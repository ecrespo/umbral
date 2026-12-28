package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// ModelsFileName is the provider configuration beside config.toml (Tech Design §5.1,
// docs/ARCHITECTURE.md §7). It is a file of its own because it is the one a user edits most
// and shares least: it names their providers, never their keys.
const ModelsFileName = "models.toml"

// ModelsPath is the models file's full path.
func ModelsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ModelsFileName), nil
}

//go:embed models.schema.json
var modelsSchemaJSON []byte

// modelsSchema is compiled once; the document is part of the binary, so a failure here is a
// build defect and panics at init rather than at the first load.
var modelsSchema = func() *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(modelsSchemaJSON))
	if err != nil {
		panic(fmt.Sprintf("config: the embedded models schema is not JSON: %v", err))
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("models.json", doc); err != nil {
		panic(fmt.Sprintf("config: the embedded models schema: %v", err))
	}
	s, err := c.Compile("models.json")
	if err != nil {
		panic(fmt.Sprintf("config: the embedded models schema does not compile: %v", err))
	}
	return s
}()

// Models is models.toml, validated.
type Models struct {
	Router    Router
	Classes   map[string][]string
	Providers []Provider
	// Rejected are provider entries refused one by one, a plaintext key above all
	// (REQ-SEC-004). The rest of the file still loads: refusing a user's local Ollama
	// because they pasted a key into another entry would punish the wrong provider.
	Rejected []Rejection
}

// Router is the `[router]` table.
type Router struct {
	// Policy is local-first, cost or quality; local-first by default.
	Policy string
	// Offline restricts candidates to local providers (REQ-LLM-004).
	Offline bool
	// MaxCostMicroUSDPerThread is `max_cost_usd_per_thread` converted at the boundary, since
	// money is int64 micro-USD everywhere past it (Art. 6). Zero means no ceiling.
	MaxCostMicroUSDPerThread int64
	// BreakerFailures is `breaker_failures`: consecutive failed calls that open a provider's
	// circuit breaker (REQ-RTR-002), 1 to 100, 3 by default.
	BreakerFailures int
	// BreakerCooldownS is `breaker_cooldown`, in seconds: how long an open breaker skips its
	// provider before one probe, 1 to 3600, 60 by default.
	BreakerCooldownS int
}

// The defaults of REQ-RTR-002's breaker keys.
const (
	DefaultBreakerFailures  = 3
	DefaultBreakerCooldownS = 60
)

// Provider is one `[[providers]]` entry.
type Provider struct {
	ID         string
	Type       string
	BaseURL    string
	Credential CredentialRef
	OAuth      *OAuthConfig
	Options    map[string]any
	LibPath    string
	ModelsDir  string
	// MaxParallel is `max_parallel`: how many calls the router sends the provider at once,
	// the rest queued in arrival order (REQ-ORC-005). 0 is unset: one for a local provider,
	// no limit for a remote one.
	MaxParallel int
	// Roles is optional `[providers.roles]` mapping task roles (`plan`, `code`, `fast`) to
	// preferred models served by this provider (DD-045, REQ-LLM-013).
	Roles map[string]string
}

// OAuthConfig is the validated `[providers.oauth]` block (REQ-SEC-020). Secrets live only in
// the OS keyring: ClientSecret is a reference (never plaintext) and the resulting OAuth token
// bundle is stored under KeyringPath.
type OAuthConfig struct {
	Preset       string
	Flow         string
	ClientID     string
	ClientSecret CredentialRef
	AuthURL      string
	TokenURL     string
	DeviceURL    string
	Scopes       []string
	KeyringPath  string
}

// OAuth preset and flow constants.
const (
	OAuthPresetGoogle     = "google"
	OAuthPresetOpenRouter = "openrouter"
	OAuthPresetCustom     = "custom"

	OAuthFlowPKCE   = "pkce"
	OAuthFlowDevice = "device"
)

// DefaultProviderBaseURL returns the canonical API endpoint for native cloud providers when
// base_url is omitted in models.toml (REQ-LLM-010).
func DefaultProviderBaseURL(providerType string) string {
	switch providerType {
	case "anthropic":
		return "https://api.anthropic.com"
	case "openai":
		return "https://api.openai.com/v1"
	case "google":
		return "https://generativelanguage.googleapis.com"
	case "xai":
		return "https://api.x.ai/v1"
	default:
		return ""
	}
}

// CredentialKind is where a provider's key comes from.
type CredentialKind string

// The credential sources a models file may name. There is no "literal": a key written in
// the file is rejected (REQ-SEC-004).
const (
	CredentialNone    CredentialKind = "none"
	CredentialKeyring CredentialKind = "keyring"
	CredentialEnv     CredentialKind = "env"
	CredentialOAuth   CredentialKind = "oauth"
)

// CredentialRef is a reference to a secret, never the secret: the keyring path or the
// environment variable name.
type CredentialRef struct {
	Kind CredentialKind
	Ref  string
}

// String renders the reference as it is written, which is safe to log and to show.
func (c CredentialRef) String() string {
	if c.Kind == CredentialNone {
		return ""
	}
	return string(c.Kind) + ":" + c.Ref
}

// Rejection is one refused provider entry: which, which field, and why, never the value.
type Rejection struct {
	ProviderID string
	Field      string
	Issue      string
}

// envName is a POSIX environment variable name.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// LoadModels reads and validates the models file. An absent file is no providers. A file the
// schema refuses is ErrSettingsInvalid naming why; a provider carrying a plaintext key is
// left out and listed in Rejected.
func LoadModels(path string) (Models, error) {
	raw, err := ReadConfigFile(path, DefaultMaxConfigBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return DefaultModels(), nil
	}
	if err != nil {
		return DefaultModels(), fmt.Errorf("config: read %s: %w", path, err)
	}
	return parseModelsBytes(path, raw)
}

// DefaultModels returns an empty local-first models configuration.
func DefaultModels() Models {
	return Models{
		Router: Router{
			Policy: "local-first", BreakerFailures: DefaultBreakerFailures, BreakerCooldownS: DefaultBreakerCooldownS,
		},
		Classes: map[string][]string{},
	}
}

func parseModelsBytes(path string, raw []byte) (Models, error) {
	models := DefaultModels()

	var doc map[string]any
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return models, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
	}
	// Through JSON so the validator sees JSON's types rather than TOML's Go ones.
	asJSON, err := json.Marshal(doc)
	if err != nil {
		return models, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(asJSON))
	if err != nil {
		return models, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
	}
	if err := modelsSchema.Validate(instance); err != nil {
		return models, fmt.Errorf("%w: %s: %s", ErrSettingsInvalid, path, schemaMessage(err))
	}

	var file struct {
		Router struct {
			Policy              string  `toml:"policy"`
			Offline             bool    `toml:"offline"`
			MaxCostUSDPerThread float64 `toml:"max_cost_usd_per_thread"`
			BreakerFailures     int     `toml:"breaker_failures"`
			BreakerCooldown     int     `toml:"breaker_cooldown"`
		} `toml:"router"`
		Classes   map[string][]string `toml:"classes"`
		Providers []struct {
			ID        string         `toml:"id"`
			Type      string         `toml:"type"`
			BaseURL   string         `toml:"base_url"`
			APIKey    string         `toml:"api_key"`
			OAuth     *rawOAuth      `toml:"oauth"`
			Options   map[string]any `toml:"options"`
			LibPath   string         `toml:"lib_path"`
			ModelsDir string         `toml:"models_dir"`
			// MaxParallel is bounded by the schema, so 0 is only ever "absent".
			MaxParallel int               `toml:"max_parallel"`
			Roles       map[string]string `toml:"roles"`
		} `toml:"providers"`
	}
	if err := toml.Unmarshal(raw, &file); err != nil {
		return models, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
	}

	if file.Router.Policy != "" {
		models.Router.Policy = file.Router.Policy
	}
	models.Router.Offline = file.Router.Offline
	// The schema bounds both; zero is only ever "absent".
	if file.Router.BreakerFailures != 0 {
		models.Router.BreakerFailures = file.Router.BreakerFailures
	}
	if file.Router.BreakerCooldown != 0 {
		models.Router.BreakerCooldownS = file.Router.BreakerCooldown
	}
	models.Router.MaxCostMicroUSDPerThread = int64(math.Round(file.Router.MaxCostUSDPerThread * 1e6))
	// 0 means no cap, so a cap that rounds to 0 micro-USD would lift the limit it was meant to set.
	if file.Router.MaxCostUSDPerThread > 0 && models.Router.MaxCostMicroUSDPerThread == 0 {
		return models, fmt.Errorf("%w: %s: router.max_cost_usd_per_thread is under one micro-USD, which would mean no cap; write 0 for none",
			ErrSettingsInvalid, path)
	}
	for class, chain := range file.Classes {
		models.Classes[class] = chain
	}

	seen := map[string]bool{}
	for _, p := range file.Providers {
		if seen[p.ID] {
			return models, fmt.Errorf("%w: %s: two providers have the id %q", ErrSettingsInvalid, path, p.ID)
		}
		seen[p.ID] = true

		if p.APIKey != "" && p.OAuth != nil {
			return models, fmt.Errorf("%w: %s: provider %q sets both api_key and [providers.oauth]; choose one",
				ErrSettingsInvalid, path, p.ID)
		}

		var (
			cred      CredentialRef
			oauthCfg  *OAuthConfig
			rejection *Rejection
		)
		if p.OAuth != nil {
			oauthCfg, cred, rejection, err = parseOAuthConfig(p.ID, p.OAuth)
			if err != nil {
				return models, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
			}
		} else {
			cred, rejection, err = parseCredential(p.ID, "api_key", p.APIKey)
			if err != nil {
				return models, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
			}
		}
		if rejection == nil {
			rejection = secretOption(p.ID, p.Options)
		}
		if rejection != nil {
			models.Rejected = append(models.Rejected, *rejection)
			continue
		}
		baseURL := p.BaseURL
		if baseURL == "" {
			baseURL = DefaultProviderBaseURL(p.Type)
		}
		var roles map[string]string
		if len(p.Roles) > 0 {
			roles = make(map[string]string, len(p.Roles))
			for k, v := range p.Roles {
				if mv := strings.TrimSpace(v); mv != "" {
					roles[k] = mv
				}
			}
		}
		models.Providers = append(models.Providers, Provider{
			ID: p.ID, Type: p.Type, BaseURL: baseURL, Credential: cred, OAuth: oauthCfg,
			Options: p.Options, LibPath: p.LibPath, ModelsDir: p.ModelsDir, MaxParallel: p.MaxParallel,
			Roles: roles,
		})
	}
	return models, nil
}

type rawOAuth struct {
	Preset       string   `toml:"preset"`
	Flow         string   `toml:"flow"`
	ClientID     string   `toml:"client_id"`
	ClientSecret string   `toml:"client_secret"`
	AuthURL      string   `toml:"auth_url"`
	TokenURL     string   `toml:"token_url"`
	DeviceURL    string   `toml:"device_url"`
	Scopes       []string `toml:"scopes"`
	KeyringPath  string   `toml:"keyring_path"`
}

func parseOAuthConfig(providerID string, raw *rawOAuth) (*OAuthConfig, CredentialRef, *Rejection, error) {
	preset := raw.Preset
	if preset == "" {
		preset = OAuthPresetCustom
	}
	flow := raw.Flow
	if flow == "" {
		flow = OAuthFlowPKCE
	}
	secretRef, rej, err := parseCredential(providerID, "oauth.client_secret", raw.ClientSecret)
	if err != nil {
		return nil, CredentialRef{}, nil, err
	}
	if rej != nil {
		return nil, CredentialRef{}, rej, nil
	}

	cfg := &OAuthConfig{
		Preset:       preset,
		Flow:         flow,
		ClientID:     raw.ClientID,
		ClientSecret: secretRef,
		AuthURL:      raw.AuthURL,
		TokenURL:     raw.TokenURL,
		DeviceURL:    raw.DeviceURL,
		Scopes:       append([]string(nil), raw.Scopes...),
		KeyringPath:  raw.KeyringPath,
	}

	switch preset {
	case OAuthPresetGoogle:
		if cfg.ClientID == "" {
			return nil, CredentialRef{}, nil, fmt.Errorf("provider %q: oauth preset %q requires client_id", providerID, preset)
		}
		if cfg.AuthURL == "" {
			cfg.AuthURL = "https://accounts.google.com/o/oauth2/v2/auth"
		}
		if cfg.TokenURL == "" {
			cfg.TokenURL = "https://oauth2.googleapis.com/token"
		}
		if len(cfg.Scopes) == 0 {
			cfg.Scopes = []string{"https://www.googleapis.com/auth/generative-language.retriever"}
		}
	case OAuthPresetOpenRouter:
		if cfg.Flow != OAuthFlowPKCE {
			return nil, CredentialRef{}, nil, fmt.Errorf("provider %q: openrouter oauth supports only flow = %q", providerID, OAuthFlowPKCE)
		}
		if cfg.AuthURL == "" {
			cfg.AuthURL = "https://openrouter.ai/auth"
		}
		if cfg.TokenURL == "" {
			cfg.TokenURL = "https://openrouter.ai/api/v1/auth/keys"
		}
	case OAuthPresetCustom:
		if cfg.ClientID == "" {
			return nil, CredentialRef{}, nil, fmt.Errorf("provider %q: custom oauth requires client_id", providerID)
		}
		if cfg.TokenURL == "" {
			return nil, CredentialRef{}, nil, fmt.Errorf("provider %q: custom oauth requires token_url", providerID)
		}
		if cfg.Flow == OAuthFlowDevice {
			if cfg.DeviceURL == "" {
				return nil, CredentialRef{}, nil, fmt.Errorf("provider %q: custom oauth device flow requires device_url", providerID)
			}
		} else if cfg.AuthURL == "" {
			return nil, CredentialRef{}, nil, fmt.Errorf("provider %q: custom oauth pkce flow requires auth_url", providerID)
		}
	}

	if cfg.KeyringPath == "" {
		cfg.KeyringPath = "umbral/oauth/" + providerID
	}
	if strings.ContainsAny(cfg.KeyringPath, " \t\n") {
		return nil, CredentialRef{}, nil, fmt.Errorf("provider %q: oauth.keyring_path must not contain whitespace", providerID)
	}
	return cfg, CredentialRef{Kind: CredentialOAuth, Ref: cfg.KeyringPath}, nil, nil
}

// parseCredential reads an api_key or oauth.client_secret. A reference is parsed; a malformed
// reference is an error (the user meant a reference and mistyped it) that names the provider
// and the field but not the value, which may be the key itself pasted after the prefix;
// anything else is a key in the clear, which rejects the entry and names what to write
// instead, without repeating the value.
func parseCredential(providerID, field, value string) (CredentialRef, *Rejection, error) {
	switch {
	case value == "":
		return CredentialRef{Kind: CredentialNone}, nil, nil
	case strings.HasPrefix(value, "keyring:"):
		ref := strings.TrimPrefix(value, "keyring:")
		if strings.TrimSpace(ref) == "" || strings.ContainsAny(ref, " \t\n") {
			return CredentialRef{}, nil, fmt.Errorf("provider %q: %s is not a keyring path; write keyring:<service>/<account>",
				providerID, field)
		}
		return CredentialRef{Kind: CredentialKeyring, Ref: ref}, nil, nil
	case strings.HasPrefix(value, "env:"):
		ref := strings.TrimPrefix(value, "env:")
		if !envName.MatchString(ref) {
			return CredentialRef{}, nil, fmt.Errorf("provider %q: %s is not an environment variable name; write env:<VAR>",
				providerID, field)
		}
		return CredentialRef{Kind: CredentialEnv, Ref: ref}, nil, nil
	default:
		return CredentialRef{}, &Rejection{
			ProviderID: providerID,
			Field:      field,
			Issue: "holds a key in plaintext; store it in the keyring and write " +
				field + ` = "keyring:<path>"`,
		}, nil
	}
}

// secretWords mark an option key that names a credential. api_key is the one place a
// credential goes, so a key like these under [providers.options] is a secret written where
// the plaintext check does not look, and is refused the same way (REQ-SEC-004).
var secretWords = []string{"key", "token", "secret", "password", "passwd", "auth", "credential", "bearer"}

// secretOption refuses the entry when an option's name says it holds a credential; like
// parseCredential it names the field and never the value. Options are provider tuning
// (num_ctx, keep_alive); nothing in them is sent as a header.
func secretOption(providerID string, options map[string]any) *Rejection {
	names := make([]string, 0, len(options))
	for name := range options {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		lower := strings.ToLower(name)
		for _, word := range secretWords {
			if strings.Contains(lower, word) {
				return &Rejection{
					ProviderID: providerID,
					Field:      "options." + name,
					Issue: "looks like a credential; options never carry one: store it in the keyring and write " +
						`api_key = "keyring:<path>"`,
				}
			}
		}
	}
	return nil
}

// englishPrinter renders validation messages; the validator requires one.
var englishPrinter = message.NewPrinter(language.English)

// schemaMessage flattens a validation error into one line that names each failing location.
func schemaMessage(err error) string {
	var verr *jsonschema.ValidationError
	if !errors.As(err, &verr) {
		return err.Error()
	}
	var lines []string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			lines = append(lines, "/"+strings.Join(e.InstanceLocation, "/")+": "+e.ErrorKind.LocalizedString(englishPrinter))
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(verr)
	sort.Strings(lines)
	return strings.Join(lines, "; ")
}
