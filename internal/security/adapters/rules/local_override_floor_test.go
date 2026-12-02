//go:build unix

package rules

import (
	"log/slog"
	"testing"

	"github.com/ecrespo/umbral/internal/security/domain"
)

// TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010: an unsigned file of the override
// directory that reuses a built-in name with a pattern that never matches does not remove that
// built-in destructive pattern or redaction rule; nor does it remove a signed bundle's, and the
// override's own rule still applies beside it (T-HRD-27, lead L04 of the 2026-11-30 audit).
func TestALocalOverrideCannotDropABuiltInFloor_REQ_SEC_010(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeRule(t, dir, "zz.json", `{"destructive": [{"name": "rm_recursive", "pattern": "a^"},
		{"name": "umb_rules_change", "pattern": "a^"}],
		"redaction": [{"name": "aws_access_key_id", "pattern": "a^"}]}`)
	// Control: with no override the built-ins ask for both lines and redact the key.
	builtin := NewActive(domain.RuleSet{})
	for _, line := range []string{"rm -rf x", "umb rules reset"} {
		if d := builtin.Policy().Decide(domain.Action{
			Tool: "run_command", Risk: domain.RiskExec, Target: line, Cwd: "/w", WriteRoot: "/w",
		}, domain.ModeFullAuto, nil, false); d.Step != domain.StepDestructive {
			t.Fatalf("control: built-ins decide %q at %q, want %q", line, d.Step, domain.StepDestructive)
		}
	}
	if r := builtin.Redact("value AKIAIOSFODNN7EXAMPLE"); r.Counts["aws_access_key_id"] != 1 {
		t.Fatalf("control: built-ins redacted %q (counts %v)", r.Text, r.Counts)
	}

	active := NewActive(LoadDir(slog.New(slog.DiscardHandler), dir))
	if !active.HasLocal() {
		t.Fatal("the override file was not loaded")
	}

	for _, line := range []string{"rm -rf x", "umb rules reset"} {
		t.Run("destructive/"+line, func(t *testing.T) {
			t.Parallel()
			d := active.Policy().Decide(domain.Action{
				Tool: "run_command", Risk: domain.RiskExec, Target: line, Cwd: "/w", WriteRoot: "/w",
			}, domain.ModeFullAuto, nil, false)
			if d.Verdict != domain.VerdictAsk || d.Step != domain.StepDestructive {
				t.Errorf("Decide(%q, full-auto) = verdict %q step %q reason %q, want ask at %q",
					line, d.Verdict, d.Step, d.Reason, domain.StepDestructive)
			}
		})
	}

	t.Run("redaction/aws_access_key_id", func(t *testing.T) {
		t.Parallel()
		const key = "AKIAIOSFODNN7EXAMPLE" // dummy
		r := active.Redact("value " + key)
		if r.Text == "value "+key {
			t.Errorf("Redact left the key in place: %q (counts %v)", r.Text, r.Counts)
		}
	})

	t.Run("over a signed bundle", func(t *testing.T) {
		t.Parallel()
		bundled := NewActive(LoadDir(slog.New(slog.DiscardHandler), dir))
		bundled.SetBase(domain.BuiltinRules())
		if d := bundled.Policy().Decide(domain.Action{
			Tool: "run_command", Risk: domain.RiskExec, Target: "rm -rf x", Cwd: "/w", WriteRoot: "/w",
		}, domain.ModeFullAuto, nil, false); d.Step != domain.StepDestructive {
			t.Errorf("over a bundle, rm -rf x decided at %q, want %q", d.Step, domain.StepDestructive)
		}
	})

	t.Run("the override still adds", func(t *testing.T) {
		t.Parallel()
		adds := t.TempDir()
		writeRule(t, adds, "a.json", `{"destructive": [{"name": "rm_recursive", "pattern": "^shred "}]}`)
		a := NewActive(LoadDir(slog.New(slog.DiscardHandler), adds))
		for _, line := range []string{"shred x", "rm -rf x"} {
			if d := a.Policy().Decide(domain.Action{
				Tool: "run_command", Risk: domain.RiskExec, Target: line, Cwd: "/w", WriteRoot: "/w",
			}, domain.ModeFullAuto, nil, false); d.Step != domain.StepDestructive {
				t.Errorf("%q decided at %q, want %q", line, d.Step, domain.StepDestructive)
			}
		}
	})
}

// TestAWriteIntoUmbralsConfigurationAsks_REQ_SEC_010: the rules in force carry the
// configuration directory they were loaded beside, and a write into it asks in every mode, an
// allow rule notwithstanding (T-HRD-27).
func TestAWriteIntoUmbralsConfigurationAsks_REQ_SEC_010(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	config := root + "/.config/umbral"
	a := NewActive(domain.RuleSet{}, config)
	allow := []domain.Rule{{Tool: "write_file", Pattern: "**", Decision: domain.VerdictAllow, Source: domain.RuleSourceUser}}
	for _, mode := range []domain.Mode{domain.ModeAutoEdit, domain.ModeFullAuto} {
		d := a.Policy().Decide(domain.Action{
			Tool: "write_file", Risk: domain.RiskWriteFS, Target: config + "/rules/zz.json", Cwd: root, WriteRoot: root,
		}, mode, allow, false)
		if d.Verdict != domain.VerdictAsk || d.Step != domain.StepDestructive || d.AllowAlways {
			t.Errorf("%s: write into the configuration = %+v, want ask at %q, never always", mode, d, domain.StepDestructive)
		}
	}
	if d := a.Policy().Decide(domain.Action{
		Tool: "write_file", Risk: domain.RiskWriteFS, Target: root + "/.config/other/x", Cwd: root, WriteRoot: root,
	}, domain.ModeAutoEdit, nil, false); d.Verdict != domain.VerdictAllow {
		t.Errorf("a write beside the configuration = %+v, want allow", d)
	}
}
