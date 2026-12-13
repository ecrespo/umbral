package domain

import "testing"

func TestSafeExecApprovalPrefixAndDeleteGuard_REQ_AGT_004(t *testing.T) {
	t.Parallel()

	// 1. Safe single commands yield `<binary> *`.
	safeCases := map[string]string{
		`python3 -c "import os; print(os.listdir('.'))"`: "python3 *",
		`mv book.pdf AI_Machine_Learning/`:               "mv *",
		`mkdir -p AI_Machine_Learning/LLMs`:              "mkdir *",
		`go test ./...`:                                  "go *",
	}
	for cmd, want := range safeCases {
		if got := SafeExecApprovalPrefix(cmd); got != want {
			t.Errorf("SafeExecApprovalPrefix(%q) = %q, want %q", cmd, got, want)
		}
		if !ValidateExecApprovalPrefix(want, cmd) {
			t.Errorf("ValidateExecApprovalPrefix(%q, %q) = false, want true", want, cmd)
		}
	}

	// 2. Delete commands, shells, wrappers, compound commands, and inline script deletes are refused.
	blocked := []string{
		"rm book.pdf",
		"rm -f book.pdf",
		"unlink book.pdf",
		"rmdir empty_dir",
		"shred secret.txt",
		"trash-put book.pdf",
		"gio trash book.pdf",
		"find . -name '*.tmp' -delete",
		"git rm README.md",
		`python3 -c "import os; os.remove('a.pdf')"`,
		`python3 -c "import shutil; shutil.rmtree('old')"`,
		`python3 -c "from pathlib import Path; Path('a.pdf').unlink()"`,
		`node -e "require('fs').rmSync('a.pdf')"`,
		`bash -c "ls"`,
		`sh -c "ls"`,
		`sudo mv a b`,
		`mv a b && rm c`,
		`umb worktree merge wtr_1`,
	}
	for _, cmd := range blocked {
		if got := SafeExecApprovalPrefix(cmd); got != "" {
			t.Errorf("SafeExecApprovalPrefix(%q) = %q, want empty (refused)", cmd, got)
		}
	}

	// 3. Mismatched or overly broad patterns are rejected.
	if ValidateExecApprovalPrefix("*", `python3 -c "print(1)"`) {
		t.Error("bare wildcard '*' must be rejected")
	}
	if ValidateExecApprovalPrefix("mv *", `python3 -c "print(1)"`) {
		t.Error("mismatched binary prefix must be rejected")
	}

	// 4. Policy.Decide: a thread-scoped `python3 *` rule auto-approves safe python3 commands
	// but STILL asks the user when a python3 command deletes files (os.remove / shutil.rmtree / .unlink).
	threadRule := Rule{
		ThreadID: "thr_books",
		Tool:     "run_command",
		Pattern:  "python3 *",
		Decision: VerdictAllow,
		Source:   RuleSourceUser,
	}
	safeAct := Action{
		ThreadID: "thr_books", Tool: "run_command", Risk: RiskExec,
		Target: `python3 -c "import shutil; shutil.move('a.pdf', 'ai/a.pdf')"`, Cwd: "/books", WriteRoot: "/books",
	}
	if shellLinesUnread {
		// On Windows (REQ-WIN-001), shell lines are not statically parsed so Exec always asks.
		if d := Decide(safeAct, ModeNormal, []Rule{threadRule}, false); d.Verdict != VerdictAsk {
			t.Fatalf("windows shell safe python3 under thread rule = %+v, want ask", d)
		}
	} else if d := Decide(safeAct, ModeNormal, []Rule{threadRule}, false); d.Verdict != VerdictAllow {
		t.Fatalf("safe python3 under thread rule = %+v, want allow", d)
	}

	deleteActs := []string{
		`python3 -c "import os; os.remove('a.pdf')"`,
		`python3 -c "import shutil; shutil.rmtree('tmp')"`,
		`python3 -c "from pathlib import Path; Path('a.pdf').unlink()"`,
	}
	for _, cmd := range deleteActs {
		act := Action{
			ThreadID: "thr_books", Tool: "run_command", Risk: RiskExec,
			Target: cmd, Cwd: "/books", WriteRoot: "/books",
		}
		if d := Decide(act, ModeNormal, []Rule{threadRule}, false); d.Verdict != VerdictAsk {
			t.Fatalf("delete command %q under thread wildcard rule = %+v, want ask", cmd, d)
		}
	}
}
