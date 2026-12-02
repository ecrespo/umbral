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
