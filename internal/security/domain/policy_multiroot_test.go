package domain

import (
	"path/filepath"
	"runtime"
	"testing"
)

// TestMultiRootPolicyWriteRootsAndFloors_REQ_WS_011 verifies that WriteRoots extends
// auto-edit and full-auto boundaries exclusively to approved folders while keeping
// unapproved folders read-only (outside_write_root) and preserving ProtectedWrites
// (REQ-SEC-025) and GitControlFile (REQ-SEC-027) hard floors across every root.
func TestMultiRootPolicyWriteRootsAndFloors_REQ_WS_011(t *testing.T) {
	t.Parallel()

	repoA := filepath.Join(t.TempDir(), "repo-a")
	repoB := filepath.Join(t.TempDir(), "repo-b")
	repoRO := filepath.Join(t.TempDir(), "repo-ro")
	protDir := filepath.Join(t.TempDir(), "umbral-config")

	p := Policy{
		Destructive:     DefaultDestructivePatterns,
		ProtectedWrites: []string{protDir},
	}

	// Approved secondary root (repoB) allows WriteFS in auto-edit.
	dAllow := p.Decide(Action{
		ThreadID:   "thr_1",
		Tool:       "edit_file",
		Risk:       RiskWriteFS,
		Target:     filepath.Join(repoB, "go.mod"),
		Cwd:        repoA,
		WriteRoot:  repoA,
		WriteRoots: []string{repoB},
	}, ModeAutoEdit, nil, false)
	if dAllow.Verdict != VerdictAllow {
		t.Fatalf("write inside approved WriteRoots: verdict=%s reason=%s, want allow", dAllow.Verdict, dAllow.Reason)
	}

	// Unapproved attached folder (repoRO not in WriteRoots) still asks with outside_write_root.
	dAskRO := p.Decide(Action{
		ThreadID:   "thr_1",
		Tool:       "edit_file",
		Risk:       RiskWriteFS,
		Target:     filepath.Join(repoRO, "go.mod"),
		Cwd:        repoA,
		WriteRoot:  repoA,
		WriteRoots: []string{repoB},
	}, ModeAutoEdit, nil, false)
	if dAskRO.Verdict != VerdictAsk || dAskRO.Reason != ReasonOutsideWriteRoot {
		t.Fatalf("write inside unapproved repoRO: verdict=%s reason=%s, want ask/outside_write_root", dAskRO.Verdict, dAskRO.Reason)
	}

	// Git control file inside approved secondary root STILL asks as destructive (REQ-SEC-027).
	dGit := p.Decide(Action{
		ThreadID:   "thr_1",
		Tool:       "write_file",
		Risk:       RiskWriteFS,
		Target:     filepath.Join(repoB, ".git", "hooks", "pre-commit"),
		Cwd:        repoA,
		WriteRoot:  repoA,
		WriteRoots: []string{repoB},
	}, ModeAutoEdit, nil, false)
	if dGit.Verdict != VerdictAsk || dGit.Reason != ReasonDestructive || dGit.AllowAlways {
		t.Fatalf("write to .git/hooks inside approved root: %+v, want ask/destructive AllowAlways=false", dGit)
	}

	// ProtectedWrites STILL asks as destructive even if listed in WriteRoots (REQ-SEC-025).
	dProt := p.Decide(Action{
		ThreadID:   "thr_1",
		Tool:       "write_file",
		Risk:       RiskWriteFS,
		Target:     filepath.Join(protDir, "config.toml"),
		Cwd:        repoA,
		WriteRoot:  repoA,
		WriteRoots: []string{repoB, protDir},
	}, ModeAutoEdit, nil, false)
	if dProt.Verdict != VerdictAsk || dProt.Reason != ReasonDestructive || dProt.AllowAlways {
		t.Fatalf("write to protected dir: %+v, want ask/destructive AllowAlways=false", dProt)
	}

	// full-auto Exec inside approved WriteRoots is allowed on POSIX; outside asks outside_write_root.
	// On Windows (REQ-WIN-001 decision 14), every Exec asks at StepDestructive, while
	// cwdWithinWriteRoot still distinguishes approved vs unapproved roots.
	actExecOK := Action{
		ThreadID:   "thr_1",
		Tool:       "run_command",
		Risk:       RiskExec,
		Target:     "go test ./...",
		Cwd:        repoB,
		WriteRoot:  repoA,
		WriteRoots: []string{repoB},
	}
	actExecRO := Action{
		ThreadID:   "thr_1",
		Tool:       "run_command",
		Risk:       RiskExec,
		Target:     "go test ./...",
		Cwd:        repoRO,
		WriteRoot:  repoA,
		WriteRoots: []string{repoB},
	}
	if !cwdWithinWriteRoot(actExecOK) {
		t.Fatal("cwdWithinWriteRoot(approved repoB) = false, want true")
	}
	if cwdWithinWriteRoot(actExecRO) {
		t.Fatal("cwdWithinWriteRoot(unapproved repoRO) = true, want false")
	}
	dExecOK := p.Decide(actExecOK, ModeFullAuto, nil, false)
	dExecAsk := p.Decide(actExecRO, ModeFullAuto, nil, false)
	if runtime.GOOS == "windows" {
		if dExecOK.Verdict != VerdictAsk || dExecOK.Step != StepDestructive {
			t.Fatalf("windows full-auto exec: verdict=%s step=%s, want ask/destructive (REQ-WIN-001)", dExecOK.Verdict, dExecOK.Step)
		}
	} else {
		if dExecOK.Verdict != VerdictAllow {
			t.Fatalf("full-auto exec in approved repoB: verdict=%s reason=%s, want allow", dExecOK.Verdict, dExecOK.Reason)
		}
		if dExecAsk.Verdict != VerdictAsk || dExecAsk.Reason != ReasonOutsideWriteRoot {
			t.Fatalf("full-auto exec in unapproved repoRO: verdict=%s reason=%s, want ask/outside_write_root", dExecAsk.Verdict, dExecAsk.Reason)
		}
	}

	// Action.Equal detects WriteRoots differences.
	a1 := Action{Tool: "write_file", WriteRoot: repoA, WriteRoots: []string{repoB}}
	a2 := Action{Tool: "write_file", WriteRoot: repoA, WriteRoots: []string{repoB}}
	a3 := Action{Tool: "write_file", WriteRoot: repoA, WriteRoots: []string{repoRO}}
	if !a1.Equal(a2) {
		t.Fatal("Action.Equal returned false for identical WriteRoots")
	}
	if a1.Equal(a3) {
		t.Fatal("Action.Equal returned true for differing WriteRoots")
	}
}
