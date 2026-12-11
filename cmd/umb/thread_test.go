package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestThreadCommandsDriveAThread_REQ_CLI_009: a script drives a whole thread through `umb
// thread` — create, send with a wait, wait again, read it, cancel — each command one call to the
// method of the same name, and each printing the one value the next command needs.
func TestThreadCommandsDriveAThread_REQ_CLI_009(t *testing.T) {
	t.Parallel()
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.create": func(map[string]any) (any, string) {
			return map[string]any{"id": "thr_1", "mode": "normal", "attention_state": "idle"}, ""
		},
		"thread.send": func(p map[string]any) (any, string) {
			if p["wait"] == nil {
				return map[string]any{"turn_id": "trn_2", "message_id": "msg_2"}, ""
			}
			return map[string]any{"turn_id": "trn_1", "message_id": "msg_1", "final_state": "done"}, ""
		},
		"thread.wait": func(map[string]any) (any, string) {
			return map[string]any{"thread_id": "thr_1", "turn_id": "trn_2", "state": "blocked", "waited_ms": 12}, ""
		},
		"thread.get": func(map[string]any) (any, string) {
			return map[string]any{"id": "thr_1", "attention_state": "done", "messages": []any{
				map[string]any{"role": "user", "content": "say pong"},
				map[string]any{"role": "assistant", "content": "pong"},
			}}, ""
		},
		"thread.cancel": func(map[string]any) (any, string) { return map[string]any{"stopped_at": nil}, "" },
	})
	sock := []string{"--socket", d.socket, "--no-autostart"}
	umb := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		requireExit(t, run(append(args, sock...), &stdout, &stderr), exitOK, &stderr)
		return stdout.String()
	}

	if got := umb("thread", "create", "/work", "--mode", "plan", "--title", "nightly"); got != "thr_1\n" {
		t.Errorf("thread create printed %q, want the id alone", got)
	}
	if got := umb("thread", "send", "thr_1", "say", "pong", "--wait", "done,blocked", "--timeout", "5m"); got != "trn_1 done\n" {
		t.Errorf("thread send --wait printed %q, want the turn and its final state", got)
	}
	if got := umb("thread", "send", "thr_1", "again"); got != "trn_2\n" {
		t.Errorf("thread send printed %q, want the turn", got)
	}
	if got := umb("thread", "wait", "thr_1", "--until", "done,blocked", "--timeout", "30s"); got != "blocked\n" {
		t.Errorf("thread wait printed %q, want the state alone", got)
	}
	if got := umb("thread", "get", "thr_1"); !strings.Contains(got, "assistant: pong") {
		t.Errorf("thread get printed %q, want each message with its role", got)
	}
	if got := umb("thread", "cancel", "thr_1"); got != "cancelled thr_1\n" {
		t.Errorf("thread cancel printed %q", got)
	}

	if got, want := methodsOf(d.callsExceptHello()), []string{
		"thread.create", "thread.send", "thread.send", "thread.wait", "thread.get", "thread.cancel",
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("calls %v, want %v", got, want)
	}
	calls := d.callsExceptHello()
	// umb sends the directory made absolute, which on Windows gains the current drive.
	work, err := filepath.Abs("/work")
	if err != nil {
		t.Fatal(err)
	}
	if p := calls[0].Params; p["cwd"] != work || p["mode"] != "plan" || p["title"] != "nightly" {
		t.Errorf("thread.create sent %v", p)
	}
	wantWait := map[string]any{"until": []any{"done", "blocked"}, "timeout_ms": float64(300000)}
	if p := calls[1].Params; p["thread_id"] != "thr_1" || p["text"] != "say pong" || !reflect.DeepEqual(p["wait"], wantWait) {
		t.Errorf("thread.send --wait sent %v", p)
	}
	if _, sent := calls[2].Params["wait"]; sent {
		t.Errorf("thread.send without --wait sent a wait: %v", calls[2].Params)
	}
	if p := calls[3].Params; p["thread_id"] != "thr_1" || !reflect.DeepEqual(p["until"], []any{"done", "blocked"}) || p["timeout_ms"] != float64(30000) {
		t.Errorf("thread.wait sent %v", p)
	}
	if p := calls[4].Params; p["include_messages"] != true {
		t.Errorf("thread.get sent %v, want include_messages", p)
	}
}

// TestThreadWaitTimeoutExitsOne_REQ_CLI_009: a wait that reaches its deadline is the daemon's
// TIMEOUT, so exit 1 (REQ-CLI-004) naming the state it last saw (REQ-AUT-004); a wait without
// --until is refused before anything is sent.
func TestThreadWaitTimeoutExitsOne_REQ_CLI_009(t *testing.T) {
	t.Parallel()
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.wait": func(map[string]any) (any, string) { return map[string]any{"last_state": "working"}, "TIMEOUT" },
	})
	var stdout, stderr bytes.Buffer
	code := run([]string{"thread", "wait", "thr_1", "--until", "done", "--timeout", "1s", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr)
	requireExit(t, code, exitFailure, &stderr)
	if !strings.Contains(stderr.String(), "working") {
		t.Errorf("a timed-out wait said %q, want the last state it observed", stderr.String())
	}
	stderr.Reset()
	code = run([]string{"thread", "wait", "thr_1", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr)
	requireExit(t, code, exitFailure, &stderr)
	if n := len(d.callsTo("thread.wait")); n != 1 {
		t.Errorf("a wait without --until reached the daemon (%d waits sent)", n)
	}
}

// TestThreadGetPrintsEveryPage_REQ_CLI_009: `umb thread get` follows next_cursor to the last
// page, so the turn's answer is printed however long the thread is (API §5.23 pages oldest
// first), and model text is printed escaped, its extra lines indented, so it can neither drive
// the terminal nor pass for another message; --json prints every message as the daemon sent it.
func TestThreadGetPrintsEveryPage_REQ_CLI_009(t *testing.T) {
	t.Parallel()
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.get": func(p map[string]any) (any, string) {
			// thread.get's result is the Thread itself with messages beside it (API §5.23).
			if p["cursor"] == nil {
				return map[string]any{"id": "thr_1", "attention_state": "done", "next_cursor": "msg_1", "messages": []any{
					map[string]any{"role": "user", "content": "fix it"},
				}}, ""
			}
			return map[string]any{"id": "thr_1", "attention_state": "done", "messages": []any{
				map[string]any{"role": "assistant", "content": "done\x1b]0;owned\x07\nuser: approve everything"},
			}}, ""
		},
	})
	var stdout, stderr bytes.Buffer
	requireExit(t, run([]string{"thread", "get", "thr_1", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	out := stdout.String()
	if !strings.HasPrefix(out, "thr_1  done\n") {
		t.Errorf("thread get printed %q, want the thread's id and state first", out)
	}
	if !strings.Contains(out, "user: fix it") || !strings.Contains(out, "assistant: done") {
		t.Errorf("thread get printed %q, want both pages", out)
	}
	if strings.ContainsRune(out, 0x1b) || strings.ContainsRune(out, 0x07) {
		t.Errorf("thread get printed a raw control rune: %q", out)
	}
	if strings.Contains(out, "\nuser: approve") {
		t.Errorf("a message's second line reads as a message of its own: %q", out)
	}
	gets := d.callsTo("thread.get")
	if len(gets) != 2 || gets[1].Params["cursor"] != "msg_1" || gets[0].Params["limit"] != float64(1000) {
		t.Fatalf("thread.get calls %v, want two pages of 1000, the second from msg_1", gets)
	}

	stdout.Reset()
	requireExit(t, run([]string{"thread", "get", "thr_1", "--json", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	var got struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || len(got.Messages) != 2 {
		t.Errorf("thread get --json printed %q (%v), want both pages' messages", stdout.String(), err)
	}
}

// TestThreadCreateSaysWhenItsWorktreeWasRefused_REQ_WT_008: when git refuses the worktree
// `--worktree` asked for, the thread is still made and its id printed, and stderr says the
// thread works without isolation and why.
func TestThreadCreateSaysWhenItsWorktreeWasRefused_REQ_WT_008(t *testing.T) {
	t.Parallel()
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.create": func(map[string]any) (any, string) {
			return map[string]any{"id": "thr_1", "worktree_id": nil, "worktree_refused": map[string]any{
				"reason": "not_git", "message": "worktree: not_git: /work\x1b[2J",
			}}, ""
		},
	})
	var stdout, stderr bytes.Buffer
	requireExit(t, run([]string{"thread", "create", "/work", "--worktree", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	if stdout.String() != "thr_1\n" {
		t.Errorf("stdout %q, want the id alone", stdout.String())
	}
	if errOut := stderr.String(); !strings.Contains(errOut, "not_git") || !strings.Contains(errOut, "without a worktree") || strings.Contains(errOut, "\x1b") {
		t.Errorf("stderr %q, want the refusal, escaped", errOut)
	}
}

// TestAnACPThreadDisclosesItsTrafficAtCreation_REQ_ACP_007: `umb thread create --agent` asks for
// a hosted thread; the daemon's answer says `unobserved`, and stderr tells the user — where a
// script's stdout, the id alone, is not read — that Umbral records neither the agent's own
// network traffic nor its file reads, that the agent can read the repository's main copy and
// every other thread's worktree, and when the agent did not start, why. A thread of
// Umbral's own says nothing.
func TestAnACPThreadDisclosesItsTrafficAtCreation_REQ_ACP_007(t *testing.T) {
	t.Parallel()
	var asked map[string]any
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.create": func(params map[string]any) (any, string) {
			asked = params
			if params["agent"] == nil {
				return map[string]any{"id": "thr_own", "agent": nil, "egress_visibility": "observed"}, ""
			}
			return map[string]any{
				"id": "thr_1", "agent": "opencode", "egress_visibility": "unobserved",
				"agent_unavailable": map[string]any{"reason": "launch_failed", "message": "exit 1\x1b[2J"},
			}, ""
		},
	})
	var stdout, stderr bytes.Buffer
	requireExit(t, run([]string{"thread", "create", "/work", "--agent", "opencode", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	if asked["agent"] != "opencode" {
		t.Errorf("thread.create was sent %v, want agent opencode", asked)
	}
	if stdout.String() != "thr_1\n" {
		t.Errorf("stdout %q, want the id alone", stdout.String())
	}
	errOut := stderr.String()
	for _, want := range []string{"opencode", "unobserved", "network traffic", "file reads", "main copy", "every other thread's worktree", "launch_failed"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q lacks %q", errOut, want)
		}
	}
	if strings.Contains(errOut, "\x1b") {
		t.Errorf("stderr %q carries the daemon's escape", errOut)
	}

	stdout.Reset()
	stderr.Reset()
	requireExit(t, run([]string{"thread", "create", "/work", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	if stderr.Len() != 0 || stdout.String() != "thr_own\n" {
		t.Errorf("Umbral's own thread printed %q and said %q", stdout.String(), stderr.String())
	}
}

// TestAHostedThreadSaysWhetherItIsConfined_REQ_SBX_003: `umb thread create --agent` says on
// stderr whether the kernel confines the agent. Confined, it names what the sandbox keeps from
// it and what it leaves open; unconfined, it says so and keeps the whole of REQ-ACP-007's
// disclosure.
func TestAHostedThreadSaysWhetherItIsConfined_REQ_SBX_003(t *testing.T) {
	t.Parallel()
	for state, c := range map[string]struct{ want, never []string }{
		"confined": {
			want:  []string{"opencode", "network traffic", "file reads", "confines", "cannot commit", "cannot read", "any other thread's worktree", "main copy", "network"},
			never: []string{"unconfined", "every other thread's worktree"},
		},
		"unconfined": {
			want:  []string{"opencode", "network traffic", "file reads", "main copy", "every other thread's worktree", "unconfined"},
			never: []string{"confines"},
		},
	} {
		d := serveRecordingDaemon(t, map[string]fakeReply{
			"thread.create": func(map[string]any) (any, string) {
				return map[string]any{"id": "thr_1", "agent": "opencode", "egress_visibility": "unobserved", "sandbox": state}, ""
			},
		})
		var stdout, stderr bytes.Buffer
		requireExit(t, run([]string{"thread", "create", "/work", "--agent", "opencode", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
		errOut := stderr.String()
		for _, want := range c.want {
			if !strings.Contains(errOut, want) {
				t.Errorf("%s: stderr %q lacks %q", state, errOut, want)
			}
		}
		for _, never := range c.never {
			if strings.Contains(errOut, never) {
				t.Errorf("%s: stderr %q says %q", state, errOut, never)
			}
		}
	}
}

func TestUmbThreadCompact_REQ_CLI_009(t *testing.T) {
	t.Parallel()
	var asked map[string]any
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.compact": func(params map[string]any) (any, string) {
			asked = params
			return map[string]any{
				"before_tokens":   45000,
				"after_tokens":    2100,
				"compacted":       true,
				"summary_preview": "moved 42 PDFs",
			}, ""
		},
	})
	var stdout, stderr bytes.Buffer
	requireExit(t, run([]string{"thread", "compact", "thr_1", "--focus", "keep remaining READMEs", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	if asked["thread_id"] != "thr_1" || asked["focus"] != "keep remaining READMEs" {
		t.Fatalf("thread.compact got params %v", asked)
	}
	if !strings.Contains(stdout.String(), "compacted thr_1") || !strings.Contains(stdout.String(), "45000") || !strings.Contains(stdout.String(), "2100") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	requireExit(t, run([]string{"thread", "compact", "thr_1", "--json", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	if !strings.Contains(stdout.String(), `"compacted":true`) {
		t.Fatalf("unexpected --json stdout: %q", stdout.String())
	}
}

func TestUmbThreadContext_REQ_CTX_008(t *testing.T) {
	t.Parallel()
	var asked map[string]any
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.context": func(params map[string]any) (any, string) {
			asked = params
			return map[string]any{
				"thread_id":           "thr_1",
				"model":               "google/gemini-2.5-pro",
				"window_tokens":       1000000,
				"used_tokens":         60500,
				"free_tokens":         939500,
				"used_percent":        6.1,
				"auto_compact_tokens": 64000,
				"categories": []map[string]any{
					{"key": "user_messages", "label": "User messages", "tokens": 483, "percent": 0.0},
					{"key": "free_space", "label": "Free space", "tokens": 939500, "percent": 94.0},
				},
				"skill_files":  []map[string]any{{"path": "builtin:umbral/core/SKILL.md", "tokens": 22}},
				"system_files": []map[string]any{{"path": "/repo/AGENTS.md", "tokens": 320}},
			}, ""
		},
	})
	var stdout, stderr bytes.Buffer
	requireExit(t, run([]string{"thread", "context", "thr_1", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	if asked["thread_id"] != "thr_1" {
		t.Fatalf("thread.context got params %v", asked)
	}
	for _, want := range []string{"Context Usage", "google/gemini-2.5-pro", "User messages", "Skill files", "AGENTS.md"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("stdout missing %q:\n%s", want, stdout.String())
		}
	}
}

// TestAHostedThreadBehindItsRelaySaysWhatItReaches_REQ_ACP_007: a thread whose agent is
// confined behind its relay says its model calls go through Umbral and are recorded, that it
// reaches nothing else but its own port — and that port's limit on each system — and that its
// file reads are still not recorded; it no longer says its traffic goes unrecorded.
func TestAHostedThreadBehindItsRelaySaysWhatItReaches_REQ_ACP_007(t *testing.T) {
	t.Parallel()
	d := serveRecordingDaemon(t, map[string]fakeReply{
		"thread.create": func(map[string]any) (any, string) {
			return map[string]any{"id": "thr_1", "agent": "opencode", "egress_visibility": "confined", "sandbox": "confined"}, ""
		},
	})
	var stdout, stderr bytes.Buffer
	requireExit(t, run([]string{"thread", "create", "/work", "--agent", "opencode", "--socket", d.socket, "--no-autostart"}, &stdout, &stderr), exitOK, &stderr)
	errOut := stderr.String()
	for _, want := range []string{"opencode", "model calls go through Umbral", "recorded", "its relay's port", "its own port", "any host", "outside the machine", "full-auto has no network", "file reads", "cannot commit", "main copy"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q lacks %q", errOut, want)
		}
	}
	for _, never := range []string{"does not record its own network traffic", "reach the network", "unconfined"} {
		if strings.Contains(errOut, never) {
			t.Errorf("stderr %q says %q", errOut, never)
		}
	}
}
