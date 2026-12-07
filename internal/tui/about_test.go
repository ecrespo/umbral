package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

// TestTUIAboutOverlay_REQ_TUI_007 verifies that alt+i (from shell or agent mode) and /about
// open the About overlay with canonical copyright, Apache-2.0 license, developer, and contact
// details from internal/appinfo, without sending /about to the daemon, and close on esc or q.
func TestTUIAboutOverlay_REQ_TUI_007(t *testing.T) {
	d := newFakeDaemon()
	m := New(d, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.width = 120
	m.height = 40

	// 1. Open from shell mode via alt+i.
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
	m = updated.(*Model)
	if !m.AboutViewOpen() {
		t.Fatal("alt+i from shell mode did not open About overlay")
	}

	rendered := strings.Join(m.renderAboutLines(72, 30), "\n")
	for _, want := range []string{
		"Umbral",
		"Copyright © 2026 Ernesto Crespo",
		"Apache-2.0",
		"Ernesto Crespo",
		"ecrespo@gmail.com",
		"https://github.com/ecrespo/umbral",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("about overlay missing %q:\n%s", want, rendered)
		}
	}

	// 2. Close via esc.
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = updated.(*Model)
	if m.AboutViewOpen() {
		t.Fatal("esc did not close About overlay")
	}

	// 3. Open via /about in agent composer without dispatching a turn to the daemon.
	m.agent.open = true
	m.agent.mode = true
	m.agent.input = []rune("/about")
	m.agent.cursor = len(m.agent.input)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(*Model)
	if !m.AboutViewOpen() {
		t.Fatal("/about + enter did not open About overlay")
	}
	if len(m.agent.input) != 0 {
		t.Fatalf("input not cleared after /about: %q", string(m.agent.input))
	}
	if m.agent.running {
		t.Fatal("/about must not start an agent turn")
	}

	// 4. Close via 'q'.
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	m = updated.(*Model)
	if m.AboutViewOpen() {
		t.Fatal("q did not close About overlay")
	}
}
