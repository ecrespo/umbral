package fyneapp_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestDesktopArtifactCardsOpenAndSaveAs_REQ_DSK_024(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	win := test.NewWindow(nil)
	defer win.Close()

	dir := t.TempDir()
	artRoot := filepath.Join(dir, "artifacts")
	thDir := filepath.Join(artRoot, "thr_art1")
	if err := os.MkdirAll(thDir, 0o700); err != nil {
		t.Fatal(err)
	}
	deckFile := filepath.Join(thDir, "art_01DECK-roadmap.html")
	if err := os.WriteFile(deckFile, []byte("<html><body><h1>Roadmap</h1></body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(dir, "outside.sh")
	if err := os.WriteFile(outsideFile, []byte("#!/bin/sh\necho bad"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Path confinement check: inside artRoot succeeds, outside artRoot is refused.
	if err := fyneapp.ValidateArtifactOpenPath(deckFile, artRoot); err != nil {
		t.Fatalf("ValidateArtifactOpenPath(valid) = %v", err)
	}
	if err := fyneapp.ValidateArtifactOpenPath(outsideFile, artRoot); err == nil {
		t.Fatal("ValidateArtifactOpenPath must refuse files outside artifactsRoot")
	}

	fb := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.Marshal(map[string]any{
					"id":    "thr_art1",
					"title": "Deck Thread",
					"state": "idle",
					"messages": []map[string]any{
						{"role": "assistant", "content": "Generated your presentation deck."},
					},
					"artifacts": []map[string]any{
						{
							"id":           "art_01DECK",
							"thread_id":    "thr_art1",
							"title":        "Q4 Roadmap Presentation",
							"kind":         "presentation",
							"mime_type":    "text/html",
							"filename":     "roadmap.html",
							"storage_path": deckFile,
							"bytes":        42,
							"sha256":       "deadbeef",
							"created_at":   1700000000000,
						},
					},
				})
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
		},
	}

	tv := fyneapp.NewThreadsView(fb, fyneapp.NewStatusBar("0.1.0-test"))
	tv.SetWindow(win)
	tv.SetArtifactsRoot(artRoot)
	if err := tv.OpenThread("thr_art1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	if got := tv.ActiveArtifacts(); len(got) != 1 || got[0].ID != "art_01DECK" {
		t.Fatalf("ActiveArtifacts = %+v, want [art_01DECK]", got)
	}

	// Live `thread.artifact_created` adds a second deliverable without reopening the thread.
	reportFile := filepath.Join(thDir, "art_02RPT-summary.md")
	if err := os.WriteFile(reportFile, []byte("# Summary"), 0o600); err != nil {
		t.Fatal(err)
	}
	evBytes, _ := json.Marshal(map[string]any{
		"thread_id": "thr_art1",
		"artifact": map[string]any{
			"id":           "art_02RPT",
			"thread_id":    "thr_art1",
			"title":        "Executive Summary",
			"kind":         "document",
			"mime_type":    "text/markdown",
			"filename":     "summary.md",
			"storage_path": reportFile,
			"bytes":        9,
			"sha256":       "cafebabe",
			"created_at":   1700000001000,
		},
	})
	tv.HandleArtifactCreated(evBytes)
	if got := tv.ActiveArtifacts(); len(got) != 2 {
		t.Fatalf("ActiveArtifacts after live event = %d, want 2", len(got))
	}

	// Verify collapsible Artifacts (2) header and inline Open / Download cards render cleanly.
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var sawTrayHdr, sawDeckTitle, sawOpen, sawDownload bool
	for _, p := range placed {
		if lbl, ok := p.obj.(*widget.Label); ok {
			if strings.Contains(lbl.Text, "Artifacts (2)") {
				sawTrayHdr = true
			}
			if strings.Contains(lbl.Text, "Q4 Roadmap Presentation") {
				sawDeckTitle = true
			}
		}
		if btn, ok := p.obj.(*widget.Button); ok {
			if btn.Text == "Open" {
				sawOpen = true
			}
			if strings.Contains(btn.Text, "Download") {
				sawDownload = true
			}
		}
	}
	if !sawTrayHdr || !sawDeckTitle || !sawOpen || !sawDownload {
		t.Fatalf("artifact UI missing elements: tray=%v title=%v open=%v download=%v", sawTrayHdr, sawDeckTitle, sawOpen, sawDownload)
	}

	// Toggling the collapsible tray expands without panicking.
	tv.ToggleArtifactsExpanded()
}
