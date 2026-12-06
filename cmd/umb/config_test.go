package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUmbConfigVersioningCommands_REQ_CFG_002(t *testing.T) {
	t.Parallel()
	sock := serveFakeDaemon(t, map[string]any{
		"config.history": configHistoryResp{
			Revisions: []configRevisionResp{
				{Hash: "aaaa1111bbbb2222", ShortHash: "aaaa1111", Message: "theme Nord", Author: "user", TimestampMs: 1700000000000, Files: []string{"config.toml"}},
			},
		},
		"config.diff": configDiffResp{
			From: "11111111", To: "aaaa1111", Diff: "--- a/config.toml\n+++ b/config.toml\n+theme = \"Nord\"\n",
		},
		"config.snapshot": configSnapshotResp{
			Revision: configRevisionResp{Hash: "cccc3333dddd4444", ShortHash: "cccc3333", Message: "manual", Author: "user"},
			Created:  true,
		},
		"config.rollback": configRollbackResp{
			Revision:     configRevisionResp{Hash: "eeee5555ffff6666", ShortHash: "eeee5555", Message: "rollback: restore aaaa1111"},
			RolledBackTo: "aaaa1111",
		},
	})

	runCase := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	code, out, errOut := runCase("config", "log", "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "aaaa1111") || !strings.Contains(out, "theme Nord") {
		t.Fatalf("config log: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCase("config", "diff", "--from", "11111111", "--to", "aaaa1111", "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "Nord") {
		t.Fatalf("config diff: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCase("config", "snapshot", "--message", "manual", "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "cccc3333") {
		t.Fatalf("config snapshot: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCase("config", "rollback", "--socket", sock, "--no-autostart", "aaaa1111")
	if code != exitOK || !strings.Contains(out, "rolled back local config to aaaa1111") {
		t.Fatalf("config rollback: code=%d out=%q err=%q", code, out, errOut)
	}
}
