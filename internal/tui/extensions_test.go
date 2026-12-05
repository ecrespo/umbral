package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func (f *fakeDaemon) AddMcpServer(_ context.Context, p ports.McpAddParams) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.addedMcps = append(f.addedMcps, p)
	f.servers = append(f.servers, ports.McpServer{
		Name:      p.Name,
		Transport: p.Transport,
		Trust:     "untrusted",
		State:     "connected",
		Held:      []string{"read_file"},
	})
	return nil
}

func (f *fakeDaemon) RemoveMcpServer(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removedMcps = append(f.removedMcps, name)
	kept := f.servers[:0]
	for _, s := range f.servers {
		if s.Name != name {
			kept = append(kept, s)
		}
	}
	f.servers = kept
	return nil
}

func (f *fakeDaemon) InspectSkill(_ context.Context, path string) (ports.SkillManifest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inspectedSkills = append(f.inspectedSkills, path)
	return ports.SkillManifest{
		Name:        "release-check",
		Description: "Verify release checklist",
		Version:     "1.0.0",
		Files:       []string{"SKILL.md"},
		SizeBytes:   512,
		SHA256:      "sha256:deadbeef1234",
	}, nil
}

func (f *fakeDaemon) InstallSkill(_ context.Context, path, expectedSHA256 string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installedSkills = append(f.installedSkills, path+"@"+expectedSHA256)
	f.skills = append(f.skills, ports.Skill{
		Name:        "release-check",
		Description: "Verify release checklist",
		Version:     "1.0.0",
		SHA256:      expectedSHA256,
		Enabled:     true,
	})
	return nil
}

func (f *fakeDaemon) SetSkillEnabled(_ context.Context, name string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.skills {
		if f.skills[i].Name == name {
			f.skills[i].Enabled = enabled
		}
	}
	return nil
}

func (f *fakeDaemon) RemoveSkill(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removedSkills = append(f.removedSkills, name)
	kept := f.skills[:0]
	for _, s := range f.skills {
		if s.Name != name {
			kept = append(kept, s)
		}
	}
	f.skills = kept
	return nil
}

// TestExtensionsManagerAddsListsAndRemovesMCPsAndSkills_REQ_TUI_004 verifies the `alt+e`
// Extensions Manager overlay: adding, listing, trusting, and removing MCP servers, plus
// inspecting, digest-pinned installing, toggling, and removing skills.
func TestExtensionsManagerAddsListsAndRemovesMCPsAndSkills_REQ_TUI_004(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.openSession()

	// Open Extensions Manager directly from shell mode via alt+e.
	h.step(altKey('e'))
	if !h.m.ExtensionsViewOpen() {
		t.Fatal("alt+e did not open Extensions Manager")
	}

	// 1. Add a stdio MCP server: a -> name -> Enter -> command+args -> Enter.
	h.typeText("a")
	h.typeText("files")
	h.step(keyPress(t, "enter"))
	h.typeText("npx -y @modelcontextprotocol/server-filesystem /tmp")
	h.step(keyPress(t, "enter"))

	h.daemon.mu.Lock()
	addedMcps := append([]ports.McpAddParams(nil), h.daemon.addedMcps...)
	h.daemon.mu.Unlock()
	if len(addedMcps) != 1 || addedMcps[0].Name != "files" || addedMcps[0].Transport != "stdio" || addedMcps[0].Command != "npx" || len(addedMcps[0].Args) != 3 {
		t.Fatalf("addedMcps = %+v", addedMcps)
	}
	if !strings.Contains(ansi.Strip(h.m.View().Content), "files") {
		t.Fatalf("expected added MCP 'files' in extensions view:\n%s", ansi.Strip(h.m.View().Content))
	}

	// 2. Delete the MCP server: d -> y confirmation.
	h.typeText("d")
	h.typeText("y")
	h.daemon.mu.Lock()
	removedMcps := append([]string(nil), h.daemon.removedMcps...)
	h.daemon.mu.Unlock()
	if len(removedMcps) != 1 || removedMcps[0] != "files" {
		t.Fatalf("removedMcps = %v, want [files]", removedMcps)
	}

	// 3. Switch to Skills tab (right arrow), inspect & install a skill pinned to sha256.
	h.step(keyPress(t, "right"))
	h.typeText("a")
	h.typeText("/tmp/skills/release-check")
	h.step(keyPress(t, "enter"))

	inspectView := ansi.Strip(h.m.View().Content)
	if !strings.Contains(inspectView, "release-check") || !strings.Contains(inspectView, "sha256:deadbeef1234") {
		t.Fatalf("expected inspected skill manifest & digest before install:\n%s", inspectView)
	}
	// Confirm install with y.
	h.typeText("y")
	h.daemon.mu.Lock()
	installed := append([]string(nil), h.daemon.installedSkills...)
	h.daemon.mu.Unlock()
	if len(installed) != 1 || installed[0] != "/tmp/skills/release-check@sha256:deadbeef1234" {
		t.Fatalf("installedSkills = %v", installed)
	}

	// 4. Toggle skill enabled -> disabled with space, then remove with d -> y.
	h.step(keyPress(t, "space"))
	h.daemon.mu.Lock()
	enabledAfterToggle := len(h.daemon.skills) == 1 && h.daemon.skills[0].Enabled
	h.daemon.mu.Unlock()
	if enabledAfterToggle {
		t.Fatal("space did not disable the selected skill")
	}

	h.typeText("d")
	h.typeText("y")
	h.daemon.mu.Lock()
	removedSkills := append([]string(nil), h.daemon.removedSkills...)
	h.daemon.mu.Unlock()
	if len(removedSkills) != 1 || removedSkills[0] != "release-check" {
		t.Fatalf("removedSkills = %v, want [release-check]", removedSkills)
	}
}
