package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

type fakeRecDaemon struct {
	*fakeDaemon
	state string
	id    string
}

func (f *fakeRecDaemon) RecordingStart(_ context.Context, sessionID, threadID, _, title string) (ports.Recording, error) {
	f.id = "rec_tui_1"
	f.state = "recording"
	return ports.Recording{ID: f.id, Kind: "combined", SessionID: sessionID, ThreadID: threadID, Title: title, State: f.state}, nil
}

func (f *fakeRecDaemon) RecordingStop(_ context.Context, id string) (ports.Recording, error) {
	f.state = "stopped"
	return ports.Recording{ID: id, Kind: "combined", State: "stopped", DurationMS: 2000, RedactionCount: 1}, nil
}

func (f *fakeRecDaemon) RecordingPause(_ context.Context, id string) (ports.Recording, error) {
	f.state = "paused"
	return ports.Recording{ID: id, Kind: "combined", State: "paused"}, nil
}

func (f *fakeRecDaemon) RecordingResume(_ context.Context, id string) (ports.Recording, error) {
	f.state = "recording"
	return ports.Recording{ID: id, Kind: "combined", State: "recording"}, nil
}

func (f *fakeRecDaemon) RecordingList(_ context.Context) ([]ports.Recording, error) {
	if f.id == "" {
		return nil, nil
	}
	return []ports.Recording{{ID: f.id, State: f.state}}, nil
}

// TestTUIRecordingShortcutAndBadge_REQ_REC_004 verifies that alt+r and /record toggle recording,
// render the live ● REC badge in the top bar, and pause/stop cleanly.
func TestTUIRecordingShortcutAndBadge_REQ_REC_004(t *testing.T) {
	d := &fakeRecDaemon{fakeDaemon: newFakeDaemon()}
	m := New(d, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.width, m.height = 120, 32
	m.richChrome = true

	// 1. alt+r starts recording.
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt})
	m = updated.(*Model)
	if cmd == nil {
		t.Fatal("alt+r returned nil cmd")
	}
	updated, _ = m.Update(cmd())
	m = updated.(*Model)
	if !m.RecordingActive() || m.ActiveRecordingID() != "rec_tui_1" {
		t.Fatalf("expected active recording, got active=%v id=%q", m.RecordingActive(), m.ActiveRecordingID())
	}
	bar := m.renderStyledTabBar()
	if !strings.Contains(bar, "● REC") {
		t.Fatalf("styled tab bar missing ● REC badge: %q", bar)
	}

	// 2. /record pause pauses and updates badge to ‖ REC.
	m.agent.open = true
	m.agent.mode = true
	m.agent.input = []rune("/record pause")
	m.agent.cursor = len(m.agent.input)
	updated, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(*Model)
	if cmd != nil {
		updated, _ = m.Update(cmd())
		m = updated.(*Model)
	}
	if m.recordingBadgeText() != "‖ REC" {
		t.Fatalf("badge after pause = %q, want ‖ REC", m.recordingBadgeText())
	}

	// 3. alt+r again stops recording cleanly.
	updated, cmd = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt})
	m = updated.(*Model)
	if cmd != nil {
		updated, _ = m.Update(cmd())
		m = updated.(*Model)
	}
	if m.RecordingActive() {
		t.Fatal("second alt+r did not stop recording")
	}
}
