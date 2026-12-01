//go:build unix

package domain

import "testing"

// TestDestructiveFlagSpellingsAsk_REQ_SEC_005: a listed destructive command written with an
// abbreviated long option or a dash spelling the program accepts still matches the floor, and in
// full-auto with the cwd inside the write root it asks as destructive and may not be remembered
// (T-HRD-24, lead L01 of the 2026-11-30 audit).
func TestDestructiveFlagSpellingsAsk_REQ_SEC_005(t *testing.T) {
	t.Parallel()

	lines := []string{
		"rm --recursiv --force build",
		"rm --r -f build",
		"git reset --har",
		"git clean --forc -d",
		"terraform apply --destroy",
		"terraform apply -destroy=true",
		"git push --forc origin main",
		"git push --force-with origin main",
		"git push --mirr",
		"chmod --recurs 777 /",
		"git push -uf origin main",
		"git push -vf origin main",
		"helm un release",
		"helm del release",
		"docker volume remove data",
		"podman volume remove data",
		// `--` taken as an option's value does not end the options.
		"git push -o -- --forc origin main",
		"terraform apply -var -- --destroy",
	}
	p := Policy{Destructive: DefaultDestructivePatterns}
	for _, line := range lines {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			name, matched := MatchDestructive(DefaultDestructivePatterns, line)
			if !matched {
				t.Errorf("MatchDestructive(%q) = (%q, false), want a match", line, name)
			}
			d := p.Decide(Action{
				Tool: "run_command", Risk: RiskExec, Target: line, Cwd: "/w", WriteRoot: "/w",
			}, ModeFullAuto, nil, false)
			if d.Verdict != VerdictAsk || d.Step != StepDestructive || d.Reason != ReasonDestructive || d.AllowAlways {
				t.Errorf("Decide(%q, full-auto) = verdict %q step %q reason %q allowAlways %v, want ask at %q (%q) with allowAlways false",
					line, d.Verdict, d.Step, d.Reason, d.AllowAlways, StepDestructive, ReasonDestructive)
			}
		})
	}
}

// TestCanonicalSpellingsLeaveOtherOptionsAlone_REQ_SEC_005: reading an abbreviated option as the
// destructive one it may stand for does not make an ordinary command destructive (T-HRD-24).
func TestCanonicalSpellingsLeaveOtherOptionsAlone_REQ_SEC_005(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"rm -i notes.txt",
		"git log --follow a.txt",
		"git push --dry-run origin main",
		"git reset --soft HEAD~1",
		"git clean -n",
		"terraform apply -destroy=false",
		"terraform plan --destroy",
		"chmod --reference=a b",
		"echo --recursive --hard --destroy",
	} {
		if name, matched := MatchDestructive(DefaultDestructivePatterns, line); matched {
			t.Errorf("MatchDestructive(%q) = %q, want no match", line, name)
		}
	}
}
