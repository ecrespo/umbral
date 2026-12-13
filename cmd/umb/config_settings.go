package main

import (
	"context"
	"encoding/json"
	"flag"
	"strconv"
	"strings"

	"github.com/ecrespo/umbral/internal/config"
)

type fullConfigWire struct {
	Settings struct {
		DesktopTheme               string `json:"desktop_theme"`
		DesktopAccent              string `json:"desktop_accent"`
		DesktopLanguage            string `json:"desktop_language"`
		OnboardingCompleted        bool   `json:"onboarding_completed"`
		MaxConcurrentTurns         int    `json:"max_concurrent_turns"`
		DefaultBudgetTokens        int64  `json:"default_budget_tokens"`
		CompactThresholdTokens     int64  `json:"compact_threshold_tokens"`
		IndexEnabled               bool   `json:"index_enabled"`
		IndexAllowRemoteEmbeddings bool   `json:"index_allow_remote_embeddings"`
		ActiveAIEnabled            bool   `json:"active_ai_enabled"`
		MaxMessageBytes            int    `json:"max_message_bytes"`
		NotificationsEnabled       bool   `json:"notifications_enabled"`
		PaneHistory                bool   `json:"pane_history"`
		AllowEnvSecrets            bool   `json:"allow_env_secrets"`
		RulesCheck                 bool   `json:"rules_check"`
		OTelEndpoint               string `json:"otel_endpoint"`
	} `json:"settings"`
	Models struct {
		Policy              string              `json:"policy"`
		Offline             bool                `json:"offline"`
		MaxCostUSDPerThread float64             `json:"max_cost_usd_per_thread"`
		Classes             map[string][]string `json:"classes"`
	} `json:"models"`
	Onboarding struct {
		Completed           bool     `json:"completed"`
		NeedsOnboarding     bool     `json:"needs_onboarding"`
		OllamaDetected      bool     `json:"ollama_detected"`
		OllamaModels        []string `json:"ollama_models"`
		ConfiguredProviders int      `json:"configured_providers"`
	} `json:"onboarding"`
	ConfigDir string `json:"config_dir"`
}

func cmdConfigShow(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config show", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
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

	var raw json.RawMessage
	if err := c.Call(callCtx, "config.settings.get", map[string]any{}, &raw); err != nil {
		return callFailed(stderr, "umb config show: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res fullConfigWire
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb config show: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("config_dir: %s\n", printable(res.ConfigDir))
	stdout.printf("[desktop] theme=%s language=%s accent=%s\n",
		printable(res.Settings.DesktopTheme), printable(res.Settings.DesktopLanguage), printable(res.Settings.DesktopAccent))
	stdout.printf("[router] policy=%s offline=%v max_cost_usd=%.2f\n",
		printable(res.Models.Policy), res.Models.Offline, res.Models.MaxCostUSDPerThread)
	stdout.printf("[agents] max_concurrent_turns=%d default_budget_tokens=%d compact_threshold_tokens=%d\n",
		res.Settings.MaxConcurrentTurns, res.Settings.DefaultBudgetTokens, res.Settings.CompactThresholdTokens)
	stdout.printf("[index] enabled=%v allow_remote_embeddings=%v\n",
		res.Settings.IndexEnabled, res.Settings.IndexAllowRemoteEmbeddings)
	stdout.printf("[active_ai] enabled=%v  [notifications] enabled=%v  [api] max_message_bytes=%d\n",
		res.Settings.ActiveAIEnabled, res.Settings.NotificationsEnabled, res.Settings.MaxMessageBytes)
	stdout.printf("[onboarding] completed=%v needs_onboarding=%v providers=%d ollama_detected=%v\n",
		res.Onboarding.Completed, res.Onboarding.NeedsOnboarding, res.Onboarding.ConfiguredProviders, res.Onboarding.OllamaDetected)
	return exitOK
}

func cmdConfigSet(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb config set", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	msg := fs.String("message", "", "optional local Git snapshot message")
	pos, rest, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, rest...)
	if len(pos) < 2 {
		stderr.println("umb config set: usage: umb config set SECTION.KEY VALUE")
		return exitFailure
	}
	key := strings.TrimSpace(pos[0])
	val := strings.TrimSpace(strings.Join(pos[1:], " "))

	params := map[string]any{}
	if strings.TrimSpace(*msg) != "" {
		params["message"] = strings.TrimSpace(*msg)
	}
	if strings.HasPrefix(key, "router.") {
		mp, perr := parseRouterKeyValue(key, val)
		if perr != nil {
			stderr.printf("umb config set: %v\n", perr)
			return exitFailure
		}
		params["models"] = mp
	} else {
		sp, perr := config.ParseSettingKeyValue(key, val)
		if perr != nil {
			stderr.printf("umb config set: %v\n", perr)
			return exitFailure
		}
		params["settings"] = sp
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var raw json.RawMessage
	if err := c.Call(callCtx, "config.settings.update", params, &raw); err != nil {
		return callFailed(stderr, "umb config set: ", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, raw)
	}
	var res struct {
		AppliedLive     []string `json:"applied_live"`
		RestartRequired []string `json:"restart_required"`
		SnapshotRev     string   `json:"snapshot_rev"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		stderr.printf("umb config set: invalid response: %v\n", err)
		return exitFailure
	}
	stdout.printf("updated %s", printable(key))
	if res.SnapshotRev != "" {
		stdout.printf(" (snapshot %s)", printable(res.SnapshotRev))
	}
	stdout.println("")
	if len(res.AppliedLive) > 0 {
		stdout.printf("  applied live: %s\n", printable(strings.Join(res.AppliedLive, ", ")))
	}
	if len(res.RestartRequired) > 0 {
		stdout.printf("  restart required: %s\n", printable(strings.Join(res.RestartRequired, ", ")))
	}
	return exitOK
}

func parseRouterKeyValue(key, val string) (config.ModelsPatch, error) {
	var mp config.ModelsPatch
	switch key {
	case "router.policy":
		mp.Policy = &val
	case "router.offline":
		b, err := strconv.ParseBool(val)
		if err != nil {
			return mp, err
		}
		mp.Offline = &b
	case "router.max_cost_usd_per_thread":
		n, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return mp, err
		}
		mp.MaxCostUSDPerThread = &n
	case "router.breaker_failures":
		n, err := strconv.Atoi(val)
		if err != nil {
			return mp, err
		}
		mp.BreakerFailures = &n
	case "router.breaker_cooldown":
		n, err := strconv.Atoi(val)
		if err != nil {
			return mp, err
		}
		mp.BreakerCooldownS = &n
	default:
		return mp, flag.ErrHelp
	}
	return mp, nil
}

// cmdOnboarding implements `umb onboarding status|skip` (DD-041, REQ-CFG-007, REQ-ONB-002).
func cmdOnboarding(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb onboarding: status [--json] | skip [--json]"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	switch args[0] {
	case subAuthStatus:
		fs := flag.NewFlagSet("umb onboarding status", flag.ContinueOnError)
		fs.SetOutput(stderr.w)
		var f commonFlags
		f.register(fs)
		if _, _, err := parseInterleaved(fs, args[1:]); err != nil {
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
		if err := c.Call(callCtx, "config.settings.get", map[string]any{}, &raw); err != nil {
			return callFailed(stderr, "umb onboarding status: ", err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, raw)
		}
		var res fullConfigWire
		if err := json.Unmarshal(raw, &res); err != nil {
			stderr.printf("umb onboarding status: invalid response: %v\n", err)
			return exitFailure
		}
		stdout.printf("completed=%v needs_onboarding=%v providers=%d ollama_detected=%v\n",
			res.Onboarding.Completed, res.Onboarding.NeedsOnboarding, res.Onboarding.ConfiguredProviders, res.Onboarding.OllamaDetected)
		if len(res.Onboarding.OllamaModels) > 0 {
			stdout.printf("ollama_models: %s\n", printable(strings.Join(res.Onboarding.OllamaModels, ", ")))
		}
		return exitOK
	case "skip":
		fs := flag.NewFlagSet("umb onboarding skip", flag.ContinueOnError)
		fs.SetOutput(stderr.w)
		var f commonFlags
		f.register(fs)
		if _, _, err := parseInterleaved(fs, args[1:]); err != nil {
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
		if err := c.Call(callCtx, "config.onboarding.complete", map[string]any{"skip": true}, &raw); err != nil {
			return callFailed(stderr, "umb onboarding skip: ", err)
		}
		if f.asJSON {
			return printJSON(stdout, stderr, raw)
		}
		stdout.println("onboarding marked completed (skipped)")
		return exitOK
	default:
		stderr.println(usageText)
		return exitFailure
	}
}
