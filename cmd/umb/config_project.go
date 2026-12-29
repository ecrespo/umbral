package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"sort"
	"strings"
)

const (
	projKeyCWD       = "cwd"
	projScopeLocal   = "local"
	projScopeProject = "project"
	projSubcmdInit   = "init"
	projSubcmdSet    = "set"
	projSubcmdReset  = "reset"
	projClassPlan    = "plan"
	projClassCode    = "code"
	projClassFast    = "fast"
	projClassEmbed   = "embed"
)

type projectModelsWire struct {
	Root                   string                       `json:"root"`
	SourcePath             string                       `json:"source_path,omitempty"`
	HasOverride            bool                         `json:"has_override"`
	Policy                 string                       `json:"policy,omitempty"`
	Offline                *bool                        `json:"offline,omitempty"`
	MaxCostUSDPerThread    *float64                     `json:"max_cost_usd_per_thread,omitempty"`
	Classes                map[string][]string          `json:"classes,omitempty"`
	Roles                  map[string]map[string]string `json:"roles,omitempty"`
	DefaultModel           string                       `json:"default_model,omitempty"`
	DefaultProfile         string                       `json:"default_profile,omitempty"`
	DefaultSubagentProfile string                       `json:"default_subagent_profile,omitempty"`
	EffectiveModel         string                       `json:"effective_model,omitempty"`
}

func cmdConfigProject(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb config project: show [--cwd DIR] [--json] | init [--cwd DIR] [--shared] [--policy P] [--model M] [--plan CSV] [--code CSV] [--fast CSV] [--embed CSV] [--profile P] [--subagent-profile P] [--offline] [--json] | reset [--cwd DIR] [--shared] [--json]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case pluginShow:
		return cmdConfigProjectShow(ctx, args[1:], stdout, stderr)
	case projSubcmdInit, projSubcmdSet:
		return cmdConfigProjectInit(ctx, args[1:], stdout, stderr)
	case projSubcmdReset:
		return cmdConfigProjectReset(ctx, args[1:], stdout, stderr)
	default:
		stderr.println(usageText)
		return exitFailure
	}
}

func resolveProjectCWD(flagCWD string) (string, error) {
	if s := strings.TrimSpace(flagCWD); s != "" {
		return s, nil
	}
	return os.Getwd()
}

func cmdConfigProjectShow(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config project show", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var cwdFlag string
	fs.StringVar(&cwdFlag, "cwd", "", "project directory (default: current directory)")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}
	cwd, err := resolveProjectCWD(cwdFlag)
	if err != nil {
		stderr.printf("umb config project show: %v\n", err)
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
	if err := c.Call(callCtx, "config.project.get", map[string]any{projKeyCWD: cwd}, &raw); err != nil {
		return callFailed(stderr, "umb config project show: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var view projectModelsWire
	if err := json.Unmarshal(raw, &view); err != nil {
		stderr.printf("umb config project show: invalid response: %v\n", err)
		return exitFailure
	}
	printProjectModelsView(stdout, view)
	return exitOK
}

func cmdConfigProjectInit(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config project init", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var (
		cwdFlag         string
		shared          bool
		policy          string
		model           string
		planCSV         string
		codeCSV         string
		fastCSV         string
		embedCSV        string
		profile         string
		subagentProfile string
		offline         bool
	)
	fs.StringVar(&cwdFlag, "cwd", "", "project directory (default: current directory)")
	fs.BoolVar(&shared, "shared", false, "write team-shared .umbral/models.toml instead of .umbral/models.local.toml")
	fs.StringVar(&policy, "policy", "", "router policy (local-first|cost|quality)")
	fs.StringVar(&model, "model", "", "default provider/model for this project")
	fs.StringVar(&planCSV, "plan", "", "comma-separated plan class model list")
	fs.StringVar(&codeCSV, "code", "", "comma-separated code class model list")
	fs.StringVar(&fastCSV, "fast", "", "comma-separated fast class model list")
	fs.StringVar(&embedCSV, "embed", "", "comma-separated embed class model list")
	fs.StringVar(&profile, "profile", "", "default primary agent profile for this project")
	fs.StringVar(&subagentProfile, "subagent-profile", "", "default subagent profile for this project")
	fs.BoolVar(&offline, "offline", false, "restrict this project to local/offline models")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}
	cwd, err := resolveProjectCWD(cwdFlag)
	if err != nil {
		stderr.printf("umb config project init: %v\n", err)
		return exitFailure
	}
	scope := projScopeLocal
	if shared {
		scope = projScopeProject
	}
	params := map[string]any{
		projKeyCWD: cwd,
		"scope":    scope,
	}
	if strings.TrimSpace(policy) != "" {
		params["policy"] = strings.TrimSpace(policy)
	}
	if strings.TrimSpace(model) != "" {
		params["default_model"] = strings.TrimSpace(model)
	}
	if strings.TrimSpace(profile) != "" {
		params["default_profile"] = strings.TrimSpace(profile)
	}
	if strings.TrimSpace(subagentProfile) != "" {
		params["default_subagent_profile"] = strings.TrimSpace(subagentProfile)
	}
	if offline {
		params["offline"] = true
	}
	classes := map[string][]string{}
	for name, csv := range map[string]string{
		projClassPlan:  planCSV,
		projClassCode:  codeCSV,
		projClassFast:  fastCSV,
		projClassEmbed: embedCSV,
	} {
		if items := splitCSV(csv); len(items) > 0 {
			classes[name] = items
		}
	}
	if len(classes) > 0 {
		params["classes"] = classes
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "config.project.update", params, &raw); err != nil {
		return callFailed(stderr, "umb config project init: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var view projectModelsWire
	if err := json.Unmarshal(raw, &view); err != nil {
		stderr.printf("umb config project init: invalid response: %v\n", err)
		return exitFailure
	}
	printProjectModelsView(stdout, view)
	return exitOK
}

func cmdConfigProjectReset(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config project reset", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	var (
		cwdFlag string
		shared  bool
	)
	fs.StringVar(&cwdFlag, "cwd", "", "project directory (default: current directory)")
	fs.BoolVar(&shared, "shared", false, "remove .umbral/models.toml instead of .umbral/models.local.toml")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}
	cwd, err := resolveProjectCWD(cwdFlag)
	if err != nil {
		stderr.printf("umb config project reset: %v\n", err)
		return exitFailure
	}
	scope := projScopeLocal
	if shared {
		scope = projScopeProject
	}
	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "config.project.update", map[string]any{
		projKeyCWD:      cwd,
		"scope":         scope,
		projSubcmdReset: true,
	}, &raw); err != nil {
		return callFailed(stderr, "umb config project reset: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var view projectModelsWire
	if err := json.Unmarshal(raw, &view); err != nil {
		stderr.printf("umb config project reset: invalid response: %v\n", err)
		return exitFailure
	}
	printProjectModelsView(stdout, view)
	return exitOK
}

func printProjectModelsView(stdout *printer, v projectModelsWire) {
	stdout.printf("root: %s\n", printable(v.Root))
	if !v.HasOverride {
		stdout.println("override: none (inheriting global ~/.config/umbral/models.toml)")
		return
	}
	stdout.printf("source: %s\n", printable(v.SourcePath))
	if v.EffectiveModel != "" {
		stdout.printf("effective_model: %s\n", printable(v.EffectiveModel))
	}
	if v.Policy != "" {
		stdout.printf("policy: %s\n", printable(v.Policy))
	}
	if v.Offline != nil {
		stdout.printf("offline: %t\n", *v.Offline)
	}
	if v.MaxCostUSDPerThread != nil {
		stdout.printf("max_cost_usd_per_thread: %.2f\n", *v.MaxCostUSDPerThread)
	}
	if v.DefaultModel != "" || v.DefaultProfile != "" || v.DefaultSubagentProfile != "" {
		var parts []string
		if v.DefaultModel != "" {
			parts = append(parts, "model="+printable(v.DefaultModel))
		}
		if v.DefaultProfile != "" {
			parts = append(parts, "profile="+printable(v.DefaultProfile))
		}
		if v.DefaultSubagentProfile != "" {
			parts = append(parts, "subagent_profile="+printable(v.DefaultSubagentProfile))
		}
		stdout.printf("defaults: %s\n", strings.Join(parts, " "))
	}
	for _, cls := range []string{projClassPlan, projClassCode, projClassFast, projClassEmbed} {
		if items := v.Classes[cls]; len(items) > 0 {
			stdout.printf("classes.%s: %s\n", cls, printable(strings.Join(items, ", ")))
		}
	}
	if len(v.Roles) > 0 {
		provs := make([]string, 0, len(v.Roles))
		for p := range v.Roles {
			provs = append(provs, p)
		}
		sort.Strings(provs)
		for _, p := range provs {
			rm := v.Roles[p]
			var parts []string
			for _, role := range []string{projClassPlan, projClassCode, projClassFast} {
				if m := strings.TrimSpace(rm[role]); m != "" {
					parts = append(parts, role+"="+m)
				}
			}
			if len(parts) > 0 {
				stdout.printf("roles.%s: %s\n", printable(p), printable(strings.Join(parts, " ")))
			}
		}
	}
}
