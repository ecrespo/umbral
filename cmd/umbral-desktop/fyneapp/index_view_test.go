package fyneapp_test

import (
	"encoding/json"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestDesktopIndexViewBuildSearchAndClear_REQ_IDX_006(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	b := newFakeBridge()
	sb := fyneapp.NewStatusBar("test")
	iv := fyneapp.NewIndexView(b, sb)

	repo := t.TempDir()
	iv.SetRootPath(repo)

	// 1. Build populates roots.
	stats, err := iv.Build(false)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if stats.Root.Mode != "hybrid" || stats.ChunksIndexed != 16 {
		t.Fatalf("unexpected build stats: %+v", stats)
	}
	if roots := iv.Roots(); len(roots) != 1 || roots[0].RootPath != repo {
		t.Fatalf("unexpected roots after build: %+v", roots)
	}

	// 2. Search returns ranked hits and preserves mode.
	res, err := iv.Search("digest pinning")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if res.Mode != "hybrid" || len(iv.Hits()) != 1 || iv.Hits()[0].Symbol != "VerifyPin" {
		t.Fatalf("unexpected search hits: mode=%q hits=%+v", iv.Mode(), iv.Hits())
	}

	// 3. Clear removes roots and hits.
	deleted, err := iv.Clear()
	if err != nil || !deleted {
		t.Fatalf("Clear: deleted=%v err=%v", deleted, err)
	}
	if len(iv.Roots()) != 0 || len(iv.Hits()) != 0 {
		t.Fatalf("expected empty roots and hits after Clear, got roots=%+v hits=%+v", iv.Roots(), iv.Hits())
	}

	// 4. `/index` slash command triggers the registered modal callback.
	b.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"thread":{"id":"thr_idx_1","workspace_id":"w1","mode":"normal","state":"idle","cwd":"."},"messages":[],"approvals":[]}`), nil
	}
	opened := false
	tv := fyneapp.NewThreadsView(b, sb)
	if err := tv.OpenThread("thr_idx_1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	tv.SetOnOpenIndex(func() { opened = true })
	if err := tv.SendPrompt("/index"); err != nil {
		t.Fatalf("SendPrompt(/index): %v", err)
	}
	if !opened {
		t.Fatal("expected /index slash command to invoke SetOnOpenIndex callback")
	}
}
