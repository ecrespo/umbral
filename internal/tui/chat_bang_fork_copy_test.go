package tui

import (
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// TestBangCommandExecutesInFocusedShellPane_REQ_TUI_002 verifies that typing `!<cmd>` in the
// agent chat prompt executes `<cmd>` directly in the focused shell pane without sending an LLM
// turn, and records the executed command in the agent panel transcript.
func TestBangCommandExecutesInFocusedShellPane_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	h.step(ctrlSpace())
	h.typeText(`!xattr -dr com.apple.quarantine "/Applications/Vigia-eew.app"`)
	h.step(keyPress(t, "enter"))

	gotPTY := h.daemon.allInputs()
	wantCmd := "xattr -dr com.apple.quarantine \"/Applications/Vigia-eew.app\"\r"
	if !strings.Contains(gotPTY, wantCmd) {
		t.Fatalf("shell PTY input = %q, want %q", gotPTY, wantCmd)
	}
	_, sent, _, _ := h.daemon.agentCalls()
	if len(sent) != 0 {
		t.Fatalf("bang command should not send a prompt to the model, got %+v", sent)
	}
	if !strings.Contains(h.m.Status(), "ran in shell:") {
		t.Fatalf("status = %q, want shell execution notice", h.m.Status())
	}
}

// TestForkSlashWithInlinePromptSendsToForkedChild_REQ_TUI_002 verifies that `/fork <prompt>`
// forks the active thread (even when its budget is spent), switches to the forked child thread,
// and immediately sends `<prompt>` to that child thread instead of the exhausted parent.
func TestForkSlashWithInlinePromptSendsToForkedChild_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	h.step(ctrlSpace())
	h.typeText("initial task")
	h.step(keyPress(t, "enter"))
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", TurnID: "trn_1", StopReason: "budget"})

	h.typeText("/fork regenera el paquete dmg para macOS")
	h.step(keyPress(t, "enter"))

	if h.m.agent.threadID != "thr_forked_1" {
		t.Fatalf("after /fork <prompt> threadID = %q, want thr_forked_1", h.m.agent.threadID)
	}
	_, sent, _, _ := h.daemon.agentCalls()
	if len(sent) != 2 {
		t.Fatalf("expected 2 total sends (initial + forked prompt), got %+v", sent)
	}
	if sent[1].threadID != "thr_forked_1" || sent[1].text != "regenera el paquete dmg para macOS" {
		t.Fatalf("forked follow-up send = %+v, want thread=thr_forked_1 text='regenera el paquete dmg para macOS'", sent[1])
	}
}

// TestCopySlashExtractsLastCommandBlockOrMessage_REQ_TUI_002 verifies that `/copy` copies the
// last assistant reply and `/copy cmd` extracts and copies the last fenced command/code block
// to the OS clipboard cleanly even while mouse-wheel scrolling is active.
func TestCopySlashExtractsLastCommandBlockOrMessage_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	var copied []string
	h.m.clipboardWrite = func(s string) error {
		copied = append(copied, s)
		return nil
	}
	h.openSession()

	h.step(ctrlSpace())
	h.typeText("how to unquarantine?")
	h.step(keyPress(t, "enter"))
	reply := "Run this command:\n```bash\nxattr -dr com.apple.quarantine \"/Applications/Vigía-eew.app\"\n```\nDone."
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_fake", Text: reply})
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", TurnID: "trn_1", StopReason: "end_turn"})

	h.typeText("/copy cmd")
	h.step(keyPress(t, "enter"))
	if len(copied) != 1 || copied[0] != `xattr -dr com.apple.quarantine "/Applications/Vigía-eew.app"` {
		t.Fatalf("/copy cmd copied = %q, want extracted bash block", copied)
	}

	h.typeText("/copy")
	h.step(keyPress(t, "enter"))
	if len(copied) != 2 || copied[1] != reply {
		t.Fatalf("/copy copied = %q, want full last assistant message", copied)
	}
}
