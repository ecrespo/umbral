package main

import (
	"context"
	"flag"
	"fmt"
	"strings"
)

const triggerUsage = "umb trigger: add --name NAME --kind block_failed|git_hook|fs_watch|cron --prompt TEXT [--mode ask|normal|auto-edit] [--exit-code N] [--command-regex RE] [--path-glob GLOB] [--branch-regex RE] [--schedule CRON] [--cwd DIR] [--workspace W] [--rate-limit N] [--max-cost-micro-usd N] | list | enable ID_OR_NAME | disable ID_OR_NAME | remove ID_OR_NAME | runs [ID_OR_NAME] [--limit N]"

func cmdTrigger(ctx context.Context, args []string, stdout, stderr *printer) int {
	if len(args) == 0 {
		stderr.println(triggerUsage)
		return exitFailure
	}
	sub := args[0]
	fs := flag.NewFlagSet("umb trigger "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)

	name := fs.String("name", "", "add: unique trigger name (1..64 chars)")
	kind := fs.String("kind", "block_failed", "add: block_failed|git_hook|fs_watch|cron")
	prompt := fs.String("prompt", "", "add: prompt template")
	mode := fs.String("mode", "ask", "add: ask|normal|auto-edit (full-auto forbidden)")
	workspace := fs.String("workspace", "", "add: optional workspace scope")
	exitCode := fs.Int("exit-code", 0, "add: optional exact exit code filter (block_failed)")
	hasExitCode := false
	cmdRegex := fs.String("command-regex", "", "add: optional command regex filter")
	pathGlob := fs.String("path-glob", "", "add: optional file glob filter (fs_watch)")
	branchRegex := fs.String("branch-regex", "", "add: optional branch regex filter (git_hook)")
	schedule := fs.String("schedule", "", "add: 5-field cron schedule (cron)")
	cwd := fs.String("cwd", "", "add: default working directory")
	rateLimit := fs.Int("rate-limit", 10, "add: max launches per hour (1..120)")
	maxCost := fs.Int64("max-cost-micro-usd", 100000, "add: per-run cost cap in micro-USD")
	limit := fs.Int("limit", 50, "runs: max audit rows")

	pos, rest, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	fs.Visit(func(fl *flag.Flag) {
		if fl.Name == "exit-code" {
			hasExitCode = true
		}
	})

	var method string
	params := map[string]any{}
	switch sub {
	case verbAdd:
		if strings.TrimSpace(*name) == "" || strings.TrimSpace(*prompt) == "" {
			stderr.println("umb trigger add: --name and --prompt are required")
			return exitFailure
		}
		filter := map[string]any{}
		if hasExitCode {
			filter["exit_code"] = *exitCode
		}
		if *cmdRegex != "" {
			filter["command_regex"] = *cmdRegex
		}
		if *pathGlob != "" {
			filter["path_glob"] = *pathGlob
		}
		if *branchRegex != "" {
			filter["branch_regex"] = *branchRegex
		}
		if *schedule != "" {
			filter["schedule"] = *schedule
		}
		if *cwd != "" {
			filter["cwd"] = *cwd
		}
		method = "trigger.add"
		params["name"] = *name
		params["kind"] = *kind
		params["filter"] = filter
		params["prompt_template"] = *prompt
		params["mode"] = *mode
		params["rate_limit_per_hr"] = *rateLimit
		params["max_cost_micro_usd"] = *maxCost
		if *workspace != "" {
			params["workspace_id"] = *workspace
		}
	case pluginList:
		method = "trigger.list"
	case "enable", "disable", pluginRemove:
		if len(pos) != 1 {
			stderr.printf("umb trigger %s: expected ID_OR_NAME\n", sub)
			return exitFailure
		}
		method = "trigger." + sub
		params["id"] = pos[0]
	case "runs":
		method = "trigger.runs"
		if len(pos) > 0 {
			params["trigger_id"] = pos[0]
		}
		params["limit"] = *limit
	default:
		stderr.println(triggerUsage)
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
		return callFailed(stderr, "umb trigger "+sub+": ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, result)
	}
	switch sub {
	case verbAdd, "enable", "disable":
		if trig, ok := result["trigger"].(map[string]any); ok {
			en, _ := trig["enabled"].(bool)
			stdout.printf("%v  %v  %v  %s\n", trig["id"], trig["name"], trig["kind"], enabledWord(en))
		}
	case pluginList:
		items, _ := result["triggers"].([]any)
		for _, raw := range items {
			trig, _ := raw.(map[string]any)
			en, _ := trig["enabled"].(bool)
			stdout.printf("%v  %v  %v  mode=%v  rate=%v/hr  %s\n",
				trig["id"], trig["name"], trig["kind"], trig["mode"], trig["rate_limit_per_hr"], enabledWord(en))
		}
	case pluginRemove:
		stdout.printf("removed %s\n", pos[0])
	case "runs":
		runs, _ := result["runs"].([]any)
		for _, raw := range runs {
			r, _ := raw.(map[string]any)
			stdout.printf("%v  %v  %v  thread=%v  %s\n",
				r["id"], r["trigger_id"], r["status"], r["thread_id"], printable(fmt.Sprint(r["reason"])))
		}
	}
	return exitOK
}
