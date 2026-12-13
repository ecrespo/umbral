package main

import (
	"encoding/json"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/client"
	"github.com/ecrespo/umbral/internal/desktop"
	"github.com/ecrespo/umbral/internal/desktop/adapters/vtframe"
)

func TestMultiTabSplitsAndThreadPaneBindingsEndToEnd_REQ_ORC_006(t *testing.T) {
	bin := buildDaemon(t)
	rt, daemonDir := isolatedRuntime(t)
	startDaemon(t, bin, rt)

	c, err := client.Connect(t.Context(), client.Options{
		SocketPath:  filepath.Join(daemonDir, "umbral.sock"),
		NoAutostart: true,
		ClientKind:  client.ClientKindDesktop,
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	stream := client.NewUnboundedStream(c)
	emit := &recordingEmitter{ch: make(chan recorded, 4096)}
	b := desktop.New(stream, emit, vtframe.New)
	t.Cleanup(func() { _ = b.Close() })

	workDir := t.TempDir()

	// 1. Create workspace, create second tab, rename it, and split pane horizontally + vertically.
	var wsCreated struct {
		Workspace struct {
			ID string `json:"id"`
		} `json:"workspace"`
		Tab struct {
			ID string `json:"id"`
		} `json:"tab"`
		RootPane struct {
			ID string `json:"id"`
		} `json:"root_pane"`
	}
	rawWS, err := b.Call("workspace.create", mustMarshalJSON(t, map[string]any{"cwd": workDir, "label": "e2e"}))
	if err != nil {
		t.Fatalf("workspace.create: %v", err)
	}
	if err := json.Unmarshal(rawWS, &wsCreated); err != nil {
		t.Fatalf("decode workspace.create: %v", err)
	}
	wsID, tab1ID, pane1ID := wsCreated.Workspace.ID, wsCreated.Tab.ID, wsCreated.RootPane.ID

	tab2ID, err := b.CreateTab(wsID, "logs")
	if err != nil || tab2ID == "" {
		t.Fatalf("CreateTab: id=%q err=%v", tab2ID, err)
	}
	if err := b.RenameTab(tab2ID, "server-logs"); err != nil {
		t.Fatalf("RenameTab: %v", err)
	}

	var splitRes struct {
		Pane struct {
			ID string `json:"id"`
		} `json:"pane"`
	}
	rawSplit, err := b.Call("pane.split", mustMarshalJSON(t, map[string]any{"pane_id": pane1ID, "direction": "right"}))
	if err != nil {
		t.Fatalf("pane.split right: %v", err)
	}
	if err := json.Unmarshal(rawSplit, &splitRes); err != nil {
		t.Fatalf("decode pane.split: %v", err)
	}
	paneRightID := splitRes.Pane.ID

	// 2. Persist split divider ratio via `pane.resize` (REQ-WS-012) and reject out-of-range ratios.
	if err := b.ResizePane(pane1ID, 0.35); err != nil {
		t.Fatalf("ResizePane(0.35): %v", err)
	}
	if err := b.ResizePane(pane1ID, 0.95); err == nil {
		t.Fatalf("ResizePane(0.95) succeeded, want validation error")
	}

	var snap struct {
		Tabs []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"tabs"`
		Panes []struct {
			ID    string `json:"id"`
			TabID string `json:"tab_id"`
		} `json:"panes"`
		Layouts []struct {
			TabID string `json:"tab_id"`
			Root  struct {
				Type  string  `json:"type"`
				Ratio float64 `json:"ratio"`
			} `json:"root"`
		} `json:"layouts"`
	}
	rawSnap, err := b.Call("session.snapshot", nil)
	if err != nil {
		t.Fatalf("session.snapshot: %v", err)
	}
	if err := json.Unmarshal(rawSnap, &snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	var tab2PaneID string
	for _, p := range snap.Panes {
		if p.TabID == tab2ID {
			tab2PaneID = p.ID
			break
		}
	}
	if tab2PaneID == "" {
		t.Fatalf("expected pane in tab2 %s; panes=%+v", tab2ID, snap.Panes)
	}
	foundRatio := false
	for _, l := range snap.Layouts {
		if l.TabID == tab1ID && l.Root.Type == "split" && math.Abs(l.Root.Ratio-0.35) < 0.001 {
			foundRatio = true
		}
	}
	if !foundRatio {
		t.Fatalf("expected persisted split ratio 0.35 in tab %s; layouts=%+v", tab1ID, snap.Layouts)
	}

	// 3. Create thread bound to multiple terminals across tabs (REQ-ORC-006) & verify scope filters.
	thrID, err := b.CreateThreadWithPanes(wsID, workDir, "normal", "", "Multi-pane debug", []string{pane1ID, tab2PaneID})
	if err != nil || thrID == "" {
		t.Fatalf("CreateThreadWithPanes: id=%q err=%v", thrID, err)
	}
	bound, err := b.ThreadPanesList(thrID)
	if err != nil {
		t.Fatalf("ThreadPanesList: %v", err)
	}
	if len(bound) != 2 || bound[0].PaneID != pane1ID || bound[0].Role != "primary" || bound[1].PaneID != tab2PaneID {
		t.Fatalf("bound panes = %+v, want [%s(primary), %s(attached)]", bound, pane1ID, tab2PaneID)
	}

	byTab2, err := b.ThreadsFiltered(wsID, tab2ID, "")
	if err != nil || len(byTab2) != 1 || byTab2[0].ID != thrID {
		t.Fatalf("ThreadsFiltered(tab2) = %+v err=%v, want [%s]", byTab2, err, thrID)
	}
	byPaneRight, err := b.ThreadsFiltered(wsID, "", paneRightID)
	if err != nil || len(byPaneRight) != 0 {
		t.Fatalf("ThreadsFiltered(unbound paneRight) = %+v err=%v, want empty", byPaneRight, err)
	}

	// 4. Pin, rename, and delete lifecycle (REQ-ORC-007).
	if err := b.SetThreadPinned(thrID, true); err != nil {
		t.Fatalf("SetThreadPinned: %v", err)
	}
	if err := b.RenameThread(thrID, "Pinned multi-pane debug"); err != nil {
		t.Fatalf("RenameThread: %v", err)
	}
	rows, err := b.ThreadsFiltered(wsID, "", "")
	if err != nil || len(rows) != 1 || !rows[0].Pinned || rows[0].Title != "Pinned multi-pane debug" {
		t.Fatalf("after pin+rename rows = %+v err=%v", rows, err)
	}

	// 5. Closing a bound pane automatically purges its `thread_panes` entry while preserving remaining bindings.
	if _, err := b.Call("pane.close", mustMarshalJSON(t, map[string]any{"pane_id": tab2PaneID})); err != nil {
		t.Fatalf("pane.close(tab2PaneID): %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		bound, err = b.ThreadPanesList(thrID)
		if err == nil && len(bound) == 1 && bound[0].PaneID == pane1ID {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(bound) != 1 || bound[0].PaneID != pane1ID {
		t.Fatalf("after closing %s, bound panes = %+v, want only [%s]", tab2PaneID, bound, pane1ID)
	}

	// 6. Delete idle thread cleanly.
	if err := b.DeleteThread(thrID); err != nil {
		t.Fatalf("DeleteThread: %v", err)
	}
	afterDel, err := b.ThreadsFiltered(wsID, "", "")
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("after DeleteThread rows = %+v err=%v, want empty", afterDel, err)
	}
}

func mustMarshalJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
