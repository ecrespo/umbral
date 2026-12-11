package ssh

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/ssh/domain"
	"github.com/ecrespo/umbral/internal/ssh/ports"
)

type memStore struct {
	mu    sync.Mutex
	hosts map[string]domain.Host
}

func newMemStore() *memStore { return &memStore{hosts: map[string]domain.Host{}} }

func (m *memStore) Add(_ context.Context, h domain.Host) (domain.Host, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.hosts[h.Name]; ok {
		return domain.Host{}, domain.ErrConflict
	}
	m.hosts[h.Name] = h
	return h, nil
}

func (m *memStore) Get(_ context.Context, name string) (domain.Host, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.hosts[name]
	if !ok {
		return domain.Host{}, domain.ErrNotFound
	}
	return h, nil
}

func (m *memStore) List(_ context.Context) ([]domain.Host, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Host, 0, len(m.hosts))
	for _, h := range m.hosts {
		out = append(out, h)
	}
	return out, nil
}

func (m *memStore) Remove(_ context.Context, name string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.hosts[name]
	delete(m.hosts, name)
	return ok, nil
}

func (m *memStore) UpdateFingerprint(_ context.Context, name, fp string, nowMs int64) (domain.Host, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h, ok := m.hosts[name]
	if !ok {
		return domain.Host{}, domain.ErrNotFound
	}
	h.KnownHostFingerprint = fp
	h.LastConnectedAt = nowMs
	m.hosts[name] = h
	return h, nil
}

func (m *memStore) TouchConnected(_ context.Context, name string, nowMs int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if h, ok := m.hosts[name]; ok {
		h.LastConnectedAt = nowMs
		m.hosts[name] = h
	}
	return nil
}

type fakeClient struct {
	mu        sync.Mutex
	trusted   map[string]string
	connected map[string]bool
	files     map[string][]byte
	lastExec  string
	dialTCPFn func(ctx context.Context, host domain.Host, addr string) (net.Conn, error)
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		trusted:   map[string]string{},
		connected: map[string]bool{},
		files:     map[string][]byte{},
	}
}

const sampleFP = "SHA256:0123456789abcdef0123456789abcdef0123456789a"

func (f *fakeClient) Test(_ context.Context, h domain.Host) (domain.TestResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.trusted[h.Name] == "" {
		return domain.TestResult{Name: h.Name, OK: false, Fingerprint: sampleFP, UnknownHostKey: true, Message: "unknown host key"}, nil
	}
	f.connected[h.Name] = true
	return domain.TestResult{Name: h.Name, OK: true, Fingerprint: f.trusted[h.Name], Message: "connected"}, nil
}

func (f *fakeClient) TrustFingerprint(_ context.Context, h domain.Host, fp string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if fp != sampleFP {
		return "", &domain.HostKeyMismatchError{Host: h.Name, Presented: sampleFP, Expected: fp}
	}
	f.trusted[h.Name] = fp
	return fp, nil
}

func (f *fakeClient) OpenPTY(_ context.Context, _ domain.Host, _, _ uint16, _ map[string]string) (sessports.PTY, error) {
	return nil, errors.New("not implemented in fake")
}

func (f *fakeClient) Exec(_ context.Context, _ domain.Host, _, cmd string, _ time.Duration, _ int) (ports.ExecResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastExec = cmd
	if strings.HasPrefix(cmd, "grep ") {
		return ports.ExecResult{ExitCode: 0, Output: "app.go:1:hello\n"}, nil
	}
	if strings.HasPrefix(cmd, "find ") {
		return ports.ExecResult{ExitCode: 0, Output: "app.go\n"}, nil
	}
	return ports.ExecResult{ExitCode: 0, Output: "remote-cmd-output\n"}, nil
}

func (f *fakeClient) ReadFile(_ context.Context, _ domain.Host, path string, _ int64) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.files[path]
	if !ok {
		return nil, false, errors.New("not found")
	}
	return b, false, nil
}

func (f *fakeClient) WriteFile(_ context.Context, _ domain.Host, path string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[path] = append([]byte(nil), data...)
	return nil
}

func (f *fakeClient) ListDir(_ context.Context, _ domain.Host, _ string, _ int) ([]ports.DirEntry, error) {
	return []ports.DirEntry{{Name: "app.go", IsDir: false, Size: 12}}, nil
}

func (f *fakeClient) DialTCP(ctx context.Context, host domain.Host, addr string) (net.Conn, error) {
	if f.dialTCPFn != nil {
		return f.dialTCPFn(ctx, host, addr)
	}
	return nil, domain.ErrUnavailable
}

func (f *fakeClient) Connected(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connected[name]
}

func (f *fakeClient) CloseHost(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.connected, name)
}
func (f *fakeClient) Close() error { return nil }

type fakeEgress struct {
	mu      sync.Mutex
	records []llmdomain.EgressRecord
}

func (e *fakeEgress) Record(_ context.Context, rec llmdomain.EgressRecord) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.records = append(e.records, rec)
	return nil
}

func TestSSHRecordingAndAgentEndToEnd_REQ_RMT_008(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	eg := &fakeEgress{}
	cli := newFakeClient()
	svc, err := New(Config{
		Store:     newMemStore(),
		Client:    cli,
		EgressLog: eg,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	h, err := svc.Add(ctx, domain.AddParams{Name: "prod-api", Hostname: "10.1.2.3", Username: "deploy", RemoteCWD: "/srv/api"})
	if err != nil || h.Name != "prod-api" {
		t.Fatalf("Add: (%+v, %v)", h, err)
	}

	// First test yields UnknownHostKey TOFU prompt.
	res, err := svc.Test(ctx, "prod-api")
	if err != nil || res.OK || !res.UnknownHostKey || res.Fingerprint != sampleFP {
		t.Fatalf("initial Test = (%+v, %v)", res, err)
	}

	// Trust SHA-256 fingerprint, then test succeeds.
	if _, err := svc.TrustFingerprint(ctx, "prod-api", sampleFP); err != nil {
		t.Fatalf("TrustFingerprint: %v", err)
	}
	res, err = svc.Test(ctx, "prod-api")
	if err != nil || !res.OK {
		t.Fatalf("Test after trust = (%+v, %v)", res, err)
	}

	// TargetExecutor routes exec, SFTP write/read/listdir, grep, glob and records egress_log!
	cmdRes, err := svc.RunCommand(ctx, "ssh:prod-api", "/srv/api", "uname -a", 10)
	if err != nil || cmdRes.ExitCode != 0 || !strings.Contains(cmdRes.Output, "remote-cmd-output") {
		t.Fatalf("RunCommand = (%+v, %v)", cmdRes, err)
	}
	if err := svc.WriteFile(ctx, "ssh:prod-api", "/srv/api/app.go", []byte("package main\n")); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	data, _, err := svc.ReadFile(ctx, "ssh:prod-api", "/srv/api/app.go", 4096)
	if err != nil || string(data) != "package main\n" {
		t.Fatalf("ReadFile = (%q, %v)", string(data), err)
	}
	entries, err := svc.ListDir(ctx, "ssh:prod-api", "/srv/api", 50)
	if err != nil || len(entries) != 1 || entries[0].Name != "app.go" {
		t.Fatalf("ListDir = (%+v, %v)", entries, err)
	}
	grepOut, err := svc.Grep(ctx, "ssh:prod-api", "/srv/api", "hello", ".", 50)
	if err != nil || !strings.Contains(grepOut, "app.go:1:hello") {
		t.Fatalf("Grep = (%q, %v)", grepOut, err)
	}
	globOut, err := svc.Glob(ctx, "ssh:prod-api", "/srv/api", "*.go", 50)
	if err != nil || len(globOut) != 1 || globOut[0] != "app.go" {
		t.Fatalf("Glob = (%+v, %v)", globOut, err)
	}

	eg.mu.Lock()
	egCount := len(eg.records)
	eg.mu.Unlock()
	if egCount < 6 {
		t.Fatalf("expected egress_log records for remote SSH operations, got %d", egCount)
	}
}
