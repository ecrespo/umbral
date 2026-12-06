package main

import (
	"context"
	"flag"
	"strings"
	"time"
)

const configSubcmdDiff = "diff"

type configRevisionResp struct {
	Hash        string   `json:"hash"`
	ShortHash   string   `json:"short_hash"`
	Message     string   `json:"message"`
	Author      string   `json:"author"`
	TimestampMs int64    `json:"timestamp_ms"`
	Files       []string `json:"files"`
}

type configHistoryResp struct {
	Revisions []configRevisionResp `json:"revisions"`
}

type configDiffResp struct {
	From string `json:"from"`
	To   string `json:"to"`
	Diff string `json:"diff"`
}

type configSnapshotResp struct {
	Revision configRevisionResp `json:"revision"`
	Created  bool               `json:"created"`
}

type configRollbackResp struct {
	Revision     configRevisionResp `json:"revision"`
	RolledBackTo string             `json:"rolled_back_to"`
	Config       configReloadResp   `json:"config"`
}

func cmdConfigLog(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config log", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	limit := fs.Int("limit", 20, "maximum local config revisions to list")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp configHistoryResp
	if err := c.Call(callCtx, "config.history", map[string]any{"limit": *limit}, &resp); err != nil {
		return callFailed(stderr, "config.history", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if len(resp.Revisions) == 0 {
		stdout.println("no local config revisions recorded yet")
		return exitOK
	}
	for _, r := range resp.Revisions {
		ts := time.UnixMilli(r.TimestampMs).UTC().Format(time.RFC3339)
		stdout.printf("%s  %s  %s  [%s]\n",
			printable(r.ShortHash), ts, printable(r.Message), printable(strings.Join(r.Files, ",")))
	}
	return exitOK
}

func cmdConfigDiff(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config diff", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	from := fs.String("from", "", "base revision hash")
	to := fs.String("to", "", "target revision hash (empty for working tree)")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp configDiffResp
	if err := c.Call(callCtx, "config.diff", map[string]any{"from": *from, "to": *to}, &resp); err != nil {
		return callFailed(stderr, "config.diff", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if strings.TrimSpace(resp.Diff) == "" {
		stdout.println("no differences")
		return exitOK
	}
	for _, line := range strings.Split(strings.TrimSuffix(resp.Diff, "\n"), "\n") {
		stdout.println(printable(line))
	}
	return exitOK
}

func cmdConfigSnapshot(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config snapshot", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	msg := fs.String("message", "", "snapshot commit message")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp configSnapshotResp
	if err := c.Call(callCtx, "config.snapshot", map[string]any{"message": *msg}, &resp); err != nil {
		return callFailed(stderr, "config.snapshot", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if !resp.Created {
		stdout.printf("no config changes since %s\n", printable(resp.Revision.ShortHash))
		return exitOK
	}
	stdout.printf("created local config snapshot %s: %s\n",
		printable(resp.Revision.ShortHash), printable(resp.Revision.Message))
	return exitOK
}

func cmdConfigRollback(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config rollback", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}
	if fs.NArg() != 1 {
		stderr.println("umb config rollback: revision hash required")
		return exitFailure
	}
	rev := strings.TrimSpace(fs.Arg(0))

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp configRollbackResp
	if err := c.Call(callCtx, "config.rollback", map[string]any{"revision": rev}, &resp); err != nil {
		return callFailed(stderr, "config.rollback", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.printf("rolled back local config to %s (new commit %s, %d providers)\n",
		printable(resp.RolledBackTo), printable(resp.Revision.ShortHash), len(resp.Config.Providers))
	return exitOK
}
