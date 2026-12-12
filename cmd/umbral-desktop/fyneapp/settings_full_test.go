package fyneapp_test

import (
	"encoding/json"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopFullSettingsCategoriesSaveAndRestartBadges_REQ_CFG_006(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	b := newFakeBridge()
	th := fyneapp.NewUmbralTheme()
	tr := fyneapp.NewTranslator("en")
	sb := fyneapp.NewStatusBar("test")

	sv := fyneapp.NewSettingsView(th, tr, sb, desktop.Prefs{Theme: "Umbral Dark", Language: "en"}, func(desktop.Prefs) error { return nil }, nil, nil)
	sv.SetBridge(b)

	// 1. Load full config from daemon.
	if err := sv.LoadFullConfig(); err != nil {
		t.Fatalf("LoadFullConfig: %v", err)
	}

	// 2. Save Models & Routing -> applies live (zero restart_required).
	mRes, err := sv.SaveModelsRouting()
	if err != nil {
		t.Fatalf("SaveModelsRouting: %v", err)
	}
	if len(mRes.AppliedLive) == 0 || len(mRes.RestartRequired) != 0 {
		t.Fatalf("expected live apply for models.toml, got live=%v restart=%v", mRes.AppliedLive, mRes.RestartRequired)
	}

	// 3. Save Agents & Harness -> reports restart_required keys.
	aRes, err := sv.SaveAgentsHarness()
	if err != nil {
		t.Fatalf("SaveAgentsHarness: %v", err)
	}
	if len(aRes.RestartRequired) == 0 || len(sv.LastRestartRequired()) == 0 {
		t.Fatalf("expected restart_required for agents/harness settings, got %+v", aRes)
	}

	// 4. Save Index & Active AI + Security & Advanced succeed cleanly.
	if _, err := sv.SaveIndexActiveAI(); err != nil {
		t.Fatalf("SaveIndexActiveAI: %v", err)
	}
	if _, err := sv.SaveSecurityAdvanced(); err != nil {
		t.Fatalf("SaveSecurityAdvanced: %v", err)
	}

	// 5. `/settings` slash command opens Settings tab callback.
	b.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"thread":{"id":"thr_set_1","workspace_id":"w1","mode":"normal","state":"idle","cwd":"."},"messages":[],"approvals":[]}`), nil
	}
	opened := false
	tv := fyneapp.NewThreadsView(b, sb)
	if err := tv.OpenThread("thr_set_1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	tv.SetOnOpenSettings(func() { opened = true })
	if err := tv.SendPrompt("/settings"); err != nil {
		t.Fatalf("SendPrompt(/settings): %v", err)
	}
	if !opened {
		t.Fatal("expected /settings to invoke SetOnOpenSettings callback")
	}
}
