// Package sshclient provides a pooled, strict-known_hosts SSH client supporting ssh-agent
// and keyring-backed private key auth, interactive SSH PTYs, bounded SSH exec, and atomic
// pure-Go SFTP file operations (DD-032, REQ-RMT-004, REQ-RMT-005, REQ-RMT-006).
package sshclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"github.com/skeema/knownhosts"
	sshagent "github.com/xanzy/ssh-agent"
	"golang.org/x/crypto/ssh"

	secports "github.com/ecrespo/umbral/internal/security/ports"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/ssh/domain"
	"github.com/ecrespo/umbral/internal/ssh/ports"
)

const (
	defaultDialTimeout = 10 * time.Second
	defaultExecTimeout = 120 * time.Second
	defaultExecMaxOut  = 64 << 10
)

// Config configures the SSH client pool.
type Config struct {
	// KnownHostsPath overrides ~/.ssh/known_hosts (required for isolated tests).
	KnownHostsPath string
	// Keyring resolves optional passphrases stored as keyring:<path>.
	Keyring secports.Keyring
	// DialTimeout bounds TCP + SSH handshakes (defaults to 10s).
	DialTimeout time.Duration
	// ExtraSigners supplies additional public-key signers (primarily for hermetic tests).
	ExtraSigners []ssh.Signer
	// DisableDefaultAgent skips reading SSH_AUTH_SOCK and ~/.ssh/id_* (for hermetic tests).
	DisableDefaultAgent bool
}

// Client implements ports.Client with strict known_hosts verification (never InsecureIgnoreHostKey).
type Client struct {
	cfg Config

	khMu sync.Mutex
	mu   sync.Mutex
	pool map[string]*pooledConn
}

type pooledConn struct {
	client      *ssh.Client
	fingerprint string
}

var _ ports.Client = (*Client)(nil)

// New creates a new pooled SSH client.
func New(cfg Config) *Client {
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = defaultDialTimeout
	}
	if cfg.KnownHostsPath == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cfg.KnownHostsPath = filepath.Join(home, ".ssh", "known_hosts")
		}
	}
	return &Client{
		cfg:  cfg,
		pool: map[string]*pooledConn{},
	}
}

// Test verifies host-key trust and authentication against host, returning structured
// UnknownHostKey / HostKeyMismatch results so clients can run explicit SHA-256 TOFU prompts.
func (c *Client) Test(ctx context.Context, host domain.Host) (domain.TestResult, error) {
	c.CloseHost(host.Name)
	pc, err := c.dial(ctx, host)
	if err != nil {
		var unk *domain.UnknownHostKeyError
		if errors.As(err, &unk) {
			return domain.TestResult{
				Name:           host.Name,
				OK:             false,
				Fingerprint:    unk.Fingerprint,
				UnknownHostKey: true,
				Message:        unk.Error(),
			}, nil
		}
		var mm *domain.HostKeyMismatchError
		if errors.As(err, &mm) {
			return domain.TestResult{
				Name:            host.Name,
				OK:              false,
				Fingerprint:     mm.Presented,
				HostKeyMismatch: true,
				Message:         mm.Error(),
			}, nil
		}
		return domain.TestResult{
			Name:    host.Name,
			OK:      false,
			Message: err.Error(),
		}, err
	}
	c.mu.Lock()
	c.pool[host.Name] = pc
	c.mu.Unlock()
	return domain.TestResult{
		Name:        host.Name,
		OK:          true,
		Fingerprint: pc.fingerprint,
		Message:     fmt.Sprintf("connected to %s (%s)", host.Address(), pc.fingerprint),
	}, nil
}

var errProbeCaptured = errors.New("sshclient: host key probe captured")

// TrustFingerprint probes the remote server's public host key, verifies its SHA-256
// fingerprint matches expectedFingerprint, and writes it to known_hosts (mode 0600).
func (c *Client) TrustFingerprint(ctx context.Context, host domain.Host, expectedFingerprint string) (string, error) {
	if err := domain.ValidateFingerprint(expectedFingerprint); err != nil {
		return "", err
	}
	var capturedKey ssh.PublicKey
	var capturedAddr string
	sshCfg := &ssh.ClientConfig{
		User:    resolveUsername(host.Username),
		Timeout: c.cfg.DialTimeout,
		HostKeyCallback: func(hostname string, _ net.Addr, key ssh.PublicKey) error {
			capturedKey = key
			capturedAddr = hostname
			return errProbeCaptured
		},
	}
	conn, err := dialContextTCP(ctx, host.Address(), c.cfg.DialTimeout)
	if err != nil {
		return "", fmt.Errorf("%w: %w", domain.ErrUnavailable, err)
	}
	defer func() { _ = conn.Close() }()
	_, _, _, _ = ssh.NewClientConn(conn, host.Address(), sshCfg)
	if capturedKey == nil {
		return "", fmt.Errorf("%w: server presented no host key", domain.ErrUnavailable)
	}
	presented := ssh.FingerprintSHA256(capturedKey)
	if presented != strings.TrimSpace(expectedFingerprint) {
		return "", &domain.HostKeyMismatchError{
			Host:      host.Name,
			Presented: presented,
			Expected:  expectedFingerprint,
		}
	}
	if err := c.appendKnownHost(capturedAddr, host.Address(), capturedKey); err != nil {
		return "", err
	}
	return presented, nil
}

func (c *Client) appendKnownHost(capturedAddr, addr string, key ssh.PublicKey) error {
	if c.cfg.KnownHostsPath == "" {
		return errors.New("sshclient: known_hosts path is not configured")
	}
	c.khMu.Lock()
	defer c.khMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(c.cfg.KnownHostsPath), 0o700); err != nil {
		return fmt.Errorf("sshclient: mkdir known_hosts dir: %w", err)
	}
	target := capturedAddr
	if target == "" {
		target = addr
	}
	norm := knownhosts.Normalize(target)
	line := knownhosts.Line([]string{norm}, key) + "\n"
	f, err := os.OpenFile(c.cfg.KnownHostsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("sshclient: open known_hosts: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(line); err != nil {
		return fmt.Errorf("sshclient: write known_hosts: %w", err)
	}
	return nil
}

// OpenPTY opens an interactive remote shell PTY implementing sessions/ports.PTY (REQ-RMT-005).
func (c *Client) OpenPTY(ctx context.Context, host domain.Host, cols, rows uint16, env map[string]string) (sessports.PTY, error) {
	pc, err := c.getOrDial(ctx, host)
	if err != nil {
		return nil, err
	}
	pty, err := openSSHPTY(pc.client, cols, rows, env)
	if err != nil {
		c.CloseHost(host.Name)
		pc, err = c.dial(ctx, host)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.pool[host.Name] = pc
		c.mu.Unlock()
		return openSSHPTY(pc.client, cols, rows, env)
	}
	return pty, nil
}

// Exec executes one command on the remote host with bounded output and timeout (REQ-RMT-006).
func (c *Client) Exec(ctx context.Context, host domain.Host, cwd, command string, timeout time.Duration, maxBytes int) (ports.ExecResult, error) {
	if timeout <= 0 {
		timeout = defaultExecTimeout
	}
	if maxBytes <= 0 {
		maxBytes = defaultExecMaxOut
	}
	pc, err := c.getOrDial(ctx, host)
	if err != nil {
		return ports.ExecResult{}, err
	}
	sess, err := pc.client.NewSession()
	if err != nil {
		c.CloseHost(host.Name)
		pc, err = c.dial(ctx, host)
		if err != nil {
			return ports.ExecResult{}, err
		}
		c.mu.Lock()
		c.pool[host.Name] = pc
		c.mu.Unlock()
		sess, err = pc.client.NewSession()
		if err != nil {
			return ports.ExecResult{}, fmt.Errorf("%w: open ssh session: %w", domain.ErrUnavailable, err)
		}
	}
	defer func() { _ = sess.Close() }()

	effectiveCwd := strings.TrimSpace(cwd)
	if effectiveCwd == "" {
		effectiveCwd = strings.TrimSpace(host.RemoteCWD)
	}
	cmdLine := command
	if effectiveCwd != "" {
		cmdLine = fmt.Sprintf("cd -- %s && %s", domain.ShellQuote(effectiveCwd), command)
	}

	out := &limitedBuffer{limit: maxBytes}
	sess.Stdout = out
	sess.Stderr = out

	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var runErr error
	done := make(chan struct{})
	go func() {
		runErr = sess.Run(cmdLine)
		close(done)
	}()

	select {
	case <-done:
		exitCode := 0
		if runErr != nil {
			var ee *ssh.ExitError
			if errors.As(runErr, &ee) {
				exitCode = ee.ExitStatus()
			} else {
				return ports.ExecResult{Output: out.String(), Truncated: out.truncated}, runErr
			}
		}
		return ports.ExecResult{
			ExitCode:  exitCode,
			Output:    out.String(),
			Truncated: out.truncated,
		}, nil
	case <-execCtx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		<-done
		return ports.ExecResult{
			ExitCode:  124,
			Output:    out.String(),
			Truncated: out.truncated,
		}, execCtx.Err()
	}
}

// ReadFile reads a regular remote file over pure-Go SFTP up to maxBytes (REQ-RMT-006).
func (c *Client) ReadFile(ctx context.Context, host domain.Host, remotePath string, maxBytes int64) ([]byte, bool, error) {
	sc, err := c.openSFTP(ctx, host)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = sc.Close() }()

	info, err := sc.Stat(remotePath)
	if err != nil {
		return nil, false, err
	}
	if info.IsDir() {
		return nil, false, fmt.Errorf("%s is a directory", remotePath)
	}
	f, err := sc.Open(remotePath)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()

	if maxBytes <= 0 {
		maxBytes = 256 << 10
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, false, err
	}
	truncated := int64(len(data)) > maxBytes
	if truncated {
		data = data[:maxBytes]
	}
	return data, truncated, nil
}

// WriteFile writes data atomically over pure-Go SFTP (temp file + rename, REQ-RMT-006).
func (c *Client) WriteFile(ctx context.Context, host domain.Host, remotePath string, data []byte) error {
	sc, err := c.openSFTP(ctx, host)
	if err != nil {
		return err
	}
	defer func() { _ = sc.Close() }()

	dir := path.Dir(remotePath)
	if dir != "" && dir != "." && dir != "/" {
		if err := sc.MkdirAll(dir); err != nil {
			return fmt.Errorf("sftp mkdir %s: %w", dir, err)
		}
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	tmpPath := path.Join(dir, fmt.Sprintf(".umbral-tmp-%s", hex.EncodeToString(rnd[:])))
	f, err := sc.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		return fmt.Errorf("sftp create temp: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = sc.Remove(tmpPath)
		return fmt.Errorf("sftp write temp: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = sc.Remove(tmpPath)
		return fmt.Errorf("sftp close temp: %w", err)
	}
	if err := sc.PosixRename(tmpPath, remotePath); err != nil {
		// Fall back for SFTP servers without the posix-rename extension.
		_ = sc.Remove(remotePath)
		if renErr := sc.Rename(tmpPath, remotePath); renErr != nil {
			_ = sc.Remove(tmpPath)
			return fmt.Errorf("sftp rename: %w", renErr)
		}
	}
	return nil
}

// ListDir lists sorted entries of a remote directory over pure-Go SFTP (REQ-RMT-006).
func (c *Client) ListDir(ctx context.Context, host domain.Host, remotePath string, maxEntries int) ([]ports.DirEntry, error) {
	sc, err := c.openSFTP(ctx, host)
	if err != nil {
		return nil, err
	}
	defer func() { _ = sc.Close() }()

	entries, err := sc.ReadDir(remotePath)
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	if maxEntries > 0 && len(entries) > maxEntries {
		entries = entries[:maxEntries]
	}
	out := make([]ports.DirEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, ports.DirEntry{
			Name:  e.Name(),
			IsDir: e.IsDir(),
			Size:  e.Size(),
		})
	}
	return out, nil
}

func (c *Client) openSFTP(ctx context.Context, host domain.Host) (*sftp.Client, error) {
	pc, err := c.getOrDial(ctx, host)
	if err != nil {
		return nil, err
	}
	sc, err := sftp.NewClient(pc.client)
	if err != nil {
		c.CloseHost(host.Name)
		pc, err = c.dial(ctx, host)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.pool[host.Name] = pc
		c.mu.Unlock()
		return sftp.NewClient(pc.client)
	}
	return sc, nil
}

// DialTCP opens a direct-tcpip stream to addr through the pooled SSH connection for host (REQ-RMT-011).
func (c *Client) DialTCP(ctx context.Context, host domain.Host, addr string) (net.Conn, error) {
	pc, err := c.getOrDial(ctx, host)
	if err != nil {
		return nil, err
	}
	conn, err := pc.client.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("%w: dial %s via %s: %w", domain.ErrUnavailable, addr, host.Name, err)
	}
	return conn, nil
}

// Connected reports whether a pooled SSH connection is currently held for host name.
func (c *Client) Connected(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.pool[name]
	return ok
}

// CloseHost closes and removes any pooled connection for host name.
func (c *Client) CloseHost(name string) {
	c.mu.Lock()
	pc, ok := c.pool[name]
	delete(c.pool, name)
	c.mu.Unlock()
	if ok && pc != nil && pc.client != nil {
		_ = pc.client.Close()
	}
}

// Close closes every pooled SSH connection.
func (c *Client) Close() error {
	c.mu.Lock()
	conns := make([]*pooledConn, 0, len(c.pool))
	for k, pc := range c.pool {
		conns = append(conns, pc)
		delete(c.pool, k)
	}
	c.mu.Unlock()
	for _, pc := range conns {
		if pc != nil && pc.client != nil {
			_ = pc.client.Close()
		}
	}
	return nil
}

func (c *Client) getOrDial(ctx context.Context, host domain.Host) (*pooledConn, error) {
	c.mu.Lock()
	if pc, ok := c.pool[host.Name]; ok && pc != nil && pc.client != nil {
		c.mu.Unlock()
		return pc, nil
	}
	c.mu.Unlock()

	pc, err := c.dial(ctx, host)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if old, ok := c.pool[host.Name]; ok && old != nil && old.client != nil {
		_ = old.client.Close()
	}
	c.pool[host.Name] = pc
	c.mu.Unlock()
	return pc, nil
}

func (c *Client) dial(ctx context.Context, host domain.Host) (*pooledConn, error) {
	authMethods, closeAgent := c.authMethods(ctx, host)
	defer closeAgent()
	if len(authMethods) == 0 {
		return nil, fmt.Errorf("%w: no ssh-agent or private key available (password auth is disabled)", domain.ErrAuthFailed)
	}

	var verifiedFP string
	hostKeyCB, hostKeyAlgs, err := c.hostKeyConfig(host, &verifiedFP)
	if err != nil {
		return nil, err
	}
	sshCfg := &ssh.ClientConfig{
		User:              resolveUsername(host.Username),
		Auth:              authMethods,
		HostKeyCallback:   hostKeyCB,
		HostKeyAlgorithms: hostKeyAlgs,
		Timeout:           c.cfg.DialTimeout,
	}
	rawConn, err := dialContextTCP(ctx, host.Address(), c.cfg.DialTimeout)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrUnavailable, err)
	}
	cc, chans, reqs, err := ssh.NewClientConn(rawConn, host.Address(), sshCfg)
	if err != nil {
		_ = rawConn.Close()
		var unk *domain.UnknownHostKeyError
		var mm *domain.HostKeyMismatchError
		if errors.As(err, &unk) || errors.As(err, &mm) {
			return nil, err
		}
		if strings.Contains(strings.ToLower(err.Error()), "unable to authenticate") {
			return nil, fmt.Errorf("%w: %w", domain.ErrAuthFailed, err)
		}
		return nil, fmt.Errorf("%w: %w", domain.ErrUnavailable, err)
	}
	return &pooledConn{
		client:      ssh.NewClient(cc, chans, reqs),
		fingerprint: verifiedFP,
	}, nil
}

func (c *Client) hostKeyConfig(host domain.Host, verifiedFP *string) (ssh.HostKeyCallback, []string, error) {
	var khDB *knownhosts.HostKeyDB
	var hostKeyAlgs []string
	if c.cfg.KnownHostsPath != "" {
		c.khMu.Lock()
		db, err := knownhosts.NewDB(c.cfg.KnownHostsPath)
		c.khMu.Unlock()
		if err != nil && !os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("sshclient: read known_hosts: %w", err)
		}
		khDB = db
		if khDB != nil {
			if algs := khDB.HostKeyAlgorithms(host.Address()); len(algs) > 0 {
				hostKeyAlgs = algs
			}
		}
	}

	cb := func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		presented := ssh.FingerprintSHA256(key)
		if host.KnownHostFingerprint != "" && host.KnownHostFingerprint != presented {
			return &domain.HostKeyMismatchError{
				Host:      host.Name,
				Presented: presented,
				Expected:  host.KnownHostFingerprint,
			}
		}
		if khDB != nil {
			err := khDB.HostKeyCallback()(hostname, remote, key)
			if err == nil {
				*verifiedFP = presented
				return nil
			}
			if knownhosts.IsHostKeyChanged(err) {
				return &domain.HostKeyMismatchError{
					Host:      host.Name,
					Presented: presented,
					Expected:  "known_hosts entry",
				}
			}
			if knownhosts.IsHostUnknown(err) {
				if host.KnownHostFingerprint != "" && host.KnownHostFingerprint == presented {
					*verifiedFP = presented
					return nil
				}
				return &domain.UnknownHostKeyError{
					Host:           host.Name,
					Fingerprint:    presented,
					KeyType:        key.Type(),
					AuthorizedLine: knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key),
				}
			}
			return err
		}
		if host.KnownHostFingerprint != "" && host.KnownHostFingerprint == presented {
			*verifiedFP = presented
			return nil
		}
		return &domain.UnknownHostKeyError{
			Host:           host.Name,
			Fingerprint:    presented,
			KeyType:        key.Type(),
			AuthorizedLine: knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key),
		}
	}
	return cb, hostKeyAlgs, nil
}

func (c *Client) authMethods(ctx context.Context, host domain.Host) ([]ssh.AuthMethod, func()) {
	var closers []io.Closer
	cleanup := func() {
		for _, cl := range closers {
			_ = cl.Close()
		}
	}

	// golang.org/x/crypto/ssh only invokes the FIRST AuthMethod for a given RFC 4252
	// method name ("publickey"). Combine all signers (explicit IdentityFile first,
	// matching OpenSSH priority, then ExtraSigners, ssh-agent, and default ~/.ssh keys)
	// into a single deduplicated publickey AuthMethod.
	seen := make(map[string]struct{})
	var allSigners []ssh.Signer
	addSigner := func(s ssh.Signer) {
		if s == nil {
			return
		}
		pub := string(s.PublicKey().Marshal())
		if _, dup := seen[pub]; dup {
			return
		}
		seen[pub] = struct{}{}
		allSigners = append(allSigners, s)
	}

	if rawPath := strings.Trim(strings.TrimSpace(host.IdentityFile), "\"'"); rawPath != "" {
		if s, err := c.loadSigner(ctx, expandTilde(rawPath), host.Name); err == nil {
			addSigner(s)
		}
	}
	for _, s := range c.cfg.ExtraSigners {
		addSigner(s)
	}
	if !c.cfg.DisableDefaultAgent {
		if ag, rawConn, err := sshagent.New(); err == nil && ag != nil {
			if rawConn != nil {
				closers = append(closers, rawConn)
			}
			if agSigners, err := ag.Signers(); err == nil {
				for _, s := range agSigners {
					addSigner(s)
				}
			}
		}
	}
	if strings.TrimSpace(host.IdentityFile) == "" && !c.cfg.DisableDefaultAgent {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			for _, p := range []string{
				filepath.Join(home, ".ssh", "id_ed25519"),
				filepath.Join(home, ".ssh", "id_ecdsa"),
				filepath.Join(home, ".ssh", "id_rsa"),
			} {
				if s, err := c.loadSigner(ctx, p, host.Name); err == nil {
					addSigner(s)
				}
			}
		}
	}

	if len(allSigners) == 0 {
		return nil, cleanup
	}
	return []ssh.AuthMethod{ssh.PublicKeys(allSigners...)}, cleanup
}

func (c *Client) loadSigner(ctx context.Context, keyPath, hostName string) (ssh.Signer, error) {
	if strings.HasPrefix(keyPath, "keyring:") {
		if c.cfg.Keyring == nil {
			return nil, errors.New("keyring unavailable")
		}
		raw, err := c.cfg.Keyring.Get(ctx, strings.TrimPrefix(keyPath, "keyring:"))
		if err != nil {
			return nil, err
		}
		return ssh.ParsePrivateKey([]byte(raw))
	}
	root, err := os.OpenRoot(filepath.Dir(keyPath))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	raw, err := root.ReadFile(filepath.Base(keyPath))
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err == nil {
		return signer, nil
	}
	var passErr *ssh.PassphraseMissingError
	if errors.As(err, &passErr) && c.cfg.Keyring != nil {
		if pass, kerr := c.cfg.Keyring.Get(ctx, "ssh/"+hostName+"/passphrase"); kerr == nil && pass != "" {
			return ssh.ParsePrivateKeyWithPassphrase(raw, []byte(pass))
		}
	}
	return nil, err
}

func dialContextTCP(ctx context.Context, addr string, timeout time.Duration) (net.Conn, error) {
	d := net.Dialer{Timeout: timeout}
	return d.DialContext(ctx, "tcp", addr)
}

func resolveUsername(u string) string {
	if strings.TrimSpace(u) != "" {
		return strings.TrimSpace(u)
	}
	if cur, err := user.Current(); err == nil && cur.Username != "" {
		return cur.Username
	}
	return "root"
}

func expandTilde(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		return b.buf.Write(p)
	}
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		b.truncated = true
		return len(p), nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		b.truncated = true
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
