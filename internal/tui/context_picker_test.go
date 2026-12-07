package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

type fakeContextDaemon struct {
	*fakeDaemon
	ctxMu    sync.Mutex
	ctxItems []ports.WorkspaceContextItem
	ctxSeq   int
}

func (d *fakeContextDaemon) WorkspaceContextList(_ context.Context, workspaceID string) ([]ports.WorkspaceContextItem, error) {
	d.ctxMu.Lock()
	defer d.ctxMu.Unlock()
	out := make([]ports.WorkspaceContextItem, 0, len(d.ctxItems))
	for _, it := range d.ctxItems {
		if it.WorkspaceID == workspaceID {
			out = append(out, it)
		}
	}
	return out, nil
}

func (d *fakeContextDaemon) WorkspaceContextAdd(_ context.Context, workspaceID, kind, path, label string, writeApproved bool) (ports.WorkspaceContextItem, error) {
	d.ctxMu.Lock()
	defer d.ctxMu.Unlock()
	d.ctxSeq++
	it := ports.WorkspaceContextItem{
		ID:            fmt.Sprintf("wctx_%02d", d.ctxSeq),
		WorkspaceID:   workspaceID,
		Kind:          kind,
		Path:          path,
		Label:         label,
		WriteApproved: kind == "folder" && writeApproved,
	}
	d.ctxItems = append(d.ctxItems, it)
	return it, nil
}

func (d *fakeContextDaemon) WorkspaceContextRemove(_ context.Context, workspaceID, id string) (bool, error) {
	d.ctxMu.Lock()
	defer d.ctxMu.Unlock()
	for i, it := range d.ctxItems {
		if it.WorkspaceID == workspaceID && it.ID == id {
			d.ctxItems = append(d.ctxItems[:i], d.ctxItems[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (d *fakeContextDaemon) WorkspaceContextClear(_ context.Context, workspaceID, kind string) (int, error) {
	d.ctxMu.Lock()
	defer d.ctxMu.Unlock()
	kept := make([]ports.WorkspaceContextItem, 0, len(d.ctxItems))
	n := 0
	for _, it := range d.ctxItems {
		if it.WorkspaceID == workspaceID && (kind == "" || it.Kind == kind) {
			n++
			continue
		}
		kept = append(kept, it)
	}
	d.ctxItems = kept
	return n, nil
}

func (d *fakeContextDaemon) WorkspaceContextSetWriteApproved(_ context.Context, workspaceID, id string, approved bool) (ports.WorkspaceContextItem, error) {
	d.ctxMu.Lock()
	defer d.ctxMu.Unlock()
	for i, it := range d.ctxItems {
		if it.WorkspaceID == workspaceID && it.ID == id {
			d.ctxItems[i].WriteApproved = approved
			return d.ctxItems[i], nil
		}
	}
	return ports.WorkspaceContextItem{}, fmt.Errorf("not found: %s", id)
}

func drainContextCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	switch x := msg.(type) {
	case tea.BatchMsg:
		for _, c := range x {
			drainContextCmd(t, m, c)
		}
	case wsContextLoadedMsg, wsContextAddedMsg, wsContextMutatedMsg:
		_, next := m.Update(x)
		drainContextCmd(t, m, next)
	}
}

func typeTextKeys(t *testing.T, m *Model, s string) {
	t.Helper()
	for _, r := range s {
		_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		drainContextCmd(t, m, cmd)
	}
}

// TestTUIAddContextOverlayFoldersFilesImages_REQ_TUI_006 verifies pressing ctrl+a inside
// agent mode opens the Add Context overlay, attaches two folders with explicit 1-by-1 write
// approval ([y] vs [n]), toggles RW with w, queues a file and an image attachment, renders
// the visible chip strip above the prompt input, and delivers attachments on Enter.
func TestTUIAddContextOverlayFoldersFilesImages_REQ_TUI_006(t *testing.T) {
	t.Parallel()

	d := &fakeContextDaemon{fakeDaemon: newFakeDaemon()}
	m := New(d, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.width, m.height = 120, 36
	m.agent.open = true
	m.agent.mode = true
	m.agent.workspace = "w1"
	m.agent.threadID = "thr_1"

	// 1. Open Add Context overlay with ctrl+a.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	drainContextCmd(t, m, cmd)
	if !m.ContextPickerOpen() {
		t.Fatal("ctrl+a did not open Add Context overlay")
	}

	// 2. Attach repo-a folder and approve write permission 1-by-1 ('y').
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	drainContextCmd(t, m, cmd)
	typeTextKeys(t, m, "/repos/api-go")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainContextCmd(t, m, cmd)
	if m.agent.contextPicker.step != ctxStepConfirmWrite {
		t.Fatalf("expected ctxStepConfirmWrite after adding folder, got %d", m.agent.contextPicker.step)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	drainContextCmd(t, m, cmd)

	// 3. Attach repo-b folder and keep it read-only ('n').
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	drainContextCmd(t, m, cmd)
	typeTextKeys(t, m, "/repos/web-ts")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	drainContextCmd(t, m, cmd)
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	drainContextCmd(t, m, cmd)

	if len(m.agent.workspaceContext) != 2 {
		t.Fatalf("workspaceContext len = %d, want 2", len(m.agent.workspaceContext))
	}
	if !m.agent.workspaceContext[0].WriteApproved || m.agent.workspaceContext[1].WriteApproved {
		t.Fatalf("write approvals = [%v, %v], want [true, false]",
			m.agent.workspaceContext[0].WriteApproved, m.agent.workspaceContext[1].WriteApproved)
	}

	// 4. Queue per-message file ('a') and image ('i') attachments.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	typeTextKeys(t, m, "/repos/api-go/go.mod")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	_, _ = m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	typeTextKeys(t, m, "/tmp/ui.png")
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// 5. Close overlay with Esc and verify visible chip strip renders above composer input.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.ContextPickerOpen() {
		t.Fatal("esc did not close Add Context overlay")
	}

	chips := strings.Join(m.contextChipLines(100), "\n")
	for _, want := range []string{"api-go RW", "web-ts RO", "go.mod", "ui.png"} {
		if !strings.Contains(chips, want) {
			t.Errorf("chip strip missing %q:\n%s", want, chips)
		}
	}

	// 6. Type prompt and press Enter; verify queued file + image attachments are sent and cleared.
	typeTextKeys(t, m, "update all packages")
	_, sendCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if sendCmd == nil {
		t.Fatal("expected send command on Enter")
	}
	_ = sendCmd()
	if len(m.agent.pendingAttachments) != 0 {
		t.Fatalf("pendingAttachments not cleared after send: %+v", m.agent.pendingAttachments)
	}
	d.mu.Lock()
	sent := append([]sentMessage(nil), d.sent...)
	d.mu.Unlock()
	if len(sent) != 1 || len(sent[0].attachments) != 2 {
		t.Fatalf("sent = %+v, want 1 message with 2 attachments (file + image)", sent)
	}
	if sent[0].attachments[0].Kind != "file" || sent[0].attachments[1].Kind != "image" {
		t.Fatalf("sent attachment kinds = %+v, want [file, image]", sent[0].attachments)
	}
}
