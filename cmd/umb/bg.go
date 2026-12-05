package main

import (
	"context"
	"flag"
	"path/filepath"
	"strings"
)

const bgUsage = "umb bg: submit [CWD] --prompt TEXT [--title T] [--mode ask|normal|auto-edit|full-auto] [--max-steps N] [--budget-tokens N] [--max-cost-micro-usd N] [--timeout-s N] [--workspace W] | list [--status S] [--limit N] | get ID | pause ID | resume ID | cancel ID"

func cmdBackground(ctx context.Context, args []string, stdout, stderr *printer) int {
	if len(args) == 0 {
		stderr.println(bgUsage)
		return exitFailure
	}
	sub := args[0]
	fs := flag.NewFlagSet("umb bg "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)

	title := fs.String("title", "", "submit: job title")
	prompt := fs.String("prompt", "", "submit: task prompt")
	mode := fs.String("mode", "auto-edit", "submit: ask|normal|auto-edit|full-auto (full-auto requires enforcing OS sandbox)")
	workspace := fs.String("workspace", "", "submit: optional workspace id")
	maxSteps := fs.Int("max-steps", 30, "submit: step cap (1..200)")
	budgetTokens := fs.Int64("budget-tokens", 200000, "submit: token budget")
	maxCost := fs.Int64("max-cost-micro-usd", 500000, "submit: cost cap in micro-USD")
	timeoutS := fs.Int("timeout-s", 600, "submit: wall-clock timeout in seconds")
	status := fs.String("status", "", "list: optional status filter")
	limit := fs.Int("limit", 50, "list: max rows")

	pos, rest, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)

	var method string
	params := map[string]any{}
	switch sub {
	case "submit":
		if strings.TrimSpace(*prompt) == "" {
			stderr.println("umb bg submit: --prompt is required")
			return exitFailure
		}
		dir := "."
		if len(pos) > 0 {
			dir = pos[0]
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			stderr.printf("umb bg submit: %v\n", err)
			return exitFailure
		}
		method = "background.submit"
		params["cwd"] = abs
		params["prompt"] = *prompt
		params["mode"] = *mode
		params["max_steps"] = *maxSteps
		params["budget_tokens"] = *budgetTokens
		params["max_cost_micro_usd"] = *maxCost
		params["timeout_s"] = *timeoutS
		if *title != "" {
			params[keyTitle] = *title
		}
		if *workspace != "" {
			params["workspace_id"] = *workspace
		}
	case pluginList:
		method = "background.list"
		if *status != "" {
			params["status"] = *status
		}
		params["limit"] = *limit
	case "get", "pause", "resume", "cancel":
		if len(pos) != 1 {
			stderr.printf("umb bg %s: expected one JOB_ID\n", sub)
			return exitFailure
		}
		method = "background." + sub
		params["id"] = pos[0]
	default:
		stderr.println(bgUsage)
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
		return callFailed(stderr, "umb bg "+sub+": ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, result)
	}
	switch sub {
	case pluginList:
		jobs, _ := result["jobs"].([]any)
		for _, raw := range jobs {
			j, _ := raw.(map[string]any)
			stdout.printf("%v  %v  mode=%v  thread=%v  worktree=%v  %s\n",
				j["id"], j["status"], j["mode"], j["thread_id"], j["worktree_id"], printable(stringField(j, "title")))
		}
	default:
		if j, ok := result["job"].(map[string]any); ok {
			stdout.printf("%v  %v  mode=%v  thread=%v  worktree=%v\n",
				j["id"], j["status"], j["mode"], j["thread_id"], j["worktree_id"])
		}
	}
	return exitOK
}

func stringField(m map[string]any, k string) string {
	v, _ := m[k].(string)
	return v
}
