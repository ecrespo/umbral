package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/configver"
	"github.com/ecrespo/umbral/internal/configver/adapters/gogit"
	cfgverdomain "github.com/ecrespo/umbral/internal/configver/domain"
	"github.com/ecrespo/umbral/internal/security/adapters/rules"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

// newConfigVersioning builds Umbral's strictly local Git configuration versioning service
// (REQ-CFG-001, DD-027) targeting the directory holding settingsPath.
func newConfigVersioning(settingsPath string, activeRules *rules.Active, logger *slog.Logger) *configver.Service {
	dir := filepath.Dir(settingsPath)
	var redFn func() secdomain.Redactor
	if activeRules != nil {
		redFn = func() secdomain.Redactor { return activeRules.Rules().Redactor() }
	}
	return configver.New(configver.Config{
		Dir:      dir,
		Repo:     gogit.New(dir),
		Redactor: redFn,
		Validate: func(files map[string][]byte) error {
			return validateConfigSnapshotFiles(files, logger)
		},
	})
}

// validateConfigSnapshotFiles verifies candidate config.toml and models.toml files in an
// isolated temporary directory before rollback writes anything to the live config directory.
func validateConfigSnapshotFiles(files map[string][]byte, logger *slog.Logger) error {
	tmpDir, err := os.MkdirTemp("", "umbral-config-validate-*")
	if err != nil {
		return fmt.Errorf("configver: create validation dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if raw, ok := files[config.SettingsFileName]; ok {
		p := filepath.Join(tmpDir, config.SettingsFileName)
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			return fmt.Errorf("configver: stage settings validation: %w", err)
		}
		if _, err := config.LoadSettings(logger, p); err != nil {
			return fmt.Errorf("configver: rollback settings invalid: %w", err)
		}
	}
	if raw, ok := files[config.ModelsFileName]; ok {
		p := filepath.Join(tmpDir, config.ModelsFileName)
		if err := os.WriteFile(p, raw, 0o600); err != nil {
			return fmt.Errorf("configver: stage models validation: %w", err)
		}
		models, err := config.LoadModels(p)
		if err != nil {
			return fmt.Errorf("configver: rollback models invalid: %w", err)
		}
		if len(models.Rejected) > 0 {
			return fmt.Errorf("configver: rollback models has %d rejected provider entries", len(models.Rejected))
		}
	}
	return nil
}

// snapshotConfigBestEffort records a local config snapshot without failing daemon startup or
// live reload if the user's directory contains an unversionable state (e.g. detected secret).
func snapshotConfigBestEffort(ctx context.Context, svc *configver.Service, msg string, logger *slog.Logger) {
	if svc == nil {
		return
	}
	if _, err := svc.Snapshot(ctx, msg, "umbrald"); err != nil && logger != nil {
		logger.Warn("local config snapshot skipped", slog.String("reason", msg), slog.Any("error", err))
	}
}

type configVerAPI struct {
	svc       *configver.Service
	providers *providerConfig
}

func newConfigVerAPI(svc *configver.Service, providers *providerConfig) *configVerAPI {
	if svc == nil {
		return nil
	}
	return &configVerAPI{svc: svc, providers: providers}
}

func toAPIRevision(r cfgverdomain.Revision) api.ConfigRevision {
	return api.ConfigRevision{
		Hash:        r.Hash,
		ShortHash:   r.ShortHash,
		Message:     r.Message,
		Author:      r.Author,
		TimestampMs: r.TimestampMs,
		Files:       r.Files,
	}
}

func mapConfigVerErr(err error) error {
	switch {
	case errors.Is(err, cfgverdomain.ErrInvalidRevision):
		return api.ValidationError(err.Error())
	case errors.Is(err, cfgverdomain.ErrRevisionNotFound):
		return fmt.Errorf("%w: %w", api.ErrNotFound, err)
	case errors.Is(err, cfgverdomain.ErrSecretDetected),
		errors.Is(err, cfgverdomain.ErrRemoteForbidden),
		errors.Is(err, cfgverdomain.ErrNotAllowlisted):
		return api.ConfigInvalidError(err.Error())
	default:
		return err
	}
}

func (a *configVerAPI) History(ctx context.Context, limit int) ([]api.ConfigRevision, error) {
	revs, err := a.svc.History(ctx, limit)
	if err != nil {
		return nil, mapConfigVerErr(err)
	}
	out := make([]api.ConfigRevision, 0, len(revs))
	for _, r := range revs {
		out = append(out, toAPIRevision(r))
	}
	return out, nil
}

func (a *configVerAPI) Diff(ctx context.Context, from, to string) (api.ConfigDiffResult, error) {
	d, err := a.svc.Diff(ctx, from, to)
	if err != nil {
		return api.ConfigDiffResult{}, mapConfigVerErr(err)
	}
	return api.ConfigDiffResult{From: d.From, To: d.To, Diff: d.Diff}, nil
}

func (a *configVerAPI) Snapshot(ctx context.Context, message string) (api.ConfigSnapshotResult, error) {
	res, err := a.svc.Snapshot(ctx, message, "user")
	if err != nil {
		return api.ConfigSnapshotResult{}, mapConfigVerErr(err)
	}
	return api.ConfigSnapshotResult{
		Revision: toAPIRevision(res.Revision),
		Created:  res.Created,
	}, nil
}

func (a *configVerAPI) Rollback(ctx context.Context, revision string) (api.ConfigRollbackResult, error) {
	res, err := a.svc.Rollback(ctx, revision, "user")
	if err != nil {
		return api.ConfigRollbackResult{}, mapConfigVerErr(err)
	}
	var view api.ConfigView
	if a.providers != nil {
		var rerr error
		view, rerr = a.providers.Reload(ctx)
		if rerr != nil {
			return api.ConfigRollbackResult{}, rerr
		}
	}
	return api.ConfigRollbackResult{
		Revision:     toAPIRevision(res.Revision),
		RolledBackTo: revision,
		Config:       view,
	}, nil
}

// configToolAdapter exposes strictly local config versioning to Umbral's built-in agent tools
// (`config_history`, `config_diff`, `config_propose_change`, REQ-CFG-003).
type configToolAdapter struct {
	svc       *configver.Service
	providers *providerConfig
}

func newConfigToolAdapter(svc *configver.Service, providers *providerConfig) toolsports.ConfigManager {
	if svc == nil {
		return nil
	}
	return &configToolAdapter{svc: svc, providers: providers}
}

func (a *configToolAdapter) ConfigDir() string { return a.svc.Dir() }

func (a *configToolAdapter) History(ctx context.Context, limit int) ([]toolsports.ConfigRevisionInfo, error) {
	revs, err := a.svc.History(ctx, limit)
	if err != nil {
		return nil, err
	}
	out := make([]toolsports.ConfigRevisionInfo, 0, len(revs))
	for _, r := range revs {
		out = append(out, toolsports.ConfigRevisionInfo{
			Hash:        r.Hash,
			ShortHash:   r.ShortHash,
			Message:     r.Message,
			Author:      r.Author,
			TimestampMs: r.TimestampMs,
			Files:       r.Files,
		})
	}
	return out, nil
}

func (a *configToolAdapter) Diff(ctx context.Context, from, to string) (toolsports.ConfigDiffInfo, error) {
	d, err := a.svc.Diff(ctx, from, to)
	if err != nil {
		return toolsports.ConfigDiffInfo{}, err
	}
	return toolsports.ConfigDiffInfo{From: d.From, To: d.To, Diff: d.Diff}, nil
}

func (a *configToolAdapter) ProposeChange(ctx context.Context, file, content, message string) (toolsports.ConfigProposeResult, error) {
	before, after, err := a.svc.ProposeChange(ctx, file, content, message, "umbral-agent")
	if err != nil {
		return toolsports.ConfigProposeResult{}, err
	}
	if a.providers != nil {
		_, _ = a.providers.Reload(ctx)
	}
	return toolsports.ConfigProposeResult{
		File:           file,
		BeforeRevision: before,
		AfterRevision:  after,
	}, nil
}
