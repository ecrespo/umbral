package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUmbSSHCommands_REQ_RMT_004(t *testing.T) {
	t.Parallel()
	const fp = "SHA256:0123456789abcdef0123456789abcdef0123456789a"
	hostObj := map[string]any{
		"id":       "ssh_01TEST00000000000000000001",
		"name":     "prod-api",
		"hostname": "10.0.1.5",
		"port":     22,
		"username": "deploy",
		"mode":     "direct",
		"state":    "disconnected",
	}
	trustedObj := map[string]any{
		"id":                     "ssh_01TEST00000000000000000001",
		"name":                   "prod-api",
		"hostname":               "10.0.1.5",
		"port":                   22,
		"known_host_fingerprint": fp,
	}

	socket := serveFakeDaemon(t, map[string]any{
		"ssh.host.add":               map[string]any{"host": hostObj},
		"ssh.host.list":              map[string]any{"hosts": []any{hostObj}},
		"ssh.host.discover":          map[string]any{"hosts": []any{map[string]any{"name": "cfg-box", "hostname": "10.0.1.9", "port": 22, "source": "ssh_config"}}},
		"ssh.host.test":              map[string]any{"name": "prod-api", "ok": true, "fingerprint": fp, "message": "connected"},
		"ssh.host.trust_fingerprint": map[string]any{"host": trustedObj},
		"ssh.host.remove":            map[string]any{"removed": true},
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

	if got := runCLI("ssh", "add", "prod-api", "10.0.1.5", "--user", "deploy", "--cwd", "/srv/api"); !strings.Contains(got, "added ssh host prod-api") {
		t.Fatalf("add: %q", got)
	}
	if got := runCLI("ssh", "list", "--json"); !strings.Contains(got, `"prod-api"`) {
		t.Fatalf("list: %q", got)
	}
	if got := runCLI("ssh", "discover"); !strings.Contains(got, "cfg-box") {
		t.Fatalf("discover: %q", got)
	}
	if got := runCLI("ssh", "trust", "prod-api", fp); !strings.Contains(got, "trusted prod-api") {
		t.Fatalf("trust: %q", got)
	}
	if got := runCLI("ssh", "test", "prod-api"); !strings.Contains(got, "ok: prod-api") {
		t.Fatalf("test: %q", got)
	}
	if got := runCLI("ssh", "remove", "prod-api"); !strings.Contains(got, "removed prod-api: true") {
		t.Fatalf("remove: %q", got)
	}
}
