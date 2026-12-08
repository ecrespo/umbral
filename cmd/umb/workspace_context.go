package main

import (
	"context"
	"flag"
	"path/filepath"
	"strings"
)

const (
	keyWorkspaceID = "workspace_id"
	keyKind        = "kind"
	wctxKindFolder = "folder"
)

type workspaceContextItemResp struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	Kind          string `json:"kind"`
	Path          string `json:"path"`
	Label         string `json:"label"`
	MimeType      string `json:"mime_type,omitempty"`
	SizeBytes     int64  `json:"size_bytes"`
	WriteApproved bool   `json:"write_approved"`
	CreatedAt     int64  `json:"created_at"`
}

type workspaceContextListResp struct {
	Items []workspaceContextItemResp `json:"items"`
}

type workspaceContextItemWrapResp struct {
	Item workspaceContextItemResp `json:"item"`
}

type workspaceContextRemoveResp struct {
	Removed bool `json:"removed"`
}

type workspaceContextClearResp struct {
	RemovedCount int `json:"removed_count"`
}

func cmdWorkspaceContext(ctx context.Context, args []string, stdout, stderr *printer) int {
	if len(args) == 0 {
		stderr.println("usage: umb workspace context <ls|add|rm|clear|approve> ...")
		return exitFailure
	}
	switch args[0] {
	case "ls", subList:
		return cmdWorkspaceContextList(ctx, args[1:], stdout, stderr)
	case verbAdd:
		return cmdWorkspaceContextAdd(ctx, args[1:], stdout, stderr)
	case "rm", pluginRemove:
		return cmdWorkspaceContextRemove(ctx, args[1:], stdout, stderr)
	case "clear":
		return cmdWorkspaceContextClear(ctx, args[1:], stdout, stderr)
	case "approve":
		return cmdWorkspaceContextApprove(ctx, args[1:], stdout, stderr)
	default:
		stderr.printf("umb workspace context: unknown subcommand %q (expected ls, add, rm, clear, approve)\n", args[0])
		return exitFailure
	}
}

func cmdWorkspaceContextList(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb workspace context ls", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, _, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	if len(pos) != 1 {
		stderr.println("usage: umb workspace context ls <workspace_id>")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp workspaceContextListResp
	if err := c.Call(callCtx, "workspace.context.list", map[string]any{keyWorkspaceID: pos[0]}, &resp); err != nil {
		return callFailed(stderr, "workspace.context.list", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if len(resp.Items) == 0 {
		stdout.println("no workspace context items attached")
		return exitOK
	}
	for _, it := range resp.Items {
		badge := "ro"
		if it.Kind == wctxKindFolder && it.WriteApproved {
			badge = "rw"
		} else if it.Kind != wctxKindFolder {
			badge = "-"
		}
		stdout.printf("%s\t%s\t[%s]\t%s\t%s\n",
			printable(it.ID), printable(it.Kind), badge, printable(it.Label), printable(it.Path))
	}
	return exitOK
}

func cmdWorkspaceContextAdd(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb workspace context add", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	label := fs.String("label", "", "optional display label")
	write := fs.Bool("write", false, "explicitly approve write access for an attached folder")
	pos, _, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	if len(pos) != 3 {
		stderr.println("usage: umb workspace context add <workspace_id> <folder|file|image> <path> [--label name] [--write]")
		return exitFailure
	}

	absPath, err := filepath.Abs(pos[2])
	if err != nil {
		stderr.printf("umb workspace context add: resolve %q: %v\n", pos[2], err)
		return exitFailure
	}

	params := map[string]any{
		keyWorkspaceID: pos[0],
		keyKind:        strings.TrimSpace(pos[1]),
		"path":         absPath,
	}
	if *label != "" {
		params["label"] = *label
	}
	if *write {
		params["write_approved"] = true
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp workspaceContextItemWrapResp
	if err := c.Call(callCtx, "workspace.context.add", params, &resp); err != nil {
		return callFailed(stderr, "workspace.context.add", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	mode := "read-only"
	if resp.Item.WriteApproved {
		mode = "write-approved"
	}
	stdout.printf("attached %s %s (%s) %s\n",
		printable(resp.Item.Kind), printable(resp.Item.ID), mode, printable(resp.Item.Path))
	return exitOK
}

func cmdWorkspaceContextRemove(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb workspace context rm", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, _, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	if len(pos) != 2 {
		stderr.println("usage: umb workspace context rm <workspace_id> <id>")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp workspaceContextRemoveResp
	if err := c.Call(callCtx, "workspace.context.remove", map[string]any{
		keyWorkspaceID: pos[0],
		"id":           pos[1],
	}, &resp); err != nil {
		return callFailed(stderr, "workspace.context.remove", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if resp.Removed {
		stdout.printf("removed %s\n", printable(pos[1]))
	} else {
		stdout.printf("not found: %s\n", printable(pos[1]))
	}
	return exitOK
}

func cmdWorkspaceContextClear(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb workspace context clear", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	kind := fs.String("kind", "", "optional filter: folder, file, or image")
	pos, _, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	if len(pos) != 1 {
		stderr.println("usage: umb workspace context clear <workspace_id> [--kind folder|file|image]")
		return exitFailure
	}

	params := map[string]any{keyWorkspaceID: pos[0]}
	if *kind != "" {
		params[keyKind] = *kind
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp workspaceContextClearResp
	if err := c.Call(callCtx, "workspace.context.clear", params, &resp); err != nil {
		return callFailed(stderr, "workspace.context.clear", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.printf("cleared %d item(s)\n", resp.RemovedCount)
	return exitOK
}

func cmdWorkspaceContextApprove(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb workspace context approve", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	revoke := fs.Bool("revoke", false, "revoke write approval (set back to read-only)")
	pos, _, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	if len(pos) != 2 {
		stderr.println("usage: umb workspace context approve <workspace_id> <id> [--revoke]")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp workspaceContextItemWrapResp
	if err := c.Call(callCtx, "workspace.context.set_write_approved", map[string]any{
		keyWorkspaceID:   pos[0],
		"id":             pos[1],
		"write_approved": !*revoke,
	}, &resp); err != nil {
		return callFailed(stderr, "workspace.context.set_write_approved", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	state := "write-approved"
	if !resp.Item.WriteApproved {
		state = "read-only"
	}
	stdout.printf("%s is now %s (%s)\n", printable(resp.Item.ID), state, printable(resp.Item.Path))
	return exitOK
}
