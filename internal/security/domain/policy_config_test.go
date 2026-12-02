//go:build unix

package domain

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_005: a WriteFS action into Umbral's configuration
// directory, which holds the rule overrides, asks as a destructive action, even when the write
// root contains it and the mode would allow a write there (T-HRD-27). An edit is a write too.
func TestAWriteIntoTheRulesDirectoryAsks_REQ_SEC_005(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	target := filepath.Join(root, ".config", "umbral", "rules", "zz.json")
	p := Policy{Destructive: DefaultDestructivePatterns, ProtectedWrites: []string{filepath.Join(root, ".config", "umbral")}}
	for _, mode := range []Mode{ModeAutoEdit, ModeFullAuto} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()
			for _, tool := range []string{"write_file", "edit_file"} {
				d := p.Decide(Action{
					Tool: tool, Risk: RiskWriteFS, Target: target, Cwd: root, WriteRoot: root,
				}, mode, nil, false)
				if d.Verdict != VerdictAsk || d.Step != StepDestructive || d.Reason != ReasonDestructive {
					t.Errorf("Decide(%s %s, %s) = verdict %q step %q reason %q, want ask",
						tool, target, mode, d.Verdict, d.Step, d.Reason)
				}
			}
		})
	}
}

// TestTheConfigurationFloorReadsOnlyAPlacedTarget_REQ_SEC_005: a relative target with no
// directory to place it — policy.explain without a thread — is not taken to lie in the
// protected directory, which is no write root; and where the filesystem ignores case, a target
// spelt in another case is matched (T-HRD-27's review).
func TestTheConfigurationFloorReadsOnlyAPlacedTarget_REQ_SEC_005(t *testing.T) {
	t.Parallel()
	config := filepath.Join(t.TempDir(), ".config", "umbral")
	p := Policy{Destructive: DefaultDestructivePatterns, ProtectedWrites: []string{config}}
	d := p.Decide(Action{Tool: "write_file", Risk: RiskWriteFS, Target: "notes.txt"}, ModeAutoEdit, nil, false)
	if d.Step == StepDestructive {
		t.Errorf("a relative target with no cwd = %+v, want no configuration floor", d)
	}
	upper := strings.Replace(filepath.Join(config, "rules", "x.json"), ".config/umbral", ".Config/Umbral", 1)
	if !protectedWrite(upper, "", config, true) {
		t.Errorf("%s not matched under %s where case is folded", upper, config)
	}
	if protectedWrite(upper, "", config, false) {
		t.Errorf("%s matched under %s where case counts", upper, config)
	}
}
