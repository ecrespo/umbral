package sshclient

import (
	"errors"
	"io"
	"os"
	"sync"

	"golang.org/x/crypto/ssh"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
)

// SSHPTY adapts an interactive golang.org/x/crypto/ssh session to sessions/ports.PTY so a
// direct SSH shell renders in libghostty-vt, resizes via window-change, receives signals, and
// feeds Stage 4c session recording (DD-032, REQ-RMT-005).
type SSHPTY struct {
	sess   *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader

	mu     sync.Mutex
	paused bool
	closed bool
}

var _ sessports.PTY = (*SSHPTY)(nil)

func openSSHPTY(client *ssh.Client, cols, rows uint16, env map[string]string) (*SSHPTY, error) {
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}
	sess, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty("xterm-256color", int(rows), int(cols), modes); err != nil {
		_ = sess.Close()
		return nil, err
	}
	for k, v := range env {
		// Servers commonly ignore Setenv unless AcceptEnv matches; errors are non-fatal.
		_ = sess.Setenv(k, v)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	pr, pw := io.Pipe()
	sess.Stdout = pw
	sess.Stderr = pw
	if err := sess.Shell(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		_ = sess.Close()
		return nil, err
	}
	p := &SSHPTY{
		sess:   sess,
		stdin:  stdin,
		stdout: pr,
	}
	go func() {
		_ = sess.Wait()
		_ = pw.Close()
	}()
	return p, nil
}

func (p *SSHPTY) Read(b []byte) (int, error) {
	p.mu.Lock()
	paused := p.paused
	p.mu.Unlock()
	if paused {
		return 0, sessports.ErrPaused
	}
	return p.stdout.Read(b)
}

func (p *SSHPTY) Write(b []byte) (int, error) {
	return p.stdin.Write(b)
}

// Close closes stdin and the remote SSH session channel.
func (p *SSHPTY) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()
	_ = p.stdin.Close()
	return p.sess.Close()
}

// Resize sends an SSH window-change request to the remote PTY.
func (p *SSHPTY) Resize(size sessdomain.Size) error {
	return p.sess.WindowChange(int(size.Rows), int(size.Cols))
}

// Wait waits for the remote shell session to exit and returns its exit code.
func (p *SSHPTY) Wait() (int, error) {
	err := p.sess.Wait()
	if err == nil {
		return 0, nil
	}
	var ee *ssh.ExitError
	if errors.As(err, &ee) {
		return ee.ExitStatus(), nil
	}
	return 1, err
}

// Signal delivers a POSIX signal over the SSH session channel.
func (p *SSHPTY) Signal(sig sessports.SignalKind) error {
	switch sig {
	case sessports.SignalHangup:
		return p.sess.Signal(ssh.SIGHUP)
	case sessports.SignalKill, sessports.SignalKillForeground:
		return p.sess.Signal(ssh.SIGKILL)
	case sessports.SignalTermForeground:
		_ = p.sess.Signal(ssh.SIGINT)
		return p.sess.Signal(ssh.SIGTERM)
	default:
		return p.sess.Signal(ssh.SIGTERM)
	}
}

// Pid returns 0 because the remote shell process has no local PID on this machine.
func (p *SSHPTY) Pid() int { return 0 }

// Pause temporarily suspends Read calls on the SSH PTY.
func (p *SSHPTY) Pause() error {
	p.mu.Lock()
	p.paused = true
	p.mu.Unlock()
	return nil
}

// Resume re-enables Read calls on the SSH PTY.
func (p *SSHPTY) Resume() error {
	p.mu.Lock()
	p.paused = false
	p.mu.Unlock()
	return nil
}

// File returns nil because an SSH PTY has no local master file descriptor for FD handoff.
func (p *SSHPTY) File() *os.File { return nil }
