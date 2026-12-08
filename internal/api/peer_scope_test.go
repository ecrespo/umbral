package api

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
)

// TestPeerCannotSpoofForeignPaneStateOrNotification_REQ_SEC_030 verifies that an agent-terminal
// peer calling pane.report_state, pane.release_state, pane.report_metadata, notification.show,
// or agent.explain is strictly bound to its own owning pane, rejected with PERMISSION_DENIED
// when addressing any foreign pane or foreign notification source, and has control/ANSI/bidi
// sequences stripped from reported fields.
func TestPeerCannotSpoofForeignPaneStateOrNotification_REQ_SEC_030(t *testing.T) {
	t.Parallel()

	integrations := &fakeIntegrations{}
	notifier := &fakeNotifier{}
	var inside atomic.Bool
	inside.Store(true)
	var peerPane atomic.Value
	peerPane.Store("w1:p1")

	s := testServerWithConfig(t, Config{
		Integrations:  integrations,
		Notifications: notifier,
		Agents:        fakeDetector{},
		AgentPeer:     func(int) bool { return inside.Load() },
		AgentPeerPane: func(int) string { return peerPane.Load().(string) },
	})
	notifier.server = s

	// Agent peer bound to w1:p1 tries to spoof foreign pane w1:p2 or foreign notification sources.
	agent := dial(t, s)
	if resp := agent.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("hello: %+v", resp.Error)
	}

	foreignCalls := []struct {
		method string
		params map[string]any
	}{
		{"pane.report_state", map[string]any{"pane_id": "w1:p2", "source": "hook", "state": "working"}},
		{"pane.release_state", map[string]any{"pane_id": "w1:p2", "source": "hook"}},
		{"pane.report_metadata", map[string]any{"pane_id": "w1:p2", "source": "hook", "title": "spoofed"}},
		{"agent.explain", map[string]any{"pane_id": "w1:p2"}},
		{"notification.show", map[string]any{"title": "spoof", "source": "system"}},
		{"notification.show", map[string]any{"title": "spoof", "source": "pane:w1:p2"}},
	}
	for i, tc := range foreignCalls {
		resp := agent.call(10+i, tc.method, tc.params)
		if resp.Error == nil || resp.Error.Code != codePermissionDenied {
			t.Errorf("%s targeting foreign scope: got %+v, want PERMISSION_DENIED", tc.method, resp.Error)
		}
	}
	if len(integrations.reports) != 0 || len(integrations.released) != 0 || len(integrations.metadata) != 0 || len(notifier.requests) != 0 {
		t.Fatalf("foreign agent calls reached services: reports=%d released=%d meta=%d notif=%d",
			len(integrations.reports), len(integrations.released), len(integrations.metadata), len(notifier.requests))
	}

	// Agent peer with NO bound pane (e.g. hosted ACP process) is rejected on all 5 RPCs.
	peerPane.Store("")
	unbound := dial(t, s)
	if resp := unbound.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("unbound hello: %+v", resp.Error)
	}
	for i, tc := range []struct {
		method string
		params map[string]any
	}{
		{"pane.report_state", map[string]any{"pane_id": "w1:p1", "source": "hook", "state": "working"}},
		{"pane.release_state", map[string]any{"pane_id": "w1:p1", "source": "hook"}},
		{"pane.report_metadata", map[string]any{"pane_id": "w1:p1", "source": "hook", "title": "x"}},
		{"agent.explain", map[string]any{"pane_id": "w1:p1"}},
		{"notification.show", map[string]any{"title": "hi", "source": "pane:w1:p1"}},
	} {
		resp := unbound.call(30+i, tc.method, tc.params)
		if resp.Error == nil || resp.Error.Code != codePermissionDenied {
			t.Errorf("unbound agent %s: got %+v, want PERMISSION_DENIED", tc.method, resp.Error)
		}
	}

	// Agent peer bound to w1:p1 addressing its OWN pane succeeds, and ANSI/bidi sequences are stripped.
	peerPane.Store("w1:p1")
	own := dial(t, s)
	if resp := own.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("own hello: %+v", resp.Error)
	}
	if resp := own.call(50, "pane.report_state", map[string]any{
		"pane_id": "w1:p1",
		"source":  "hook",
		"state":   "working",
		"message": "\x1b[31mhi\u202eevil\x07",
	}); resp.Error != nil {
		t.Fatalf("own pane.report_state: %+v", resp.Error)
	}
	if len(integrations.reports) != 1 {
		t.Fatalf("expected 1 report, got %d", len(integrations.reports))
	}
	if got := integrations.reports[0].Message; strings.ContainsAny(got, "\x1b\x07\u202e") || got != "hievil" {
		t.Errorf("sanitized report message = %q, want %q", got, "hievil")
	}

	if resp := own.call(51, "pane.report_metadata", map[string]any{
		"pane_id": "w1:p1",
		"source":  "hook",
		"title":   "\x1b]0;pwn\x07clean\u202e",
	}); resp.Error != nil {
		t.Fatalf("own pane.report_metadata: %+v", resp.Error)
	}
	if len(integrations.metadata) != 1 {
		t.Fatalf("expected 1 metadata report, got %+v", integrations.metadata)
	}
	if got := integrations.metadata[0].Set["title"]; strings.ContainsAny(got, "\x1b\x07\u202e") || got != "clean" {
		t.Errorf("sanitized metadata title = %q, want %q", got, "clean")
	}

	if resp := own.call(52, "notification.show", map[string]any{
		"title":  "\x1b[1mAlert\x1b[0m\u202e",
		"body":   "done\x07!",
		"source": "pane:w1:p1",
	}); resp.Error != nil {
		t.Fatalf("own notification.show: %+v", resp.Error)
	}
	if len(notifier.requests) != 1 {
		t.Fatalf("expected 1 notification, got %d", len(notifier.requests))
	}
	if got := notifier.requests[0].Title; strings.ContainsAny(got, "\x1b\u202e") || got != "Alert" {
		t.Errorf("sanitized notification title = %q, want %q", got, "Alert")
	}

	if resp := own.call(53, "agent.explain", map[string]any{"pane_id": "w1:p1"}); resp.Error != nil {
		t.Fatalf("own agent.explain: %+v", resp.Error)
	}
	if resp := own.call(54, "pane.release_state", map[string]any{"pane_id": "w1:p1", "source": "hook"}); resp.Error != nil {
		t.Fatalf("own pane.release_state: %+v", resp.Error)
	}

	// Non-agent user client can still address any pane and any notification source.
	inside.Store(false)
	user := dial(t, s)
	if resp := user.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("user hello: %+v", resp.Error)
	}
	if resp := user.call(60, "pane.report_state", map[string]any{
		"pane_id": "w1:p2", "source": "hook", "state": "idle",
	}); resp.Error != nil {
		t.Fatalf("user pane.report_state: %+v", resp.Error)
	}
	if resp := user.call(61, "notification.show", map[string]any{
		"title": "hello", "source": "system",
	}); resp.Error != nil {
		t.Fatalf("user notification.show: %+v", resp.Error)
	}
}

// TestAgentTerminalThreadSendAttachmentsBoundedAndTainted_REQ_SEC_031 verifies that
// thread.send attachments from an agent-terminal peer enforce count and byte bounds,
// refuse file/dir refs targeting Umbral state/config or paths outside the thread's CWD
// (including symlink escapes), and mark the resulting turn tainted.
func TestAgentTerminalThreadSendAttachmentsBoundedAndTainted_REQ_SEC_031(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(home, ".run"))

	workDir := filepath.Join(home, "project")
	outsideFile := filepath.Join(home, "secret.txt")
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "ok.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(workDir, "escape_link.txt")); err != nil {
		t.Fatal(err)
	}

	ft := &fakeThreads{
		thread: agentsdomain.Thread{ID: "thr_1", Cwd: workDir},
	}
	var inside atomic.Bool
	inside.Store(true)
	s := testServerWithConfig(t, Config{
		Threads:   ft,
		AgentPeer: func(int) bool { return inside.Load() },
	})

	agent := dial(t, s)
	if resp := agent.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("hello: %+v", resp.Error)
	}

	// 1. Excessive attachment count (> maxAgentAttachments = 8) rejected with VALIDATION_ERROR.
	tooMany := make([]map[string]any, 9)
	for i := range tooMany {
		tooMany[i] = map[string]any{"kind": "file", "ref": "ok.txt"}
	}
	if resp := agent.call(10, "thread.send", map[string]any{
		"thread_id": "thr_1", "text": "hi", "attachments": tooMany,
	}); resp.Error == nil || resp.Error.Code != codeValidationError {
		t.Errorf("too many attachments: got %+v, want VALIDATION_ERROR", resp.Error)
	}

	// 2. Oversized stdin attachment (> 64 KiB for agent peer) rejected with VALIDATION_ERROR.
	bigStdin := base64.StdEncoding.EncodeToString(make([]byte, 65<<10))
	if resp := agent.call(11, "thread.send", map[string]any{
		"thread_id": "thr_1", "text": "hi",
		"attachments": []map[string]any{{"kind": "stdin", "data_b64": bigStdin}},
	}); resp.Error == nil || resp.Error.Code != codeValidationError {
		t.Errorf("oversized agent stdin: got %+v, want VALIDATION_ERROR", resp.Error)
	}

	// 3. Out-of-workspace file refs (traversal, absolute, symlink escape) rejected with PERMISSION_DENIED.
	for i, ref := range []string{"../secret.txt", outsideFile, "escape_link.txt"} {
		if resp := agent.call(20+i, "thread.send", map[string]any{
			"thread_id": "thr_1", "text": "hi",
			"attachments": []map[string]any{{"kind": "file", "ref": ref}},
		}); resp.Error == nil || resp.Error.Code != codePermissionDenied {
			t.Errorf("out-of-workspace ref %q: got %+v, want PERMISSION_DENIED", ref, resp.Error)
		}
	}

	// 4. Umbral config/data/runtime/home-secrets rejected even if thread CWD is $HOME.
	ft.thread.Cwd = home
	for i, ref := range []string{
		filepath.Join(home, ".config", "umbral", "config.toml"),
		filepath.Join(home, ".local", "share", "umbral", "umbral.db"),
		filepath.Join(home, ".run", "umbral", "token"),
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".gnupg", "pubring.kbx"),
	} {
		if resp := agent.call(30+i, "thread.send", map[string]any{
			"thread_id": "thr_1", "text": "hi",
			"attachments": []map[string]any{{"kind": "file", "ref": ref}},
		}); resp.Error == nil || resp.Error.Code != codePermissionDenied {
			t.Errorf("protected ref %q: got %+v, want PERMISSION_DENIED", ref, resp.Error)
		}
	}

	// 5. Valid in-workspace attachment from agent peer succeeds and marks SendParams.Tainted = true.
	ft.thread.Cwd = workDir
	smallStdin := base64.StdEncoding.EncodeToString([]byte("output"))
	if resp := agent.call(40, "thread.send", map[string]any{
		"thread_id": "thr_1", "text": "inspect",
		"attachments": []map[string]any{
			{"kind": "file", "ref": "ok.txt"},
			{"kind": "stdin", "data_b64": smallStdin},
		},
	}); resp.Error != nil {
		t.Fatalf("valid agent attachment: %+v", resp.Error)
	}
	if len(ft.sent) != 1 || !ft.sent[0].Tainted {
		t.Fatalf("expected 1 tainted SendParams, got %+v", ft.sent)
	}

	// 6. Regular user peer is not tainted and may attach files outside CWD.
	inside.Store(false)
	user := dial(t, s)
	if resp := user.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("user hello: %+v", resp.Error)
	}
	if resp := user.call(50, "thread.send", map[string]any{
		"thread_id": "thr_1", "text": "inspect",
		"attachments": []map[string]any{{"kind": "file", "ref": outsideFile}},
	}); resp.Error != nil {
		t.Fatalf("user attachment: %+v", resp.Error)
	}
	if len(ft.sent) != 2 || ft.sent[1].Tainted {
		t.Fatalf("expected untainted user SendParams, got %+v", ft.sent[1])
	}
}

// TestSessionAndPaneEnvCWDWireValidation_REQ_SEC_032 verifies that session.create,
// workspace.create, and pane.split reject dangerous loader/shell-injection env vars and
// NUL-byte cwd values with VALIDATION_ERROR on the JSON-RPC wire.
func TestSessionAndPaneEnvCWDWireValidation_REQ_SEC_032(t *testing.T) {
	t.Parallel()

	s := testServerWithConfig(t, Config{
		Sessions:   newFakeSessions(),
		Workspaces: &fakeTree{},
	})
	c := dial(t, s)
	if resp := c.hello(s.Token(), ClientTUI); resp.Error != nil {
		t.Fatalf("hello: %+v", resp.Error)
	}

	cases := []struct {
		method string
		params map[string]any
	}{
		{"session.create", map[string]any{"cols": 80, "rows": 24, "env": map[string]string{"LD_PRELOAD": "/tmp/evil.so"}}},
		{"session.create", map[string]any{"cols": 80, "rows": 24, "cwd": "/tmp/bad\x00path"}},
		{"workspace.create", map[string]any{"cwd": "/tmp/bad\x00ws"}},
		{"pane.split", map[string]any{"pane_id": "w1:p1", "direction": "right", "env": map[string]string{"DYLD_INSERT_LIBRARIES": "/tmp/x.dylib"}}},
		{"pane.split", map[string]any{"pane_id": "w1:p1", "direction": "right", "env": map[string]string{"NODE_OPTIONS": "--require=/tmp/pwn.js"}}},
	}
	for i, tc := range cases {
		resp := c.call(70+i, tc.method, tc.params)
		if resp.Error == nil || resp.Error.Code != codeValidationError {
			t.Errorf("%s %v: got %+v, want VALIDATION_ERROR", tc.method, tc.params, resp.Error)
		}
	}
}
