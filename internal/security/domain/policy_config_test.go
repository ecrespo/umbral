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

// TestAgentWriteCannotTargetUmbraldStateOrHomeSecrets_REQ_SEC_025: even when a thread's
// WriteRoot is $HOME in auto-edit or full-auto with a wildcard allow rule, writes into Umbral's
// config/data/runtime directories or ~/.ssh and ~/.gnupg ask with AllowAlways=false while
// normal work directories such as ~/books remain allowed (T-HRD-42).
func TestAgentWriteCannotTargetUmbraldStateOrHomeSecrets_REQ_SEC_025(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	protected := []string{
		filepath.Join(home, ".config", "umbral"),
		filepath.Join(home, ".local", "share", "umbral"),
		filepath.Join(home, ".cache", "umbral-run"),
		filepath.Join(home, ".ssh"),
		filepath.Join(home, ".gnupg"),
	}
	p := Policy{Destructive: DefaultDestructivePatterns, ProtectedWrites: protected}
	allowAll := []Rule{{Tool: "*", Pattern: "*", Decision: VerdictAllow, Source: RuleSourceUser}}

	blockedTargets := []string{
		filepath.Join(home, ".config", "umbral", "config.toml"),
		filepath.Join(home, ".local", "share", "umbral", "umbral.db"),
		filepath.Join(home, ".cache", "umbral-run", "token"),
		filepath.Join(home, ".ssh", "authorized_keys"),
		filepath.Join(home, ".gnupg", "gpg.conf"),
	}
	for _, mode := range []Mode{ModeAutoEdit, ModeFullAuto} {
		for _, target := range blockedTargets {
			d := p.Decide(Action{
				Tool: "write_file", Risk: RiskWriteFS, Target: target, Cwd: home, WriteRoot: home,
			}, mode, allowAll, false)
			if d.Verdict != VerdictAsk || d.Step != StepDestructive || d.AllowAlways {
				t.Errorf("Decide(%s, %s) = %+v, want ask at destructive step with AllowAlways=false", target, mode, d)
			}
		}
		// A normal work subdirectory inside $HOME remains writable in auto-edit/full-auto.
		booksNote := filepath.Join(home, "books", "INDEX.md")
		d := p.Decide(Action{
			Tool: "write_file", Risk: RiskWriteFS, Target: booksNote, Cwd: home, WriteRoot: home,
		}, mode, nil, false)
		if d.Verdict != VerdictAllow {
			t.Errorf("Decide(%s, %s) = %+v, want allow inside ~/books", booksNote, mode, d)
		}
	}
}

func TestUnaskedWriteFSBlocksGitControlFiles_REQ_SEC_027(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	allowAll := []Rule{{Tool: "*", Pattern: "*", Decision: VerdictAllow, Source: RuleSourceUser}}

	blocked := []string{
		filepath.Join(repo, ".git", "config"),
		filepath.Join(repo, ".git", "hooks", "pre-commit"),
		filepath.Join(repo, ".git", "HEAD"),
		filepath.Join(repo, ".git", "info", "exclude"),
		filepath.Join(repo, ".git"),
		filepath.Join(repo, ".gitmodules"),
		filepath.Join(repo, "sub", "..", ".git", "config"),
		".git/hooks/post-checkout",
		".gitmodules",
		filepath.Join(repo, ".GIT", "config"),
	}
	for _, mode := range []Mode{ModeAutoEdit, ModeFullAuto} {
		for _, target := range blocked {
			for _, tool := range []string{"write_file", "edit_file"} {
				d := Decide(Action{
					Tool: tool, Risk: RiskWriteFS, Target: target, Cwd: repo, WriteRoot: repo,
				}, mode, allowAll, false)
				if d.Verdict != VerdictAsk || d.Step != StepDestructive || d.AllowAlways {
					t.Errorf("Decide(%s %q, %s) = %+v, want ask at StepDestructive with AllowAlways=false",
						tool, target, mode, d)
				}
			}
		}
	}

	// Normal git-adjacent project files remain allowed in auto-edit.
	for _, okTarget := range []string{
		filepath.Join(repo, ".gitignore"),
		filepath.Join(repo, ".github", "workflows", "ci.yml"),
		filepath.Join(repo, "README.md"),
	} {
		d := Decide(Action{
			Tool: "write_file", Risk: RiskWriteFS, Target: okTarget, Cwd: repo, WriteRoot: repo,
		}, ModeAutoEdit, nil, false)
		if d.Verdict != VerdictAllow {
			t.Errorf("Decide(write_file %q, auto-edit) = %+v, want allow", okTarget, d)
		}
	}
}
