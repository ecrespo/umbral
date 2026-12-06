package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/configver"
	"github.com/ecrespo/umbral/internal/configver/adapters/gogit"
	"github.com/ecrespo/umbral/internal/security/adapters/rules"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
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
