package fyneapp_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

// TestDesktopUnsentChatDraftPersistsAcrossRestartAndClearsOnSend_REQ_DSK_009 verifies that:
//  1. Unsent text typed in a thread is saved per-thread to disk and restored when reopening
//     the thread in a brand-new umbral-desktop window (simulated close & reopen);
//  2. A failed send (for example BUDGET_EXCEEDED) preserves the unsent draft;
//  3. A successful send clears the saved draft so it does not reappear after restart.
func TestDesktopUnsentChatDraftPersistsAcrossRestartAndClearsOnSend_REQ_DSK_009(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()

	failSend := true
	makeBridge := func() *fakeBridge {
		fb := newFakeBridge()
		fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
			return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"books"}]}`), nil
		}
		fb.handlers["thread.get"] = func(raw json.RawMessage) (json.RawMessage, error) {
			var p map[string]any
			_ = json.Unmarshal(raw, &p)
			tid, _ := p["thread_id"].(string)
			if tid == "" {
				tid = "thr_1"
			}
			return json.RawMessage(`{"id":"` + tid + `","title":"` + tid + `","state":"idle","mode":"normal","cwd":"` + filepath.ToSlash(homeDir) + `","messages":[]}`), nil
		}
		fb.handlers["thread.send"] = func(json.RawMessage) (json.RawMessage, error) {
			if failSend {
				return nil, errors.New("BUDGET_EXCEEDED: spent")
			}
			return json.RawMessage(`{"turn_id":"trn_1","message_id":"msg_1"}`), nil
		}
		return fb
	}

	// Session 1: open thr_1, type an unsent draft, fail a send, switch to thr_2 with another
	// draft, then simulate closing umbral-desktop (FlushDrafts).
	w1, shell1 := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell1.MountWorkspace(w1, makeBridge(), homeDir)
	tv1 := shell1.ThreadsView()
	if err := tv1.Refresh("w1"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if err := tv1.OpenThread("thr_1"); err != nil {
		t.Fatalf("OpenThread(thr_1): %v", err)
	}
	const draft1 = "Continúa actualizando los README.md restantes sin borrar duplicados."
	tv1.SetPromptText(draft1)

	// Failed send must keep the draft intact.
	if err := tv1.SendPrompt(tv1.PromptText()); err == nil {
		t.Fatal("expected first SendPrompt to fail with BUDGET_EXCEEDED")
	}
	if got := tv1.DraftFor("thr_1"); got != draft1 {
		t.Fatalf("draft for thr_1 after failed send = %q, want %q", got, draft1)
	}

	// Switch to thr_2 and type a different draft; thr_1's draft must stay isolated.
	if err := tv1.OpenThread("thr_2"); err != nil {
		t.Fatalf("OpenThread(thr_2): %v", err)
	}
	if got := tv1.PromptText(); got != "" {
		t.Fatalf("thr_2 prompt text = %q, want empty", got)
	}
	const draft2 = "Borrador del segundo thread"
	tv1.SetPromptText(draft2)
	tv1.FlushDrafts()

	// Verify drafts file lives inside homeDir with private 0600 permissions.
	draftsPath := filepath.Join(homeDir, ".local", "state", "umbral", "desktop-drafts.json")
	info, err := os.Stat(draftsPath)
	if err != nil {
		t.Fatalf("expected drafts file at %s: %v", draftsPath, err)
	}
	if mode := info.Mode().Perm(); mode&0o077 != 0 {
		t.Errorf("drafts file mode = %04o, want owner-only (0600)", mode)
	}

	// Session 2: simulate closing and reopening umbral-desktop from scratch.
	w2, shell2 := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell2.MountWorkspace(w2, makeBridge(), homeDir)
	tv2 := shell2.ThreadsView()
	if err := tv2.Refresh("w1"); err != nil {
		t.Fatalf("session 2 Refresh: %v", err)
	}
	if err := tv2.OpenThread("thr_1"); err != nil {
		t.Fatalf("session 2 OpenThread(thr_1): %v", err)
	}
	if got := tv2.PromptText(); got != draft1 {
		t.Fatalf("restored thr_1 prompt = %q, want %q", got, draft1)
	}

	// Successful send clears thr_1's draft from memory and disk while preserving thr_2's draft.
	failSend = false
	if err := tv2.SendPrompt(tv2.PromptText()); err != nil {
		t.Fatalf("SendPrompt(thr_1): %v", err)
	}
	if got := tv2.DraftFor("thr_1"); got != "" {
		t.Fatalf("draft for thr_1 after successful send = %q, want empty", got)
	}

	// Session 3: verify thr_1 stays empty and thr_2 still has its unsent draft.
	w3, shell3 := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell3.MountWorkspace(w3, makeBridge(), homeDir)
	tv3 := shell3.ThreadsView()
	if err := tv3.OpenThread("thr_1"); err != nil {
		t.Fatalf("session 3 OpenThread(thr_1): %v", err)
	}
	if got := tv3.PromptText(); got != "" {
		t.Fatalf("session 3 thr_1 prompt after send = %q, want empty", got)
	}
	if err := tv3.OpenThread("thr_2"); err != nil {
		t.Fatalf("session 3 OpenThread(thr_2): %v", err)
	}
	if got := tv3.PromptText(); got != draft2 {
		t.Fatalf("session 3 thr_2 restored prompt = %q, want %q", got, draft2)
	}
}
