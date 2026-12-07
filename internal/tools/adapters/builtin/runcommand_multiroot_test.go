package builtin

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
)

type captureAgentTerminal struct {
	lastThreadID string
	lastCwd      string
	lastCommand  string
}

func (c *captureAgentTerminal) RunForThread(_ context.Context, threadID, cwd, command string) (sessdomain.AgentRun, error) {
	c.lastThreadID = threadID
	c.lastCwd = cwd
	c.lastCommand = command
	zero := 0
	return sessdomain.AgentRun{
		Block:  sessdomain.Block{ExitCode: &zero, State: sessdomain.BlockFinished},
		Output: "ok\n",
	}, nil
}

// TestMultiRootPolicyAndRunCommandAcrossRepos_REQ_WS_011 verifies that run_command accepts
// an optional cwd pointing to another attached repository, populates Action.Cwd and
// WriteRoots for security.Decide, executes in the target repo directory, and that
// write_file writes safely into approved secondary roots (T-MW-03, REQ-WS-011).
func TestMultiRootPolicyAndRunCommandAcrossRepos_REQ_WS_011(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	repoA := filepath.Join(tmp, "repo-a")
	repoB := filepath.Join(tmp, "repo-b")
	repoRO := filepath.Join(tmp, "repo-ro")
	for _, d := range []string{repoA, repoB, repoRO} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	env := domain.Env{
		ThreadID:   "thr_multi",
		Cwd:        repoA,
		WriteRoot:  repoA,
		WriteRoots: []string{repoB},
	}

	term := &captureAgentTerminal{}
	rc := runCommand{term: term}

	// 1. run_command targeting approved repoB resolves Action.Cwd to repoB and is allowed in full-auto (on POSIX; Windows always asks at StepDestructive per REQ-WIN-001).
	actB, err := rc.Action(env, in(map[string]any{"command": "go test ./...", "cwd": repoB}))
	if err != nil {
		t.Fatalf("runCommand.Action(repoB): %v", err)
	}
	if actB.Cwd != realPath(repoB) {
		t.Fatalf("actB.Cwd = %q, want %q", actB.Cwd, realPath(repoB))
	}
	if dec := secdomain.Decide(actB, secdomain.ModeFullAuto, nil, false); runtime.GOOS != "windows" && dec.Verdict != secdomain.VerdictAllow {
		t.Fatalf("full-auto decision for approved repoB = %+v, want allow", dec)
	}

	// 2. run_command targeting unapproved repoRO still asks outside_write_root in full-auto (on POSIX).
	actRO, err := rc.Action(env, in(map[string]any{"command": "go test ./...", "cwd": repoRO}))
	if err != nil {
		t.Fatalf("runCommand.Action(repoRO): %v", err)
	}
	if dec := secdomain.Decide(actRO, secdomain.ModeFullAuto, nil, false); runtime.GOOS != "windows" && (dec.Verdict != secdomain.VerdictAsk || dec.Reason != secdomain.ReasonOutsideWriteRoot) {
		t.Fatalf("full-auto decision for unapproved repoRO = %+v, want ask/outside_write_root", dec)
	}

	// 3. Running with cwd=repoB switches to repoB before executing the command.
	if _, err := rc.Run(t.Context(), env, in(map[string]any{"command": "go test ./...", "cwd": repoB})); err != nil {
		t.Fatalf("runCommand.Run(repoB): %v", err)
	}
	if term.lastCwd != realPath(repoB) {
		t.Fatalf("RunForThread cwd = %q, want %q", term.lastCwd, realPath(repoB))
	}
	if !strings.Contains(term.lastCommand, realPath(repoB)) || !strings.Contains(term.lastCommand, "go test ./...") {
		t.Fatalf("RunForThread command = %q, want cd to repoB and go test", term.lastCommand)
	}

	// 4. Non-existent cwd is rejected.
	if _, err := rc.Action(env, in(map[string]any{"command": "pwd", "cwd": filepath.Join(tmp, "nope")})); err == nil {
		t.Fatal("expected error for non-existent cwd")
	}

	// 5. write_file into approved secondary root repoB succeeds under auto-edit policy & os.OpenRoot.
	targetB := filepath.Join(repoB, "updated.txt")
	wf := writeFile{}
	wAct, err := wf.Action(env, in(map[string]any{"path": targetB, "content": "v2\n"}))
	if err != nil {
		t.Fatalf("writeFile.Action: %v", err)
	}
	if dec := secdomain.Decide(wAct, secdomain.ModeAutoEdit, nil, false); dec.Verdict != secdomain.VerdictAllow {
		t.Fatalf("writeFile auto-edit in repoB = %+v, want allow", dec)
	}
	envWithTarget := env
	envWithTarget.Target = wAct.Target
	if _, err := wf.Run(t.Context(), envWithTarget, in(map[string]any{"path": targetB, "content": "v2\n"})); err != nil {
		t.Fatalf("writeFile.Run in repoB: %v", err)
	}
	got, err := os.ReadFile(targetB)
	if err != nil || string(got) != "v2\n" {
		t.Fatalf("written file = (%q, %v), want %q", string(got), err, "v2\n")
	}
}
