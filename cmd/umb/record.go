package main

import (
	"context"
	"flag"
	"strings"
)

const paramRecordingID = "recording_id"

type wireRecording struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	SessionID      string `json:"session_id,omitempty"`
	ThreadID       string `json:"thread_id,omitempty"`
	WorkspaceID    string `json:"workspace_id,omitempty"`
	Title          string `json:"title,omitempty"`
	State          string `json:"state"`
	CastPath       string `json:"cast_path,omitempty"`
	AgentPath      string `json:"agent_path,omitempty"`
	Cols           int    `json:"cols"`
	Rows           int    `json:"rows"`
	CaptureInput   bool   `json:"capture_input"`
	StartedAt      int64  `json:"started_at"`
	EndedAt        *int64 `json:"ended_at,omitempty"`
	DurationMS     int64  `json:"duration_ms"`
	BytesWritten   int64  `json:"bytes_written"`
	EventCount     int64  `json:"event_count"`
	RedactionCount int64  `json:"redaction_count"`
}

func cmdRecord(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb record: start [--session S] [--thread T] [--workspace W] [--title TITLE] [--kind terminal|agent|combined] | stop ID | pause ID | resume ID | list [--state S] | show ID | export ID --format cast|markdown|jsonl|bundle [-o PATH] | delete ID"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	sub := args[0]
	fs := flag.NewFlagSet("umb record "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	sessionID := fs.String("session", "", "session id to record (ses_...)")
	threadID := fs.String("thread", "", "thread id to record (thr_...)")
	workspaceID := fs.String("workspace", "", "workspace id (w<n>)")
	title := fs.String("title", "", "recording title")
	kind := fs.String("kind", "", "recording kind (terminal, agent, combined)")
	state := fs.String("state", "", "filter by state (recording, paused, stopped)")
	format := fs.String("format", "markdown", "export format (cast, markdown, jsonl, bundle)")
	outPath := fs.String("o", "", "output file path for export")
	outPathLong := fs.String("out", "", "output file path for export")

	pos, more, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	prefix := "umb record " + sub + ": "

	switch sub {
	case "start":
		params := map[string]any{}
		if *sessionID != "" {
			params["session_id"] = *sessionID
		}
		if *threadID != "" {
			params["thread_id"] = *threadID
		}
		if *workspaceID != "" {
			params["workspace_id"] = *workspaceID
		}
		if *title != "" {
			params["title"] = *title
		}
		if *kind != "" {
			params["kind"] = *kind
		}
		var out struct {
			Recording wireRecording `json:"recording"`
		}
		if err := c.Call(callCtx, "recording.start", params, &out); err != nil {
			return callFailed(stderr, prefix, err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out.Recording)
		}
		stdout.printf("recording started: %s (%s)\n", printable(out.Recording.ID), printable(out.Recording.Kind))
		return exitOK

	case "stop", "pause", "resume":
		if len(pos) != 1 {
			stderr.println(usageText)
			return exitFailure
		}
		var out struct {
			Recording wireRecording `json:"recording"`
		}
		if err := c.Call(callCtx, "recording."+sub, map[string]any{paramRecordingID: pos[0]}, &out); err != nil {
			return callFailed(stderr, prefix, err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out.Recording)
		}
		stdout.printf("%s: %s (%.2fs, %d bytes, %d redactions)\n",
			printable(out.Recording.ID), printable(out.Recording.State),
			float64(out.Recording.DurationMS)/1000.0, out.Recording.BytesWritten, out.Recording.RedactionCount)
		return exitOK

	case skillList:
		params := map[string]any{}
		if *state != "" {
			params["state"] = *state
		}
		if *sessionID != "" {
			params["session_id"] = *sessionID
		}
		if *threadID != "" {
			params["thread_id"] = *threadID
		}
		var out struct {
			Items []wireRecording `json:"items"`
		}
		if err := c.Call(callCtx, "recording.list", params, &out); err != nil {
			return callFailed(stderr, prefix, err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		if len(out.Items) == 0 {
			stdout.println("no recordings")
			return exitOK
		}
		for _, r := range out.Items {
			label := printable(r.Title)
			if label == "" {
				label = "-"
			}
			stdout.printf("%s  %-9s %-9s %6.1fs  %8dB  %s\n",
				printable(r.ID), printable(r.Kind), printable(r.State),
				float64(r.DurationMS)/1000.0, r.BytesWritten, label)
		}
		return exitOK

	case "show":
		if len(pos) != 1 {
			stderr.println(usageText)
			return exitFailure
		}
		var out struct {
			Recording wireRecording `json:"recording"`
		}
		if err := c.Call(callCtx, "recording.get", map[string]any{paramRecordingID: pos[0]}, &out); err != nil {
			return callFailed(stderr, prefix, err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out.Recording)
		}
		r := out.Recording
		stdout.printf("id:         %s\nkind:       %s\nstate:      %s\ntitle:      %s\nduration:   %.2fs\nbytes:      %d\nevents:     %d\nredactions: %d\n",
			printable(r.ID), printable(r.Kind), printable(r.State), printable(r.Title),
			float64(r.DurationMS)/1000.0, r.BytesWritten, r.EventCount, r.RedactionCount)
		return exitOK

	case "export":
		if len(pos) != 1 {
			stderr.println(usageText)
			return exitFailure
		}
		dest := strings.TrimSpace(*outPath)
		if dest == "" {
			dest = strings.TrimSpace(*outPathLong)
		}
		params := map[string]any{
			paramRecordingID: pos[0],
			"format":         *format,
		}
		if dest != "" {
			params["output_path"] = dest
		}
		var out struct {
			RecordingID string `json:"recording_id"`
			Format      string `json:"format"`
			OutputPath  string `json:"output_path,omitempty"`
			Content     string `json:"content,omitempty"`
			Bytes       int64  `json:"bytes"`
			SHA256      string `json:"sha256"`
		}
		if err := c.Call(callCtx, "recording.export", params, &out); err != nil {
			return callFailed(stderr, prefix, err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		if out.OutputPath != "" {
			stdout.printf("exported %s (%s, %d bytes, sha256:%s)\n",
				printable(out.OutputPath), printable(out.Format), out.Bytes, printable(out.SHA256))
			return exitOK
		}
		stdout.print(out.Content)
		return exitOK

	case "delete":
		if len(pos) != 1 {
			stderr.println(usageText)
			return exitFailure
		}
		var out struct {
			Deleted bool `json:"deleted"`
		}
		if err := c.Call(callCtx, "recording.delete", map[string]any{paramRecordingID: pos[0]}, &out); err != nil {
			return callFailed(stderr, prefix, err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		stdout.printf("deleted %s\n", printable(pos[0]))
		return exitOK

	default:
		stderr.println(usageText)
		return exitFailure
	}
}
