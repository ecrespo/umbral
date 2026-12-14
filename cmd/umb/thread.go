package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/client"
)

// The subcommands of `umb thread` (REQ-CLI-009, REQ-CLI-013, REQ-CLI-014).
const (
	threadCreate    = "create"
	threadSend      = "send"
	threadWait      = "wait"
	threadGet       = "get"
	threadCancel    = "cancel"
	threadFork      = "fork"
	threadCompact   = "compact"
	threadContext   = "context"
	threadPanes     = "panes"
	threadArtifacts = "artifacts"
	threadDelete    = "delete"
)

const threadUsage = "umb thread: create [CWD] [--mode M] [--title T] [--model M] [--agent A] [--worktree] [--workspace W] [--pane P]... | " +
	"send THREAD TEXT… [--audio PATH]... [--video PATH]... [--wait STATES] [--timeout D] | wait THREAD --until STATES [--timeout D] | " +
	"get THREAD | cancel THREAD | delete THREAD | fork THREAD [--step N] [--title T] | compact THREAD [--focus TEXT] | " +
	"context THREAD | panes list|attach|detach ... | artifacts list THREAD | artifacts export THREAD ARTIFACT --out PATH"

type repeatedStringFlag []string

func (r *repeatedStringFlag) String() string { return strings.Join(*r, ",") }
func (r *repeatedStringFlag) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if s := strings.TrimSpace(part); s != "" {
			*r = append(*r, s)
		}
	}
	return nil
}

// defaultThreadWait is how long `send --wait` and `wait` wait when --timeout is not given. API
// §8 allows 1 s to 1 h; a turn of a local model on a real task takes minutes.
const defaultThreadWait = 10 * time.Minute

// cmdThread is `umb thread` (REQ-CLI-009): a script drives a thread with one command per step,
// each one call to the method of the same name, and waits without polling — `send --wait` and
// `wait` hold the connection open until the daemon answers (REQ-AUT-001). Each prints the one
// value the next step needs: the thread id, the turn id, the state.
func cmdThread(ctx context.Context, args []string, stdout, stderr *printer) int {
	if len(args) == 0 {
		stderr.println(threadUsage)
		return exitFailure
	}
	sub := args[0]
	if sub == threadPanes {
		return cmdThreadPanes(ctx, args[1:], stdout, stderr)
	}
	if sub == threadArtifacts {
		return cmdThreadArtifacts(ctx, args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("umb thread "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var paneIDs, sendAudios, sendVideos repeatedStringFlag
	fs.Var(&paneIDs, "pane", "create: bind a user terminal pane id to the thread (repeatable, REQ-ORC-006)")
	fs.Var(&sendAudios, "audio", "send: attach an audio file for multimodal models (repeatable, REQ-CLI-014)")
	fs.Var(&sendVideos, "video", "send: attach a video file for multimodal models (repeatable, REQ-CLI-014)")
	mode := fs.String("mode", "", "create: the thread's mode, as the daemon names it (API §4)")
	title := fs.String("title", "", "create: the thread's title")
	model := fs.String("model", "", "create: the model, provider/name")
	agent := fs.String("agent", "", "create: host this configured ACP agent instead of Umbral's own (REQ-ACP-001)")
	worktree := fs.Bool("worktree", false, "create: give the thread its own git worktree (REQ-WT-001)")
	workspace := fs.String("workspace", os.Getenv("UMBRAL_WORKSPACE_ID"), "create: the workspace the thread belongs to; the pane's own by default")
	wait := fs.String("wait", "", "send: wait for one of these states, comma-separated: idle,done,blocked,stopped")
	until := fs.String("until", "", "wait: the states that end it, comma-separated: idle,done,blocked,stopped")
	timeout := fs.Duration("timeout", defaultThreadWait, "send --wait and wait: how long to wait, 1s to 1h")
	step := fs.Int("step", 0, "fork: 1-based assistant step cutoff (0 copies full history)")
	focus := fs.String("focus", "", "compact: optional guidance on what the summary should preserve")
	pos, rest, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)

	var method string
	params := map[string]any{}
	callFor := callTimeout
	switch sub {
	case threadCreate:
		if len(pos) > 1 {
			stderr.printf("umb thread create: unexpected argument %q\n", pos[1])
			return exitFailure
		}
		dir := "."
		if len(pos) == 1 {
			dir = pos[0]
		}
		// The daemon's working directory is not this shell's.
		abs, err := filepath.Abs(dir)
		if err != nil {
			stderr.printf("umb thread create: %v\n", err)
			return exitFailure
		}
		method, params["cwd"] = "thread.create", abs
		for key, v := range map[string]string{"mode": *mode, keyTitle: *title, "model": *model, "workspace": *workspace, "agent": *agent} {
			if v != "" {
				params[key] = v
			}
		}
		if *worktree {
			params["worktree"] = true
		}
		if len(paneIDs) > 0 {
			params["pane_ids"] = []string(paneIDs)
		}
	case threadSend:
		if len(pos) < 2 {
			stderr.println("umb thread send: expected THREAD TEXT…, e.g. umb thread send thr_01K5… \"fix the test\"")
			return exitFailure
		}
		method, params["thread_id"], params["text"] = "thread.send", pos[0], strings.Join(pos[1:], " ")
		if len(sendAudios) > 0 || len(sendVideos) > 0 {
			var atts []any
			for _, p := range sendAudios {
				abs, aerr := filepath.Abs(p)
				if aerr != nil {
					stderr.printf("umb thread send: resolve audio %q: %v\n", p, aerr)
					return exitFailure
				}
				atts = append(atts, map[string]any{keyKind: "audio", keyRef: abs})
			}
			for _, p := range sendVideos {
				abs, aerr := filepath.Abs(p)
				if aerr != nil {
					stderr.printf("umb thread send: resolve video %q: %v\n", p, aerr)
					return exitFailure
				}
				atts = append(atts, map[string]any{keyKind: "video", keyRef: abs})
			}
			params["attachments"] = atts
		}
		if *wait != "" {
			params["wait"] = map[string]any{"until": splitStates(*wait), "timeout_ms": timeout.Milliseconds()}
			callFor = *timeout + callTimeout
		}
	case threadWait:
		if len(pos) != 1 || *until == "" {
			stderr.println("umb thread wait: expected THREAD --until STATES, e.g. umb thread wait thr_01K5… --until done,blocked")
			return exitFailure
		}
		method = "thread.wait"
		params["thread_id"], params["until"], params["timeout_ms"] = pos[0], splitStates(*until), timeout.Milliseconds()
		callFor = *timeout + callTimeout
	case threadGet, threadCancel:
		if len(pos) != 1 {
			stderr.printf("umb thread %s: expected one THREAD\n", sub)
			return exitFailure
		}
		method, params["thread_id"] = "thread."+sub, pos[0]
		if sub == threadGet {
			params["include_messages"], params["limit"] = true, threadGetPage
		}
	case threadFork:
		if len(pos) != 1 {
			stderr.println("umb thread fork: expected one THREAD, e.g. umb thread fork thr_01K5… --step 2")
			return exitFailure
		}
		method, params["thread_id"] = "thread.fork", pos[0]
		if *step > 0 {
			params["step"] = *step
		}
		if *title != "" {
			params[keyTitle] = *title
		}
	case threadCompact:
		if len(pos) != 1 {
			stderr.println("umb thread compact: expected one THREAD, e.g. umb thread compact thr_01K5… --focus \"keep remaining tasks\"")
			return exitFailure
		}
		method, params["thread_id"] = "thread.compact", pos[0]
		if strings.TrimSpace(*focus) != "" {
			params["focus"] = strings.TrimSpace(*focus)
		}
		// Summarization calls a model, so allow more than the 10s control timeout.
		callFor = 2 * time.Minute
	case threadContext:
		if len(pos) != 1 {
			stderr.println("umb thread context: expected one THREAD, e.g. umb thread context thr_01K5…")
			return exitFailure
		}
		method, params["thread_id"] = "thread.context", pos[0]
	case threadDelete:
		if len(pos) != 1 {
			stderr.println("umb thread delete: expected one THREAD, e.g. umb thread delete thr_01K5…")
			return exitFailure
		}
		method, params["thread_id"] = "thread.delete", pos[0]
	default:
		stderr.println(threadUsage)
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callFor)
	defer cancel()

	var result map[string]any
	if err := callThread(callCtx, c, method, params, &result); err != nil {
		var rpcErr *client.Error
		if errors.As(err, &rpcErr) && rpcErr.DomainCode == "TIMEOUT" {
			stderr.printf("umb thread %s: no target state within %s; the thread was last %s\n", sub, *timeout, rpcErr.LastState)
			return exitFailure
		}
		return callFailed(stderr, "umb thread "+sub+": ", err)
	}
	if refused, ok := result["worktree_refused"].(map[string]any); ok {
		// The thread exists and works in its own directory (REQ-WT-008); say so where a script's
		// stdout is not read.
		stderr.printf("umb thread create: the thread works without a worktree: %s (%v)\n",
			printable(fmt.Sprint(refused["message"])), printable(fmt.Sprint(refused["reason"])))
	}
	if hosted, ok := result["agent"].(string); ok && hosted != "" {
		// REQ-ACP-007: what Umbral cannot see is said where the user reads, not where a script
		// takes the id.
		// REQ-SBX-003: and whether the kernel confines the agent. A daemon that does not say is
		// read as before the sandbox existed.
		reach := "%[1]s can read the repository's main copy and every other thread's worktree"
		switch result["sandbox"] {
		case "confined":
			reach = "the kernel confines %[1]s: it can write this thread's directory only, so it cannot commit, and cannot read Umbral's data or any other thread's worktree; it can still read the repository's main copy and reach the network"
		case "unconfined":
			reach += ", and runs unconfined: nothing but its own asking keeps it from other files"
		}
		if result["egress_visibility"] == "confined" {
			// Behind its relay, in a network the kernel enforces (REQ-ACP-007, REQ-SBX-008).
			stderr.printf("umb thread create: %[1]s is an external agent behind Umbral's relay: its model calls go through Umbral and are recorded when they leave the machine, and it reaches nothing else over the network but its relay's port and its own port — on Linux both on any host, and on macOS its own port can be reached from outside the machine — and a terminal it opens unasked in full-auto has no network; Umbral does not record its file reads (egress_visibility confined); the kernel confines %[1]s: it can write this thread's directory only, so it cannot commit, and cannot read Umbral's data or any other thread's worktree; it can still read the repository's main copy\n",
				printable(hosted))
		} else {
			stderr.printf("umb thread create: %[1]s is an external agent; Umbral does not record its own network traffic or file reads (egress_visibility %[2]s); "+reach+"\n",
				printable(hosted), printable(fmt.Sprint(result["egress_visibility"])))
		}
		if gone, ok := result["agent_unavailable"].(map[string]any); ok {
			stderr.printf("umb thread create: %s did not start: %s (%v)\n", printable(hosted),
				printable(fmt.Sprint(gone["message"])), printable(fmt.Sprint(gone["reason"])))
		}
	}
	if f.asJSON {
		return printJSON(stdout, stderr, result)
	}
	switch sub {
	case threadCreate, threadFork:
		stdout.printf("%s\n", printable(fmt.Sprint(result["id"])))
	case threadSend:
		if state, ok := result["final_state"]; ok {
			stdout.printf("%s %s\n", printable(fmt.Sprint(result["turn_id"])), printable(fmt.Sprint(state)))
		} else {
			stdout.printf("%s\n", printable(fmt.Sprint(result["turn_id"])))
		}
	case threadWait:
		stdout.printf("%s\n", printable(fmt.Sprint(result["state"])))
	case threadGet:
		printThread(stdout, result)
	case threadCancel:
		stdout.printf("cancelled %s\n", printable(pos[0]))
	case threadCompact:
		before, _ := result["before_tokens"].(float64)
		after, _ := result["after_tokens"].(float64)
		if compacted, _ := result["compacted"].(bool); compacted {
			stdout.printf("compacted %s: %.0f -> %.0f tokens\n", printable(pos[0]), before, after)
		} else {
			stdout.printf("not compacted %s: fewer than 4 messages since last checkpoint (%.0f tokens)\n", printable(pos[0]), before)
		}
	case threadContext:
		printThreadContext(stdout, result)
	case threadDelete:
		stdout.printf("deleted %s\n", printable(pos[0]))
	}
	return exitOK
}

// cmdThreadPanes implements `umb thread panes list|attach|detach` (REQ-CLI-013, REQ-ORC-006).
func cmdThreadPanes(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usage = "umb thread panes: list THREAD | attach THREAD PANE... [--primary PANE] | detach THREAD PANE..."
	if len(args) == 0 {
		stderr.println(usage)
		return exitFailure
	}
	action := args[0]
	fs := flag.NewFlagSet("umb thread panes "+action, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	primary := fs.String("primary", "", "attach: designate this pane id as primary")
	pos, rest, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)

	var method string
	params := map[string]any{}
	switch action {
	case subList:
		if len(pos) != 1 {
			stderr.println("umb thread panes list: expected one THREAD")
			return exitFailure
		}
		method = "thread.panes.list"
		params["thread_id"] = pos[0]
	case "attach":
		if len(pos) < 2 {
			stderr.println("umb thread panes attach: expected THREAD PANE...")
			return exitFailure
		}
		method = "thread.panes.attach"
		params["thread_id"] = pos[0]
		params["pane_ids"] = pos[1:]
		if strings.TrimSpace(*primary) != "" {
			params["primary_pane_id"] = strings.TrimSpace(*primary)
		}
	case "detach":
		if len(pos) < 2 {
			stderr.println("umb thread panes detach: expected THREAD PANE...")
			return exitFailure
		}
		method = "thread.panes.detach"
		params["thread_id"] = pos[0]
		params["pane_ids"] = pos[1:]
	default:
		stderr.println(usage)
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var result map[string]any
	if err := c.Call(callCtx, method, params, &result); err != nil {
		return callFailed(stderr, "umb thread panes "+action+": ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, result)
	}
	printBoundPanes(stdout, result)
	return exitOK
}

func printBoundPanes(out *printer, result map[string]any) {
	panes, _ := result["panes"].([]any)
	if len(panes) == 0 {
		out.println("(no bound panes)")
		return
	}
	for _, raw := range panes {
		p, _ := raw.(map[string]any)
		paneID := printable(str(p["pane_id"]))
		role := printable(str(p["role"]))
		tabID := printable(str(p["tab_id"]))
		label := printable(str(p["label"]))
		cwd := printable(str(p["cwd"]))
		line := fmt.Sprintf("%-10s %-8s %s", paneID, role, tabID)
		if label != "" {
			line += "  " + label
		}
		if cwd != "" {
			line += "  " + cwd
		}
		out.println(line)
	}
}

// threadGetPage is the largest page API §5.23 serves.
const threadGetPage = 1000

// callThread makes the call, and for `thread.get` follows `next_cursor` to the last page,
// gathering every message into one result: pages run oldest first, so the first alone would
// leave out the turn's answer on any thread longer than a page.
func callThread(ctx context.Context, c *client.Client, method string, params map[string]any, result *map[string]any) error {
	if err := c.Call(ctx, method, params, result); err != nil || method != "thread.get" {
		return err
	}
	messages, _ := (*result)["messages"].([]any)
	for {
		cursor, _ := (*result)["next_cursor"].(string)
		if cursor == "" {
			break
		}
		params["cursor"] = cursor
		var page map[string]any
		if err := c.Call(ctx, method, params, &page); err != nil {
			return err
		}
		more, _ := page["messages"].([]any)
		messages = append(messages, more...)
		(*result)["next_cursor"] = page["next_cursor"]
	}
	delete(*result, "next_cursor")
	(*result)["messages"] = messages
	return nil
}

// splitStates turns "done, blocked" into the list a wait takes; the daemon validates the names.
func splitStates(s string) []string {
	var out []string
	for _, state := range strings.Split(s, ",") {
		if state = strings.TrimSpace(state); state != "" {
			out = append(out, state)
		}
	}
	return out
}

// printThread is the human form of `thread.get`: the thread's id and state, then each message
// with its role, oldest first, escaped as `umb skill show` escapes a body so model text cannot
// drive the terminal, and with its extra lines indented so a line of model text cannot pass
// for a message of its own. A script reads `--json`.
func printThread(out *printer, result map[string]any) {
	// The result is the Thread itself, with its messages beside it (API §5.23).
	id, _ := result["id"].(string)
	state, _ := result["attention_state"].(string)
	out.printf("%s  %s\n", printable(id), printable(state))
	messages, _ := result["messages"].([]any)
	for _, m := range messages {
		obj, _ := m.(map[string]any)
		role, _ := obj["role"].(string)
		content, _ := obj["content"].(string)
		out.printf("%s: %s\n", printable(role), strings.ReplaceAll(printableText(content), "\n", "\n  "))
	}
}

func printThreadContext(out *printer, result map[string]any) {
	model, _ := result["model"].(string)
	used, _ := result["used_tokens"].(float64)
	win, _ := result["window_tokens"].(float64)
	pct, _ := result["used_percent"].(float64)
	acTok, _ := result["auto_compact_tokens"].(float64)
	out.printf("Context Usage · %s · %.0f/%.0f tokens (%.1f%%) · auto-compact %.0f\n",
		printable(model), used, win, pct, acTok)
	if cats, ok := result["categories"].([]any); ok {
		for _, item := range cats {
			m, _ := item.(map[string]any)
			label, _ := m["label"].(string)
			tok, _ := m["tokens"].(float64)
			cpct, _ := m["percent"].(float64)
			out.printf("  - %s: %.0f tokens (%.1f%%)\n", printable(label), tok, cpct)
		}
	}
	for _, sec := range []struct {
		key, title string
	}{
		{"skill_files", "Skill files"},
		{"system_files", "System files"},
		{"workspace_files", "Workspace files"},
	} {
		files, _ := result[sec.key].([]any)
		if len(files) == 0 {
			continue
		}
		out.printf("%s:\n", sec.title)
		for _, item := range files {
			m, _ := item.(map[string]any)
			p, _ := m["path"].(string)
			tok, _ := m["tokens"].(float64)
			out.printf("  └ %s: %.0f tokens\n", printable(p), tok)
		}
	}
}

const (
	threadArtifactsUsage = "umb thread artifacts: list THREAD [--json] | export THREAD ARTIFACT_ID --out PATH [--json]"
	keyRef               = "ref"
)

func cmdThreadArtifacts(ctx context.Context, args []string, stdout, stderr *printer) int {
	if len(args) == 0 {
		stderr.println(threadArtifactsUsage)
		return exitFailure
	}
	action := args[0]
	fs := flag.NewFlagSet("umb thread artifacts "+action, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	outPath := fs.String("out", "", "export: destination file path")
	pos, rest, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)

	switch action {
	case pluginList:
		if len(pos) != 1 {
			stderr.println(threadArtifactsUsage)
			return exitFailure
		}
		c, code := connect(ctx, f.options(), stderr)
		if code != exitOK {
			return code
		}
		defer func() { _ = c.Close() }()
		callCtx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		var res map[string]any
		if err := c.Call(callCtx, "thread.artifacts.list", map[string]any{paramThreadID: pos[0]}, &res); err != nil {
			return callFailed(stderr, "", err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, res)
		}
		arts, _ := res["artifacts"].([]any)
		for _, raw := range arts {
			m, _ := raw.(map[string]any)
			id, _ := m["id"].(string)
			kind, _ := m[keyKind].(string)
			title, _ := m[keyTitle].(string)
			fname, _ := m["filename"].(string)
			bytesVal, _ := m["bytes"].(float64)
			stdout.printf("%s\t%s\t%s\t%s\t%.0fB\n", printable(id), printable(kind), printable(title), printable(fname), bytesVal)
		}
		return exitOK
	case subExport:
		if len(pos) != 2 || strings.TrimSpace(*outPath) == "" {
			stderr.println(threadArtifactsUsage)
			return exitFailure
		}
		c, code := connect(ctx, f.options(), stderr)
		if code != exitOK {
			return code
		}
		defer func() { _ = c.Close() }()
		callCtx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		var res struct {
			Artifacts []struct {
				ID          string `json:"id"`
				StoragePath string `json:"storage_path"`
				Filename    string `json:"filename"`
				Bytes       int64  `json:"bytes"`
			} `json:"artifacts"`
		}
		if err := c.Call(callCtx, "thread.artifacts.list", map[string]any{paramThreadID: pos[0]}, &res); err != nil {
			return callFailed(stderr, "", err)
		}
		var storagePath string
		for _, a := range res.Artifacts {
			if a.ID == pos[1] {
				storagePath = a.StoragePath
				break
			}
		}
		if storagePath == "" {
			stderr.printf("umb thread artifacts export: artifact %q not found on thread %q\n", printable(pos[1]), printable(pos[0]))
			return exitFailure
		}
		written, err := exportArtifactFile(storagePath, *outPath)
		if err != nil {
			stderr.printf("umb thread artifacts export: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, map[string]any{"artifact_id": pos[1], "out": *outPath, "bytes": written})
		}
		stdout.printf("%s (%d bytes)\n", printable(*outPath), written)
		return exitOK
	default:
		stderr.println(threadArtifactsUsage)
		return exitFailure
	}
}

func exportArtifactFile(src, dst string) (int64, error) {
	info, err := os.Stat(src)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("artifact %q is not a regular file", src)
	}
	in, err := os.Open(src) //nolint:gosec // user-requested export of daemon-stored artifact
	if err != nil {
		return 0, err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil { //nolint:gosec // user-specified --out destination directory
		return 0, err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // user-specified export destination
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	return n, closeErr
}
