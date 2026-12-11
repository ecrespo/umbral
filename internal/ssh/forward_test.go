package ssh

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/ecrespo/umbral/internal/ssh/domain"
)

func TestSSHPortForwardLoopbackOnlyAndTeardown_REQ_RMT_011(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Spin up a local echo server standing in for the remote 127.0.0.1:8080 service.
	remoteLn, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = remoteLn.Close() }()
	go func() {
		for {
			c, acceptErr := remoteLn.Accept()
			if acceptErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }()
				_, _ = io.Copy(conn, conn)
			}(c)
		}
	}()

	st := newMemStore()
	fc := newFakeClient()
	var dialMu sync.Mutex
	var dialedAddr string
	fc.dialTCPFn = func(dialCtx context.Context, _ domain.Host, addr string) (net.Conn, error) {
		dialMu.Lock()
		dialedAddr = addr
		dialMu.Unlock()
		d := net.Dialer{}
		return d.DialContext(dialCtx, "tcp", remoteLn.Addr().String())
	}
	svc, err := New(Config{Store: st, Client: fc})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Close() }()

	if _, err := svc.Add(ctx, domain.AddParams{Name: "prod", Hostname: "10.0.0.5", Username: "ops"}); err != nil {
		t.Fatal(err)
	}

	// 1. Non-loopback remote_host MUST be rejected with ErrValidation (security invariant).
	if _, err := svc.ForwardAdd(ctx, domain.ForwardParams{
		Host:       "prod",
		RemoteHost: "169.254.169.254",
		RemotePort: 80,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("non-loopback remote_host err = %v, want ErrValidation", err)
	}

	// 2. Valid forward binds strictly to 127.0.0.1 and proxies data bidirectionally.
	fwd, err := svc.ForwardAdd(ctx, domain.ForwardParams{
		Host:       "prod",
		RemotePort: 8080,
	})
	if err != nil {
		t.Fatalf("ForwardAdd: %v", err)
	}
	if !strings.HasPrefix(fwd.LocalAddr, "127.0.0.1:") {
		t.Fatalf("LocalAddr = %q, must bind strictly to 127.0.0.1", fwd.LocalAddr)
	}
	if fwd.RemoteHost != "127.0.0.1" || fwd.RemotePort != 8080 || fwd.State != domain.ForwardStateActive {
		t.Fatalf("unexpected forward = %+v", fwd)
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", fwd.LocalAddr)
	if err != nil {
		t.Fatalf("dial local forward: %v", err)
	}
	if _, err := conn.Write([]byte("ping-umbral")); err != nil {
		t.Fatal(err)
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
	reply, err := io.ReadAll(conn)
	_ = conn.Close()
	if err != nil || string(reply) != "ping-umbral" {
		t.Fatalf("proxied echo = %q (err=%v), want ping-umbral", reply, err)
	}
	dialMu.Lock()
	gotDialed := dialedAddr
	dialMu.Unlock()
	if gotDialed != "127.0.0.1:8080" {
		t.Fatalf("SSH DialTCP target = %q, want 127.0.0.1:8080", gotDialed)
	}

	// 3. ForwardList returns the active forward.
	list, err := svc.ForwardList(ctx, "prod")
	if err != nil || len(list) != 1 || list[0].ID != fwd.ID {
		t.Fatalf("ForwardList = %+v (err=%v), want 1 forward", list, err)
	}

	// 4. ForwardRemove closes listener cleanly so subsequent dials fail.
	removed, err := svc.ForwardRemove(ctx, fwd.ID)
	if err != nil || !removed {
		t.Fatalf("ForwardRemove = (%v, %v), want (true, nil)", removed, err)
	}
	if c2, dialErr := dialer.DialContext(ctx, "tcp", fwd.LocalAddr); dialErr == nil {
		_ = c2.Close()
		t.Fatal("expected local listener to be closed after ForwardRemove")
	}

	// 5. Removing host or closing Service tears down remaining forwards automatically.
	fwd2, err := svc.ForwardAdd(ctx, domain.ForwardParams{Host: "prod", RemotePort: 9090})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	if c3, dialErr := dialer.DialContext(ctx, "tcp", fwd2.LocalAddr); dialErr == nil {
		_ = c3.Close()
		t.Fatal("expected forward to close on Service.Close()")
	}
}
