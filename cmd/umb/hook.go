package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"io"
	"strings"
)

type hookViewWire struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Scope          string `json:"scope"`
	RepoRoot       string `json:"repo_root,omitempty"`
	AgentName      string `json:"agent_name,omitempty"`
	FilePath       string `json:"file_path,omitempty"`
	Event          string `json:"event"`
	Matcher        string `json:"matcher"`
	HandlerType    string `json:"handler_type"`
	Command        string `json:"command,omitempty"`
	PromptTemplate string `json:"prompt_template,omitempty"`
	Model          string `json:"model,omitempty"`
	ModelClass     string `json:"model_class,omitempty"`
	LocalOnly      bool   `json:"local_only,omitempty"`
	WasmPlugin     string `json:"wasm_plugin,omitempty"`
	TimeoutMs      int    `json:"timeout_ms"`
	FailMode       string `json:"fail_mode"`
	SHA256         string `json:"sha256"`
	Enabled        bool   `json:"enabled"`
	TrustState     string `json:"trust_state"`
	TrustedSHA256  string `json:"trusted_sha256,omitempty"`
}

// cmdHook implements `umb hook list|show|create|update|enable|disable|trust|test|rm|import`
// (REQ-CLI-012, API §5.62).
func cmdHook(ctx context.Context, args []string, stdin io.Reader, stdout, stderr *printer) int {
	const usageText = "umb hook: list | show ID | create NAME ... | update ID ... | enable ID | disable ID | trust ID [--yes] | test ID | rm ID | import PATH --repo DIR"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case pluginList:
		return cmdHookList(ctx, args[1:], stdout, stderr)
	case pluginShow:
		return cmdHookShow(ctx, args[1:], stdout, stderr)
	case threadCreate:
		return cmdHookCreate(ctx, args[1:], stdout, stderr)
	case "update":
		return cmdHookUpdate(ctx, args[1:], stdout, stderr)
	case skillEnable:
		return cmdHookSetEnabled(ctx, args[1:], true, stdout, stderr)
	case skillDisable:
		return cmdHookSetEnabled(ctx, args[1:], false, stdout, stderr)
	case subMcpTrust:
		return cmdHookTrust(ctx, args[1:], stdin, stdout, stderr)
	case subTest:
		return cmdHookTest(ctx, args[1:], stdout, stderr)
	case "rm", subDelete:
		return cmdHookDelete(ctx, args[1:], stdout, stderr)
	case "import":
		return cmdHookImport(ctx, args[1:], stdout, stderr)
	default:
		stderr.println(usageText)
		return exitFailure
	}
}

func cmdHookList(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook list", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root")
	event := fs.String("event", "", "filter by lifecycle event")
	agentName := fs.String("agent", "", "filter by agent profile name")
	all := fs.Bool("all", false, "include disabled hooks")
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

	params := map[string]any{"include_disabled": *all}
	if *repo != "" {
		params["repo_root"] = *repo
	}
	if *event != "" {
		params["event"] = *event
	}
	if *agentName != "" {
		params["agent_name"] = *agentName
	}
	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.list", params, &raw); err != nil {
		return callFailed(stderr, "umb hook list: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Hooks []hookViewWire `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb hook list: invalid response: %v\n", err)
		return exitFailure
	}
	if len(res.Hooks) == 0 {
		stdout.println("no hooks")
		return exitOK
	}
	for _, h := range res.Hooks {
		stdout.printf("%-20s %-18s %-8s %-8s %-12s %s\n",
			printable(h.Name), printable(h.Event), printable(h.Scope), printable(h.HandlerType), printable(h.TrustState), printable(h.ID))
	}
	return exitOK
}

func cmdHookShow(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook show", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb hook show: expected hook ID")
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.get", map[string]any{"id": pos[0]}, &raw); err != nil {
		return callFailed(stderr, "umb hook show: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Hook hookViewWire `json:"hook"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb hook show: invalid response: %v\n", err)
		return exitFailure
	}
	printHookDetail(stdout, res.Hook)
	return exitOK
}

func cmdHookCreate(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook create", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	scope := fs.String(paramScope, "user", "scope: user|project|agent")
	repo := fs.String("repo", "", "repository root")
	agentName := fs.String("agent", "", "agent profile name (when scope=agent)")
	event := fs.String("event", "", "lifecycle event (e.g. PreToolUse, PostToolUse, Stop)")
	matcher := fs.String("matcher", "*", "glob or regex matcher")
	ht := fs.String("type", paramCommand, "handler type: command|prompt|wasm")
	command := fs.String(paramCommand, "", "shell command (for type=command)")
	prompt := fs.String("prompt", "", "prompt template (for type=prompt)")
	model := fs.String(paramModel, "", "provider/model (for type=prompt)")
	class := fs.String("class", "", "model class (for type=prompt)")
	localOnly := fs.Bool("local-only", false, "require local provider (for type=prompt)")
	wasmPlugin := fs.String("wasm", "", "wasm plugin name (for type=wasm)")
	timeoutMs := fs.Int("timeout-ms", 10000, "timeout in ms (100-120000)")
	failMode := fs.String("fail-mode", "", "fail mode: closed|open")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 || strings.TrimSpace(*event) == "" {
		stderr.println("umb hook create: expected NAME and --event")
		return exitFailure
	}
	params := map[string]any{
		paramScope:     *scope,
		paramName:      pos[0],
		"event":        *event,
		"matcher":      *matcher,
		"handler_type": *ht,
		paramTimeoutMs: *timeoutMs,
		"local_only":   *localOnly,
	}
	if *repo != "" {
		params["repo_root"] = *repo
	}
	if *agentName != "" {
		params["agent_name"] = *agentName
	}
	if *command != "" {
		params[paramCommand] = *command
	}
	if *prompt != "" {
		params["prompt_template"] = *prompt
	}
	if *model != "" {
		params[paramModel] = *model
	}
	if *class != "" {
		params["model_class"] = *class
	}
	if *wasmPlugin != "" {
		params["wasm_plugin"] = *wasmPlugin
	}
	if *failMode != "" {
		params["fail_mode"] = *failMode
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.create", params, &raw); err != nil {
		return callFailed(stderr, "umb hook create: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Hook hookViewWire `json:"hook"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb hook create: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("created %s (%s, trust=%s)\n", printable(res.Hook.Name), printable(res.Hook.ID), printable(res.Hook.TrustState))
	return exitOK
}

func cmdHookUpdate(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook update", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	matcher := fs.String("matcher", "", "new matcher")
	command := fs.String(paramCommand, "", "new command")
	prompt := fs.String("prompt", "", "new prompt template")
	model := fs.String(paramModel, "", "new model")
	failMode := fs.String("fail-mode", "", "new fail mode (closed|open)")
	timeoutMs := fs.Int("timeout-ms", 0, "new timeout in ms")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb hook update: expected hook ID")
		return exitFailure
	}
	params := map[string]any{"id": pos[0]}
	fs.Visit(func(fl *flag.Flag) {
		switch fl.Name {
		case "matcher":
			params["matcher"] = *matcher
		case paramCommand:
			params[paramCommand] = *command
		case "prompt":
			params["prompt_template"] = *prompt
		case paramModel:
			params[paramModel] = *model
		case "fail-mode":
			params["fail_mode"] = *failMode
		case "timeout-ms":
			params[paramTimeoutMs] = *timeoutMs
		}
	})
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.update", params, &raw); err != nil {
		return callFailed(stderr, "umb hook update: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	stdout.printf("updated %s\n", printable(pos[0]))
	return exitOK
}

func cmdHookSetEnabled(ctx context.Context, args []string, enabled bool, stdout, stderr *printer) int {
	verb := skillEnable
	if !enabled {
		verb = skillDisable
	}
	fs := flag.NewFlagSet("umb hook "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.printf("umb hook %s: expected hook ID\n", verb)
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.set_enabled", map[string]any{"id": pos[0], paramEnabled: enabled}, &raw); err != nil {
		return callFailed(stderr, "umb hook "+verb+": ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	stdout.printf("%sd %s\n", verb, printable(pos[0]))
	return exitOK
}

// cmdHookTrust previews the exact SHA-256 digest and command/prompt/plugin before asking the
// user to confirm trust pinning (`REQ-CLI-012`, `REQ-HOK-004`).
func cmdHookTrust(ctx context.Context, args []string, stdin io.Reader, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook trust", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	yes := fs.Bool("yes", false, "confirm trust pinning without interactive prompt")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb hook trust: expected hook ID")
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var getRaw json.RawMessage
	if err := c.Call(callCtx, "hook.get", map[string]any{"id": pos[0]}, &getRaw); err != nil {
		return callFailed(stderr, "umb hook trust: ", err)
	}
	var got struct {
		Hook hookViewWire `json:"hook"`
	}
	if err := json.Unmarshal(getRaw, &got); err != nil {
		stderr.printf("umb hook trust: invalid hook.get response: %v\n", err)
		return exitFailure
	}
	if !*yes {
		printHookDetail(stderr, got.Hook)
		stderr.printf("Trust hook %s with digest %s? [y/N]: ", printable(got.Hook.Name), printable(got.Hook.SHA256))
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			stderr.println("umb hook trust: cancelled")
			return exitFailure
		}
	}

	var trustRaw json.RawMessage
	if err := c.Call(callCtx, "hook.trust", map[string]any{"id": got.Hook.ID, paramExpectedSHA256: got.Hook.SHA256}, &trustRaw); err != nil {
		return callFailed(stderr, "umb hook trust: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, trustRaw)
	}
	stdout.printf("trusted %s (%s)\n", printable(got.Hook.Name), printable(got.Hook.SHA256))
	return exitOK
}

func cmdHookTest(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook test", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	tool := fs.String("tool", "", "synthetic tool name")
	threadID := fs.String("thread", "thr_dryrun", "synthetic thread ID")
	cwd := fs.String("cwd", "", "synthetic cwd")
	prompt := fs.String("prompt", "", "synthetic user prompt")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb hook test: expected hook ID")
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	sample := map[string]any{paramThreadID: *threadID}
	if *tool != "" {
		sample["tool"] = *tool
	}
	if *cwd != "" {
		sample["cwd"] = *cwd
	}
	if *prompt != "" {
		sample["user_prompt"] = *prompt
	}
	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.test", map[string]any{"id": pos[0], "sample_payload": sample}, &raw); err != nil {
		return callFailed(stderr, "umb hook test: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Decision       string `json:"decision"`
		Reason         string `json:"reason"`
		ExitCode       int    `json:"exit_code"`
		DurationMs     int64  `json:"duration_ms"`
		Blocked        bool   `json:"blocked"`
		StdoutRedacted string `json:"stdout_redacted"`
		StderrRedacted string `json:"stderr_redacted"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb hook test: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("decision  %s (blocked=%t, exit=%d, %dms)\n", printable(res.Decision), res.Blocked, res.ExitCode, res.DurationMs)
	if res.Reason != "" {
		stdout.printf("reason    %s\n", printable(res.Reason))
	}
	if res.StdoutRedacted != "" {
		stdout.printf("stdout    %s\n", printable(res.StdoutRedacted))
	}
	if res.StderrRedacted != "" {
		stdout.printf("stderr    %s\n", printable(res.StderrRedacted))
	}
	return exitOK
}

func cmdHookDelete(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook rm", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb hook rm: expected hook ID")
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.delete", map[string]any{"id": pos[0]}, &raw); err != nil {
		return callFailed(stderr, "umb hook rm: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	stdout.printf("deleted %s\n", printable(pos[0]))
	return exitOK
}

func cmdHookImport(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb hook import", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root (required)")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 || strings.TrimSpace(*repo) == "" {
		stderr.println("umb hook import: expected PATH and --repo DIR")
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "hook.import", map[string]any{"source_path": pos[0], "repo_root": *repo}, &raw); err != nil {
		return callFailed(stderr, "umb hook import: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Imported []hookViewWire `json:"imported"`
		Warnings []string       `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb hook import: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("imported %d hook(s) (held untrusted until `umb hook trust`)\n", len(res.Imported))
	for _, h := range res.Imported {
		stdout.printf("  %s (%s, %s)\n", printable(h.Name), printable(h.Event), printable(h.ID))
	}
	return exitOK
}

func printHookDetail(out *printer, h hookViewWire) {
	out.printf("id        %s\n", printable(h.ID))
	out.printf("name      %s\n", printable(h.Name))
	out.printf("scope     %s\n", printable(h.Scope))
	out.printf("event     %s (matcher=%s)\n", printable(h.Event), printable(h.Matcher))
	out.printf("handler   %s (timeout=%dms, fail_mode=%s)\n", printable(h.HandlerType), h.TimeoutMs, printable(h.FailMode))
	if h.Command != "" {
		out.printf("command   %s\n", printable(h.Command))
	}
	if h.PromptTemplate != "" {
		out.printf("prompt    %s\n", printable(h.PromptTemplate))
	}
	if h.WasmPlugin != "" {
		out.printf("wasm      %s\n", printable(h.WasmPlugin))
	}
	out.printf("trust     %s\n", printable(h.TrustState))
	out.printf("sha256    %s\n", printable(h.SHA256))
	out.printf("enabled   %t\n", h.Enabled)
}
