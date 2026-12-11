package fyneapp

import (
	"testing"

	"fyne.io/fyne/v2/test"
)

func TestDesktopCommandPaletteFuzzySearchAndExecute_REQ_DSK_012(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("Umbral")

	var ran []string
	items := []PaletteItem{
		{ID: "sidebar", Category: "View", Title: "Toggle Workspace Sidebar", Shortcut: "Ctrl+B", Run: func() { ran = append(ran, "sidebar") }},
		{ID: "compact", Category: "Agent", Title: "Compact Active Thread", Subtitle: "/compact", Shortcut: "/compact", Run: func() { ran = append(ran, "compact") }},
		{ID: "ws1", Category: "Workspace", Title: "umbral", Subtitle: "/repo/umbral", Run: func() { ran = append(ran, "ws1") }},
		{ID: "thr1", Category: "Thread", Title: "Fix OSC parser", Subtitle: "thr_01", Run: func() { ran = append(ran, "thr1") }},
	}

	pal := NewCommandPalette()
	pal.Open(w, "Command Palette", "", items)
	if !pal.IsOpen() {
		t.Fatal("expected palette to be open")
	}
	if len(pal.Filtered()) != 4 {
		t.Fatalf("filtered = %d, want 4", len(pal.Filtered()))
	}

	// Fuzzy query should match "Compact Active Thread" via subsequence/substring.
	pal.SetQuery("cmpct")
	filtered := pal.Filtered()
	if len(filtered) != 1 || filtered[0].ID != "compact" {
		t.Fatalf("fuzzy filter for 'cmpct' = %+v, want [compact]", filtered)
	}
	if filtered[0].Shortcut != "/compact" {
		t.Fatalf("shortcut = %q, want /compact", filtered[0].Shortcut)
	}

	// Executing selected closes the palette and runs the callback.
	if !pal.ExecuteSelected() {
		t.Fatal("ExecuteSelected returned false")
	}
	if pal.IsOpen() {
		t.Fatal("expected palette to close after execution")
	}
	if len(ran) != 1 || ran[0] != "compact" {
		t.Fatalf("ran = %v, want [compact]", ran)
	}

	// Keyboard navigation wraps around cleanly.
	pal.Open(w, "Command Palette", "", items)
	pal.MoveSelection(+1)
	if pal.SelectedIndex() != 1 {
		t.Fatalf("selected = %d, want 1", pal.SelectedIndex())
	}
	pal.MoveSelection(-2)
	if pal.SelectedIndex() != 3 {
		t.Fatalf("wrapped selected = %d, want 3", pal.SelectedIndex())
	}
	if !pal.ExecuteSelected() {
		t.Fatal("ExecuteSelected after wrap returned false")
	}
	if len(ran) != 2 || ran[1] != "thr1" {
		t.Fatalf("ran = %v, want [compact thr1]", ran)
	}
}
