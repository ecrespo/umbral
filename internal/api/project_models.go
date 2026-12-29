package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/ecrespo/umbral/internal/config"
)

// ProjectModelsGetParams are `config.project.get`'s parameters (§5.67, REQ-CFG-008).
type ProjectModelsGetParams struct {
	CWD string `json:"cwd"`
}

// ProjectModelsUpdateParams are `config.project.update`'s parameters (§5.67, REQ-CFG-008).
type ProjectModelsUpdateParams struct {
	CWD                    string                       `json:"cwd"`
	Scope                  string                       `json:"scope,omitempty" api:"optional"`
	Policy                 *string                      `json:"policy,omitempty" api:"optional"`
	Offline                *bool                        `json:"offline,omitempty" api:"optional"`
	MaxCostUSDPerThread    *float64                     `json:"max_cost_usd_per_thread,omitempty" api:"optional"`
	Classes                map[string][]string          `json:"classes,omitempty" api:"optional"`
	Roles                  map[string]map[string]string `json:"roles,omitempty" api:"optional"`
	DefaultModel           *string                      `json:"default_model,omitempty" api:"optional"`
	DefaultProfile         *string                      `json:"default_profile,omitempty" api:"optional"`
	DefaultSubagentProfile *string                      `json:"default_subagent_profile,omitempty" api:"optional"`
	Reset                  bool                         `json:"reset,omitempty" api:"optional"`
}

// ProjectModelsView is `config.project.get` and `config.project.update`'s answer (§5.67, REQ-CFG-008).
type ProjectModelsView struct {
	Root                   string                       `json:"root"`
	SourcePath             string                       `json:"source_path,omitempty" api:"optional"`
	HasOverride            bool                         `json:"has_override"`
	Policy                 string                       `json:"policy,omitempty" api:"optional"`
	Offline                *bool                        `json:"offline,omitempty" api:"optional"`
	MaxCostUSDPerThread    *float64                     `json:"max_cost_usd_per_thread,omitempty" api:"optional"`
	Classes                map[string][]string          `json:"classes,omitempty" api:"optional"`
	Roles                  map[string]map[string]string `json:"roles,omitempty" api:"optional"`
	DefaultModel           string                       `json:"default_model,omitempty" api:"optional"`
	DefaultProfile         string                       `json:"default_profile,omitempty" api:"optional"`
	DefaultSubagentProfile string                       `json:"default_subagent_profile,omitempty" api:"optional"`
	EffectiveModel         string                       `json:"effective_model,omitempty" api:"optional"`
}

func projectModelsViewFrom(root string, pr *config.ProjectModels) ProjectModelsView {
	view := ProjectModelsView{Root: root}
	if pr == nil || !pr.HasOverrides() {
		return view
	}
	view.Root = pr.Root
	view.SourcePath = pr.SourcePath
	view.HasOverride = true
	view.Policy = pr.Policy
	if pr.Offline != nil {
		v := *pr.Offline
		view.Offline = &v
	}
	if pr.MaxCostMicroUSD != nil {
		v := float64(*pr.MaxCostMicroUSD) / 1_000_000.0
		view.MaxCostUSDPerThread = &v
	}
	if len(pr.Classes) > 0 {
		view.Classes = make(map[string][]string, len(pr.Classes))
		for k, items := range pr.Classes {
			view.Classes[k] = append([]string(nil), items...)
		}
	}
	if len(pr.Roles) > 0 {
		view.Roles = make(map[string]map[string]string, len(pr.Roles))
		for prov, rm := range pr.Roles {
			cp := make(map[string]string, len(rm))
			for role, model := range rm {
				cp[role] = model
			}
			view.Roles[prov] = cp
		}
	}
	view.DefaultModel = pr.DefaultModel
	view.DefaultProfile = pr.DefaultProfile
	view.DefaultSubagentProfile = pr.DefaultSubagentProfile
	view.EffectiveModel = pr.EffectiveModel()
	return view
}

func handleConfigProjectGet(_ context.Context, c *conn, raw json.RawMessage) (any, error) {
	if _, err := settingsSvc(c); err != nil {
		return nil, err
	}
	var params ProjectModelsGetParams
	if err := decode(raw, &params, "config.project.get"); err != nil {
		return nil, err
	}
	cwd := strings.TrimSpace(params.CWD)
	if cwd == "" || strings.ContainsRune(cwd, 0) {
		return nil, fmt.Errorf("%w: cwd is required", errValidation)
	}
	root := config.ProjectModelsRoot(cwd)
	pr, err := config.LoadProjectModels(cwd)
	if err != nil {
		if errors.Is(err, config.ErrProjectModelsInvalid) {
			return nil, fmt.Errorf("%w: %w", errValidation, err)
		}
		return nil, err
	}
	return projectModelsViewFrom(root, pr), nil
}

func handleConfigProjectUpdate(_ context.Context, c *conn, raw json.RawMessage) (any, error) {
	if _, err := settingsSvc(c); err != nil {
		return nil, err
	}
	var params ProjectModelsUpdateParams
	if err := decode(raw, &params, "config.project.update"); err != nil {
		return nil, err
	}
	cwd := strings.TrimSpace(params.CWD)
	if cwd == "" || strings.ContainsRune(cwd, 0) {
		return nil, fmt.Errorf("%w: cwd is required", errValidation)
	}
	var local bool
	switch strings.ToLower(strings.TrimSpace(params.Scope)) {
	case "", "local":
		local = true
	case "project", "shared":
		local = false
	default:
		return nil, fmt.Errorf("%w: scope must be \"local\" or \"project\"", errValidation)
	}
	if params.Reset {
		if _, _, err := config.ResetProjectModels(cwd, local); err != nil {
			if errors.Is(err, config.ErrProjectModelsInvalid) {
				return nil, fmt.Errorf("%w: %w", errValidation, err)
			}
			return nil, err
		}
		root := config.ProjectModelsRoot(cwd)
		pr, err := config.LoadProjectModels(cwd)
		if err != nil {
			if errors.Is(err, config.ErrProjectModelsInvalid) {
				return nil, fmt.Errorf("%w: %w", errValidation, err)
			}
			return nil, err
		}
		return projectModelsViewFrom(root, pr), nil
	}

	var base config.ProjectModels
	if existing, err := config.LoadProjectModels(cwd); err == nil && existing != nil {
		base = *existing
		if existing.Classes != nil {
			base.Classes = make(map[string][]string, len(existing.Classes))
			for k, v := range existing.Classes {
				base.Classes[k] = append([]string(nil), v...)
			}
		}
		if existing.Roles != nil {
			base.Roles = make(map[string]map[string]string, len(existing.Roles))
			for p, rm := range existing.Roles {
				cp := make(map[string]string, len(rm))
				for r, m := range rm {
					cp[r] = m
				}
				base.Roles[p] = cp
			}
		}
	}
	if params.Policy != nil {
		base.Policy = strings.TrimSpace(*params.Policy)
	}
	if params.Offline != nil {
		v := *params.Offline
		base.Offline = &v
	}
	if params.MaxCostUSDPerThread != nil {
		if math.IsNaN(*params.MaxCostUSDPerThread) || math.IsInf(*params.MaxCostUSDPerThread, 0) || *params.MaxCostUSDPerThread < 0 {
			return nil, fmt.Errorf("%w: max_cost_usd_per_thread must be >= 0", errValidation)
		}
		micro := int64(math.Round(*params.MaxCostUSDPerThread * 1_000_000))
		base.MaxCostMicroUSD = &micro
	}
	if params.Classes != nil {
		if base.Classes == nil {
			base.Classes = make(map[string][]string, len(params.Classes))
		}
		for k, v := range params.Classes {
			if len(v) == 0 {
				delete(base.Classes, k)
				continue
			}
			base.Classes[k] = append([]string(nil), v...)
		}
	}
	if params.Roles != nil {
		if base.Roles == nil {
			base.Roles = make(map[string]map[string]string, len(params.Roles))
		}
		for prov, rm := range params.Roles {
			if len(rm) == 0 {
				delete(base.Roles, prov)
				continue
			}
			if base.Roles[prov] == nil {
				base.Roles[prov] = make(map[string]string, len(rm))
			}
			for r, m := range rm {
				if strings.TrimSpace(m) == "" {
					delete(base.Roles[prov], r)
					continue
				}
				base.Roles[prov][r] = strings.TrimSpace(m)
			}
		}
	}
	if params.DefaultModel != nil {
		base.DefaultModel = strings.TrimSpace(*params.DefaultModel)
	}
	if params.DefaultProfile != nil {
		base.DefaultProfile = strings.TrimSpace(*params.DefaultProfile)
	}
	if params.DefaultSubagentProfile != nil {
		base.DefaultSubagentProfile = strings.TrimSpace(*params.DefaultSubagentProfile)
	}

	if _, err := config.SaveProjectModels(cwd, local, base); err != nil {
		if errors.Is(err, config.ErrProjectModelsInvalid) {
			return nil, fmt.Errorf("%w: %w", errValidation, err)
		}
		return nil, err
	}
	root := config.ProjectModelsRoot(cwd)
	updated, err := config.LoadProjectModels(cwd)
	if err != nil {
		if errors.Is(err, config.ErrProjectModelsInvalid) {
			return nil, fmt.Errorf("%w: %w", errValidation, err)
		}
		return nil, err
	}
	return projectModelsViewFrom(root, updated), nil
}
