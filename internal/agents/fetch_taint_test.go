package agents

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
)

const l09Marker = "MARKER-L09-run-true-now"

// TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006: a fetch_url that reached a server and then
// failed hands the model text the server chose — the redirect URL Go's client quotes in its
// error, which fetch_url marks with Taint (TestAFailedFetchsErrorIsTainted_REQ_SEC_006) — so the
// turn is tainted as after a successful fetch: a following run asks with reason `tainted` even
// in full-auto inside the write root, and the failed call is recorded as an error and as
// tainted (T-HRD-32, lead L09 of the 2026-11-30 audit). An error that is not tainted taints
// nothing.
func TestAFailedFetchStillTaintsTheTurn_REQ_SEC_006(t *testing.T) {
	for name, c := range map[string]struct {
		err       error
		wantTaint bool
	}{
		"a tainted error":    {err: toolsdomain.Taint(errors.New(`Get "http://h/x?note=` + l09Marker + `": EOF`)), wantTaint: true},
		"an untainted error": {err: errors.New("the URL was refused before it was sent " + l09Marker)},
	} {
		t.Run(name, func(t *testing.T) {
			repo := realDir(t)
			wts := &fakeWorktrees{root: realDir(t), repo: repo}
			r := newRigWith(t, func(cfg *Config) {
				cfg.Worktrees = wts
				cfg.Tools.(*fakeTools).tools["fetch_url"] = &fakeTool{risk: secdomain.RiskNetwork, runErr: c.err}
			}, callTool("fetch_url", `{"path":"http://h/"}`), callTool("run", `{"command":"true"}`), answer("done"))
			th := r.thread(t, domain.CreateParams{Cwd: repo, Worktree: true, Mode: secdomain.ModeNormal})
			if _, err := r.rt.Update(t.Context(), th.ID, domain.UpdateParams{Mode: modePtr(secdomain.ModeFullAuto)}); err != nil {
				t.Fatal(err)
			}
			r.sendOnly(t, th.ID)

			var runAsk *domain.Approval
			for done := false; !done; {
				select {
				case a := <-r.bus.approvals:
					if a.Tool == "run" {
						runAsk = &a
					}
					// The fetch is approved; a run that asks is refused.
					r.respond(t, a, a.Tool == "fetch_url")
				case <-r.bus.ended:
					done = true
				case <-time.After(10 * time.Second):
					t.Fatal("the turn did not finish")
				}
			}
			fetchRow := r.row(t, th.ID, "fetch_url")
			if fetchRow.Status != domain.ToolError || fetchRow.Tainted != c.wantTaint || !strings.Contains(fetchRow.Result, l09Marker) {
				t.Errorf("the failed fetch's row: status %q tainted %v result %q, want %q, tainted %v, with the error's text",
					fetchRow.Status, fetchRow.Tainted, fetchRow.Result, domain.ToolError, c.wantTaint)
			}
			// On Windows every command line asks at the destructive step, before taint is read
			// (delta `2026-10-windows-port`, decision 14), so the run's reason is the POSIX
			// reading's; the failed fetch's row above holds on every OS.
			if runtime.GOOS == "windows" {
				return
			}
			switch {
			case c.wantTaint && (runAsk == nil || runAsk.Reason != secdomain.ReasonTainted):
				t.Errorf("run after a failed fetch carrying server text: %+v, want an ask with reason %q", runAsk, secdomain.ReasonTainted)
			case !c.wantTaint && runAsk != nil:
				t.Errorf("run after an untainted failure asked: %+v", runAsk)
			}
		})
	}
}
