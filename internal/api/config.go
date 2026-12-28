package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ConfigService is the daemon's configuration as `config.get` and `config.reload` see it
// (API Spec §5.28). The composition root implements it, which is how api avoids importing
// the configuration and the keyring it reports on.
type ConfigService interface {
	Get(ctx context.Context) (ConfigView, error)
	// Reload validates both files before applying anything. Entries it refuses are a
	// ConfigInvalidError with one detail each, and nothing changes (REQ-SEC-004).
	Reload(ctx context.Context) (ConfigView, error)
}

// ConfigView is `config.get`'s and `config.reload`'s result. Credentials appear as the
// reference the file writes (`keyring:<path>`, `env:<VAR>`), never as a value.
type ConfigView struct {
	Settings  ConfigSettings    `json:"settings"`
	Providers []ConfigProvider  `json:"providers"`
	Rejected  []ConfigRejection `json:"rejected"`
}

// ConfigSettings are config.toml's keys as the daemon runs with them.
type ConfigSettings struct {
	PaneHistory     bool  `json:"pane_history"`
	MaxMessageBytes int64 `json:"max_message_bytes"`
	AllowEnv        bool  `json:"allow_env"`
	// OTelEndpoint is `[otel] endpoint`, absent when nothing is exported (REQ-OBS-003).
	OTelEndpoint string `json:"otel_endpoint,omitempty"`
}

// ConfigProvider is one provider of models.toml and its state.
type ConfigProvider struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	BaseURL    string            `json:"base_url" api:"optional"`
	Credential string            `json:"credential" api:"optional"`
	Health     string            `json:"health"`
	Reason     string            `json:"reason,omitempty"`
	Roles      map[string]string `json:"roles,omitempty" api:"optional"`
}

// ConfigRejection is a provider entry refused at start, which the daemon runs without.
type ConfigRejection struct {
	ProviderID string `json:"provider_id"`
	Field      string `json:"field"`
	Issue      string `json:"issue"`
}

// ConfigInvalidError reports configuration the daemon refuses, naming each rejected entry.
func ConfigInvalidError(message string, details ...ErrorField) error {
	return &apiError{err: ErrConfigInvalid, message: message, details: details}
}

func handleConfigGet(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	svc := c.server.cfg.Configuration
	if svc == nil {
		return nil, fmt.Errorf("%w: config.get", ErrNotImplemented)
	}
	view, err := svc.Get(ctx)
	return normalizeView(view), err
}

func handleConfigReload(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	svc := c.server.cfg.Configuration
	if svc == nil {
		return nil, fmt.Errorf("%w: config.reload", ErrNotImplemented)
	}
	view, err := svc.Reload(ctx)
	if err != nil {
		return nil, err
	}
	return normalizeView(view), nil
}

// normalizeView turns nil lists into empty ones: a client ranges over them.
func normalizeView(v ConfigView) ConfigView {
	if v.Providers == nil {
		v.Providers = []ConfigProvider{}
	}
	if v.Rejected == nil {
		v.Rejected = []ConfigRejection{}
	}
	return v
}

// configWired is config.*'s `available`.
func configWired(cfg Config) bool { return cfg.Configuration != nil }

// ConfigVersioningService serves strictly local Git configuration versioning RPCs:
// `config.history`, `config.diff`, `config.snapshot`, and `config.rollback` (API Spec §5.54,
// REQ-CFG-001, REQ-CFG-002).
type ConfigVersioningService interface {
	History(ctx context.Context, limit int) ([]ConfigRevision, error)
	Diff(ctx context.Context, from, to string) (ConfigDiffResult, error)
	Snapshot(ctx context.Context, message string) (ConfigSnapshotResult, error)
	Rollback(ctx context.Context, revision string) (ConfigRollbackResult, error)
}

// ConfigRevision describes one local configuration commit.
type ConfigRevision struct {
	Hash        string   `json:"hash"`
	ShortHash   string   `json:"short_hash"`
	Message     string   `json:"message"`
	Author      string   `json:"author"`
	TimestampMs int64    `json:"timestamp_ms"`
	Files       []string `json:"files"`
}

// ConfigHistoryParams are `config.history`'s parameters.
type ConfigHistoryParams struct {
	Limit int `json:"limit,omitempty" api:"optional"`
}

// ConfigHistoryResult is `config.history`'s result.
type ConfigHistoryResult struct {
	Revisions []ConfigRevision `json:"revisions"`
}

// ConfigDiffParams are `config.diff`'s parameters.
type ConfigDiffParams struct {
	From string `json:"from,omitempty" api:"optional"`
	To   string `json:"to,omitempty" api:"optional"`
}

// ConfigDiffResult is `config.diff`'s result.
type ConfigDiffResult struct {
	From string `json:"from"`
	To   string `json:"to"`
	Diff string `json:"diff"`
}

// ConfigSnapshotParams are `config.snapshot`'s parameters.
type ConfigSnapshotParams struct {
	Message string `json:"message,omitempty" api:"optional"`
}

// ConfigSnapshotResult is `config.snapshot`'s result.
type ConfigSnapshotResult struct {
	Revision ConfigRevision `json:"revision"`
	Created  bool           `json:"created"`
}

// ConfigRollbackParams are `config.rollback`'s parameters.
type ConfigRollbackParams struct {
	Revision string `json:"revision"`
}

// ConfigRollbackResult is `config.rollback`'s result.
type ConfigRollbackResult struct {
	Revision     ConfigRevision `json:"revision"`
	RolledBackTo string         `json:"rolled_back_to"`
	Config       ConfigView     `json:"config"`
}

func configVerWired(cfg Config) bool { return cfg.ConfigVersioning != nil }

func handleConfigHistory(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.ConfigVersioning
	if svc == nil {
		return nil, fmt.Errorf("%w: config.history", ErrNotImplemented)
	}
	var params ConfigHistoryParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, ValidationError("config.history parameters are not an object")
		}
	}
	if params.Limit < 0 || params.Limit > 200 {
		return nil, ValidationError("limit must be between 1 and 200", ErrorField{Field: "limit", Issue: "want 1..200"})
	}
	revs, err := svc.History(ctx, params.Limit)
	if err != nil {
		return nil, err
	}
	if revs == nil {
		revs = []ConfigRevision{}
	}
	for i := range revs {
		if revs[i].Files == nil {
			revs[i].Files = []string{}
		}
	}
	return ConfigHistoryResult{Revisions: revs}, nil
}

func handleConfigDiff(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.ConfigVersioning
	if svc == nil {
		return nil, fmt.Errorf("%w: config.diff", ErrNotImplemented)
	}
	var params ConfigDiffParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, ValidationError("config.diff parameters are not an object")
		}
	}
	return svc.Diff(ctx, strings.TrimSpace(params.From), strings.TrimSpace(params.To))
}

func handleConfigSnapshot(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.ConfigVersioning
	if svc == nil {
		return nil, fmt.Errorf("%w: config.snapshot", ErrNotImplemented)
	}
	var params ConfigSnapshotParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, ValidationError("config.snapshot parameters are not an object")
		}
	}
	res, err := svc.Snapshot(ctx, strings.TrimSpace(params.Message))
	if err != nil {
		return nil, err
	}
	if res.Revision.Files == nil {
		res.Revision.Files = []string{}
	}
	return res, nil
}

func handleConfigRollback(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc := c.server.cfg.ConfigVersioning
	if svc == nil {
		return nil, fmt.Errorf("%w: config.rollback", ErrNotImplemented)
	}
	var params ConfigRollbackParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("config.rollback parameters are not an object")
	}
	rev := strings.TrimSpace(params.Revision)
	if rev == "" {
		return nil, ValidationError("revision is required", ErrorField{Field: "revision", Issue: "required"})
	}
	res, err := svc.Rollback(ctx, rev)
	if err != nil {
		return nil, err
	}
	if res.Revision.Files == nil {
		res.Revision.Files = []string{}
	}
	res.Config = normalizeView(res.Config)
	return res, nil
}
