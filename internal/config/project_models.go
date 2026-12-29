package config

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
)

const (
	projectDirName                   = ".umbral"
	projectModelsFile                = "models.toml"
	projectModelsLocalFile           = "models.local.toml"
	maxProjectModelsBytes            = 64 * 1024
	projectClassPlan                 = "plan"
	projectClassCode                 = "code"
	projectClassFast                 = "fast"
	projectClassEmbed                = "embed"
	projectKeyDefaultProfile         = "default_profile"
	projectKeyDefaultSubagentProfile = "default_subagent_profile"
)

// ErrProjectModelsInvalid is returned when a repository's `.umbral/models(.local).toml`
// violates schema, security (credentials/endpoints), or symlink-containment rules (REQ-CFG-008).
var ErrProjectModelsInvalid = errors.New("config: invalid project models configuration")

var (
	allowedProjectPolicies = map[string]bool{
		"local-first": true,
		"cost":        true,
		"quality":     true,
	}
	allowedProjectClasses = map[string]bool{
		projectClassPlan:  true,
		projectClassCode:  true,
		projectClassFast:  true,
		projectClassEmbed: true,
	}
	allowedProjectRoles = map[string]bool{
		projectClassPlan: true,
		projectClassCode: true,
		projectClassFast: true,
	}
	forbiddenProjectKeys = map[string]bool{
		"api_key":           true,
		"api_key_ref":       true,
		"apikey":            true,
		"token":             true,
		"access_token":      true,
		"refresh_token":     true,
		"secret":            true,
		"client_secret":     true,
		"client_secret_ref": true,
		"password":          true,
		"base_url":          true,
		"endpoint":          true,
		"oauth":             true,
		"providers":         true,
		"lib_path":          true,
		"models_dir":        true,
		"command":           true,
		"env":               true,
	}
)

// ProjectModels aliases llmdomain.ProjectRouting so callers that already depend on
// internal/config (such as internal/api) do not need a direct import of llmgw/domain.
type ProjectModels = llmdomain.ProjectRouting

// ProjectModelsRoot resolves cwd to the nearest enclosing git repository root (or cleaned
// absolute cwd when outside a git repo).
func ProjectModelsRoot(cwd string) string {
	raw := strings.TrimSpace(cwd)
	if raw == "" {
		return ""
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	cur := filepath.Clean(abs)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		cur = parent
	}
}

// LoadProjectModels reads and merges `<root>/.umbral/models.toml` (shared) and
// `<root>/.umbral/models.local.toml` (personal override, highest precedence) for cwd
// (DD-047, REQ-CFG-008). Returns (nil, nil) when neither file exists.
func LoadProjectModels(cwd string) (*llmdomain.ProjectRouting, error) {
	root := ProjectModelsRoot(cwd)
	if root == "" {
		return nil, nil
	}
	sharedPath := filepath.Join(root, projectDirName, projectModelsFile)
	localPath := filepath.Join(root, projectDirName, projectModelsLocalFile)

	shared, hasShared, err := loadOneProjectModelsFile(root, sharedPath)
	if err != nil {
		return nil, err
	}
	local, hasLocal, err := loadOneProjectModelsFile(root, localPath)
	if err != nil {
		return nil, err
	}
	if !hasShared && !hasLocal {
		return nil, nil
	}
	merged := &llmdomain.ProjectRouting{Root: root}
	if hasShared {
		mergeProjectRouting(merged, shared)
		merged.SourcePath = sharedPath
	}
	if hasLocal {
		mergeProjectRouting(merged, local)
		merged.SourcePath = localPath
	}
	return merged, nil
}

// SaveProjectModels validates and atomically writes `<root>/.umbral/models.local.toml`
// (when local=true, mode 0600) or `<root>/.umbral/models.toml` (when local=false, mode 0644)
// without touching global `~/.config/umbral/models.toml` (DD-047, REQ-CFG-008).
func SaveProjectModels(cwd string, local bool, pr llmdomain.ProjectRouting) (string, error) {
	root := ProjectModelsRoot(cwd)
	if root == "" {
		return "", fmt.Errorf("%w: cwd is required", ErrProjectModelsInvalid)
	}
	if err := validateProjectRouting(&pr); err != nil {
		return "", err
	}
	dir := filepath.Join(root, projectDirName)
	if err := ensureInsideRoot(root, dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("config: create %s: %w", dir, err)
	}
	name := projectModelsFile
	mode := os.FileMode(0o644)
	if local {
		name = projectModelsLocalFile
		mode = 0o600
	}
	target := filepath.Join(dir, name)
	if err := ensureInsideRoot(root, target); err != nil {
		return "", err
	}
	body := renderProjectModelsTOML(&pr)
	if _, err := parseProjectModelsBytes(target, []byte(body)); err != nil {
		return "", err
	}
	if err := writeAtomically(target, body, mode); err != nil {
		return "", err
	}
	return target, nil
}

// ResetProjectModels removes `<root>/.umbral/models.local.toml` (when local=true) or
// `<root>/.umbral/models.toml` (when local=false) if present.
func ResetProjectModels(cwd string, local bool) (string, bool, error) {
	root := ProjectModelsRoot(cwd)
	if root == "" {
		return "", false, fmt.Errorf("%w: cwd is required", ErrProjectModelsInvalid)
	}
	name := projectModelsFile
	if local {
		name = projectModelsLocalFile
	}
	target := filepath.Join(root, projectDirName, name)
	if err := ensureInsideRoot(root, target); err != nil {
		return target, false, err
	}
	if err := os.Remove(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return target, false, nil
		}
		return target, false, err
	}
	return target, true, nil
}

func loadOneProjectModelsFile(root, path string) (*llmdomain.ProjectRouting, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if err := ensureInsideRoot(root, path); err != nil {
			return nil, false, err
		}
	}
	if err := ensureInsideRoot(root, path); err != nil {
		return nil, false, err
	}
	f, err := os.Open(path) // #nosec G304 -- path is verified inside project root
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxProjectModelsBytes+1))
	if err != nil {
		return nil, false, err
	}
	if len(raw) > maxProjectModelsBytes {
		return nil, false, fmt.Errorf("%w: %s exceeds %d bytes", ErrProjectModelsInvalid, path, maxProjectModelsBytes)
	}
	pr, err := parseProjectModelsBytes(path, raw)
	if err != nil {
		return nil, false, err
	}
	pr.Root = root
	pr.SourcePath = path
	return pr, true, nil
}

func ensureInsideRoot(root, target string) error {
	cleanRoot := filepath.Clean(root)
	if realRoot, err := filepath.EvalSymlinks(cleanRoot); err == nil {
		cleanRoot = realRoot
	}
	// Resolve existing prefix of target to catch symlinks escaping the repository root.
	check := filepath.Clean(target)
	for {
		if realCheck, err := filepath.EvalSymlinks(check); err == nil {
			rel, rerr := filepath.Rel(cleanRoot, realCheck)
			if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return fmt.Errorf("%w: %s escapes project root %s", ErrProjectModelsInvalid, target, cleanRoot)
			}
			return nil
		}
		parent := filepath.Dir(check)
		if parent == check {
			return fmt.Errorf("%w: %s escapes project root %s", ErrProjectModelsInvalid, target, cleanRoot)
		}
		check = parent
	}
}

func parseProjectModelsBytes(path string, raw []byte) (*llmdomain.ProjectRouting, error) {
	var doc map[string]any
	if err := toml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrProjectModelsInvalid, path, err)
	}
	if err := rejectForbiddenProjectKeys(path, doc); err != nil {
		return nil, err
	}
	pr := &llmdomain.ProjectRouting{}
	for secName, secVal := range doc {
		switch secName {
		case "router":
			tbl, ok := secVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%w: %s: [router] must be a table", ErrProjectModelsInvalid, path)
			}
			for k, v := range tbl {
				switch k {
				case "policy":
					s, ok := v.(string)
					if !ok {
						return nil, fmt.Errorf("%w: %s: router.policy must be a string", ErrProjectModelsInvalid, path)
					}
					pr.Policy = strings.TrimSpace(s)
				case "offline":
					b, ok := v.(bool)
					if !ok {
						return nil, fmt.Errorf("%w: %s: router.offline must be a boolean", ErrProjectModelsInvalid, path)
					}
					pr.Offline = &b
				case "max_cost_usd_per_thread":
					f, err := asFloat64(v)
					if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
						return nil, fmt.Errorf("%w: %s: router.max_cost_usd_per_thread must be >= 0", ErrProjectModelsInvalid, path)
					}
					micro := int64(math.Round(f * 1_000_000))
					pr.MaxCostMicroUSD = &micro
				default:
					return nil, fmt.Errorf("%w: %s: unknown key router.%s", ErrProjectModelsInvalid, path, k)
				}
			}
		case "classes":
			tbl, ok := secVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%w: %s: [classes] must be a table", ErrProjectModelsInvalid, path)
			}
			pr.Classes = make(map[string][]string, len(tbl))
			for cls, v := range tbl {
				if !allowedProjectClasses[cls] {
					return nil, fmt.Errorf("%w: %s: unknown class %q (want plan, code, fast, embed)", ErrProjectModelsInvalid, path, cls)
				}
				arr, ok := v.([]any)
				if !ok {
					return nil, fmt.Errorf("%w: %s: classes.%s must be an array of provider/model strings", ErrProjectModelsInvalid, path, cls)
				}
				items := make([]string, 0, len(arr))
				for _, el := range arr {
					s, ok := el.(string)
					if !ok || strings.TrimSpace(s) == "" {
						return nil, fmt.Errorf("%w: %s: classes.%s entries must be non-empty strings", ErrProjectModelsInvalid, path, cls)
					}
					items = append(items, strings.TrimSpace(s))
				}
				pr.Classes[cls] = items
			}
		case "defaults", "agents":
			tbl, ok := secVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%w: %s: [%s] must be a table", ErrProjectModelsInvalid, path, secName)
			}
			for k, v := range tbl {
				s, ok := v.(string)
				if !ok {
					return nil, fmt.Errorf("%w: %s: %s.%s must be a string", ErrProjectModelsInvalid, path, secName, k)
				}
				s = strings.TrimSpace(s)
				switch k {
				case "model", "default_model":
					pr.DefaultModel = s
				case "profile", projectKeyDefaultProfile:
					pr.DefaultProfile = s
				case "subagent_profile", projectKeyDefaultSubagentProfile:
					pr.DefaultSubagentProfile = s
				default:
					return nil, fmt.Errorf("%w: %s: unknown key %s.%s", ErrProjectModelsInvalid, path, secName, k)
				}
			}
		case "roles":
			tbl, ok := secVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%w: %s: [roles] must be a table of provider tables", ErrProjectModelsInvalid, path)
			}
			pr.Roles = make(map[string]map[string]string, len(tbl))
			for provID, rv := range tbl {
				rtbl, ok := rv.(map[string]any)
				if !ok {
					return nil, fmt.Errorf("%w: %s: [roles.%s] must be a table", ErrProjectModelsInvalid, path, provID)
				}
				rm := make(map[string]string, len(rtbl))
				for role, mv := range rtbl {
					if !allowedProjectRoles[role] {
						return nil, fmt.Errorf("%w: %s: unknown role roles.%s.%s (want plan, code, fast)", ErrProjectModelsInvalid, path, provID, role)
					}
					s, ok := mv.(string)
					if !ok || strings.TrimSpace(s) == "" {
						return nil, fmt.Errorf("%w: %s: roles.%s.%s must be a non-empty string", ErrProjectModelsInvalid, path, provID, role)
					}
					rm[role] = strings.TrimSpace(s)
				}
				pr.Roles[strings.TrimSpace(provID)] = rm
			}
		default:
			return nil, fmt.Errorf("%w: %s: unsupported section [%s] (allowed: router, classes, defaults, roles)", ErrProjectModelsInvalid, path, secName)
		}
	}
	if err := validateProjectRouting(pr); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrProjectModelsInvalid, path, err)
	}
	return pr, nil
}

func rejectForbiddenProjectKeys(path string, v any) error {
	switch m := v.(type) {
	case map[string]any:
		for k, val := range m {
			if forbiddenProjectKeys[strings.ToLower(strings.TrimSpace(k))] {
				return fmt.Errorf("%w: %s: key %q is forbidden in project models config (Art. 4: credentials and endpoints belong exclusively in global ~/.config/umbral/models.toml)", ErrProjectModelsInvalid, path, k)
			}
			if err := rejectForbiddenProjectKeys(path, val); err != nil {
				return err
			}
		}
	case []any:
		for _, el := range m {
			if err := rejectForbiddenProjectKeys(path, el); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateProjectRouting(pr *llmdomain.ProjectRouting) error {
	if pr == nil {
		return nil
	}
	if pr.Policy != "" && !allowedProjectPolicies[pr.Policy] {
		return fmt.Errorf("%w: invalid router.policy %q (want local-first, cost, or quality)", ErrProjectModelsInvalid, pr.Policy)
	}
	if pr.MaxCostMicroUSD != nil && *pr.MaxCostMicroUSD < 0 {
		return fmt.Errorf("%w: max_cost_usd_per_thread must be >= 0", ErrProjectModelsInvalid)
	}
	if pr.DefaultModel != "" && !strings.Contains(pr.DefaultModel, "/") {
		return fmt.Errorf("%w: defaults.model %q must be qualified as <provider>/<model>", ErrProjectModelsInvalid, pr.DefaultModel)
	}
	for cls, items := range pr.Classes {
		if !allowedProjectClasses[cls] {
			return fmt.Errorf("%w: unknown class %q", ErrProjectModelsInvalid, cls)
		}
		for _, item := range items {
			if !strings.Contains(item, "/") {
				return fmt.Errorf("%w: classes.%s entry %q must be qualified as <provider>/<model>", ErrProjectModelsInvalid, cls, item)
			}
		}
	}
	for provID, rm := range pr.Roles {
		if strings.TrimSpace(provID) == "" {
			return fmt.Errorf("%w: empty provider id in [roles]", ErrProjectModelsInvalid)
		}
		for role, m := range rm {
			if !allowedProjectRoles[role] {
				return fmt.Errorf("%w: unknown role %q", ErrProjectModelsInvalid, role)
			}
			if strings.TrimSpace(m) == "" {
				return fmt.Errorf("%w: empty model for roles.%s.%s", ErrProjectModelsInvalid, provID, role)
			}
		}
	}
	return nil
}

func mergeProjectRouting(dst, src *llmdomain.ProjectRouting) {
	if src == nil {
		return
	}
	if src.Policy != "" {
		dst.Policy = src.Policy
	}
	if src.Offline != nil {
		v := *src.Offline
		dst.Offline = &v
	}
	if src.MaxCostMicroUSD != nil {
		v := *src.MaxCostMicroUSD
		dst.MaxCostMicroUSD = &v
	}
	if len(src.Classes) > 0 {
		if dst.Classes == nil {
			dst.Classes = make(map[string][]string, len(src.Classes))
		}
		for cls, items := range src.Classes {
			dst.Classes[cls] = append([]string(nil), items...)
		}
	}
	if len(src.Roles) > 0 {
		if dst.Roles == nil {
			dst.Roles = make(map[string]map[string]string, len(src.Roles))
		}
		for prov, rm := range src.Roles {
			if dst.Roles[prov] == nil {
				dst.Roles[prov] = make(map[string]string, len(rm))
			}
			for role, m := range rm {
				dst.Roles[prov][role] = m
			}
		}
	}
	if src.DefaultModel != "" {
		dst.DefaultModel = src.DefaultModel
	}
	if src.DefaultProfile != "" {
		dst.DefaultProfile = src.DefaultProfile
	}
	if src.DefaultSubagentProfile != "" {
		dst.DefaultSubagentProfile = src.DefaultSubagentProfile
	}
}

func renderProjectModelsTOML(pr *llmdomain.ProjectRouting) string {
	var b strings.Builder
	b.WriteString("# Project-scoped Umbral model routing (DD-047, REQ-CFG-008).\n")
	b.WriteString("# Credentials and base URLs remain exclusively in ~/.config/umbral/models.toml.\n")

	if pr.Policy != "" || pr.Offline != nil || pr.MaxCostMicroUSD != nil {
		b.WriteString("\n[router]\n")
		if pr.Policy != "" {
			fmt.Fprintf(&b, "policy = %s\n", strconv.Quote(pr.Policy))
		}
		if pr.Offline != nil {
			fmt.Fprintf(&b, "offline = %t\n", *pr.Offline)
		}
		if pr.MaxCostMicroUSD != nil {
			usd := float64(*pr.MaxCostMicroUSD) / 1_000_000.0
			fmt.Fprintf(&b, "max_cost_usd_per_thread = %s\n", strconv.FormatFloat(usd, 'f', -1, 64))
		}
	}

	if len(pr.Classes) > 0 {
		b.WriteString("\n[classes]\n")
		for _, cls := range []string{projectClassPlan, projectClassCode, projectClassFast, projectClassEmbed} {
			items, ok := pr.Classes[cls]
			if !ok {
				continue
			}
			quoted := make([]string, 0, len(items))
			for _, it := range items {
				quoted = append(quoted, strconv.Quote(it))
			}
			fmt.Fprintf(&b, "%s = [%s]\n", cls, strings.Join(quoted, ", "))
		}
	}

	if pr.DefaultModel != "" || pr.DefaultProfile != "" || pr.DefaultSubagentProfile != "" {
		b.WriteString("\n[defaults]\n")
		if pr.DefaultModel != "" {
			fmt.Fprintf(&b, "model = %s\n", strconv.Quote(pr.DefaultModel))
		}
		if pr.DefaultProfile != "" {
			fmt.Fprintf(&b, "profile = %s\n", strconv.Quote(pr.DefaultProfile))
		}
		if pr.DefaultSubagentProfile != "" {
			fmt.Fprintf(&b, "subagent_profile = %s\n", strconv.Quote(pr.DefaultSubagentProfile))
		}
	}

	if len(pr.Roles) > 0 {
		provs := make([]string, 0, len(pr.Roles))
		for p := range pr.Roles {
			provs = append(provs, p)
		}
		sort.Strings(provs)
		for _, p := range provs {
			rm := pr.Roles[p]
			if len(rm) == 0 {
				continue
			}
			fmt.Fprintf(&b, "\n[roles.%s]\n", p)
			for _, role := range []string{projectClassPlan, projectClassCode, projectClassFast} {
				if m := strings.TrimSpace(rm[role]); m != "" {
					fmt.Fprintf(&b, "%s = %s\n", role, strconv.Quote(m))
				}
			}
		}
	}
	return b.String()
}

func asFloat64(v any) (float64, error) {
	switch n := v.(type) {
	case float64:
		return n, nil
	case int64:
		return float64(n), nil
	case int:
		return float64(n), nil
	default:
		return 0, fmt.Errorf("expected number, got %T", v)
	}
}
