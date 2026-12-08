package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUmbWorkspaceContextCommands_REQ_WS_009(t *testing.T) {
	t.Parallel()
	sock := serveFakeDaemon(t, map[string]any{
		"workspace.context.list": workspaceContextListResp{
			Items: []workspaceContextItemResp{
				{ID: "wctx_01", WorkspaceID: "w1", Kind: "folder", Path: "/repos/api", Label: "api", WriteApproved: false},
				{ID: "wctx_02", WorkspaceID: "w1", Kind: "folder", Path: "/repos/web", Label: "web", WriteApproved: true},
			},
		},
		"workspace.context.add": workspaceContextItemWrapResp{
			Item: workspaceContextItemResp{ID: "wctx_01", WorkspaceID: "w1", Kind: "folder", Path: "/repos/api", Label: "api", WriteApproved: false},
		},
		"workspace.context.set_write_approved": workspaceContextItemWrapResp{
			Item: workspaceContextItemResp{ID: "wctx_01", WorkspaceID: "w1", Kind: "folder", Path: "/repos/api", Label: "api", WriteApproved: true},
		},
		"workspace.context.remove": workspaceContextRemoveResp{Removed: true},
		"workspace.context.clear":  workspaceContextClearResp{RemovedCount: 2},
	})

	runCase := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	code, out, errOut := runCase("workspace", "context", "ls", "w1", "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "[ro]") || !strings.Contains(out, "[rw]") {
		t.Fatalf("workspace context ls: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCase("workspace", "context", "add", "w1", "folder", t.TempDir(), "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "read-only") {
		t.Fatalf("workspace context add: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCase("workspace", "context", "approve", "w1", "wctx_01", "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "write-approved") {
		t.Fatalf("workspace context approve: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCase("workspace", "context", "rm", "w1", "wctx_01", "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "removed wctx_01") {
		t.Fatalf("workspace context rm: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCase("workspace", "context", "clear", "w1", "--socket", sock, "--no-autostart")
	if code != exitOK || !strings.Contains(out, "cleared 2 item(s)") {
		t.Fatalf("workspace context clear: code=%d out=%q err=%q", code, out, errOut)
	}
}
