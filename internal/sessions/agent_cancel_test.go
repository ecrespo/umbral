package sessions

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/sessions/ports"
)

type fakeCancelPTY struct {
	mu      sync.Mutex
	written bytes.Buffer
	gotCtrl chan struct{}
	once    sync.Once
}

func (f *fakeCancelPTY) Read([]byte) (int, error) { return 0, io.EOF }
func (f *fakeCancelPTY) Write(p []byte) (int, error) {
	f.mu.Lock()
	_, _ = f.written.Write(p)
	hasCtrlC := bytes.Contains(p, []byte{0x03})
	f.mu.Unlock()
	if hasCtrlC && f.gotCtrl != nil {
		f.once.Do(func() { close(f.gotCtrl) })
	}
	return len(p), nil
}
func (f *fakeCancelPTY) Close() error                  { return nil }
func (f *fakeCancelPTY) Resize(domain.Size) error      { return nil }
func (f *fakeCancelPTY) Wait() (int, error)            { return 0, nil }
func (f *fakeCancelPTY) Signal(ports.SignalKind) error { return nil }
func (f *fakeCancelPTY) Pid() int                      { return 1234 }
func (f *fakeCancelPTY) Pause() error                  { return nil }
func (f *fakeCancelPTY) Resume() error                 { return nil }
func (f *fakeCancelPTY) File() *os.File                { return nil }

// TestAbandonedUnstartedRunSendsCtrlCToRecoverPTY_REQ_AGT_007: when a cancelled agent command
// never opened a block (e.g. an unclosed quote leaving the shell at PS2 > or exceeding the
// canonical line buffer), abandoning it after agentCancelBudget sends Ctrl-C (\x03) so the
// shell returns to its prompt and releases the PTY instead of sticking in ErrAgentBusy forever.
func TestAbandonedUnstartedRunSendsCtrlCToRecoverPTY_REQ_AGT_007(t *testing.T) {
	t.Parallel()

	pty := &fakeCancelPTY{gotCtrl: make(chan struct{})}
	live := &liveSession{
		session: domain.Session{
			ID:         "ses_cancel_1",
			State:      domain.StateAlive,
			InputOwner: domain.InputOwnerAgent,
		},
		pty: pty,
		recorder: domain.NewRecorder(domain.RecorderConfig{
			SessionID: "ses_cancel_1",
			Host:      "host",
			NewID:     func() string { return "blk_1" },
		}),
		done: make(chan struct{}),
	}
	svc := &Service{
		cfg:  Config{Logger: slog.New(slog.DiscardHandler)},
		live: map[string]*liveSession{"ses_cancel_1": live},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	run := &agentRun{threadID: "thr_1", via: domain.ViaShell, done: make(chan domain.AgentRun, 1)}
	_, err := svc.runAgent(ctx, live, run, `ls "unclosed`)
	if err == nil {
		t.Fatal("expected timeout error from runAgent")
	}

	select {
	case <-pty.gotCtrl:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("abandoned unstarted run did not write Ctrl-C (0x03) to recover stuck shell prompt")
	}

	// Simulate the shell emitting OSC 133;A in response to Ctrl-C: releaseAbandoned frees the PTY.
	svc.releaseAbandoned(live, []domain.Event{{Kind: domain.EventPromptStart}})

	live.mu.RLock()
	stillHeld := live.agent != nil
	desynced := live.desynced
	live.mu.RUnlock()
	if stillHeld {
		t.Fatal("live.agent was not released after shell prompt returned")
	}
	if !desynced {
		t.Fatal("abandoned run did not mark session desynced for PTY recycle on next command")
	}
}

// TestDesyncedThreadSessionRefusesCloseWhenTakenOver_REQ_FTU_002 ensures that marking a
// thread PTY desynced never closes a terminal the user has taken over (REQ-FTU-002).
func TestDesyncedThreadSessionRefusesCloseWhenTakenOver_REQ_FTU_002(t *testing.T) {
	t.Parallel()

	live := &liveSession{
		session: domain.Session{
			ID:            "ses_desync_taken",
			OwnerThreadID: "thr_01TESTDESYNCTAKEN0000000",
			State:         domain.StateAlive,
			InputOwner:    domain.InputOwnerHuman,
		},
		threadCwd: shellKey("/tmp", false),
		takenOver: true,
		desynced:  true,
		done:      make(chan struct{}),
	}
	svc := &Service{
		cfg:  Config{Logger: slog.New(slog.DiscardHandler)},
		live: map[string]*liveSession{live.session.ID: live},
	}

	_, err := svc.threadSession(context.Background(), live.session.OwnerThreadID, "/tmp")
	if !errors.Is(err, domain.ErrTakenOver) {
		t.Fatalf("threadSession on desynced taken-over PTY = %v, want ErrTakenOver", err)
	}
}
