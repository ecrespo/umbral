package main

import (
	"bytes"
	"strings"
	"testing"
	"unicode"
)

// TestBlockLastPrintsNoControlCharacter_REQ_CLI_002: a block's command and cwd come from the
// PTY stream (OSC 633;E, the cwd report), which any program's output can forge. `umb block last`
// writes them to the user's own terminal, with no emulator in between, so an escape there would
// act — a title, a clipboard write, a cursor move — rather than be shown. They are printed
// escaped; `--json` keeps the daemon's bytes, encoded (T-HRD-38, delta addendum I).
func TestBlockLastPrintsNoControlCharacter_REQ_CLI_002(t *testing.T) {
	t.Parallel()
	sent := map[string]any{
		"id": "blk_01J9Z3K8T2QH6W4V5X7Y8Z9A0B", "session_id": "ses_01J9Z3K8T2QH6W4V5X7Y8Z9A0B",
		"origin": "user", "thread_id": nil,
		"command": "ls\x1b]52;c;ZXZpbA==\x07\x1b[2J\nfake \u202etxt",
		"cwd":     "/tmp/\x1b]0;owned\x07x",
		"host":    "thinkpad", "state": "finished", "exit_code": 0,
		"started_at": 1757592001000, "ended_at": 1757592005200, "duration_ms": 4200,
		"output_bytes": 0, "output_truncated": false,
	}
	socket := serveFakeDaemon(t, map[string]any{"block.get": sent})

	var stdout, stderr bytes.Buffer
	if code := run([]string{"block", "last", "--socket", socket, "--no-autostart"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("exit = %d, stderr = %q", code, stderr.String())
	}
	out := strings.TrimSuffix(stdout.String(), "\n")
	if lines := strings.Split(out, "\n"); len(lines) != 2 {
		t.Errorf("the block printed as %d lines, want the command's and the summary's: %q", len(lines), out)
	}
	for _, r := range out {
		if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r)) {
			t.Fatalf("umb block last wrote %U to the terminal: %q", r, out)
		}
	}
	if !strings.Contains(out, `ls\x1b]52`) {
		t.Errorf("the command is not shown escaped: %q", out)
	}
}

// TestUmbCLISanitizesTerminalOutputEscapesAndBidi_REQ_SEC_035 verifies that non---json
// human-readable output of umb across workspaces, layouts, waits, policies, threads, and
// status neutralizes ANSI/CSI/OSC escape sequences, C0/C1 control characters, and Unicode
// bidi override runes.
func TestUmbCLISanitizesTerminalOutputEscapesAndBidi_REQ_SEC_035(t *testing.T) {
	t.Parallel()

	spoof := "ok\x1b]52;c;ZXZpbA==\x07\x1b[31m\u202ebad\x9b2J"
	socket := serveFakeDaemon(t, map[string]any{
		"workspace.list": map[string]any{
			"items": []map[string]any{
				{"id": "w1", "label": spoof, "cwd": "/tmp/" + spoof},
			},
		},
		"layout.export": map[string]any{
			"tab_id": "w1:t1", "focused_pane_id": "w1:p1",
			"root": map[string]any{
				"type": "pane", "pane_id": "w1:p1", "label": spoof, "cwd": "/tmp/" + spoof,
				"command": []string{"echo", spoof},
			},
		},
		"wait.list": map[string]any{
			"items": []map[string]any{
				{
					"wait_id": "wt_1", "connection_id": spoof,
					"target": map[string]any{"thread_id": "thr_" + spoof},
					"regex":  spoof, "age_ms": 1200, "stalled": false,
				},
			},
		},
		"policy.explain": map[string]any{
			"decision": "ask", "deciding_rule": spoof, "reason": spoof, "allow_always": false,
			"trace": []map[string]any{
				{"step": "deny_rules", "matched": true, "decided": true, "detail": spoof, "note": spoof},
			},
		},
		"thread.get": map[string]any{
			"id": "thr_1", "attention_state": spoof,
			"messages": []map[string]any{
				{"id": "msg_1", "role": "assistant", "content": "hello\n" + spoof},
			},
		},
		"system.status": map[string]any{
			"daemon_version": "0.1.0", "uptime_ms": 1000, "sessions_alive": 1, "threads_running": 0,
			"providers": []map[string]any{{"id": "openai", "health": "degraded", "reason": spoof}},
			"mcp":       []map[string]any{{"name": spoof, "state": "connected"}},
		},
	})

	cmds := [][]string{
		{"workspace", "list", "--socket", socket, "--no-autostart"},
		{"layout", "export", "w1:t1", "--socket", socket, "--no-autostart"},
		{"wait", "ls", "--socket", socket, "--no-autostart"},
		{"policy", "explain", "--mode", "normal", "--tool", "run_command", "--risk", "Exec", "ls", "--socket", socket, "--no-autostart"},
		{"thread", "get", "thr_1", "--socket", socket, "--no-autostart"},
		{"status", "--socket", socket, "--no-autostart"},
	}

	for _, args := range cmds {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != exitOK {
			t.Fatalf("umb %v exited %d: stderr=%q", args[:2], code, stderr.String())
		}
		out := stdout.String()
		for _, r := range out {
			if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r)) {
				t.Errorf("umb %v wrote unsafe rune %U to terminal: %q", args[:2], r, out)
				break
			}
		}
	}
}
