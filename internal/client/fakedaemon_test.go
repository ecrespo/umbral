package client

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The autostart tests need something that can actually be launched as a process and that
// then listens on the socket. The real umbrald is not usable here: it needs libghostty
// and a database, and REQ-CLI-003 is about the launch-and-retry loop rather than about
// what gets launched.
//
// So the fake daemon is this test binary, re-executed through a one-line shell script
// that sets the marker variable. The script exists because the variable has to be set for
// the child only: setting it in the test process would turn every other subprocess into a
// daemon, and t.Setenv cannot be used from a parallel test anyway.
const (
	fakeDaemonEnv     = "UMBRAL_CLIENT_TEST_FAKE_DAEMON"
	fakeDaemonStopEnv = "UMBRAL_CLIENT_TEST_FAKE_STOP"
	fakeDaemonPIDEnv  = "UMBRAL_CLIENT_TEST_FAKE_PID"
	fakeDaemonVersion = "0.0.0-fake"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeDaemonEnv) == "fail_perm" {
		// Mimics umbrald refusing a group/world-writable models.toml (REQ-SEC-037) and exiting immediately.
		_, _ = os.Stderr.WriteString(`{"time":"2026-12-08T13:37:29Z","level":"ERROR","msg":"the models file cannot be read; refusing to start with providers the user did not configure","error":"config: read /home/test/.config/umbral/models.toml: the settings file is invalid: /home/test/.config/umbral/models.toml: mode 0664 is group- or world-writable (must not have 0022 bits)"}` + "\n")
		os.Exit(1)
	}
	if os.Getenv(fakeDaemonEnv) == "silent" {
		// Binds the socket and answers nothing: a daemon wedged during startup.
		os.Exit(runSilentDaemon(socketFromArgs(os.Args)))
	}
	if os.Getenv(fakeDaemonEnv) == "1" {
		// Not a test run: this process was started by launchDaemon.
		os.Exit(runFakeDaemon(socketFromArgs(os.Args)))
	}
	os.Exit(m.Run())
}

// buildFakeDaemon writes the launcher script and returns its path.
func buildFakeDaemon(t *testing.T, dir string) string {
	t.Helper()

	self, err := os.Executable()
	if err != nil {
		t.Fatalf("locate the test binary: %v", err)
	}
	stopFile, pidFile := registerFakeDaemonCleanup(t, dir, "fake-umbrald")
	return writeLauncher(t, dir, "fake-umbrald", "1", self, stopFile, pidFile)
}

// buildSilentDaemon is buildFakeDaemon's counterpart: it binds the socket and then never
// answers, which is what makes the autostart budget expire inside a dial.
func buildSilentDaemon(t *testing.T, dir string) string {
	t.Helper()

	self, err := os.Executable()
	if err != nil {
		t.Fatalf("locate the test binary: %v", err)
	}
	stopFile, pidFile := registerFakeDaemonCleanup(t, dir, "silent-umbrald")
	return writeLauncher(t, dir, "silent-umbrald", "silent", self, stopFile, pidFile)
}

// buildFailingDaemon writes a launcher that prints a structured slog startup error and
// exits immediately with code 1, without binding the socket.
func buildFailingDaemon(t *testing.T, dir string) string {
	t.Helper()

	self, err := os.Executable()
	if err != nil {
		t.Fatalf("locate the test binary: %v", err)
	}
	stopFile, pidFile := registerFakeDaemonCleanup(t, dir, "failing-umbrald")
	return writeLauncher(t, dir, "failing-umbrald", "fail_perm", self, stopFile, pidFile)
}

// registerFakeDaemonCleanup signals any detached fake daemon to exit when the test ends and
// waits briefly for it to go away so Windows can unlink client.test.exe when go test exits.
func registerFakeDaemonCleanup(t *testing.T, dir, name string) (stopFile, pidFile string) {
	t.Helper()
	stopFile = filepath.Join(dir, name+".stop")
	pidFile = filepath.Join(dir, name+".pid")
	t.Cleanup(func() {
		_ = os.WriteFile(stopFile, []byte("stop"), 0o600)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(pidFile); os.IsNotExist(err) {
				// Give the exiting child a brief beat to finish os.Exit so Windows releases
				// the image lock on client.test.exe before go test removes its build dir.
				time.Sleep(100 * time.Millisecond)
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		if raw, err := os.ReadFile(pidFile); err == nil {
			if pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw))); parseErr == nil && pid > 0 {
				if proc, findErr := os.FindProcess(pid); findErr == nil {
					_ = proc.Kill()
				}
			}
		}
	})
	return stopFile, pidFile
}

// runSilentDaemon accepts connections and reads nothing, so the client's handshake blocks
// until its deadline.
func runSilentDaemon(socket string) int {
	ln, cleanup, ok := listenAndExpire(socket)
	if !ok {
		return 1
	}
	defer cleanup()
	defer func() { _ = ln.Close() }()

	// Accepted connections are kept referenced and never answered. Dropping the
	// reference instead would let the runtime finalize the socket and close it, and a
	// close is an EOF, which is an answer; the point is that the client never gets one.
	var held []net.Conn
	defer func() {
		for _, c := range held {
			_ = c.Close()
		}
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			return 0
		}
		held = append(held, conn)
	}
}

// socketFromArgs reads -socket by hand, because the flag package here belongs to the
// testing framework and would reject it.
func socketFromArgs(args []string) string {
	for i, a := range args {
		if a == "-socket" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// fakeDaemonLifetime bounds both fakes. They are detached processes: nothing closes them
// when the test that started them ends, so without a lifetime every run of this package
// leaves one behind, and a stale one still holding a socket path is a flaky neighbour for
// the next run. It is generous against the 3 s budget the tests exercise.
const fakeDaemonLifetime = 30 * time.Second

// runFakeDaemon answers system.hello and nothing else, which is all the autostart path
// needs to call the connection established.
func runFakeDaemon(socket string) int {
	ln, cleanup, ok := listenAndExpire(socket)
	if !ok {
		return 1
	}
	defer cleanup()
	defer func() { _ = ln.Close() }()

	for {
		conn, err := ln.Accept()
		if err != nil {
			return 0
		}
		go serveFake(conn)
	}
}

// listenAndExpire binds the socket, writes its PID file if configured, and arms both the
// hard lifetime self-destruct and the test-cleanup stop-file watcher.
func listenAndExpire(socket string) (net.Listener, func(), bool) {
	if socket == "" {
		return nil, func() {}, false
	}
	pidFile := os.Getenv(fakeDaemonPIDEnv)
	if pidFile != "" {
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
	cleanup := func() {
		if pidFile != "" {
			_ = os.Remove(pidFile)
		}
	}
	ln, err := listenFake(socket)
	if err != nil {
		cleanup()
		return nil, func() {}, false
	}
	timer := time.AfterFunc(fakeDaemonLifetime, func() { _ = ln.Close() })
	stopWatch := make(chan struct{})
	if stopFile := os.Getenv(fakeDaemonStopEnv); stopFile != "" {
		go func() {
			ticker := time.NewTicker(25 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopWatch:
					return
				case <-ticker.C:
					if _, statErr := os.Stat(stopFile); statErr == nil {
						_ = ln.Close()
						return
					}
				}
			}
		}()
	}
	return ln, func() {
		timer.Stop()
		close(stopWatch)
		cleanup()
	}, true
}

func serveFake(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	rd := bufio.NewReader(conn)
	enc := json.NewEncoder(conn)
	for {
		line, err := rd.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			return
		}
		var result any
		switch req.Method {
		case "system.hello":
			result = map[string]any{
				"daemon_version":   fakeDaemonVersion,
				"protocol_version": ProtocolVersion,
				"capabilities":     []string{},
				"connection_id":    "con_fake",
			}
		default:
			_ = enc.Encode(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"error": map[string]any{
					"code": -32601, "message": "method not found",
					"data": map[string]any{"domain_code": "METHOD_NOT_FOUND"},
				},
			})
			continue
		}
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
}
