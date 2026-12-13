package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestUmbPaneResizeAndThreadPanesCLI_REQ_CLI_013(t *testing.T) {
	t.Parallel()

	d := serveRecordingDaemon(t, map[string]fakeReply{
		"pane.resize": func(p map[string]any) (any, string) {
			return map[string]any{"tab_id": "w1:t1", "layout": map[string]any{"kind": "split", "ratio": p["ratio"]}}, ""
		},
		"thread.create": func(p map[string]any) (any, string) {
			return map[string]any{"id": "thr_9", "bound_pane_ids": p["pane_ids"]}, ""
		},
		"thread.panes.attach": func(map[string]any) (any, string) {
			return map[string]any{
				"thread_id": "thr_9",
				"panes": []any{
					map[string]any{"pane_id": "w1:p1", "tab_id": "w1:t1", "role": "primary", "label": "api\x1b[31m", "cwd": "/work"},
					map[string]any{"pane_id": "w1:p2", "tab_id": "w1:t2", "role": "attached", "label": "logs", "cwd": "/work"},
				},
			}, ""
		},
		"thread.panes.list": func(map[string]any) (any, string) {
			return map[string]any{
				"thread_id": "thr_9",
				"panes": []any{
					map[string]any{"pane_id": "w1:p1", "tab_id": "w1:t1", "role": "primary", "label": "api", "cwd": "/work"},
				},
			}, ""
		},
		"thread.panes.detach": func(map[string]any) (any, string) {
			return map[string]any{"thread_id": "thr_9", "panes": []any{}}, ""
		},
		"thread.delete": func(map[string]any) (any, string) {
			return map[string]any{"deleted": true}, ""
		},
	})

	sock := []string{"--socket", d.socket, "--no-autostart"}
	umb := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		requireExit(t, run(append(args, sock...), &stdout, &stderr), exitOK, &stderr)
		return stdout.String()
	}

	// 1. `umb pane resize`
	if got := umb("pane", "resize", "w1:p1", "--ratio", "0.35"); !strings.Contains(got, "resized w1:t1") {
		t.Fatalf("pane resize output = %q", got)
	}
	// Missing --ratio fails locally without hitting the daemon.
	var outMissing, errMissing bytes.Buffer
	if code := run(append([]string{"pane", "resize", "w1:p1"}, sock...), &outMissing, &errMissing); code == exitOK {
		t.Fatalf("expected non-zero exit when --ratio omitted")
	}

	// 2. `umb thread create --pane w1:p1 --pane w1:p2`
	if got := umb("thread", "create", "/work", "--pane", "w1:p1", "--pane", "w1:p2"); got != "thr_9\n" {
		t.Fatalf("thread create --pane output = %q", got)
	}

	// 3. `umb thread panes attach` (sanitizes ANSI escape in label per REQ-SEC-035)
	gotAttach := umb("thread", "panes", "attach", "thr_9", "w1:p1", "w1:p2", "--primary", "w1:p1")
	if strings.Contains(gotAttach, "\x1b") {
		t.Fatalf("raw ANSI escape leaked into human output: %q", gotAttach)
	}
	if !strings.Contains(gotAttach, "w1:p1") || !strings.Contains(gotAttach, "primary") || !strings.Contains(gotAttach, "w1:p2") {
		t.Fatalf("unexpected attach output:\n%s", gotAttach)
	}

	// 4. `umb thread panes list --json`
	gotListJSON := umb("thread", "panes", "list", "thr_9", "--json")
	var parsed map[string]any
	if err := json.Unmarshal([]byte(gotListJSON), &parsed); err != nil {
		t.Fatalf("panes list --json invalid JSON: %v\n%s", err, gotListJSON)
	}
	if parsed["thread_id"] != "thr_9" {
		t.Fatalf("panes list --json = %+v", parsed)
	}

	// 5. `umb thread panes detach`
	if got := umb("thread", "panes", "detach", "thr_9", "w1:p1"); !strings.Contains(got, "no bound panes") {
		t.Fatalf("panes detach output = %q", got)
	}

	// 6. `umb thread delete`
	if got := umb("thread", "delete", "thr_9"); got != "deleted thr_9\n" {
		t.Fatalf("thread delete output = %q", got)
	}

	// Verify exact JSON-RPC call sequence and payload shapes.
	calls := d.callsExceptHello()
	wantMethods := []string{
		"pane.resize",
		"thread.create",
		"thread.panes.attach",
		"thread.panes.list",
		"thread.panes.detach",
		"thread.delete",
	}
	if got := methodsOf(calls); !reflect.DeepEqual(got, wantMethods) {
		t.Fatalf("methods = %v, want %v", got, wantMethods)
	}
	if calls[0].Params["pane_id"] != "w1:p1" || calls[0].Params["ratio"] != 0.35 {
		t.Fatalf("pane.resize params = %+v", calls[0].Params)
	}
	if !reflect.DeepEqual(calls[1].Params["pane_ids"], []any{"w1:p1", "w1:p2"}) {
		t.Fatalf("thread.create pane_ids = %+v", calls[1].Params["pane_ids"])
	}
	if calls[2].Params["primary_pane_id"] != "w1:p1" || !reflect.DeepEqual(calls[2].Params["pane_ids"], []any{"w1:p1", "w1:p2"}) {
		t.Fatalf("thread.panes.attach params = %+v", calls[2].Params)
	}
}
