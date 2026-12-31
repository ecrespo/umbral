package api

import (
	"context"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// racingListener delivers a connection and signals `accepted` at the moment Accept returns,
// letting a test call Server.Close concurrently with Serve's post-Accept tracking path.
type racingListener struct {
	addr      net.Addr
	accepted  chan struct{}
	closed    chan struct{}
	once      sync.Once
	delivered bool
	mu        sync.Mutex
	peers     []net.Conn
}

func (l *racingListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if !l.delivered {
		l.delivered = true
		srv, cli := net.Pipe()
		l.peers = append(l.peers, cli)
		l.mu.Unlock()
		close(l.accepted)
		return srv, nil
	}
	l.mu.Unlock()
	<-l.closed
	return nil, net.ErrClosed
}

func (l *racingListener) Close() error {
	l.once.Do(func() {
		close(l.closed)
		l.mu.Lock()
		peers := l.peers
		l.peers = nil
		l.mu.Unlock()
		for _, p := range peers {
			_ = p.Close()
		}
	})
	return nil
}

func (l *racingListener) Addr() net.Addr { return l.addr }

// TestServerCloseWhileAcceptingDoesNotRace_REQ_API_001 proves that calling Close concurrently
// with Serve accepting a connection neither races on Server.wg nor leaks an untracked conn.
func TestServerCloseWhileAcceptingDoesNotRace_REQ_API_001(t *testing.T) {
	for range 50 {
		dir := socketDir(t)
		s, err := Listen(t.Context(), Config{
			SocketPath:    filepath.Join(dir, SocketFileName),
			TokenPath:     filepath.Join(dir, TokenFileName),
			DaemonVersion: "0.1.0-test",
		})
		if err != nil {
			t.Fatalf("Listen: %v", err)
		}
		origLn := s.listener
		ln := &racingListener{
			addr:     origLn.Addr(),
			accepted: make(chan struct{}),
			closed:   make(chan struct{}),
		}
		_ = origLn.Close()
		s.listener = ln

		ctx, cancel := context.WithCancel(t.Context())
		served := make(chan error, 1)
		go func() { served <- s.Serve(ctx) }()

		<-ln.accepted
		cancel()
		_ = s.Close()

		select {
		case err := <-served:
			if err != nil {
				t.Fatalf("Serve: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Serve did not return after Close")
		}
	}
}
