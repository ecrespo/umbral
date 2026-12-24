package fyneapp_test

import (
	"encoding/json"
	"image/color"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

// TestTUIAndDesktopUsageViewsRenderProviderBreakdown_REQ_OBS_006 verifies the Desktop Usage
// tab fetches usage.summary for the selected period and renders per-provider and per-model
// token/cost breakdowns cleanly.
func TestTUIAndDesktopUsageViewsRenderProviderBreakdown_REQ_OBS_006(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	bridge := newFakeBridge()
	var seenPeriods []string
	bridge.usageSummaryFn = func(period string) (desktop.UsageSummaryView, error) {
		seenPeriods = append(seenPeriods, period)
		return desktop.UsageSummaryView{
			Period: period,
			Total:  desktop.UsageTotalsView{Calls: 5, OKCalls: 4, ErrorCalls: 1, InTokens: 12000, OutTokens: 3400, CostMicroUSD: 25000},
			ByProvider: []desktop.ProviderUsageView{
				{Provider: "gemini", UsageTotalsView: desktop.UsageTotalsView{Calls: 3, OKCalls: 3, InTokens: 7000, OutTokens: 2000, CostMicroUSD: 25000}},
				{Provider: "ollama", UsageTotalsView: desktop.UsageTotalsView{Calls: 2, OKCalls: 1, ErrorCalls: 1, InTokens: 5000, OutTokens: 1400, CostMicroUSD: 0}},
			},
			ByModel: []desktop.ModelUsageView{
				{Provider: "gemini", ModelID: "gemini/gemini-2.5-flash", UsageTotalsView: desktop.UsageTotalsView{Calls: 3, OKCalls: 3, InTokens: 7000, OutTokens: 2000, CostMicroUSD: 25000}},
			},
		}, nil
	}

	w, shell := fyneapp.NewShellWindow(app, "0.1.0-test")
	shell.MountWorkspace(w, bridge, t.TempDir())

	uv := shell.UsageView()
	if uv == nil {
		t.Fatal("UsageView is nil")
	}
	if err := uv.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if !strings.Contains(uv.TotalsText(), "$0.0250") || !strings.Contains(uv.TotalsText(), "12000 in") {
		t.Fatalf("totals label = %q", uv.TotalsText())
	}
	if uv.ProviderRowCount() != 2 {
		t.Fatalf("provider rows = %d, want 2", uv.ProviderRowCount())
	}
	if uv.ModelRowCount() != 1 {
		t.Fatalf("model rows = %d, want 1", uv.ModelRowCount())
	}

	if err := uv.SetPeriod("today"); err != nil {
		t.Fatalf("SetPeriod(today): %v", err)
	}
	if uv.Period() != "today" || len(seenPeriods) == 0 || seenPeriods[len(seenPeriods)-1] != "today" {
		t.Fatalf("expected period 'today', got %q (seen=%v)", uv.Period(), seenPeriods)
	}
}

// TestDesktopThemePresetsAndCustomAccentPersist_REQ_DSK_006 proves all 6 built-in presets
// and custom hex accent colors apply live to UmbralTheme and round-trip through config.toml.
func TestDesktopThemePresetsAndCustomAccentPersist_REQ_DSK_006(t *testing.T) {
	presets := fyneapp.ThemePresetNames()
	if len(presets) != 6 {
		t.Fatalf("preset count = %d, want 6 (%v)", len(presets), presets)
	}

	th := fyneapp.NewUmbralTheme()
	seenBg := map[color.NRGBA]string{}
	for _, name := range presets {
		if err := th.SetPreset(name); err != nil {
			t.Fatalf("SetPreset(%q): %v", name, err)
		}
		if th.PresetName() != name {
			t.Fatalf("PresetName = %q, want %q", th.PresetName(), name)
		}
		bg, ok := th.Color(theme.ColorNameBackground, theme.VariantDark).(color.NRGBA)
		if !ok {
			t.Fatalf("preset %q background is not color.NRGBA", name)
		}
		if prev, dup := seenBg[bg]; dup {
			t.Fatalf("preset %q shares identical background with %q", name, prev)
		}
		seenBg[bg] = name
	}

	if err := th.SetPreset("NonExistent"); err == nil {
		t.Fatal("expected error for unknown theme preset")
	}

	// Custom accent hex overrides primary color live.
	if err := th.SetAccentHex("#22AAFF"); err != nil {
		t.Fatalf("SetAccentHex: %v", err)
	}
	wantAccent := color.NRGBA{R: 0x22, G: 0xaa, B: 0xff, A: 0xff}
	gotPrimary := th.Color(theme.ColorNamePrimary, theme.VariantDark)
	if gotPrimary != wantAccent {
		t.Fatalf("primary color = %#v, want %#v", gotPrimary, wantAccent)
	}
	if err := th.SetAccentHex("zzzzzz"); err == nil {
		t.Fatal("expected error for invalid hex accent")
	}

	// Round-trip persistence in config.toml.
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	saved := desktop.Prefs{
		Theme:    "Nord",
		Accent:   "#22AAFF",
		Language: "en",
	}
	if err := desktop.SavePrefsTo(cfgPath, saved); err != nil {
		t.Fatalf("SavePrefsTo: %v", err)
	}
	loaded, err := desktop.LoadPrefsFrom(cfgPath)
	if err != nil {
		t.Fatalf("LoadPrefsFrom: %v", err)
	}
	if loaded.Theme != "Nord" || loaded.Accent != "#22aaff" {
		t.Fatalf("loaded prefs = %+v, want Nord / #22aaff", loaded)
	}

	th2 := fyneapp.NewUmbralTheme()
	if err := th2.ApplyPrefs(loaded); err != nil {
		t.Fatalf("ApplyPrefs: %v", err)
	}
	if th2.PresetName() != "Nord" || th2.AccentHex() != "#22aaff" {
		t.Fatalf("reloaded theme = (%q, %q), want (Nord, #22aaff)", th2.PresetName(), th2.AccentHex())
	}
	if th2.Color(theme.ColorNamePrimary, theme.VariantDark) != wantAccent {
		t.Fatalf("reloaded primary color mismatch")
	}
}

// TestDesktopLanguageSwitchingUpdatesUIAndPersists_REQ_DSK_007 verifies switching between
// English ("en") and Spanish ("es") updates visible UI tab and settings labels live without
// restart and persists `[desktop] language` in `config.toml`.
func TestDesktopLanguageSwitchingUpdatesUIAndPersists_REQ_DSK_007(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := test.NewApp()
	defer app.Quit()

	bridge := newFakeBridge()
	w, shell := fyneapp.NewShellWindow(app, "0.1.0-test")
	shell.MountWorkspace(w, bridge, t.TempDir())

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	shell.SetSavePrefs(func(p desktop.Prefs) error {
		return desktop.SavePrefsTo(cfgPath, p)
	})

	sv := shell.SettingsView()
	if sv == nil {
		t.Fatal("SettingsView is nil")
	}
	initialTabs := strings.Join(shell.TabTitles(), ",")
	if !strings.Contains(initialTabs, "Threads") || !strings.Contains(initialTabs, "Settings") {
		t.Fatalf("expected English tabs initially, got %q", initialTabs)
	}

	if err := sv.SetLanguage("es"); err != nil {
		t.Fatalf("SetLanguage(es): %v", err)
	}
	esTabs := strings.Join(shell.TabTitles(), ",")
	if !strings.Contains(esTabs, "Hilos") || !strings.Contains(esTabs, "Ajustes") {
		t.Fatalf("expected Spanish tabs after switch, got %q", esTabs)
	}
	if strings.Contains(esTabs, "Aprobaciones") || strings.Contains(esTabs, "Approvals") {
		t.Fatalf("Approvals tab should not be mounted, got %q", esTabs)
	}
	if sv.SectionHeading() != "Apariencia" || sv.LanguageLabelText() != "Idioma" {
		t.Fatalf("settings labels not translated: heading=%q lang=%q", sv.SectionHeading(), sv.LanguageLabelText())
	}

	persisted, err := desktop.LoadPrefsFrom(cfgPath)
	if err != nil {
		t.Fatalf("LoadPrefsFrom: %v", err)
	}
	if persisted.Language != "es" {
		t.Fatalf("persisted language = %q, want es", persisted.Language)
	}

	// Switching back to English restores labels and persists.
	if err := sv.SetLanguage("en"); err != nil {
		t.Fatalf("SetLanguage(en): %v", err)
	}
	enTabs := strings.Join(shell.TabTitles(), ",")
	if !strings.Contains(enTabs, "Threads") || !strings.Contains(enTabs, "Settings") {
		t.Fatalf("expected English tabs restored, got %q", enTabs)
	}
	persisted2, err := desktop.LoadPrefsFrom(cfgPath)
	if err != nil {
		t.Fatalf("LoadPrefsFrom(en): %v", err)
	}
	if persisted2.Language != "en" {
		t.Fatalf("persisted language = %q, want en", persisted2.Language)
	}
}

// TestDesktopLeftSidebarCollapseToggleAndPersistence_REQ_DSK_008 verifies tapping the top-bar
// sidebar toggle button hides the left workspace sidebar, persists `sidebar_collapsed = true`
// across restart, and tapping the same button again restores the left sidebar.
func TestDesktopLeftSidebarCollapseToggleAndPersistence_REQ_DSK_008(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := test.NewApp()
	defer app.Quit()

	bridge := newFakeBridge()
	w, shell := fyneapp.NewShellWindow(app, "0.1.0-test")
	shell.MountWorkspace(w, bridge, t.TempDir())

	btn := shell.StatusBar().SidebarButton()
	if btn == nil || btn.Hidden {
		t.Fatal("expected visible sidebar toggle button after MountWorkspace")
	}
	if shell.SidebarCollapsed() || !shell.IsLeftTreeVisible() {
		t.Fatal("expected left sidebar to start expanded")
	}
	if btn.Text != "«" {
		t.Fatalf("initial button text = %q, want «", btn.Text)
	}

	// Tap button to collapse left sidebar.
	test.Tap(btn)
	if !shell.SidebarCollapsed() || shell.IsLeftTreeVisible() {
		t.Fatal("expected left sidebar to be collapsed and hidden after tap")
	}
	if btn.Text != "»" {
		t.Fatalf("collapsed button text = %q, want »", btn.Text)
	}

	// Reload into a fresh window and verify persisted collapsed state is restored on startup.
	w2, shell2 := fyneapp.NewShellWindow(app, "0.1.0-test")
	shell2.MountWorkspace(w2, bridge, t.TempDir())
	if !shell2.SidebarCollapsed() || shell2.IsLeftTreeVisible() {
		t.Fatal("expected reloaded window to start with collapsed left sidebar")
	}
	btn2 := shell2.StatusBar().SidebarButton()
	if btn2.Text != "»" {
		t.Fatalf("reloaded button text = %q, want »", btn2.Text)
	}

	// Tap the same button again to expand the left sidebar.
	test.Tap(btn2)
	if shell2.SidebarCollapsed() || !shell2.IsLeftTreeVisible() {
		t.Fatal("expected left sidebar to expand again after second tap")
	}
	if btn2.Text != "«" {
		t.Fatalf("expanded button text = %q, want «", btn2.Text)
	}

	reloadedPrefs, err := desktop.LoadPrefs()
	if err != nil {
		t.Fatalf("LoadPrefs: %v", err)
	}
	if reloadedPrefs.SidebarCollapsed {
		t.Fatal("expected persisted SidebarCollapsed = false after expanding")
	}
}

// TestDesktopAddContextMenuFoldersFilesImages_REQ_DSK_009 verifies the Antigravity-style
// `+ Add Context` menu options (en/es), attaching multiple workspace repository folders
// with explicit 1-by-1 write approval, toggling [RO]/[RW], removing chips, queueing file
// and image message attachments, and submitting them cleanly on thread.send.
func TestDesktopAddContextMenuFoldersFilesImages_REQ_DSK_009(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := test.NewApp()
	defer app.Quit()

	bridge := newFakeBridge()
	var capturedSend map[string]any
	bridge.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_1","title":"Multi-Repo","state":"idle","mode":"auto-edit","cwd":"/repos/api","messages":[]}`), nil
	}
	bridge.handlers["thread.focus"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	}
	bridge.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"approvals":[]}`), nil
	}
	bridge.handlers["thread.send"] = func(raw json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(raw, &capturedSend)
		return json.RawMessage(`{"turn_id":"trn_1","message_id":"msg_1"}`), nil
	}

	w, shell := fyneapp.NewShellWindow(app, "0.1.0-test")
	shell.MountWorkspace(w, bridge, t.TempDir())
	tv := shell.ThreadsView()

	// 1. Verify Antigravity-style `+ Add Context` menu labels in EN and ES.
	enLabels := tv.AddContextMenuLabels()
	if len(enLabels) != 7 || enLabels[0] != "Files" || !strings.Contains(enLabels[1], "Folder") || enLabels[2] != "Images" || enLabels[3] != "Audio" || enLabels[4] != "Video" {
		t.Fatalf("EN menu labels = %v", enLabels)
	}
	shell.Translator().SetLanguage("es")
	tv.ApplyLabels(shell.Translator())
	esLabels := tv.AddContextMenuLabels()
	if len(esLabels) != 7 || esLabels[0] != "Archivos" || !strings.Contains(esLabels[1], "Carpeta") || esLabels[2] != "Imágenes" || esLabels[3] != "Audio" || esLabels[4] != "Vídeo" {
		t.Fatalf("ES menu labels = %v", esLabels)
	}

	// 2. Focus workspace w1 and attach 2 folders with 1-by-1 explicit approval choices.
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1): %v", err)
	}
	repoA, err := tv.AttachWorkspaceFolder("/repos/api-service", true)
	if err != nil {
		t.Fatalf("AttachWorkspaceFolder(api-service): %v", err)
	}
	if !repoA.WriteApproved {
		t.Fatalf("repoA.WriteApproved = false, want true after 1-by-1 approval")
	}
	repoB, err := tv.AttachWorkspaceFolder("/repos/web-client", false)
	if err != nil {
		t.Fatalf("AttachWorkspaceFolder(web-client): %v", err)
	}
	if repoB.WriteApproved {
		t.Fatalf("repoB.WriteApproved = true, want false when kept read-only")
	}
	if got := tv.WorkspaceContextItems(); len(got) != 2 {
		t.Fatalf("workspace context items = %d, want 2", len(got))
	}

	// 3. Toggle [RO] -> [RW] on repoB chip and remove repoA chip.
	if err := tv.ToggleFolderWriteApproved(repoB.ID); err != nil {
		t.Fatalf("ToggleFolderWriteApproved: %v", err)
	}
	var repoBUpdated desktop.WorkspaceContextItemView
	for _, it := range tv.WorkspaceContextItems() {
		if it.ID == repoB.ID {
			repoBUpdated = it
		}
	}
	if !repoBUpdated.WriteApproved {
		t.Fatal("expected repoB to become WriteApproved=true after toggle")
	}
	if err := tv.RemoveWorkspaceContext(repoA.ID); err != nil {
		t.Fatalf("RemoveWorkspaceContext: %v", err)
	}
	if got := tv.WorkspaceContextItems(); len(got) != 1 || got[0].ID != repoB.ID {
		t.Fatalf("remaining workspace context = %+v, want only repoB", got)
	}

	// 4. Open thread, queue per-message file + image attachments, send prompt, and verify wire payload.
	if err := tv.OpenThread("thr_1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	if err := tv.AddPendingAttachment("file", "/repos/web-client/package.json"); err != nil {
		t.Fatalf("AddPendingAttachment(file): %v", err)
	}
	if err := tv.AddPendingAttachment("image", "/tmp/screenshot.png"); err != nil {
		t.Fatalf("AddPendingAttachment(image): %v", err)
	}
	if len(tv.PendingAttachments()) != 2 {
		t.Fatalf("pending attachments = %d, want 2", len(tv.PendingAttachments()))
	}
	if err := tv.SendPrompt("Update packages across all attached repos and check the UI screenshot"); err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	if len(tv.PendingAttachments()) != 0 {
		t.Fatalf("pending attachments were not cleared after send: %+v", tv.PendingAttachments())
	}
	rawAtts, ok := capturedSend["attachments"].([]any)
	if !ok || len(rawAtts) != 2 {
		t.Fatalf("thread.send attachments = %#v, want 2 (file + image)", capturedSend["attachments"])
	}
}
