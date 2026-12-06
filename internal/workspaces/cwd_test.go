package workspaces

import (
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/workspaces/domain"
	"github.com/ecrespo/umbral/internal/workspaces/ports"
)

type fakeLiveCWDTerminals struct {
	ports.Terminals
	cwds map[string]string
}

func (f fakeLiveCWDTerminals) LiveCWD(sessionID string) (string, bool) {
	dir, ok := f.cwds[sessionID]
	return dir, ok
}

func TestLabelUsesLiveSessionCWD_REQ_WS_001(t *testing.T) {
	t.Parallel()

	s := &Service{
		terminals: fakeLiveCWDTerminals{
			cwds: map[string]string{"ses_1": "/home/tester/books"},
		},
	}

	got := s.label(domain.Pane{ID: "w1:p1", SessionID: "ses_1", CWD: "/tmp/qa-f1-tui"})
	if got.CWD != "/home/tester/books" {
		t.Fatalf("live pane CWD = %q, want /home/tester/books", got.CWD)
	}

	closed := time.Now()
	closedPane := s.label(domain.Pane{ID: "w1:p2", SessionID: "ses_1", CWD: "/tmp/qa-f1-tui", ClosedAt: &closed})
	if closedPane.CWD != "/tmp/qa-f1-tui" {
		t.Fatalf("closed pane CWD = %q, want /tmp/qa-f1-tui", closedPane.CWD)
	}
}
