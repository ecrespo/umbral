//go:build unix

package domain

import "testing"

// TestDestructiveShellDialectAsks_REQ_SEC_005: a line that the thread's shell (zsh without
// interactive_comments, or fish) may read as running a destructive command, while bash reads it
// as harmless, still asks in full-auto with the cwd inside the write root and may not be
// remembered (T-HRD-25, lead L02 of the 2026-11-30 audit; both lines observed running their
// marker in a real interactive zsh and fish).
func TestDestructiveShellDialectAsks_REQ_SEC_005(t *testing.T) {
	t.Parallel()

	lines := map[string]string{
		"zsh_hash_word":       "true # ; rm -rf /tmp/umbral-probe",
		"fish_quote_escape":   "echo 'a\\' '; rm -rf /tmp/umbral-probe; echo \\'",
		"zsh_hash_after_word": "ls #; git reset --hard",
		"zsh_hash_in_script":  "sh -c 'true # ; rm -rf /tmp/umbral-probe'",
		"fish_and":            "true; and rm -rf /tmp/umbral-probe",
		"fish_or":             "false; or git reset --hard",
		"fish_not":            "not git push --force",
		"zsh_repeat":          "repeat 1 rm -rf /tmp/umbral-probe",
		"zsh_repeat_braces":   "repeat 3 { git reset --hard }",
		"zsh_dash_modifier":   "- rm -rf /tmp/umbral-probe",
	}
	p := Policy{Destructive: DefaultDestructivePatterns}
	for label, line := range lines {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			name, matched := MatchDestructive(DefaultDestructivePatterns, line)
			if !matched {
				t.Errorf("MatchDestructive(%q) = (%q, false), want a match or an unknown reason", line, name)
			}
			d := p.Decide(Action{
				Tool: "run_command", Risk: RiskExec, Target: line, Cwd: "/w", WriteRoot: "/w",
			}, ModeFullAuto, nil, false)
			if d.Verdict != VerdictAsk || d.Step != StepDestructive || d.AllowAlways {
				t.Errorf("Decide(%q, full-auto) = verdict %q step %q reason %q allowAlways %v, want ask at %q with allowAlways false",
					line, d.Verdict, d.Step, d.Reason, d.AllowAlways, StepDestructive)
			}
		})
	}
}

// TestDialectReadingsLeaveOrdinaryLinesAlone_REQ_SEC_005: a comment whose text runs nothing
// destructive, and a backslash inside single quotes that does not end them, do not ask (T-HRD-25).
func TestDialectReadingsLeaveOrdinaryLinesAlone_REQ_SEC_005(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"ls -la # list the files",
		"go test ./... # run the tests",
		`sed 's/\./,/g' a.txt`,
		"grep -E 'a|b' x # two words",
		"echo 'a#b'",
	} {
		if name, matched := MatchDestructive(DefaultDestructivePatterns, line); matched {
			t.Errorf("MatchDestructive(%q) = %q, want no match", line, name)
		}
	}
}

// TestADialectReadingAsksAsADynamicWord_REQ_SEC_005: a comment zsh cannot read — an apostrophe
// leaves its quote open — asks as a word built at run time, and the reading does not use up the
// nesting a line may have (T-HRD-25).
func TestADialectReadingAsksAsADynamicWord_REQ_SEC_005(t *testing.T) {
	t.Parallel()
	if name, matched := MatchDestructive(DefaultDestructivePatterns, "npm test # it's fine"); !matched || name != UnknownDynamicWord {
		t.Errorf("MatchDestructive(comment with an apostrophe) = (%q, %v), want (%q, true)", name, matched, UnknownDynamicWord)
	}
	line := `sh -c "sh -c \"sh -c 'echo hi'\"" # c`
	if name, matched := MatchDestructive(DefaultDestructivePatterns, line); matched {
		t.Errorf("MatchDestructive(%q) = %q, want no match", line, name)
	}
}
