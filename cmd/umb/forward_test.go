package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUmbForwardCommands_REQ_RMT_011(t *testing.T) {
	t.Parallel()
	fwdObj := map[string]any{
		"id":          "fwd_01TEST",
		"host":        "prod-api",
		"local_addr":  "127.0.0.1:43210",
		"remote_host": "127.0.0.1",
		"remote_port": 8080,
		"state":       "active",
		"created_at":  1,
	}
	socket := serveFakeDaemon(t, map[string]any{
		"ssh.forward.add":    map[string]any{"forward": fwdObj},
		"ssh.forward.list":   map[string]any{"forwards": []any{fwdObj}},
		"ssh.forward.remove": map[string]any{"removed": true},
	})

	runCLI := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append(args, "--socket", socket, "--no-autostart")
		if code := run(full, &out, &errBuf); code != exitOK {
			t.Fatalf("umb %v exit=%d stderr=%q", args, code, errBuf.String())
		}
		return out.String()
	}

	if got := runCLI("forward", "add", "prod-api", "8080"); !strings.Contains(got, "127.0.0.1:43210") {
		t.Fatalf("forward add: %q", got)
	}
	if got := runCLI("forward", "list", "--json"); !strings.Contains(got, `"fwd_01TEST"`) {
		t.Fatalf("forward list: %q", got)
	}
	if got := runCLI("forward", "remove", "fwd_01TEST"); !strings.Contains(got, "removed fwd_01TEST: true") {
		t.Fatalf("forward remove: %q", got)
	}
}
