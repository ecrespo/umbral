package api

import (
	"strings"
	"sync/atomic"
	"testing"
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
