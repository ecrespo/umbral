package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"strings"
)

// agentExplainResult mirrors `agent.explain` (API Spec §5.39).
type agentExplainResult struct {
	PaneID        string `json:"pane_id"`
	DetectedAgent *struct {
		Name        string `json:"name"`
		StateSource string `json:"state_source"`
	} `json:"detected_agent"`
	Manifest *struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Origin      string `json:"origin"`
	} `json:"manifest"`
	Rule *struct {
		Kind       string `json:"kind"`
		Pattern    string `json:"pattern"`
		PID        int    `json:"pid"`
		Executable string `json:"executable"`
	} `json:"rule"`
	StateAuthority struct {
		AttentionState string  `json:"attention_state"`
		StateSource    *string `json:"state_source"`
	} `json:"state_authority"`
	Skipped []struct {
		File   string `json:"file"`
		Reason string `json:"reason"`
	} `json:"skipped_manifests"`
}

type agentProfileWire struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Scope           string   `json:"scope"`
	Mode            string   `json:"mode"`
	Runtime         string   `json:"runtime"`
	ACPAgent        string   `json:"acp_agent,omitempty"`
	Description     string   `json:"description"`
	Model           string   `json:"model,omitempty"`
	ModelClass      string   `json:"model_class,omitempty"`
	FallbackModels  []string `json:"fallback_models,omitempty"`
	LocalOnly       bool     `json:"local_only,omitempty"`
	ReasoningEffort string   `json:"reasoning_effort,omitempty"`
	PermissionMode  string   `json:"permission_mode,omitempty"`
	Isolation       string   `json:"isolation"`
	Tools           []string `json:"tools,omitempty"`
	DisallowedTools []string `json:"disallowed_tools,omitempty"`
	Skills          []string `json:"skills,omitempty"`
	MCPServers      []string `json:"mcp_servers,omitempty"`
	MaxSteps        int      `json:"max_steps,omitempty"`
	BudgetTokens    int64    `json:"budget_tokens,omitempty"`
	SystemPrompt    string   `json:"system_prompt,omitempty"`
	SHA256          string   `json:"sha256"`
	Enabled         bool     `json:"enabled"`
	FilePath        string   `json:"file_path,omitempty"`
}

const (
	subDelete           = "delete"
	subTest             = "test"
	paramEnabled        = "enabled"
	paramScope          = "scope"
	paramModel          = "model"
	paramTimeoutMs      = "timeout_ms"
	paramCommand        = "command"
	paramExpectedSHA256 = "expected_sha256"
	paramThreadID       = "thread_id"
)

// cmdAgent serves `umb agent explain PANE` (REQ-XAG-003) and declarative agent profile CRUD
// `umb agent list|show|create|update|enable|disable|rm|import` (REQ-CLI-012, API §5.61).
func cmdAgent(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb agent: explain PANE | list | show NAME_OR_ID | create NAME ... | update ID ... | enable ID | disable ID | rm ID | import PATH"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case "explain":
		return cmdAgentExplain(ctx, args[1:], stdout, stderr)
	case pluginList:
		return cmdAgentList(ctx, args[1:], stdout, stderr)
	case pluginShow:
		return cmdAgentShow(ctx, args[1:], stdout, stderr)
	case threadCreate:
		return cmdAgentCreate(ctx, args[1:], stdout, stderr)
	case "update":
		return cmdAgentUpdate(ctx, args[1:], stdout, stderr)
	case skillEnable:
		return cmdAgentSetEnabled(ctx, args[1:], true, stdout, stderr)
	case skillDisable:
		return cmdAgentSetEnabled(ctx, args[1:], false, stdout, stderr)
	case "rm", subDelete:
		return cmdAgentDelete(ctx, args[1:], stdout, stderr)
	case "import":
		return cmdAgentImport(ctx, args[1:], stdout, stderr)
	default:
		stderr.println(usageText)
		return exitFailure
	}
}

func cmdAgentExplain(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb agent explain", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb agent explain: expected one PANE, e.g. umb agent explain w1:p2")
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
	if err := c.Call(callCtx, "agent.explain", map[string]any{"pane_id": pos[0]}, &raw); err != nil {
		return callFailed(stderr, "umb agent explain: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var result agentExplainResult
	if err := json.Unmarshal(raw, &result); err != nil {
		stderr.printf("umb agent explain: the daemon's answer is not an explanation: %v\n", err)
		return exitFailure
	}
	stdout.printf("pane      %s\n", printable(result.PaneID))
	if a, m, r := result.DetectedAgent, result.Manifest, result.Rule; a != nil && m != nil && r != nil {
		stdout.printf("agent     %s (%s), could report through %s\n",
			printable(a.Name), printable(m.DisplayName), printable(a.StateSource))
		stdout.printf("manifest  %s\n", printable(m.Origin))
		stdout.printf("rule      %s %s matched pid %d (%s)\n",
			printable(r.Kind), printable(fmt.Sprintf("%q", r.Pattern)), r.PID, printable(r.Executable))
	} else {
		stdout.println("agent     none detected")
	}
	source := "no source"
	if s := result.StateAuthority.StateSource; s != nil {
		source = printable(*s)
	}
	stdout.printf("state     %s, decided by %s\n", printable(result.StateAuthority.AttentionState), source)
	for _, s := range result.Skipped {
		stdout.printf("skipped   %s: %s\n", printable(s.File), printable(s.Reason))
	}
	return exitOK
}

func cmdAgentList(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb agent list", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root for project-scoped profiles")
	mode := fs.String(paramMode, "", "filter by mode (primary|subagent|orchestrator|all)")
	all := fs.Bool("all", false, "include disabled profiles")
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
	if *mode != "" {
		params[paramMode] = *mode
	}
	var raw json.RawMessage
	if err := c.Call(callCtx, "agent.profile.list", params, &raw); err != nil {
		return callFailed(stderr, "umb agent list: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Profiles []agentProfileWire `json:"profiles"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb agent list: invalid response: %v\n", err)
		return exitFailure
	}
	if len(res.Profiles) == 0 {
		stdout.println("no agent profiles")
		return exitOK
	}
	for _, p := range res.Profiles {
		model := p.Model
		if p.Runtime == "acp" && p.ACPAgent != "" {
			model = "acp:" + p.ACPAgent
		} else if model == "" {
			model = "class:" + p.ModelClass
		}
		state := paramEnabled
		if !p.Enabled {
			state = "disabled"
		}
		stdout.printf("%-20s %-9s %-12s %-28s %-8s %s\n",
			printable(p.Name), printable(p.Scope), printable(p.Mode), printable(model), state, printable(p.Description))
	}
	return exitOK
}

func cmdAgentShow(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb agent show", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	repo := fs.String("repo", "", "repository root for project-scoped profiles")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb agent show: expected NAME or ID")
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	params := map[string]any{}
	if strings.HasPrefix(pos[0], "agp_") {
		params["id"] = pos[0]
	} else {
		params["name"] = pos[0]
	}
	if *repo != "" {
		params["repo_root"] = *repo
	}
	var raw json.RawMessage
	if err := c.Call(callCtx, "agent.profile.get", params, &raw); err != nil {
		return callFailed(stderr, "umb agent show: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Profile agentProfileWire `json:"profile"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb agent show: invalid response: %v\n", err)
		return exitFailure
	}
	printAgentProfileDetail(stdout, res.Profile)
	return exitOK
}

func cmdAgentCreate(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb agent create", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	scope := fs.String(paramScope, "user", "scope: user or project")
	repo := fs.String("repo", "", "repository root (required for project scope)")
	mode := fs.String(paramMode, "subagent", "mode: primary|subagent|orchestrator|all")
	rt := fs.String("runtime", "native", "runtime: native|acp")
	acpAgent := fs.String("acp-agent", "", "ACP agent name (when runtime=acp)")
	desc := fs.String("description", "", "short description of when to use this profile")
	model := fs.String(paramModel, "", "canonical provider/model")
	class := fs.String("class", "", "model class: fast|code|plan")
	fallbacks := fs.String("fallback", "", "comma-separated ordered fallback provider/models")
	localOnly := fs.Bool("local-only", false, "forbid remote providers (Art. 4)")
	reasoning := fs.String("reasoning", "", "reasoning effort: low|medium|high")
	perm := fs.String("permission", "", "permission mode ceiling: ask|normal|auto-edit")
	isolation := fs.String("isolation", "inherit", "isolation: inherit|worktree")
	tools := fs.String("tools", "", "comma-separated tool allowlist")
	disallow := fs.String("disallow", "", "comma-separated tool denylist")
	skills := fs.String("skills", "", "comma-separated skill allowlist")
	mcps := fs.String("mcp", "", "comma-separated MCP server allowlist")
	maxSteps := fs.Int("max-steps", 0, "optional max steps")
	budget := fs.Int64("budget", 0, "optional token budget")
	prompt := fs.String("prompt", "", "system prompt body")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 || strings.TrimSpace(*desc) == "" {
		stderr.println("umb agent create: expected NAME and --description")
		return exitFailure
	}
	params := map[string]any{
		paramScope:    *scope,
		paramName:     pos[0],
		paramMode:     *mode,
		"runtime":     *rt,
		"description": *desc,
		"isolation":   *isolation,
		"local_only":  *localOnly,
	}
	if *repo != "" {
		params["repo_root"] = *repo
	}
	if *acpAgent != "" {
		params["acp_agent"] = *acpAgent
	}
	if *model != "" {
		params[paramModel] = *model
	}
	if *class != "" {
		params["model_class"] = *class
	}
	if list := splitCSV(*fallbacks); len(list) > 0 {
		params["fallback_models"] = list
	}
	if *reasoning != "" {
		params["reasoning_effort"] = *reasoning
	}
	if *perm != "" {
		params["permission_mode"] = *perm
	}
	if list := splitCSV(*tools); len(list) > 0 {
		params["tools"] = list
	}
	if list := splitCSV(*disallow); len(list) > 0 {
		params["disallowed_tools"] = list
	}
	if list := splitCSV(*skills); len(list) > 0 {
		params["skills"] = list
	}
	if list := splitCSV(*mcps); len(list) > 0 {
		params["mcp_servers"] = list
	}
	if *maxSteps > 0 {
		params["max_steps"] = *maxSteps
	}
	if *budget > 0 {
		params["budget_tokens"] = *budget
	}
	if *prompt != "" {
		params["system_prompt"] = *prompt
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "agent.profile.create", params, &raw); err != nil {
		return callFailed(stderr, "umb agent create: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Profile agentProfileWire `json:"profile"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb agent create: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("created %s (%s)\n", printable(res.Profile.Name), printable(res.Profile.ID))
	return exitOK
}

func cmdAgentUpdate(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb agent update", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	model := fs.String(paramModel, "", "new canonical provider/model")
	class := fs.String("class", "", "new model class")
	desc := fs.String("description", "", "new description")
	isolation := fs.String("isolation", "", "new isolation (inherit|worktree)")
	prompt := fs.String("prompt", "", "new system prompt body")
	fallbacks := fs.String("fallback", "", "new comma-separated fallback provider/models")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb agent update: expected profile ID")
		return exitFailure
	}
	params := map[string]any{"id": pos[0]}
	fs.Visit(func(fl *flag.Flag) {
		switch fl.Name {
		case paramModel:
			params[paramModel] = *model
		case "class":
			params["model_class"] = *class
		case "description":
			params["description"] = *desc
		case "isolation":
			params["isolation"] = *isolation
		case "prompt":
			params["system_prompt"] = *prompt
		case "fallback":
			params["fallback_models"] = splitCSV(*fallbacks)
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
	if err := c.Call(callCtx, "agent.profile.update", params, &raw); err != nil {
		return callFailed(stderr, "umb agent update: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	stdout.printf("updated %s\n", printable(pos[0]))
	return exitOK
}

func cmdAgentSetEnabled(ctx context.Context, args []string, enabled bool, stdout, stderr *printer) int {
	verb := skillEnable
	if !enabled {
		verb = skillDisable
	}
	fs := flag.NewFlagSet("umb agent "+verb, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.printf("umb agent %s: expected profile ID\n", verb)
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
	if err := c.Call(callCtx, "agent.profile.set_enabled", map[string]any{"id": pos[0], paramEnabled: enabled}, &raw); err != nil {
		return callFailed(stderr, "umb agent "+verb+": ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	stdout.printf("%sd %s\n", verb, printable(pos[0]))
	return exitOK
}

func cmdAgentDelete(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb agent rm", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb agent rm: expected profile ID")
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
	if err := c.Call(callCtx, "agent.profile.delete", map[string]any{"id": pos[0]}, &raw); err != nil {
		return callFailed(stderr, "umb agent rm: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	stdout.printf("deleted %s\n", printable(pos[0]))
	return exitOK
}

func cmdAgentImport(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb agent import", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	scope := fs.String(paramScope, "user", "target scope: user|project")
	repo := fs.String("repo", "", "repository root (required for project scope)")
	overwrite := fs.Bool("overwrite", false, "overwrite existing profiles of the same name")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) != 1 {
		stderr.println("umb agent import: expected PATH to .claude/agents, .gemini/agents, or .opencode/agents")
		return exitFailure
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	params := map[string]any{
		"source_path": pos[0],
		paramScope:    *scope,
		"overwrite":   *overwrite,
	}
	if *repo != "" {
		params["repo_root"] = *repo
	}
	var raw json.RawMessage
	if err := c.Call(callCtx, "agent.profile.import", params, &raw); err != nil {
		return callFailed(stderr, "umb agent import: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		Imported []agentProfileWire `json:"imported"`
		Warnings []string           `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb agent import: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("imported %d profile(s)\n", len(res.Imported))
	for _, p := range res.Imported {
		stdout.printf("  %s (%s, %s)\n", printable(p.Name), printable(p.Scope), printable(p.ID))
	}
	for _, w := range res.Warnings {
		stdout.printf("warning: %s\n", printable(w))
	}
	return exitOK
}

func printAgentProfileDetail(stdout *printer, p agentProfileWire) {
	stdout.printf("id          %s\n", printable(p.ID))
	stdout.printf("name        %s\n", printable(p.Name))
	stdout.printf("scope       %s\n", printable(p.Scope))
	stdout.printf("mode        %s\n", printable(p.Mode))
	stdout.printf("runtime     %s\n", printable(p.Runtime))
	if p.ACPAgent != "" {
		stdout.printf("acp_agent   %s\n", printable(p.ACPAgent))
	}
	if p.Model != "" {
		stdout.printf("model       %s\n", printable(p.Model))
	}
	if p.ModelClass != "" {
		stdout.printf("model_class %s\n", printable(p.ModelClass))
	}
	if len(p.FallbackModels) > 0 {
		stdout.printf("fallbacks   %s\n", printable(strings.Join(p.FallbackModels, ", ")))
	}
	stdout.printf("local_only  %t\n", p.LocalOnly)
	stdout.printf("isolation   %s\n", printable(p.Isolation))
	stdout.printf("enabled     %t\n", p.Enabled)
	stdout.printf("description %s\n", printable(p.Description))
	if p.FilePath != "" {
		stdout.printf("file        %s\n", printable(p.FilePath))
	}
}

func splitCSV(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
