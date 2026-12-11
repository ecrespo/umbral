// Package ssh is the application core for direct SSH hosts, interactive SSH PTYs, and
// remote agent execution via TargetExecutor (DD-032, REQ-RMT-004..009).
package ssh

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/ssh/domain"
	"github.com/ecrespo/umbral/internal/ssh/ports"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

const (
	defaultSearchTimeout = 30 * time.Second
	defaultExecMaxBytes  = 64 << 10
	prefixSSH            = "ssh"
	egressStatusOK       = "ok"
	egressStatusError    = "error"
)

// Config wires the direct SSH service. Store and Client are required.
type Config struct {
	Store     ports.Store
	Discover  ports.ConfigDiscoverer
	Client    ports.Client
	Bus       ports.Publisher
	EgressLog toolsports.EgressLog
	NewID     func(prefix string) string
	Now       func() time.Time
}

// Service implements ports.Service and tools/ports.TargetExecutor.
type Service struct {
	cfg      Config
	fwdMu    sync.Mutex
	forwards map[string]*activeForward
}

var (
	_ ports.Service             = (*Service)(nil)
	_ toolsports.TargetExecutor = (*Service)(nil)
)

// New constructs a direct SSH service.
func New(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, errors.New("ssh: Store is required")
	}
	if cfg.Client == nil {
		return nil, errors.New("ssh: Client is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = func(p string) string {
			return fmt.Sprintf("%s_%d", p, cfg.Now().UnixNano())
		}
	}
	return &Service{cfg: cfg}, nil
}

func (s *Service) nowMs() int64 { return s.cfg.Now().UnixMilli() }

func (s *Service) publish(ev ports.HostStateChanged) {
	if s.cfg.Bus != nil {
		s.cfg.Bus.Publish(ev)
	}
}

func (s *Service) recordEgress(ctx context.Context, host domain.Host, op string, bytesOut, bytesIn int64, status string) {
	if s.cfg.EgressLog == nil {
		return
	}
	_ = s.cfg.EgressLog.Record(ctx, llmdomain.EgressRecord{
		ThreadID:      llmdomain.ThreadOf(ctx),
		Provider:      "ssh:" + op,
		Host:          host.Address(),
		Bytes:         bytesOut + bytesIn,
		PayloadSHA256: status,
		CreatedAt:     s.nowMs(),
	})
}

// List returns all saved SSH hosts with their live connection state.
func (s *Service) List(ctx context.Context) ([]domain.Host, error) {
	hosts, err := s.cfg.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	for i := range hosts {
		if s.cfg.Client.Connected(hosts[i].Name) {
			hosts[i].State = domain.StateConnected
		} else {
			hosts[i].State = domain.StateDisconnected
		}
	}
	return hosts, nil
}

// Discover reads ~/.ssh/config read-only and merges saved host metadata.
func (s *Service) Discover(ctx context.Context) ([]domain.Host, error) {
	if s.cfg.Discover == nil {
		return nil, nil
	}
	discovered, err := s.cfg.Discover.Discover()
	if err != nil {
		return nil, err
	}
	savedByName := map[string]domain.Host{}
	if saved, listErr := s.cfg.Store.List(ctx); listErr == nil {
		for _, h := range saved {
			savedByName[h.Name] = h
		}
	}
	out := make([]domain.Host, 0, len(discovered))
	for _, h := range discovered {
		if existing, ok := savedByName[h.Name]; ok {
			existing.Source = domain.SourceSaved
			if s.cfg.Client.Connected(existing.Name) {
				existing.State = domain.StateConnected
			}
			out = append(out, existing)
			continue
		}
		h.Source = domain.SourceSSHConfig
		h.State = domain.StateUnknown
		out = append(out, h)
	}
	return out, nil
}

// Add validates and persists a new direct SSH host.
func (s *Service) Add(ctx context.Context, params domain.AddParams) (domain.Host, error) {
	v, err := domain.ValidateAdd(params)
	if err != nil {
		return domain.Host{}, err
	}
	h := domain.Host{
		ID:           s.cfg.NewID(prefixSSH),
		Name:         v.Name,
		Hostname:     v.Hostname,
		Port:         v.Port,
		Username:     v.Username,
		IdentityFile: v.IdentityFile,
		RemoteCWD:    v.RemoteCWD,
		Mode:         v.Mode,
		CreatedAt:    s.nowMs(),
		Source:       domain.SourceSaved,
		State:        domain.StateDisconnected,
	}
	added, err := s.cfg.Store.Add(ctx, h)
	if err != nil {
		return domain.Host{}, err
	}
	s.publish(ports.HostStateChanged{Name: added.Name, State: domain.StateDisconnected})
	return added, nil
}

// Remove disconnects and deletes an SSH host by alias.
func (s *Service) Remove(ctx context.Context, name string) (bool, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	if err := domain.ValidateName(name); err != nil {
		return false, err
	}
	s.closeForwardsForHost(name)
	s.cfg.Client.CloseHost(name)
	removed, err := s.cfg.Store.Remove(ctx, name)
	if err != nil {
		return false, err
	}
	if removed {
		s.publish(ports.HostStateChanged{Name: name, State: domain.StateDisconnected})
	}
	return removed, nil
}

// Get fetches one configured SSH host with live connection state.
func (s *Service) Get(ctx context.Context, name string) (domain.Host, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	if err := domain.ValidateName(name); err != nil {
		return domain.Host{}, err
	}
	h, err := s.cfg.Store.Get(ctx, name)
	if err != nil {
		return domain.Host{}, err
	}
	if s.cfg.Client.Connected(h.Name) {
		h.State = domain.StateConnected
	} else {
		h.State = domain.StateDisconnected
	}
	return h, nil
}

// Test performs an authenticated SSH handshake verifying known_hosts.
func (s *Service) Test(ctx context.Context, name string) (domain.TestResult, error) {
	h, err := s.Get(ctx, name)
	if err != nil {
		return domain.TestResult{}, err
	}
	res, testErr := s.cfg.Client.Test(ctx, h)
	if res.OK {
		_ = s.cfg.Store.TouchConnected(ctx, h.Name, s.nowMs())
		if res.Fingerprint != "" && h.KnownHostFingerprint == "" {
			_, _ = s.cfg.Store.UpdateFingerprint(ctx, h.Name, res.Fingerprint, s.nowMs())
		}
		s.recordEgress(ctx, h, "test", 0, 0, egressStatusOK)
		s.publish(ports.HostStateChanged{Name: h.Name, State: domain.StateConnected, Fingerprint: res.Fingerprint})
		return res, nil
	}
	lastErr := res.Message
	if testErr != nil && lastErr == "" {
		lastErr = testErr.Error()
	}
	s.recordEgress(ctx, h, "test", 0, 0, egressStatusError)
	s.publish(ports.HostStateChanged{Name: h.Name, State: domain.StateDisconnected, Fingerprint: res.Fingerprint, LastError: lastErr})
	return res, testErr
}

// TrustFingerprint verifies and records an explicit user-confirmed SHA-256 host key fingerprint.
func (s *Service) TrustFingerprint(ctx context.Context, name, fingerprint string) (domain.Host, error) {
	if err := domain.ValidateFingerprint(fingerprint); err != nil {
		return domain.Host{}, err
	}
	h, err := s.Get(ctx, name)
	if err != nil {
		return domain.Host{}, err
	}
	verified, err := s.cfg.Client.TrustFingerprint(ctx, h, strings.TrimSpace(fingerprint))
	if err != nil {
		s.recordEgress(ctx, h, "trust_fingerprint", 0, 0, egressStatusError)
		return domain.Host{}, err
	}
	updated, err := s.cfg.Store.UpdateFingerprint(ctx, h.Name, verified, s.nowMs())
	if err != nil {
		return domain.Host{}, err
	}
	s.recordEgress(ctx, h, "trust_fingerprint", 0, 0, egressStatusOK)
	s.publish(ports.HostStateChanged{Name: updated.Name, State: domain.StateDisconnected, Fingerprint: verified})
	return updated, nil
}

// OpenPTY opens an interactive remote SSH PTY for an ssh_direct execution target.
func (s *Service) OpenPTY(ctx context.Context, target domain.ExecutionTarget, cols, rows uint16, env map[string]string) (sessports.PTY, error) {
	if !target.IsSSHDirect() {
		return nil, fmt.Errorf("%w: OpenPTY requires an ssh:<name> execution target", domain.ErrValidation)
	}
	h, err := s.Get(ctx, target.HostName)
	if err != nil {
		return nil, err
	}
	pty, err := s.cfg.Client.OpenPTY(ctx, h, cols, rows, env)
	if err != nil {
		s.recordEgress(ctx, h, "pty", 0, 0, egressStatusError)
		return nil, err
	}
	_ = s.cfg.Store.TouchConnected(ctx, h.Name, s.nowMs())
	s.recordEgress(ctx, h, "pty", 0, 0, egressStatusOK)
	s.publish(ports.HostStateChanged{Name: h.Name, State: domain.StateConnected, Fingerprint: h.KnownHostFingerprint})
	return pty, nil
}

func (s *Service) resolveTargetHost(ctx context.Context, targetRaw string) (domain.Host, error) {
	t, err := domain.ParseExecutionTarget(targetRaw)
	if err != nil {
		return domain.Host{}, err
	}
	if !t.IsSSHDirect() {
		return domain.Host{}, fmt.Errorf("%w: target %q is not an ssh_direct host", domain.ErrValidation, targetRaw)
	}
	return s.Get(ctx, t.HostName)
}

// RunCommand executes one shell command over SSH exec on target.
func (s *Service) RunCommand(ctx context.Context, target, cwd, command string, timeoutSeconds int) (toolsports.TargetCommandResult, error) {
	h, err := s.resolveTargetHost(ctx, target)
	if err != nil {
		return toolsports.TargetCommandResult{}, err
	}
	timeout := 120 * time.Second
	if timeoutSeconds > 0 {
		timeout = time.Duration(timeoutSeconds) * time.Second
	}
	res, err := s.cfg.Client.Exec(ctx, h, cwd, command, timeout, defaultExecMaxBytes)
	status := egressStatusOK
	if err != nil {
		status = egressStatusError
	} else {
		_ = s.cfg.Store.TouchConnected(ctx, h.Name, s.nowMs())
	}
	s.recordEgress(ctx, h, "exec", int64(len(command)), int64(len(res.Output)), status)
	return toolsports.TargetCommandResult{
		ExitCode:  res.ExitCode,
		Output:    res.Output,
		Truncated: res.Truncated,
	}, err
}

// ReadFile reads a bounded remote file over SFTP.
func (s *Service) ReadFile(ctx context.Context, target, remotePath string, maxBytes int64) ([]byte, bool, error) {
	h, err := s.resolveTargetHost(ctx, target)
	if err != nil {
		return nil, false, err
	}
	data, trunc, err := s.cfg.Client.ReadFile(ctx, h, remotePath, maxBytes)
	status := egressStatusOK
	if err != nil {
		status = egressStatusError
	}
	s.recordEgress(ctx, h, "sftp_read", int64(len(remotePath)), int64(len(data)), status)
	return data, trunc, err
}

// WriteFile writes a remote file atomically over SFTP.
func (s *Service) WriteFile(ctx context.Context, target, remotePath string, data []byte) error {
	h, err := s.resolveTargetHost(ctx, target)
	if err != nil {
		return err
	}
	err = s.cfg.Client.WriteFile(ctx, h, remotePath, data)
	status := egressStatusOK
	if err != nil {
		status = egressStatusError
	}
	s.recordEgress(ctx, h, "sftp_write", int64(len(data)), 0, status)
	return err
}

// ListDir lists entries of a remote directory over SFTP.
func (s *Service) ListDir(ctx context.Context, target, remotePath string, maxEntries int) ([]toolsports.TargetDirEntry, error) {
	h, err := s.resolveTargetHost(ctx, target)
	if err != nil {
		return nil, err
	}
	entries, err := s.cfg.Client.ListDir(ctx, h, remotePath, maxEntries)
	status := egressStatusOK
	if err != nil {
		status = egressStatusError
	}
	s.recordEgress(ctx, h, "sftp_listdir", int64(len(remotePath)), int64(len(entries)), status)
	if err != nil {
		return nil, err
	}
	out := make([]toolsports.TargetDirEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, toolsports.TargetDirEntry{
			Name:  e.Name,
			IsDir: e.IsDir,
			Size:  e.Size,
		})
	}
	return out, nil
}

// Grep runs a bounded POSIX-escaped grep on the remote target.
func (s *Service) Grep(ctx context.Context, target, cwd, pattern, searchPath string, maxMatches int) (string, error) {
	h, err := s.resolveTargetHost(ctx, target)
	if err != nil {
		return "", err
	}
	if maxMatches <= 0 {
		maxMatches = 200
	}
	if strings.TrimSpace(searchPath) == "" {
		searchPath = "."
	}
	cmd := fmt.Sprintf("grep -rnE -- %s %s 2>/dev/null | head -n %d",
		domain.ShellQuote(pattern), domain.ShellQuote(searchPath), maxMatches)
	res, err := s.cfg.Client.Exec(ctx, h, cwd, cmd, defaultSearchTimeout, defaultExecMaxBytes)
	status := egressStatusOK
	if err != nil {
		status = egressStatusError
	}
	s.recordEgress(ctx, h, "grep", int64(len(pattern)), int64(len(res.Output)), status)
	if err != nil {
		return "", err
	}
	return res.Output, nil
}

// Glob runs a bounded POSIX-escaped filename search on the remote target.
func (s *Service) Glob(ctx context.Context, target, cwd, pattern string, maxMatches int) ([]string, error) {
	h, err := s.resolveTargetHost(ctx, target)
	if err != nil {
		return nil, err
	}
	if maxMatches <= 0 {
		maxMatches = 200
	}
	cmd := fmt.Sprintf("find . -name %s 2>/dev/null | sed 's|^\\./||' | sort | head -n %d",
		domain.ShellQuote(pattern), maxMatches)
	res, err := s.cfg.Client.Exec(ctx, h, cwd, cmd, defaultSearchTimeout, defaultExecMaxBytes)
	status := egressStatusOK
	if err != nil {
		status = egressStatusError
	}
	s.recordEgress(ctx, h, "glob", int64(len(pattern)), int64(len(res.Output)), status)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(res.Output), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out, nil
}

// Close tears down all active SSH port forwards and closes every pooled SSH connection.
func (s *Service) Close() error {
	s.closeForwardsForHost("")
	return s.cfg.Client.Close()
}
