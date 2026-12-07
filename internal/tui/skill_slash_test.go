package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

func TestTUISlashSkillAndBuiltinBadge_REQ_SKL_009(t *testing.T) {
	d := newFakeDaemon()
	d.skills = []ports.Skill{
		{Name: "umbral-core-guide", Description: "Core Umbral guide", Origin: "builtin", Enabled: true},
		{Name: "custom-skill", Description: "Custom skill", Origin: "user", Enabled: true},
	}
	m := New(d, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.width, m.height = 120, 36
	m.agent.open = true
	m.agent.mode = true
	m.agent.threadID = "thr_1"
	m.agent.skills = d.skills

	// 1. Extensions overlay renders [builtin] tag for built-in skills.
	m.openExtensionsView()
	m.agent.extensions.tab = extTabSkills
	ext := strings.Join(m.renderExtensionsLines(72, 24), "\n")
	if !strings.Contains(ext, "[builtin]") || !strings.Contains(ext, "umbral-core-guide") {
		t.Fatalf("extensions overlay missing [builtin] tag:\n%s", ext)
	}
	m.agent.extensions = nil

	// 2. Typing `/skill umbral-core-guide inspect status` expands into a skill-directed prompt.
	m.agent.input = []rune("/skill umbral-core-guide inspect status")
	m.agent.cursor = len(m.agent.input)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(*Model)
	if cmd == nil {
		t.Fatal("expected send command for /skill invocation")
	}
	if len(m.agent.entries) == 0 {
		t.Fatal("expected user entry recorded for /skill")
	}
	last := m.agent.entries[len(m.agent.entries)-1].text
	if !strings.Contains(last, "skill_load") || !strings.Contains(last, "umbral-core-guide") || !strings.Contains(last, "inspect status") {
		t.Fatalf("unexpected /skill expanded prompt: %q", last)
	}
}
