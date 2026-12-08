package api

import (
	"context"
	"encoding/json"
	"testing"

	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	sshdomain "github.com/ecrespo/umbral/internal/ssh/domain"
	sshports "github.com/ecrespo/umbral/internal/ssh/ports"
)

type fakeSSHService struct {
	hosts map[string]sshdomain.Host
}

func newFakeSSHService() *fakeSSHService {
	return &fakeSSHService{hosts: map[string]sshdomain.Host{}}
}

func (f *fakeSSHService) List(_ context.Context) ([]sshdomain.Host, error) {
	out := make([]sshdomain.Host, 0, len(f.hosts))
	for _, h := range f.hosts {
		out = append(out, h)
	}
	return out, nil
}

func (f *fakeSSHService) Discover(_ context.Context) ([]sshdomain.Host, error) {
	return []sshdomain.Host{{Name: "from-cfg", Hostname: "10.0.0.9", Port: 22, Username: "ops", Mode: sshdomain.ModeDirect, Source: sshdomain.SourceSSHConfig}}, nil
}

func (f *fakeSSHService) Add(_ context.Context, p sshdomain.AddParams) (sshdomain.Host, error) {
	v, err := sshdomain.ValidateAdd(p)
	if err != nil {
		return sshdomain.Host{}, err
	}
	h := sshdomain.Host{ID: "ssh_test1", Name: v.Name, Hostname: v.Hostname, Port: v.Port, Username: v.Username, RemoteCWD: v.RemoteCWD, Mode: v.Mode, Source: sshdomain.SourceSaved, State: sshdomain.StateDisconnected}
	f.hosts[h.Name] = h
	return h, nil
}

func (f *fakeSSHService) Remove(_ context.Context, name string) (bool, error) {
	_, ok := f.hosts[name]
	delete(f.hosts, name)
	return ok, nil
}

func (f *fakeSSHService) Test(_ context.Context, name string) (sshdomain.TestResult, error) {
	h, ok := f.hosts[name]
	if !ok {
		return sshdomain.TestResult{}, sshdomain.ErrNotFound
	}
	if h.KnownHostFingerprint == "" {
		return sshdomain.TestResult{Name: name, OK: false, Fingerprint: "SHA256:0123456789abcdef0123456789abcdef0123456789a", UnknownHostKey: true, Message: "unknown host key"}, nil
	}
	return sshdomain.TestResult{Name: name, OK: true, Fingerprint: h.KnownHostFingerprint, Message: "connected"}, nil
}

func (f *fakeSSHService) TrustFingerprint(_ context.Context, name, fp string) (sshdomain.Host, error) {
	if err := sshdomain.ValidateFingerprint(fp); err != nil {
		return sshdomain.Host{}, err
	}
	h, ok := f.hosts[name]
	if !ok {
		return sshdomain.Host{}, sshdomain.ErrNotFound
	}
	h.KnownHostFingerprint = fp
	f.hosts[name] = h
	return h, nil
}

func (f *fakeSSHService) Get(_ context.Context, name string) (sshdomain.Host, error) {
	h, ok := f.hosts[name]
	if !ok {
		return sshdomain.Host{}, sshdomain.ErrNotFound
	}
	return h, nil
}

func (f *fakeSSHService) OpenPTY(_ context.Context, _ sshdomain.ExecutionTarget, _, _ uint16, _ map[string]string) (sessports.PTY, error) {
	return nil, sshdomain.ErrUnavailable
}
func (f *fakeSSHService) Close() error { return nil }

var _ sshports.Service = (*fakeSSHService)(nil)

func TestSSHRPCUserOnlyAndExecutionTarget_REQ_RMT_004(t *testing.T) {
	t.Parallel()
	s := testServerWithConfig(t, Config{SSH: newFakeSSHService()})
	c := dial(t, s)
	c.hello(s.Token(), ClientCLI)

	decodeRes := func(v, into any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal result: %v", err)
		}
		if err := json.Unmarshal(b, into); err != nil {
			t.Fatalf("unmarshal result: %v", err)
		}
	}

	// Discover ~/.ssh/config candidates.
	resp := c.call(1, "ssh.host.discover", map[string]any{})
	if resp.Error != nil {
		t.Fatalf("ssh.host.discover: %+v", resp.Error)
	}
	var disc sshHostListResult
	decodeRes(resp.Result, &disc)
	if len(disc.Hosts) != 1 || disc.Hosts[0].Name != "from-cfg" {
		t.Fatalf("discover result = %+v", disc)
	}

	// Add, test (TOFU unknown), trust_fingerprint, test (OK), list, remove.
	resp = c.call(2, "ssh.host.add", map[string]any{"name": "prod-api", "hostname": "10.0.1.5", "username": "deploy", "remote_cwd": "/srv/api"})
	if resp.Error != nil {
		t.Fatalf("ssh.host.add: %+v", resp.Error)
	}
	resp = c.call(3, "ssh.host.test", map[string]any{"name": "prod-api"})
	if resp.Error != nil {
		t.Fatalf("ssh.host.test initial: %+v", resp.Error)
	}
	var tr sshHostTestResult
	decodeRes(resp.Result, &tr)
	if tr.OK || !tr.UnknownHostKey || tr.Fingerprint == "" {
		t.Fatalf("initial test = %+v", tr)
	}
	resp = c.call(4, "ssh.host.trust_fingerprint", map[string]any{"name": "prod-api", "fingerprint": tr.Fingerprint})
	if resp.Error != nil {
		t.Fatalf("ssh.host.trust_fingerprint: %+v", resp.Error)
	}
	resp = c.call(5, "ssh.host.test", map[string]any{"name": "prod-api"})
	if resp.Error != nil {
		t.Fatalf("ssh.host.test after trust: %+v", resp.Error)
	}
	tr = sshHostTestResult{}
	decodeRes(resp.Result, &tr)
	if !tr.OK {
		t.Fatalf("test after trust = %+v", tr)
	}
	resp = c.call(6, "ssh.host.list", map[string]any{})
	if resp.Error != nil {
		t.Fatalf("ssh.host.list: %+v", resp.Error)
	}
	resp = c.call(7, "ssh.host.remove", map[string]any{"name": "prod-api"})
	if resp.Error != nil {
		t.Fatalf("ssh.host.remove: %+v", resp.Error)
	}
}
