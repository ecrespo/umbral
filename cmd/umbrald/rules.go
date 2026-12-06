package main

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/config"
	llmports "github.com/ecrespo/umbral/internal/llmgw/ports"
	"github.com/ecrespo/umbral/internal/security"
	"github.com/ecrespo/umbral/internal/security/adapters/rules"
	"github.com/ecrespo/umbral/internal/security/adapters/rules/trustseed"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	secports "github.com/ecrespo/umbral/internal/security/ports"
	"github.com/ecrespo/umbral/internal/store"
)

// rulesDir is REQ-SEC-010's override directory, beside config.toml:
// `$XDG_CONFIG_HOME/umbral/rules/`.
func rulesDir(settingsPath string) string {
	return filepath.Join(filepath.Dir(settingsPath), "rules")
}

// loadRules builds the rule set in force at start: the built-in rules, with the override
// directory's valid files on top (T-F1-29). The agent runtime, policy.explain and every
// redaction read the one value returned, so they cannot disagree.
//
// Protected directories (T-HRD-27, T-HRD-42, REQ-SEC-025): Umbral's config, data, and runtime
// directories plus the user's ~/.ssh and ~/.gnupg directories always require approval for
// WriteFS in every mode (including auto-edit and full-auto when WriteRoot is $HOME).
func loadRules(logger *slog.Logger, settingsPath string, extraProtected ...string) *rules.Active {
	homeDir, _ := os.UserHomeDir()
	dirs := protectedWriteDirs(settingsPath, "", "", homeDir, extraProtected...)
	return rules.NewActive(rules.LoadDir(logger.With(slog.String("module", "rules")), rulesDir(settingsPath)), dirs...)
}

// protectedDataPaths returns the resolved daemon state paths inside the data directory
// (`umbral.db` and its SQLite sidecars, lockfile, `skills/`, `plugins/`, `artifacts/`, `rules/`).
// It intentionally leaves `$XDG_DATA_HOME/umbral/worktrees/` unblocked so a thread whose own
// WriteRoot is a daemon-managed worktree can still write inside that worktree (REQ-WT-002).
func protectedDataPaths(dbPath string) []string {
	if dbPath == "" {
		return nil
	}
	resDB := resolvedAbove(dbPath)
	dataDir := filepath.Dir(resDB)
	return []string{
		resDB,
		resDB + "-wal",
		resDB + "-shm",
		resDB + "-journal",
		resDB + config.DatabaseLockSuffix,
		filepath.Join(dataDir, "skills"),
		filepath.Join(dataDir, "plugins"),
		filepath.Join(dataDir, "artifacts"),
		filepath.Join(dataDir, "rules"),
	}
}

// protectedWriteDirs returns the symlink-resolved, deduplicated list of paths protected
// by REQ-SEC-025's hard write floor.
func protectedWriteDirs(settingsPath, dbPath, socketPath, homeDir string, extra ...string) []string {
	raw := make([]string, 0, 12+len(extra))
	if settingsPath != "" {
		raw = append(raw, filepath.Dir(settingsPath))
	}
	if dbPath != "" {
		raw = append(raw, protectedDataPaths(dbPath)...)
	}
	if socketPath != "" {
		raw = append(raw, filepath.Dir(socketPath))
	}
	if homeDir != "" {
		raw = append(raw, filepath.Join(homeDir, ".ssh"), filepath.Join(homeDir, ".gnupg"))
	}
	raw = append(raw, extra...)

	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		if p == "" {
			continue
		}
		res := resolvedAbove(p)
		if _, ok := seen[res]; ok {
			continue
		}
		seen[res] = struct{}{}
		out = append(out, res)
	}
	return out
}

// resolvedAbove is path with its nearest existing ancestor's links resolved, the rest joined
// as written.
func resolvedAbove(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for d := path; ; {
		if real, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(append([]string{real}, rest...)...)
		}
		parent := filepath.Dir(d)
		if parent == d {
			return path
		}
		rest = append([]string{filepath.Base(d)}, rest...)
		d = parent
	}
}

// startRules builds the rule manager over the database, applies the trust seed and the active
// bundle, and runs REQ-SEC-011's opt-in fetch in the background. With `[update] rules_check`
// off the fetcher makes no request at all, and with updates failed closed it makes none
// either (REQ-SEC-015). A rules_url the active redactor would change is refused, and the
// daemon does not start (Art. 4).
func startRules(ctx context.Context, logger *slog.Logger, db *store.Store, settings config.Settings, egress llmports.EgressLog,
	redact func(string) string, active *rules.Active, events *bus.Bus, metrics security.RuleMetrics,
) (*security.Rules, error) {
	seed, err := trustseed.Load()
	if err != nil {
		return nil, err
	}
	return startRulesWithSeed(ctx, logger, db, settings, egress, redact, active, events, metrics, seed)
}

// startRulesWithSeed is startRules over a given trust seed. The daemon always passes the one
// built into the binary; a test of a trust store that starts with no key passes an empty one,
// since the embedded seed carries the project's key (T-HRD-01).
func startRulesWithSeed(ctx context.Context, logger *slog.Logger, db *store.Store, settings config.Settings, egress llmports.EgressLog,
	redact func(string) string, active *rules.Active, events *bus.Bus, metrics security.RuleMetrics, seed secdomain.Seed,
) (*security.Rules, error) {
	logger = logger.With(slog.String("module", "rules"))
	var host string
	if u, err := url.Parse(settings.RulesURL); err == nil {
		host = u.Host
	}
	manager, err := security.NewRules(security.RulesConfig{
		Store: rules.NewStore(db), Base: active, Seed: seed, Builtin: secdomain.BuiltinRules(),
		Enabled: settings.RulesCheck, Host: host, LocalOverride: active.HasLocal(),
		Publish:  func(e secports.RuleUpdateRejected) { events.Publish(e) },
		Metrics:  metrics,
		NewKeyID: func() string { return store.NewID(store.PrefixTrustKey) },
		Logger:   logger,
	})
	if err != nil {
		return nil, err
	}
	if err := manager.Start(ctx); err != nil {
		return nil, err
	}
	f, err := rules.NewFetcher(rules.FetchConfig{
		Enabled: settings.RulesCheck, URL: settings.RulesURL, Redact: redact, Allowed: manager.UpdatesAllowed,
		Egress: egress, Updater: manager, Logger: logger,
	})
	if err != nil {
		return nil, err
	}
	go f.Run(ctx)
	return manager, nil
}
