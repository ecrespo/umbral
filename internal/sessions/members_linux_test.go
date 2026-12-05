package sessions

import (
	"os"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/sessions/ports"
)

// pidPTY is a Unix PTY as the agent's-terminal check sees it: a pid, and no process tree.
type pidPTY struct {
	ports.PTY
	pid int
}

func (p pidPTY) Pid() int { return p.pid }

// TestAnExitedShellsReusedPidIsNotAnAgent_REQ_ORC_004: an exited thread shell counts while its
// session holds a live process, but once the session has emptied its reaped pid can be reused.
// A live session leader with members under that pid is another process's — the user's own
// shell, say — and must not be taken for the agent's (T-HRD-36, the review's M1).
func TestAnExitedShellsReusedPidIsNotAnAgent_REQ_ORC_004(t *testing.T) {
	t.Parallel()
	sid, err := unix.Getsid(0)
	if err != nil || sid == os.Getpid() {
		t.Skipf("the test does not run inside another process's session (sid %d, %v)", sid, err)
	}
	if _, err := os.Stat("/proc/" + strconv.Itoa(sid)); err != nil {
		t.Skipf("the session leader %d is not live: %v", sid, err)
	}
	// The leader of this test's session stands for a process that reused the shell's pid: it is
	// live, and its session holds members (this test among them).
	live := &liveSession{
		session: domain.Session{ID: "ses_a", OwnerThreadID: "thr_a", State: domain.StateExited},
		pty:     pidPTY{pid: sid},
	}
	s := &Service{live: map[string]*liveSession{"ses_a": live}}
	if pids := s.AgentShellPIDs(); len(pids) != 0 {
		t.Errorf("AgentShellPIDs = %v: an exited shell's pid, live again under another process, was listed", pids)
	}
}

// TestOnePassDoesNotEndAnExitedShellsSession_REQ_ORC_004: a pass over /proc is not atomic, and a
// survivor that forks and exits while it is read is missed by it. The verdict that a session is
// over is kept, so it takes two passes that agree (T-HRD-36).
func TestOnePassDoesNotEndAnExitedShellsSession_REQ_ORC_004(t *testing.T) {
	const shell = 4242
	passes := 0
	readSessions = func() (map[int]bool, map[int]bool, bool) {
		passes++
		if passes == 1 { // the pass that missed the survivor
			return map[int]bool{}, map[int]bool{}, true
		}
		return map[int]bool{shell: true}, map[int]bool{4243: true}, true
	}
	t.Cleanup(func() { readSessions = liveSessionIDs })
	live := &liveSession{
		session: domain.Session{ID: "ses_a", OwnerThreadID: "thr_a", State: domain.StateExited},
		pty:     pidPTY{pid: shell},
	}
	s := &Service{live: map[string]*liveSession{"ses_a": live}}
	if pids := s.AgentShellPIDs(); len(pids) != 1 || pids[0] != shell {
		t.Fatalf("AgentShellPIDs = %v: one pass that saw the session empty ended it", pids)
	}
	if live.membersGone.Load() {
		t.Fatal("the session was cached as over on one pass")
	}
}
