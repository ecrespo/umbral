package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

type traceListReq struct {
	ThreadID   string `json:"thread_id,omitempty"`
	Status     string `json:"status,omitempty"`
	StopReason string `json:"stop_reason,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

type traceListResp struct {
	Traces []trcdomain.Turn `json:"traces"`
}

type traceGetReq struct {
	TraceID string `json:"trace_id"`
}

type traceAnnotateReq struct {
	TraceID string   `json:"trace_id"`
	Label   string   `json:"label"`
	Score   *float64 `json:"score,omitempty"`
	Comment string   `json:"comment,omitempty"`
	Author  string   `json:"author,omitempty"`
}

type traceAnnotateResp struct {
	Annotation trcdomain.Annotation `json:"annotation"`
}

type traceExportReq struct {
	TraceID string `json:"trace_id"`
	Format  string `json:"format,omitempty"`
}

type traceExportResp struct {
	TraceID string `json:"trace_id"`
	Format  string `json:"format"`
	Content string `json:"content"`
}

// cmdTrace implements `umb trace list|show|annotate|export` (REQ-TRC-001, REQ-TRC-002).
func cmdTrace(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb trace: list [--thread ID] [--status S] [--stop-reason R] [--limit N] [--json] | show ID [--json] | annotate ID --label L [--score F] [--comment C] [--json] | export ID [--format agentevals_json|jsonl] [--out FILE]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case pluginList:
		return cmdTraceList(ctx, args[1:], stdout, stderr)
	case "show":
		return cmdTraceShow(ctx, args[1:], stdout, stderr)
	case "annotate":
		return cmdTraceAnnotate(ctx, args[1:], stdout, stderr)
	case "export":
		return cmdTraceExport(ctx, args[1:], stdout, stderr)
	default:
		stderr.printf("umb trace: unknown subcommand %q\n%s\n", args[0], usageText)
		return exitFailure
	}
}

func cmdTraceList(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb trace list", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var threadID, status, stopReason string
	var limit, offset int
	fs.StringVar(&threadID, "thread", "", "filter by thread id")
	fs.StringVar(&status, "status", "", "filter by status (running|completed|failed|cancelled)")
	fs.StringVar(&stopReason, "stop-reason", "", "filter by stop_reason")
	fs.IntVar(&limit, "limit", 50, "maximum traces to list")
	fs.IntVar(&offset, "offset", 0, "pagination offset")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp traceListResp
	if err := c.Call(callCtx, "trace.list", traceListReq{
		ThreadID: threadID, Status: status, StopReason: stopReason, Limit: limit, Offset: offset,
	}, &resp); err != nil {
		return callFailed(stderr, "trace.list", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if len(resp.Traces) == 0 {
		stdout.println("no traces recorded")
		return exitOK
	}
	for _, t := range resp.Traces {
		stdout.printf("%s\t%s\t%s\t%s\tsteps=%d\ttokens=%d/%d\tcost=$%.4f\n",
			t.ID, t.TraceID, t.Status, t.StopReason, t.Steps, t.InTokens, t.OutTokens, float64(t.CostMicroUSD)/1_000_000)
	}
	return exitOK
}

func cmdTraceShow(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb trace show", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.println("umb trace show: expected TRACE_OR_TURN_ID")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var detail trcdomain.TraceDetail
	if err := c.Call(callCtx, "trace.get", traceGetReq{TraceID: pos[0]}, &detail); err != nil {
		return callFailed(stderr, "trace.get", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, detail)
	}
	stdout.printf("Turn:   %s (trace %s)\n", detail.Turn.ID, detail.Turn.TraceID)
	stdout.printf("Thread: %s  Status: %s  Stop: %s  Steps: %d\n", detail.Turn.ThreadID, detail.Turn.Status, detail.Turn.StopReason, detail.Turn.Steps)
	stdout.printf("Tokens: in=%d out=%d cache_read=%d reasoning=%d  Cost: $%.4f\n",
		detail.Turn.InTokens, detail.Turn.OutTokens, detail.Turn.CacheReadTokens, detail.Turn.ReasoningTokens,
		float64(detail.Turn.CostMicroUSD)/1_000_000)
	if len(detail.Spans) > 0 {
		stdout.printf("\nSpans (%d):\n", len(detail.Spans))
		for _, sp := range detail.Spans {
			dur := int64(0)
			if sp.EndedAt >= sp.StartedAt && sp.EndedAt > 0 {
				dur = sp.EndedAt - sp.StartedAt
			}
			stdout.printf("  [%s] %s (%s, %dms)\n", sp.Kind, sp.Name, sp.Status, dur)
		}
	}
	if len(detail.Annotations) > 0 {
		stdout.printf("\nAnnotations (%d):\n", len(detail.Annotations))
		for _, ann := range detail.Annotations {
			scoreStr := ""
			if ann.Score != nil {
				scoreStr = fmt.Sprintf(" score=%.2f", *ann.Score)
			}
			stdout.printf("  %s [%s%s] %s\n", ann.ID, ann.Label, scoreStr, ann.Comment)
		}
	}
	return exitOK
}

func cmdTraceAnnotate(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb trace annotate", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var label, scoreRaw, comment, author string
	fs.StringVar(&label, "label", "", "annotation label (1..64 chars)")
	fs.StringVar(&scoreRaw, "score", "", "optional numeric score")
	fs.StringVar(&comment, "comment", "", "optional comment")
	fs.StringVar(&author, "author", "user", "annotation author")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 || strings.TrimSpace(label) == "" {
		stderr.println("umb trace annotate: expected TRACE_OR_TURN_ID and --label")
		return exitFailure
	}
	var score *float64
	if strings.TrimSpace(scoreRaw) != "" {
		v, parseErr := strconv.ParseFloat(strings.TrimSpace(scoreRaw), 64)
		if parseErr != nil {
			stderr.printf("umb trace annotate: invalid --score %q\n", scoreRaw)
			return exitFailure
		}
		score = &v
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp traceAnnotateResp
	if err := c.Call(callCtx, "trace.annotate", traceAnnotateReq{
		TraceID: pos[0], Label: label, Score: score, Comment: comment, Author: author,
	}, &resp); err != nil {
		return callFailed(stderr, "trace.annotate", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.printf("annotated %s: %s (%s)\n", resp.Annotation.TraceID, resp.Annotation.Label, resp.Annotation.ID)
	return exitOK
}

func cmdTraceExport(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb trace export", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var format, outPath string
	fs.StringVar(&format, "format", "agentevals_json", "export format: agentevals_json or jsonl")
	fs.StringVar(&outPath, "out", "", "write export to file instead of stdout")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.println("umb trace export: expected TRACE_OR_TURN_ID")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp traceExportResp
	if err := c.Call(callCtx, "trace.export", traceExportReq{TraceID: pos[0], Format: format}, &resp); err != nil {
		return callFailed(stderr, "trace.export", err)
	}
	if strings.TrimSpace(outPath) != "" {
		if err := os.WriteFile(outPath, []byte(resp.Content), 0o600); err != nil {
			stderr.printf("umb trace export: write %s: %v\n", outPath, err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, map[string]string{"trace_id": resp.TraceID, "format": resp.Format, "path": outPath})
		}
		stdout.printf("exported %s (%s) -> %s\n", resp.TraceID, resp.Format, outPath)
		return exitOK
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.print(resp.Content)
	if !strings.HasSuffix(resp.Content, "\n") {
		stdout.println("")
	}
	return exitOK
}
