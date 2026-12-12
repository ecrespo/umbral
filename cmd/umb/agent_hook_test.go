package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestUmbAgentAndHookCLICommands_REQ_CLI_012 verifies REQ-CLI-012:
//  1. `umb agent list|show|create|update|enable|disable|rm|import` invoke `agent.profile.*` RPCs
//     with `--json` support and escape-sequence sanitization (`REQ-SEC-035`).
//  2. `umb hook list|show|create|update|enable|disable|trust|test|rm|import` invoke `hook.*` RPCs.
//  3. `umb hook trust` previews the exact SHA-256 digest and command before confirmation, cancels
//     on `n`, and sends `expected_sha256` on `y`.
func TestUmbAgentAndHookCLICommands_REQ_CLI_012(t *testing.T) {
	t.Parallel()

	sampleProfile := map[string]any{
		"id":          "agp_01TEST",
		"name":        "go-worker",
		"scope":       "user",
		"mode":        "subagent",
		"runtime":     "native",
		"description": "TDD worker \x1b[31mred",
		"model":       "anthropic/claude-sonnet-4-6",
		"isolation":   "worktree",
		"sha256":      "sha256:prof123",
		"enabled":     true,
	}
	sampleHook := map[string]any{
		"id":           "hok_01TEST",
		"name":         "repo-gate",
		"scope":        "project",
		"event":        "PreToolUse",
		"matcher":      "run_command",
		"handler_type": "command",
		"command":      "sh scripts/gate.sh",
		"timeout_ms":   10000,
		"fail_mode":    "closed",
		"sha256":       "sha256:cafebabe",
		"trust_state":  "held",
		"enabled":      true,
	}

	seen := make(chan map[string]any, 32)
	socket := serveFakeDaemonWithParams(t, map[string]any{
		"agent.profile.list":        map[string]any{"profiles": []any{sampleProfile}},
		"agent.profile.get":         map[string]any{"profile": sampleProfile},
		"agent.profile.create":      map[string]any{"profile": sampleProfile},
		"agent.profile.update":      map[string]any{"profile": sampleProfile},
		"agent.profile.set_enabled": map[string]any{"profile": sampleProfile},
		"agent.profile.delete":      map[string]any{"deleted": true},
		"agent.profile.import":      map[string]any{"imported": []any{sampleProfile}, "warnings": []any{}},
		"hook.list":                 map[string]any{"hooks": []any{sampleHook}},
		"hook.get":                  map[string]any{"hook": sampleHook},
		"hook.create":               map[string]any{"hook": sampleHook},
		"hook.update":               map[string]any{"hook": sampleHook},
		"hook.set_enabled":          map[string]any{"hook": sampleHook},
		"hook.trust":                map[string]any{"hook": sampleHook},
		"hook.test":                 map[string]any{"decision": "allow", "reason": "ok", "exit_code": 0, "duration_ms": 5, "blocked": false},
		"hook.delete":               map[string]any{"deleted": true},
		"hook.import":               map[string]any{"imported": []any{sampleHook}, "warnings": []any{}},
	}, seen)

	var stdout, stderr bytes.Buffer

	// 1. Agent list sanitizes ANSI escape sequences (REQ-SEC-035) and supports --json.
	if code := run([]string{"agent", "list", "--socket", socket, "--no-autostart"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("agent list exit=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "go-worker") || strings.Contains(stdout.String(), "\x1b[31m") {
		t.Fatalf("agent list output not sanitized or missing profile: %q", stdout.String())
	}

	stdout.Reset()
	if code := run([]string{"agent", "show", "go-worker", "--json", "--socket", socket, "--no-autostart"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("agent show --json exit=%d stderr=%q", code, stderr.String())
	}
	var parsed map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		t.Fatalf("agent show --json invalid: %v", err)
	}

	for _, argv := range [][]string{
		{"agent", "create", "go-worker", "--description", "TDD worker", "--model", "anthropic/claude-sonnet-4-6", "--isolation", "worktree", "--socket", socket, "--no-autostart"},
		{"agent", "update", "agp_01TEST", "--model", "gemini/gemini-2.5-pro", "--socket", socket, "--no-autostart"},
		{"agent", "enable", "agp_01TEST", "--socket", socket, "--no-autostart"},
		{"agent", "disable", "agp_01TEST", "--socket", socket, "--no-autostart"},
		{"agent", "rm", "agp_01TEST", "--socket", socket, "--no-autostart"},
		{"agent", "import", "/tmp/agents", "--socket", socket, "--no-autostart"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run(argv, &stdout, &stderr); code != exitOK {
			t.Fatalf("%v failed: exit=%d stderr=%q", argv, code, stderr.String())
		}
	}

	// 2. Hook CRUD & dry-run commands.
	for _, argv := range [][]string{
		{"hook", "list", "--socket", socket, "--no-autostart"},
		{"hook", "show", "hok_01TEST", "--socket", socket, "--no-autostart"},
		{"hook", "create", "repo-gate", "--event", "PreToolUse", "--type", "command", "--command", "sh gate.sh", "--socket", socket, "--no-autostart"},
		{"hook", "update", "hok_01TEST", "--matcher", "edit_file", "--socket", socket, "--no-autostart"},
		{"hook", "enable", "hok_01TEST", "--socket", socket, "--no-autostart"},
		{"hook", "disable", "hok_01TEST", "--socket", socket, "--no-autostart"},
		{"hook", "test", "hok_01TEST", "--tool", "run_command", "--socket", socket, "--no-autostart"},
		{"hook", "rm", "hok_01TEST", "--socket", socket, "--no-autostart"},
		{"hook", "import", "/tmp/settings.json", "--repo", "/tmp/repo", "--socket", socket, "--no-autostart"},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run(argv, &stdout, &stderr); code != exitOK {
			t.Fatalf("%v failed: exit=%d stderr=%q", argv, code, stderr.String())
		}
	}

	// 3. `umb hook trust` previews exact SHA-256 + command, refuses on "n", pins on "y".
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"hook", "trust", "hok_01TEST", "--socket", socket, "--no-autostart"}, strings.NewReader("n\n"), &stdout, &stderr); code != exitFailure {
		t.Fatalf("hook trust with 'n' should fail/cancel, got exit=%d", code)
	}
	if !strings.Contains(stderr.String(), "sha256:cafebabe") || !strings.Contains(stderr.String(), "sh scripts/gate.sh") {
		t.Fatalf("hook trust did not preview exact SHA-256 and command: %q", stderr.String())
	}

	// Drain channel before trusting with "y".
	for len(seen) > 0 {
		<-seen
	}
	stdout.Reset()
	stderr.Reset()
	if code := runIO([]string{"hook", "trust", "hok_01TEST", "--socket", socket, "--no-autostart"}, strings.NewReader("y\n"), &stdout, &stderr); code != exitOK {
		t.Fatalf("hook trust with 'y' failed: exit=%d stderr=%q", code, stderr.String())
	}
	var sawTrustPin bool
	for len(seen) > 0 {
		p := <-seen
		if p["expected_sha256"] == "sha256:cafebabe" {
			sawTrustPin = true
		}
	}
	if !sawTrustPin {
		t.Fatal("umb hook trust did not send expected_sha256 to hook.trust RPC")
	}
}
