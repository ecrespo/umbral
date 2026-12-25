package sshclient

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"github.com/skeema/knownhosts"
	"golang.org/x/crypto/ssh"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/ssh/domain"
)

// fakeSSHServer is a real in-memory SSH2 + SFTP + interactive PTY server for hermetic TDD.
type fakeSSHServer struct {
	addr        string
	port        int
	hostKey     ssh.Signer
	fingerprint string
	clientKey   ssh.Signer
	ln          net.Listener
	rootDir     string

	mu       sync.Mutex
	resizes  [][2]uint32
	signals  []string
	execCmds []string
}

func startFakeSSHServer(t *testing.T, rootDir string) *fakeSSHServer {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}
	_, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	clientSigner, err := ssh.NewSignerFromKey(clientPriv)
	if err != nil {
		t.Fatalf("client signer: %v", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	srv := &fakeSSHServer{
		addr:        ln.Addr().String(),
		port:        port,
		hostKey:     hostSigner,
		fingerprint: ssh.FingerprintSHA256(hostSigner.PublicKey()),
		clientKey:   clientSigner,
		ln:          ln,
		rootDir:     rootDir,
	}

	sshCfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), clientSigner.PublicKey().Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unknown client key")
		},
	}
	sshCfg.AddHostKey(hostSigner)

	go srv.serve(sshCfg)
	t.Cleanup(func() { _ = ln.Close() })
	return srv
}

func (s *fakeSSHServer) serve(cfg *ssh.ServerConfig) {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn, cfg)
	}
}

func (s *fakeSSHServer) handleConn(raw net.Conn, cfg *ssh.ServerConfig) {
	defer func() { _ = raw.Close() }()
	sc, chans, reqs, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	defer func() { _ = sc.Close() }()
	go ssh.DiscardRequests(reqs)
	for newCh := range chans {
		if newCh.ChannelType() != "session" {
			_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
			continue
		}
		ch, chReqs, err := newCh.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, chReqs)
	}
}

func (s *fakeSSHServer) handleSession(ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer func() { _ = ch.Close() }()
	for req := range reqs {
		switch req.Type {
		case "pty-req":
			_ = req.Reply(true, nil)
		case "env":
			_ = req.Reply(true, nil)
		case "window-change":
			if len(req.Payload) >= 8 {
				cols := binary.BigEndian.Uint32(req.Payload[0:4])
				rows := binary.BigEndian.Uint32(req.Payload[4:8])
				s.mu.Lock()
				s.resizes = append(s.resizes, [2]uint32{cols, rows})
				s.mu.Unlock()
			}
			_ = req.Reply(true, nil)
		case "signal":
			var p struct{ Name string }
			if ssh.Unmarshal(req.Payload, &p) == nil {
				s.mu.Lock()
				s.signals = append(s.signals, p.Name)
				s.mu.Unlock()
			}
			_ = req.Reply(true, nil)
		case "shell":
			_ = req.Reply(true, nil)
			go func() {
				_, _ = io.WriteString(ch, "welcome-ssh-pty\r\n")
				buf := make([]byte, 256)
				for {
					n, err := ch.Read(buf)
					if n > 0 {
						line := string(buf[:n])
						_, _ = io.WriteString(ch, "echo:"+line)
						if strings.Contains(line, "exit") {
							_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
							_ = ch.Close()
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()
		case "exec":
			var p struct{ Command string }
			if err := ssh.Unmarshal(req.Payload, &p); err != nil {
				_ = req.Reply(false, nil)
				continue
			}
			s.mu.Lock()
			s.execCmds = append(s.execCmds, p.Command)
			s.mu.Unlock()
			_ = req.Reply(true, nil)
			go func(cmdStr string) {
				var cmd *exec.Cmd
				if runtime.GOOS == "windows" {
					cmd = exec.CommandContext(context.Background(), "cmd", "/C", cmdStr)
				} else {
					cmd = exec.CommandContext(context.Background(), "sh", "-c", cmdStr)
				}
				cmd.Dir = s.rootDir
				out, runErr := cmd.CombinedOutput()
				_, _ = ch.Write(out)
				var code uint32
				if runErr != nil {
					var ee *exec.ExitError
					if errors.As(runErr, &ee) {
						code = uint32(ee.ExitCode())
					} else {
						code = 1
					}
				}
				_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{code}))
				_ = ch.Close()
			}(p.Command)
		case "subsystem":
			var p struct{ Name string }
			if err := ssh.Unmarshal(req.Payload, &p); err == nil && p.Name == "sftp" {
				_ = req.Reply(true, nil)
				server, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(s.rootDir))
				if err != nil {
					return
				}
				_ = server.Serve()
				_ = server.Close()
				return
			}
			_ = req.Reply(false, nil)
		default:
			_ = req.Reply(false, nil)
		}
	}
}

func TestSSHStrictKnownHostsTOFUAndMITMRejection_REQ_RMT_004(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tmp := t.TempDir()
	srv := startFakeSSHServer(t, tmp)
	khPath := filepath.Join(tmp, "known_hosts")

	cli := New(Config{
		KnownHostsPath:      khPath,
		ExtraSigners:        []ssh.Signer{srv.clientKey},
		DisableDefaultAgent: true,
	})
	t.Cleanup(func() { _ = cli.Close() })

	host := domain.Host{
		Name:     "dev-box",
		Hostname: "127.0.0.1",
		Port:     srv.port,
		Username: "deploy",
	}

	// 1. Unknown host MUST NOT auto-connect (no InsecureIgnoreHostKey); returns TOFU fingerprint.
	res, err := cli.Test(ctx, host)
	if err != nil {
		t.Fatalf("Test unknown host unexpected err: %v", err)
	}
	if res.OK || !res.UnknownHostKey || res.Fingerprint != srv.fingerprint {
		t.Fatalf("Test unknown host = %+v, want UnknownHostKey=true with %s", res, srv.fingerprint)
	}

	// 2. Trusting a WRONG fingerprint MUST fail with HostKeyMismatchError.
	wrongFP := "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, err := cli.TrustFingerprint(ctx, host, wrongFP); err == nil {
		t.Fatal("TrustFingerprint accepted wrong fingerprint")
	} else {
		var mm *domain.HostKeyMismatchError
		if !errors.As(err, &mm) {
			t.Fatalf("wrong fingerprint err = %v, want HostKeyMismatchError", err)
		}
	}

	// 3. Trusting the exact SHA-256 fingerprint writes known_hosts (0600) and allows Test to succeed.
	fp, err := cli.TrustFingerprint(ctx, host, srv.fingerprint)
	if err != nil || fp != srv.fingerprint {
		t.Fatalf("TrustFingerprint = (%q, %v)", fp, err)
	}
	res, err = cli.Test(ctx, host)
	if err != nil || !res.OK || res.Fingerprint != srv.fingerprint {
		t.Fatalf("Test after trust = (%+v, %v)", res, err)
	}

	// 4. MITM protection: if a different server key appears on the same host:port (or expected FP differs), refuse strictly!
	hostChanged := host
	hostChanged.KnownHostFingerprint = wrongFP
	res, err = cli.Test(ctx, hostChanged)
	if err != nil {
		t.Fatalf("Test mismatch err = %v", err)
	}
	if res.OK || !res.HostKeyMismatch {
		t.Fatalf("Test mismatch = %+v, want HostKeyMismatch=true", res)
	}
}

func TestSSHPTYInteractiveResizeAndSignal_REQ_RMT_005(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	tmp := t.TempDir()
	srv := startFakeSSHServer(t, tmp)
	khPath := filepath.Join(tmp, "known_hosts")

	cli := New(Config{
		KnownHostsPath:      khPath,
		ExtraSigners:        []ssh.Signer{srv.clientKey},
		DisableDefaultAgent: true,
	})
	t.Cleanup(func() { _ = cli.Close() })

	host := domain.Host{Name: "pty-box", Hostname: "127.0.0.1", Port: srv.port, Username: "deploy"}
	if _, err := cli.TrustFingerprint(ctx, host, srv.fingerprint); err != nil {
		t.Fatalf("TrustFingerprint: %v", err)
	}

	pty, err := cli.OpenPTY(ctx, host, 100, 30, map[string]string{"TERM": "xterm-256color"})
	if err != nil {
		t.Fatalf("OpenPTY: %v", err)
	}
	defer func() { _ = pty.Close() }()

	if pty.Pid() != 0 || pty.File() != nil {
		t.Fatalf("expected Pid()==0 and File()==nil for remote SSH PTY")
	}

	buf := make([]byte, 256)
	n, err := pty.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), "welcome-ssh-pty") {
		t.Fatalf("initial PTY read = (%q, %v)", string(buf[:n]), err)
	}

	if err := pty.Resize(sessdomain.Size{Cols: 120, Rows: 40}); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if err := pty.Signal(sessports.SignalTermForeground); err != nil {
		t.Fatalf("Signal: %v", err)
	}
	if _, err := pty.Write([]byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	n, err = pty.Read(buf)
	if err != nil || !strings.Contains(string(buf[:n]), "echo:hello") {
		t.Fatalf("echo read = (%q, %v)", string(buf[:n]), err)
	}

	// Verify server received resize & signal.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		gotResize := len(srv.resizes) > 0 && srv.resizes[0] == [2]uint32{120, 40}
		gotSig := len(srv.signals) > 0
		srv.mu.Unlock()
		if gotResize && gotSig {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	srv.mu.Lock()
	gotResizes := append([][2]uint32(nil), srv.resizes...)
	gotSignals := append([]string(nil), srv.signals...)
	srv.mu.Unlock()
	if len(gotResizes) == 0 || gotResizes[0] != [2]uint32{120, 40} {
		t.Fatalf("server resizes = %+v, want [120 40]", gotResizes)
	}
	if len(gotSignals) == 0 {
		t.Fatal("server received no SSH signals")
	}

	// Verify SFTP atomic WriteFile + ReadFile + ListDir + SSH Exec.
	// SFTP paths are always POSIX slash-separated relative to the server working directory (tmp).
	targetPath := "sub/hello.txt"
	if err := cli.WriteFile(ctx, host, targetPath, []byte("remote-sftp-ok\n")); err != nil {
		t.Fatalf("SFTP WriteFile: %v", err)
	}
	data, trunc, err := cli.ReadFile(ctx, host, targetPath, 4096)
	if err != nil || trunc || string(data) != "remote-sftp-ok\n" {
		t.Fatalf("SFTP ReadFile = (%q, %v, %v)", string(data), trunc, err)
	}
	entries, err := cli.ListDir(ctx, host, "sub", 100)
	if err != nil || len(entries) != 1 || entries[0].Name != "hello.txt" {
		t.Fatalf("SFTP ListDir = (%+v, %v)", entries, err)
	}
	if runtime.GOOS != "windows" {
		execRes, err := cli.Exec(ctx, host, tmp, "cat sub/hello.txt", 5*time.Second, 4096)
		if err != nil || execRes.ExitCode != 0 || strings.TrimSpace(execRes.Output) != "remote-sftp-ok" {
			t.Fatalf("SSH Exec = (%+v, %v)", execRes, err)
		}
	}
	if _, err := os.Stat(khPath); err != nil {
		t.Fatalf("known_hosts missing: %v", err)
	}
	t.Logf("verified ssh test server at %s", srv.addr)
}

func TestSSHClientMatchesExistingKnownHostsAlgorithmWhenServerHasMultipleHostKeys_REQ_RMT_004(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519 key: %v", err)
	}
	edSigner, err := ssh.NewSignerFromKey(edPriv)
	if err != nil {
		t.Fatalf("ed25519 signer: %v", err)
	}
	ecdsaPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("ecdsa key: %v", err)
	}
	ecdsaSigner, err := ssh.NewSignerFromKey(ecdsaPriv)
	if err != nil {
		t.Fatalf("ecdsa signer: %v", err)
	}
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	rsaSigner, err := ssh.NewSignerFromKey(rsaPriv)
	if err != nil {
		t.Fatalf("rsa signer: %v", err)
	}
	_, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("client key: %v", err)
	}
	clientSigner, err := ssh.NewSignerFromKey(clientPriv)
	if err != nil {
		t.Fatalf("client signer: %v", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	srvCfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), clientSigner.PublicKey().Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unknown client key")
		},
	}
	// Server advertises ed25519, ecdsa, and rsa host keys (standard OpenSSH / AWS EC2 setup).
	srvCfg.AddHostKey(edSigner)
	srvCfg.AddHostKey(ecdsaSigner)
	srvCfg.AddHostKey(rsaSigner)

	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				sc, chans, reqs, err := ssh.NewServerConn(c, srvCfg)
				if err != nil {
					return
				}
				defer func() { _ = sc.Close() }()
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					_ = ch.Reject(ssh.UnknownChannelType, "unused")
				}
			}(raw)
		}
	}()

	// Test every single key algorithm stored alone in known_hosts (ed25519, ecdsa, rsa):
	// client MUST advertise HostKeyAlgorithms from known_hosts so Go negotiates the matching key
	// instead of triggering a false HOST KEY MISMATCH.
	for _, tc := range []struct {
		name   string
		signer ssh.Signer
	}{
		{name: "ed25519", signer: edSigner},
		{name: "ecdsa", signer: ecdsaSigner},
		{name: "rsa", signer: rsaSigner},
	} {
		t.Run(tc.name, func(t *testing.T) {
			khPath := filepath.Join(t.TempDir(), "known_hosts")
			line := knownhosts.Line([]string{knownhosts.Normalize(ln.Addr().String())}, tc.signer.PublicKey())
			if err := os.WriteFile(khPath, []byte(line+"\n"), 0o600); err != nil {
				t.Fatalf("write known_hosts: %v", err)
			}

			cli := New(Config{
				KnownHostsPath:      khPath,
				DialTimeout:         5 * time.Second,
				ExtraSigners:        []ssh.Signer{clientSigner},
				DisableDefaultAgent: true,
			})
			t.Cleanup(func() { _ = cli.Close() })

			host := domain.Host{
				Name:     "ec2-qa",
				Hostname: "127.0.0.1",
				Port:     port,
				Username: "ubuntu",
				Mode:     domain.ModeDirect,
			}
			res, err := cli.Test(ctx, host)
			if err != nil || !res.OK || res.HostKeyMismatch {
				t.Fatalf("Test with existing %s known_hosts entry = (%+v, %v), want OK=true without false HostKeyMismatch", tc.name, res, err)
			}
			if res.Fingerprint != ssh.FingerprintSHA256(tc.signer.PublicKey()) {
				t.Fatalf("negotiated fingerprint = %q, want %s %q", res.Fingerprint, tc.name, ssh.FingerprintSHA256(tc.signer.PublicKey()))
			}
		})
	}
}

func TestSSHClientCombinesIdentityFileAndAgentIntoSinglePublicKeyAuthMethod_REQ_RMT_004(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}
	// Unrelated key simulating ssh-agent holding keys that do not match this server.
	_, unrelatedPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("unrelated key: %v", err)
	}
	unrelatedSigner, err := ssh.NewSignerFromKey(unrelatedPriv)
	if err != nil {
		t.Fatalf("unrelated signer: %v", err)
	}
	// Explicit RSA .pem IdentityFile (as used on AWS EC2) accepted by the server.
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	rsaSigner, err := ssh.NewSignerFromKey(rsaPriv)
	if err != nil {
		t.Fatalf("rsa signer: %v", err)
	}
	pemPath := filepath.Join(t.TempDir(), "test-ec2.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(rsaPriv),
	})
	if err := os.WriteFile(pemPath, pemBytes, 0o600); err != nil {
		t.Fatalf("write pem: %v", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	srvCfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), rsaSigner.PublicKey().Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("rejected unrelated key")
		},
	}
	srvCfg.AddHostKey(hostSigner)

	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				sc, chans, reqs, err := ssh.NewServerConn(c, srvCfg)
				if err != nil {
					return
				}
				defer func() { _ = sc.Close() }()
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					_ = ch.Reject(ssh.UnknownChannelType, "unused")
				}
			}(raw)
		}
	}()

	khPath := filepath.Join(t.TempDir(), "known_hosts")
	khLine := knownhosts.Line([]string{knownhosts.Normalize(ln.Addr().String())}, hostSigner.PublicKey())
	if err := os.WriteFile(khPath, []byte(khLine+"\n"), 0o600); err != nil {
		t.Fatalf("write known_hosts: %v", err)
	}

	cli := New(Config{
		KnownHostsPath:      khPath,
		DialTimeout:         5 * time.Second,
		ExtraSigners:        []ssh.Signer{unrelatedSigner},
		DisableDefaultAgent: true,
	})
	t.Cleanup(func() { _ = cli.Close() })

	host := domain.Host{
		Name:         "ec2-pem",
		Hostname:     "127.0.0.1",
		Port:         port,
		Username:     "ubuntu",
		IdentityFile: pemPath,
		Mode:         domain.ModeDirect,
	}
	res, err := cli.Test(ctx, host)
	if err != nil || !res.OK {
		t.Fatalf("Test with IdentityFile alongside other signers = (%+v, %v), want OK=true", res, err)
	}
}
