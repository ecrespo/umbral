package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type compactFakeDaemon struct {
	*fakeDaemon
	gotThread string
	gotFocus  string
	res       ports.CompactResult
	err       error
}

func (c *compactFakeDaemon) CompactThread(_ context.Context, threadID, focus string) (ports.CompactResult, error) {
	c.gotThread = threadID
	c.gotFocus = focus
	return c.res, c.err
}

func TestTUISlashCompactAndEvent_REQ_CTX_004(t *testing.T) {
	t.Parallel()
	base := newFakeDaemon()
	fd := &compactFakeDaemon{
		fakeDaemon: base,
		res:        ports.CompactResult{BeforeTokens: 42000, AfterTokens: 2100, Compacted: true},
	}
	m := New(fd, nil)
	m.agent.open = true
	m.agent.threadID = "thr_fake"

	m.agent.setInput("/compact focus on READMEs")
	cmd := m.sendInput()
	if cmd == nil {
		t.Fatal("expected compactThreadCmd from /compact")
	}
	msg := cmd()
	m.Update(msg)
	if fd.gotThread != "thr_fake" || fd.gotFocus != "focus on READMEs" {
		t.Fatalf("CompactThread got (%q, %q)", fd.gotThread, fd.gotFocus)
	}
	if len(base.sent) != 0 {
		t.Fatalf("/compact must not call Send, got %d sends", len(base.sent))
	}
	if !strings.Contains(m.status, "42000 → 2100") {
		t.Fatalf("status = %q, want compaction summary", m.status)
	}

	// Duplicate EventContextCompacted does not duplicate the transcript entry.
	before := len(m.agent.entries)
	m.applyAgentEvent(ports.Event{Kind: ports.EventContextCompacted, ThreadID: "thr_fake", BeforeTokens: 42000, AfterTokens: 2100})
	if len(m.agent.entries) != before {
		t.Fatalf("duplicate EventContextCompacted added extra entry: %d -> %d", before, len(m.agent.entries))
	}

	// A new automatic compaction event appends a note to the transcript.
	m.applyAgentEvent(ports.Event{Kind: ports.EventContextCompacted, ThreadID: "thr_fake", BeforeTokens: 60000, AfterTokens: 3200})
	if len(m.agent.entries) != before+1 || !strings.Contains(m.agent.entries[len(m.agent.entries)-1].text, "60000 → 3200") {
		t.Fatalf("expected auto compaction note, entries=%+v", m.agent.entries)
	}
	_ = tea.KeyPressMsg{}
}
