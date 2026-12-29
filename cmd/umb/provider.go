package main

import (
	"context"
	"flag"
	"strings"
)

type providerTestResp struct {
	ProviderID  string `json:"provider_id"`
	OK          bool   `json:"ok"`
	ModelsCount int    `json:"models_count"`
	LatencyMs   int64  `json:"latency_ms"`
	Error       string `json:"error,omitempty"`
}

type modelItem struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Local    bool   `json:"local"`
	Caps     struct {
		Tools         bool  `json:"tools"`
		Vision        bool  `json:"vision"`
		Reasoning     bool  `json:"reasoning"`
		JSONSchema    bool  `json:"json_schema"`
		ContextWindow int64 `json:"context_window"`
	} `json:"caps"`
	Health string `json:"health"`
	Reason string `json:"reason,omitempty"`
}

type modelListResp struct {
	Items []modelItem `json:"items"`
}

type modelRouteCandidate struct {
	ModelID string `json:"model_id"`
	Rank    *int   `json:"rank"`
	Kept    bool   `json:"kept"`
	Reason  string `json:"reason"`
}

type modelRouteResp struct {
	Class      string                `json:"class,omitempty"`
	Model      string                `json:"model,omitempty"`
	Policy     string                `json:"policy"`
	Candidates []modelRouteCandidate `json:"candidates"`
}

type configReloadResp struct {
	Providers []struct {
		ID     string `json:"id"`
		Type   string `json:"type"`
		Health string `json:"health"`
		Reason string `json:"reason,omitempty"`
	} `json:"providers"`
}

// cmdProvider implements `umb provider list|test` (REQ-CLI-010).
func cmdProvider(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb provider: list [--json] | test PROVIDER [--json]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case pluginList:
		return cmdAuthStatus(ctx, args[1:], stdout, stderr)
	case "test":
		return cmdProviderTest(ctx, args[1:], stdout, stderr)
	default:
		stderr.printf("umb provider: unknown subcommand %q\n%s\n", args[0], usageText)
		return exitFailure
	}
}

func cmdProviderTest(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb provider test", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.println("umb provider test: expected PROVIDER")
		return exitFailure
	}
	providerID := pos[0]

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp providerTestResp
	if err := c.Call(callCtx, "provider.test", authProviderReq{ProviderID: providerID}, &resp); err != nil {
		return callFailed(stderr, "provider.test", err)
	}
	if f.asJSON {
		if code := printJSON(stdout, stderr, resp); code != exitOK {
			return code
		}
		if !resp.OK {
			return exitFailure
		}
		return exitOK
	}
	if !resp.OK {
		stderr.printf("%s: failed (%s)\n", printable(resp.ProviderID), printable(resp.Error))
		return exitFailure
	}
	stdout.printf("%s: ok (%d models, %dms)\n", printable(resp.ProviderID), resp.ModelsCount, resp.LatencyMs)
	return exitOK
}

// cmdModel implements `umb model list|route` (REQ-CLI-010).
func cmdModel(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb model: list [--refresh] [--json] | route CLASS [--model M] [--tools] [--vision] [--json-schema] [--reasoning] [--json]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case pluginList:
		return cmdModelList(ctx, args[1:], stdout, stderr)
	case "route":
		return cmdModelRoute(ctx, args[1:], stdout, stderr)
	default:
		stderr.printf("umb model: unknown subcommand %q\n%s\n", args[0], usageText)
		return exitFailure
	}
}

func cmdModelList(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb model list", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	refresh := fs.Bool("refresh", false, "re-query providers before listing")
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
	var resp modelListResp
	if err := c.Call(callCtx, "model.list", map[string]any{"refresh": *refresh}, &resp); err != nil {
		return callFailed(stderr, "model.list: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if len(resp.Items) == 0 {
		stdout.println("no models discovered")
		return exitOK
	}
	for _, m := range resp.Items {
		loc := "remote"
		if m.Local {
			loc = "local"
		}
		stdout.printf("%-40s %-6s %-8s ctx=%d\n", printable(m.ID), loc, printable(m.Health), m.Caps.ContextWindow)
	}
	return exitOK
}

func cmdModelRoute(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb model route", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	model := fs.String("model", "", "explicit provider/model override")
	tools := fs.Bool("tools", false, "require tool calling")
	vision := fs.Bool("vision", false, "require vision")
	jsonSchema := fs.Bool("json-schema", false, "require structured JSON schema output")
	reasoning := fs.Bool("reasoning", false, "require reasoning")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	class := ""
	if len(pos) > 0 {
		class = pos[0]
	}
	if class == "" && *model == "" {
		stderr.println("umb model route: expected CLASS (fast|code|plan|embed) or --model")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	type modelRouteReq struct {
		Class      string `json:"class,omitempty"`
		Model      string `json:"model,omitempty"`
		Tools      bool   `json:"tools,omitempty"`
		Vision     bool   `json:"vision,omitempty"`
		JSONSchema bool   `json:"json_schema,omitempty"`
		Reasoning  bool   `json:"reasoning,omitempty"`
	}
	var resp modelRouteResp
	if err := c.Call(callCtx, "model.route", modelRouteReq{
		Class:      class,
		Model:      *model,
		Tools:      *tools,
		Vision:     *vision,
		JSONSchema: *jsonSchema,
		Reasoning:  *reasoning,
	}, &resp); err != nil {
		return callFailed(stderr, "model.route: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.printf("policy: %s\n", printable(resp.Policy))
	var kept []string
	var skipped []modelRouteCandidate
	for _, cand := range resp.Candidates {
		if cand.Kept {
			kept = append(kept, cand.ModelID)
		} else {
			skipped = append(skipped, cand)
		}
	}
	if len(kept) == 0 {
		stdout.println("candidates: (none)")
	} else {
		stdout.printf("candidates: %s\n", strings.Join(kept, " -> "))
	}
	for _, s := range skipped {
		stdout.printf("skipped: %s (%s)\n", printable(s.ModelID), printable(s.Reason))
	}
	return exitOK
}

// cmdConfig dispatches `umb config show|set|project|reload|log|diff|snapshot|rollback` (REQ-CLI-010, REQ-CFG-002, REQ-CFG-008).
func cmdConfig(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb config: show | set KEY VALUE | project show|init|reset | reload | log [--limit N] | diff [--from H] [--to H] | snapshot [--message MSG] | rollback <hash>"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case pluginShow:
		return cmdConfigShow(ctx, args[1:], stdout, stderr)
	case "set":
		return cmdConfigSet(ctx, args[1:], stdout, stderr)
	case "project":
		return cmdConfigProject(ctx, args[1:], stdout, stderr)
	case "reload":
		return cmdConfigReload(ctx, args[1:], stdout, stderr)
	case "log", "history":
		return cmdConfigLog(ctx, args[1:], stdout, stderr)
	case configSubcmdDiff:
		return cmdConfigDiff(ctx, args[1:], stdout, stderr)
	case "snapshot":
		return cmdConfigSnapshot(ctx, args[1:], stdout, stderr)
	case "rollback":
		return cmdConfigRollback(ctx, args[1:], stdout, stderr)
	default:
		stderr.println(usageText)
		return exitFailure
	}
}

func cmdConfigReload(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config reload", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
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
	var resp configReloadResp
	if err := c.Call(callCtx, "config.reload", nil, &resp); err != nil {
		return callFailed(stderr, "config.reload", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	stdout.printf("reloaded configuration (%d providers)\n", len(resp.Providers))
	return exitOK
}
