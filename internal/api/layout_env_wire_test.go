package api

import (
	"testing"

	wsdomain "github.com/ecrespo/umbral/internal/workspaces/domain"
)

// TestLayoutApplyForwardsApplyEnv_REQ_TERM_011: the user's consent to a layout's env crosses the
// wire as `apply_env` and reaches the module; without the field the module is told no (T-HRD-34,
// delta `2026-12-layout-env-consent`).
func TestLayoutApplyForwardsApplyEnv_REQ_TERM_011(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		params map[string]any
		want   bool
	}{
		{"absent", map[string]any{}, false},
		{"true", map[string]any{"apply_env": true}, true},
		{"false", map[string]any{"apply_env": false}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			sample := sampleTree()
			tree := &fakeTree{tree: sample, applied: wsdomain.Applied{Tab: sample.Tab, Panes: []wsdomain.Pane{sample.RootPane}}}
			c := dialTree(t, testServerWithTree(t, tree))
			params := map[string]any{
				"workspace_id": "w1",
				"root":         map[string]any{"type": "pane", "label": "a", "cwd": "/repo", "env": map[string]any{"PROMPT_COMMAND": "true"}},
			}
			for k, v := range tc.params {
				params[k] = v
			}
			resultOf(t, c.call(2, "layout.apply", params))
			if got := tree.lastCall.applyParams.ApplyEnv; got != tc.want {
				t.Errorf("the module was told ApplyEnv = %v, want %v", got, tc.want)
			}
		})
	}
}
