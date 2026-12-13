package daemon

import (
	"context"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

var _ ports.SettingsClient = (*Daemon)(nil)

// SettingsGet calls `config.settings.get` (API §5.64).
func (d *Daemon) SettingsGet(ctx context.Context) (ports.FullConfigView, error) {
	var res ports.FullConfigView
	if err := d.current().Call(ctx, "config.settings.get", map[string]any{}, &res); err != nil {
		return ports.FullConfigView{}, err
	}
	return res, nil
}

// SettingsUpdate calls `config.settings.update` (API §5.64, `userOnly`).
func (d *Daemon) SettingsUpdate(ctx context.Context, settings *ports.SettingsPatch, models *ports.ModelsPatch, message string) (ports.SettingsUpdateResult, error) {
	params := map[string]any{}
	if settings != nil {
		params["settings"] = settings
	}
	if models != nil {
		params["models"] = models
	}
	if message != "" {
		params["message"] = message
	}
	var res ports.SettingsUpdateResult
	if err := d.current().Call(ctx, "config.settings.update", params, &res); err != nil {
		return ports.SettingsUpdateResult{}, err
	}
	return res, nil
}

// OnboardingComplete calls `config.onboarding.complete` (API §5.64, `userOnly`).
func (d *Daemon) OnboardingComplete(ctx context.Context, req ports.OnboardingCompleteRequest) (ports.OnboardingCompleteResult, error) {
	var res ports.OnboardingCompleteResult
	if err := d.current().Call(ctx, "config.onboarding.complete", req, &res); err != nil {
		return ports.OnboardingCompleteResult{}, err
	}
	return res, nil
}
