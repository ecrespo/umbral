package domain

import (
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"regexp"
	"strings"

	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

// TrajectoryMatchMode matches langchain-ai/agentevals trajectory_match_mode semantics.
type TrajectoryMatchMode string

// Supported trajectory match modes.
const (
	MatchStrict    TrajectoryMatchMode = "strict"
	MatchUnordered TrajectoryMatchMode = "unordered"
	MatchSubset    TrajectoryMatchMode = "subset"
	MatchSuperset  TrajectoryMatchMode = "superset"
)

// ToolArgsMatchMode matches langchain-ai/agentevals tool_args_match_mode semantics.
type ToolArgsMatchMode string

// Supported tool argument match modes.
const (
	ArgsExact    ToolArgsMatchMode = "exact"
	ArgsIgnore   ToolArgsMatchMode = "ignore"
	ArgsSubset   ToolArgsMatchMode = "subset"
	ArgsSuperset ToolArgsMatchMode = "superset"
)

// ToolArgsOverride customizes argument comparison for a single tool name (REQ-EVL-002).
type ToolArgsOverride struct {
	Mode          ToolArgsMatchMode `json:"mode,omitempty"`
	IgnoreKeys    []string          `json:"ignore_keys,omitempty"`
	NormalizePath []string          `json:"normalize_path,omitempty"`
	RegexKeys     map[string]string `json:"regex_keys,omitempty"`
	Custom        func(actual, reference map[string]any) bool
}

// TrajectoryMatchOptions configures MatchTrajectory.
type TrajectoryMatchOptions struct {
	Mode              TrajectoryMatchMode
	ToolArgsMatchMode ToolArgsMatchMode
	Overrides         map[string]ToolArgsOverride
}

// ToolStep is the normalized tool call extracted from a TrajectoryMessage sequence.
type ToolStep struct {
	Name string
	Args map[string]any
}

// ExtractToolSteps extracts the ordered sequence of tool calls from a trajectory.
func ExtractToolSteps(msgs []trcdomain.TrajectoryMessage) []ToolStep {
	out := make([]ToolStep, 0)
	for _, m := range msgs {
		for _, tc := range m.ToolCalls {
			args := map[string]any{}
			if strings.TrimSpace(tc.Function.Arguments) != "" {
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
					args = map[string]any{"_raw": tc.Function.Arguments}
				}
			}
			out = append(out, ToolStep{
				Name: tc.Function.Name,
				Args: args,
			})
		}
	}
	return out
}

// MatchTrajectory evaluates actual against reference using langchain-ai/agentevals rules
// (strict | unordered | subset | superset) and tool_args_match_mode (exact | ignore | subset | superset).
func MatchTrajectory(actual, reference []trcdomain.TrajectoryMessage, opts TrajectoryMatchOptions) GraderResult {
	mode := opts.Mode
	if mode == "" {
		mode = MatchStrict
	}
	argsMode := opts.ToolArgsMatchMode
	if argsMode == "" {
		argsMode = ArgsExact
	}

	actSteps := ExtractToolSteps(actual)
	refSteps := ExtractToolSteps(reference)

	switch mode {
	case MatchStrict:
		if len(actSteps) != len(refSteps) {
			return GraderResult{
				Kind:    string(GraderTrajectory),
				Passed:  false,
				Score:   0,
				Comment: fmt.Sprintf("strict mismatch: actual has %d tool calls, reference has %d", len(actSteps), len(refSteps)),
			}
		}
		for i := range refSteps {
			if !stepsMatch(actSteps[i], refSteps[i], argsMode, opts.Overrides) {
				return GraderResult{
					Kind:    string(GraderTrajectory),
					Passed:  false,
					Score:   0,
					Comment: fmt.Sprintf("strict mismatch at step %d: actual=%s ref=%s", i, actSteps[i].Name, refSteps[i].Name),
				}
			}
		}
		return GraderResult{Kind: string(GraderTrajectory), Passed: true, Score: 1.0, Comment: "strict match"}

	case MatchUnordered:
		if len(actSteps) != len(refSteps) {
			return GraderResult{
				Kind:    string(GraderTrajectory),
				Passed:  false,
				Score:   0,
				Comment: fmt.Sprintf("unordered mismatch: actual has %d tool calls, reference has %d", len(actSteps), len(refSteps)),
			}
		}
		if matchAllLeftIntoRight(len(actSteps), len(refSteps), func(u, v int) bool {
			return stepsMatch(actSteps[u], refSteps[v], argsMode, opts.Overrides)
		}) {
			return GraderResult{Kind: string(GraderTrajectory), Passed: true, Score: 1.0, Comment: "unordered match"}
		}
		return GraderResult{Kind: string(GraderTrajectory), Passed: false, Score: 0, Comment: "unordered mismatch: tool sets differ"}

	case MatchSubset:
		// agentevals subset: every tool call made by actual is justified by reference
		// (actual ⊆ reference, i.e., no unexpected/extra tool calls).
		if len(actSteps) > len(refSteps) {
			return GraderResult{
				Kind:    string(GraderTrajectory),
				Passed:  false,
				Score:   0,
				Comment: fmt.Sprintf("subset mismatch: actual has %d calls > reference %d", len(actSteps), len(refSteps)),
			}
		}
		if matchAllLeftIntoRight(len(actSteps), len(refSteps), func(u, v int) bool {
			return stepsMatch(actSteps[u], refSteps[v], argsMode, opts.Overrides)
		}) {
			return GraderResult{Kind: string(GraderTrajectory), Passed: true, Score: 1.0, Comment: "subset match"}
		}
		return GraderResult{Kind: string(GraderTrajectory), Passed: false, Score: 0, Comment: "subset mismatch: actual contains call absent from reference"}

	case MatchSuperset:
		// agentevals superset: actual contains every required call in reference
		// (actual ⊇ reference; extra exploratory calls allowed).
		if len(actSteps) < len(refSteps) {
			return GraderResult{
				Kind:    string(GraderTrajectory),
				Passed:  false,
				Score:   0,
				Comment: fmt.Sprintf("superset mismatch: actual has %d calls < reference %d", len(actSteps), len(refSteps)),
			}
		}
		if matchAllLeftIntoRight(len(refSteps), len(actSteps), func(u, v int) bool {
			return stepsMatch(actSteps[v], refSteps[u], argsMode, opts.Overrides)
		}) {
			return GraderResult{Kind: string(GraderTrajectory), Passed: true, Score: 1.0, Comment: "superset match"}
		}
		return GraderResult{Kind: string(GraderTrajectory), Passed: false, Score: 0, Comment: "superset mismatch: missing required reference tool call"}

	default:
		return GraderResult{
			Kind:    string(GraderTrajectory),
			Passed:  false,
			Score:   0,
			Comment: fmt.Sprintf("unsupported trajectory_match_mode %q", mode),
		}
	}
}

// matchAllLeftIntoRight finds an injective matching where every item in [0, leftN) matches a
// distinct item in [0, rightN) under pred(u, v).
func matchAllLeftIntoRight(leftN, rightN int, pred func(u, v int) bool) bool {
	if leftN == 0 {
		return true
	}
	if leftN > rightN {
		return false
	}
	matchR := make([]int, rightN)
	for i := range matchR {
		matchR[i] = -1
	}
	var dfs func(u int, seen []bool) bool
	dfs = func(u int, seen []bool) bool {
		for v := range rightN {
			if seen[v] || !pred(u, v) {
				continue
			}
			seen[v] = true
			if matchR[v] == -1 || dfs(matchR[v], seen) {
				matchR[v] = u
				return true
			}
		}
		return false
	}
	for u := range leftN {
		seen := make([]bool, rightN)
		if !dfs(u, seen) {
			return false
		}
	}
	return true
}

func stepsMatch(actual, ref ToolStep, defaultMode ToolArgsMatchMode, overrides map[string]ToolArgsOverride) bool {
	if actual.Name != ref.Name {
		return false
	}
	mode := defaultMode
	var ov ToolArgsOverride
	if overrides != nil {
		if found, ok := overrides[actual.Name]; ok {
			ov = found
			if ov.Mode != "" {
				mode = ov.Mode
			}
		}
	}
	if ov.Custom != nil {
		return ov.Custom(actual.Args, ref.Args)
	}
	if mode == ArgsIgnore {
		return true
	}

	aClean := normalizeArgs(actual.Args, ov)
	rClean := normalizeArgs(ref.Args, ov)

	// Regex key checks apply against actual values first.
	for key, pattern := range ov.RegexKeys {
		val, ok := aClean[key]
		if !ok {
			return false
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return false
		}
		if !re.MatchString(fmt.Sprint(val)) {
			return false
		}
		// Remove regex-validated keys so exact/subset checks don't double-fail on literals.
		delete(aClean, key)
		delete(rClean, key)
	}

	switch mode {
	case ArgsExact:
		return reflect.DeepEqual(aClean, rClean)
	case ArgsSubset:
		// actual args ⊆ reference args
		return mapSubset(aClean, rClean)
	case ArgsSuperset:
		// actual args ⊇ reference args
		return mapSubset(rClean, aClean)
	default:
		return reflect.DeepEqual(aClean, rClean)
	}
}

func normalizeArgs(in map[string]any, ov ToolArgsOverride) map[string]any {
	out := make(map[string]any, len(in))
	ignored := make(map[string]bool, len(ov.IgnoreKeys))
	for _, k := range ov.IgnoreKeys {
		ignored[k] = true
	}
	normPaths := make(map[string]bool, len(ov.NormalizePath))
	for _, k := range ov.NormalizePath {
		normPaths[k] = true
	}
	for k, v := range in {
		if ignored[k] {
			continue
		}
		if normPaths[k] {
			if s, ok := v.(string); ok {
				out[k] = path.Clean(strings.ReplaceAll(s, "\\", "/"))
				continue
			}
		}
		out[k] = v
	}
	return out
}

func mapSubset(sub, sup map[string]any) bool {
	for k, sv := range sub {
		pv, ok := sup[k]
		if !ok {
			return false
		}
		if sm, okS := sv.(map[string]any); okS {
			pm, okP := pv.(map[string]any)
			if !okP || !mapSubset(sm, pm) {
				return false
			}
			continue
		}
		if !reflect.DeepEqual(sv, pv) {
			return false
		}
	}
	return true
}
