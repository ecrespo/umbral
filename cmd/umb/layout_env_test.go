package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestLayoutApplySendsApplyEnvOnlyWithWithEnv_REQ_TERM_011: a layout's env reaches each shell
// as it starts, so `umb layout apply` asks the daemon to set it only when the user typed
// --with-env (delta `2026-11-security-audit`, decision 5, T-HRD-34).
func TestLayoutApplySendsApplyEnvOnlyWithWithEnv_REQ_TERM_011(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{"without the flag", nil, false},
		{"with --with-env", []string{"--with-env"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			d := serveRecordingDaemon(t, layoutReplies())
			file := filepath.Join(t.TempDir(), "layout.json")
			raw, err := json.Marshal(exportedLayout())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"layout", "apply", "w2", "--from", file, "--socket", d.socket, "--no-autostart"}, tc.args...)
			var stdout, stderr bytes.Buffer
			requireExit(t, run(args, &stdout, &stderr), exitOK, &stderr)
			applies := d.callsTo("layout.apply")
			if len(applies) != 1 {
				t.Fatalf("layout.apply was called %d times, want 1", len(applies))
			}
			got, present := applies[0].Params["apply_env"]
			if tc.want && got != true {
				t.Errorf("apply_env = %v, want true with --with-env", got)
			}
			if !tc.want && present {
				t.Errorf("apply_env = %v was sent without --with-env", got)
			}
		})
	}
}
