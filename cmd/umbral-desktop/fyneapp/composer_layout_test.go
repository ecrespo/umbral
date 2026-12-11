package fyneapp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

type placedObject struct {
	obj fyne.CanvasObject
	pos fyne.Position
}

func collectPlaced(root fyne.CanvasObject, origin fyne.Position, out *[]placedObject) {
	if root == nil || !root.Visible() {
		return
	}
	abs := fyne.NewPos(origin.X+root.Position().X, origin.Y+root.Position().Y)
	*out = append(*out, placedObject{obj: root, pos: abs})
	switch c := root.(type) {
	case *fyne.Container:
		for _, child := range c.Objects {
			collectPlaced(child, abs, out)
		}
	case *container.Scroll:
		collectPlaced(c.Content, abs, out)
	case *container.Split:
		collectPlaced(c.Leading, abs, out)
		collectPlaced(c.Trailing, abs, out)
	}
}

// TestDesktopComposerPinsBottomButtonsOutsideApprovalScroll_REQ_DSK_009 reproduces the
// desktop layout bug where a long multi-line approval summary pushed the Approve/Deny
// buttons and the entire bottom composer toolbar off-screen, and verifies that:
//  1. The Send button sits beside the prompt entry (chatbot style), not below it;
//  2. Even with a 60-line pending approval command, the bottom toolbar, Send/Cancel, and
//     Approve/Deny buttons all stay strictly inside the visible drawer height.
func TestDesktopComposerPinsBottomButtonsOutsideApprovalScroll_REQ_DSK_009(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"books"}]}`), nil
	}
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_big","title":"Classify books","state":"running","mode":"normal","cwd":"` + homeDir + `","messages":[{"role":"user","text":"Classify all 42 PDFs"}]}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	w.Resize(fyne.NewSize(1280, 720))
	shell.MountWorkspace(w, fb, homeDir)
	tv := shell.ThreadsView()
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1): %v", err)
	}
	if err := tv.OpenThread("thr_big"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// Build a 60-line command approval payload like the real books/ classification run.
	lines := make([]string, 0, 60)
	for i := range 60 {
		lines = append(lines, fmt.Sprintf("mv -n 97818060%05d.pdf AI_Machine_Learning/Book_%02d.pdf &&", i, i))
	}
	payload, err := json.Marshal(map[string]string{
		"id":        "apr_huge",
		"thread_id": "thr_big",
		"tool":      "run_command",
		"risk":      "Exec",
		"reason":    "destructive",
		"summary":   strings.Join(lines, "\n"),
	})
	if err != nil {
		t.Fatalf("marshal approval: %v", err)
	}
	tv.HandleApprovalRequested(payload)

	// Mount DetailLayout in a realistic right-drawer viewport (460x620) and let the window
	// canvas lay it out cleanly with its normal padding.
	const viewW, viewH float32 = 460, 620
	detail := tv.DetailLayout()
	w.SetContent(detail)
	w.Resize(fyne.NewSize(viewW, viewH))
	detail.Refresh()

	if minH := detail.MinSize().Height; minH > viewH {
		t.Errorf("DetailLayout MinSize().Height = %.1f exceeds viewport %.1f (huge approval pushes bottom controls off-screen)", minH, viewH)
	}

	var placed []placedObject
	collectPlaced(detail, fyne.NewPos(0, 0), &placed)

	var promptPlaced *placedObject
	buttons := make(map[string]placedObject)
	promptWidget := tv.PromptEntry()
	for i := range placed {
		if any(placed[i].obj) == any(promptWidget) {
			promptPlaced = &placed[i]
			continue
		}
		switch obj := placed[i].obj.(type) {
		case *widget.Entry:
			if strings.Contains(obj.PlaceHolder, "Message") {
				promptPlaced = &placed[i]
			}
		case *widget.Button:
			buttons[obj.Text] = placed[i]
		}
	}

	if promptPlaced == nil {
		t.Fatal("prompt entry not found in DetailLayout")
	}

	for _, label := range []string{"Send", "Cancel", "This Computer ▾", "+ Add Context", "Approve once", "Deny"} {
		b, ok := buttons[label]
		if !ok {
			t.Errorf("expected button %q in DetailLayout (found keys: %v)", label, buttonKeys(buttons))
			continue
		}
		bottomY := b.pos.Y + b.obj.Size().Height
		if bottomY > viewH+2 {
			t.Errorf("button %q bottom edge Y=%.1f is pushed outside viewport height %.1f", label, bottomY, viewH)
		}
	}

	// Send must be positioned to the right of the prompt input (chatbot style), not below it.
	if sendBtn, ok := buttons["Send"]; ok {
		promptRight := promptPlaced.pos.X + promptPlaced.obj.Size().Width
		if sendBtn.pos.X < promptRight-2 {
			t.Errorf("Send button X=%.1f is not beside prompt entry (prompt X=%.1f..%.1f, Y=%.1f; Send Y=%.1f)",
				sendBtn.pos.X, promptPlaced.pos.X, promptRight, promptPlaced.pos.Y, sendBtn.pos.Y)
		}
		if sendBtn.pos.Y >= promptPlaced.pos.Y+promptPlaced.obj.Size().Height {
			t.Errorf("Send button Y=%.1f sits below prompt entry (bottom=%.1f); expected beside prompt",
				sendBtn.pos.Y, promptPlaced.pos.Y+promptPlaced.obj.Size().Height)
		}
	}
}

// TestDesktopExecutionTargetDialogIncludesLocalContextActions_REQ_DSK_011 verifies that the
// "This Computer / Execution Target" dialog includes quick actions for local folders, files,
// and images and uses a proper Border layout so discovered SSH hosts never collapse/overlap.
func TestDesktopExecutionTargetDialogIncludesLocalContextActions_REQ_DSK_011(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()

	fb := newFakeBridge()
	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.MountWorkspace(w, fb, homeDir)
	tv := shell.ThreadsView()

	discovered := []desktop.SSHHostView{
		{Name: "prod-1", Hostname: "10.0.0.1", Port: 22, Source: "ssh_config"},
		{Name: "prod-2", Hostname: "10.0.0.2", Port: 22, Source: "ssh_config"},
	}
	body := tv.BuildTargetSelectorBody(nil, nil, discovered)
	w.SetContent(body)
	const dlgW, dlgH float32 = 540, 420
	body.Resize(fyne.NewSize(dlgW, dlgH))
	body.Refresh()

	var placed []placedObject
	collectPlaced(body, fyne.NewPos(0, 0), &placed)

	var hasFolderBtn, hasFileBtn, hasImageBtn bool
	var sshScrollHeight float32
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *widget.Button:
			lower := strings.ToLower(obj.Text)
			if strings.Contains(lower, "folder") || strings.Contains(lower, "carpeta") {
				hasFolderBtn = true
			}
			if strings.Contains(lower, "file") || strings.Contains(lower, "archivo") {
				hasFileBtn = true
			}
			if strings.Contains(lower, "image") || strings.Contains(lower, "imágen") || strings.Contains(lower, "imagen") {
				hasImageBtn = true
			}
		case *container.Scroll:
			if h := obj.Size().Height; h > sshScrollHeight {
				sshScrollHeight = h
			}
		}
	}
	if !hasFolderBtn || !hasFileBtn || !hasImageBtn {
		t.Errorf("Execution Target dialog missing local context actions: folder=%v file=%v image=%v",
			hasFolderBtn, hasFileBtn, hasImageBtn)
	}
	if sshScrollHeight < 100 {
		t.Errorf("Execution Target SSH scroll area collapsed to height=%.1f (want >= 100 to prevent overlap)", sshScrollHeight)
	}
}

func buttonKeys(m map[string]placedObject) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestDesktopBudgetExceededBannerExtendsOrForksThread_REQ_AGT_008 verifies that when a thread
// spends its token budget (e.g. 409445 / 400000), the header shows the live token counter,
// the inline recovery banner surfaces "+400k tokens" and "Fork thread" inside the viewport,
// tapping "+400k tokens" raises budget_tokens via SetThreadBudget and clears the banner, and
// ForkActiveThread creates and opens the forked child thread.
func TestDesktopBudgetExceededBannerExtendsOrForksThread_REQ_AGT_008(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()

	var extendedThread string
	var extendedBudget int64
	var forkedFrom string

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"books"}]}`), nil
	}
	fb.handlers["thread.get"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if p["thread_id"] == "thr_forked" {
			return json.RawMessage(`{"id":"thr_forked","title":"fork: Books","state":"idle","mode":"normal","cwd":"` + homeDir + `","budget_tokens":400000,"tokens_used":0,"messages":[]}`), nil
		}
		return json.RawMessage(`{"id":"thr_budget","title":"Books","state":"idle","mode":"normal","cwd":"` + homeDir + `","budget_tokens":400000,"tokens_used":409445,"messages":[]}`), nil
	}
	fb.setThreadBudgetFn = func(tid string, budget int64) error {
		extendedThread = tid
		extendedBudget = budget
		return nil
	}
	fb.forkThreadFn = func(tid string) (string, error) {
		forkedFrom = tid
		return "thr_forked", nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.MountWorkspace(w, fb, homeDir)
	tv := shell.ThreadsView()
	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1): %v", err)
	}
	if err := tv.OpenThread("thr_budget"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	const viewW, viewH float32 = 460, 620
	detail := tv.DetailLayout()
	w.SetContent(detail)
	w.Resize(fyne.NewSize(viewW, viewH))
	detail.Refresh()

	var placed []placedObject
	collectPlaced(detail, fyne.NewPos(0, 0), &placed)

	var foundCounter bool
	var extendBtn, forkBtn *widget.Button
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *widget.Label:
			if strings.Contains(obj.Text, "409k / 400k tok") {
				foundCounter = true
			}
		case *widget.Button:
			switch obj.Text {
			case "+400k tokens":
				extendBtn = obj
			case "Fork thread":
				forkBtn = obj
			}
		}
	}
	if !foundCounter {
		t.Error("expected token usage counter '409k / 400k tok' in thread header")
	}
	if extendBtn == nil || forkBtn == nil {
		t.Fatalf("expected inline budget buttons (+400k tokens=%v, Fork thread=%v)", extendBtn != nil, forkBtn != nil)
	}

	// Tap "+400k tokens": raises budget to 409445 + 400000 = 809445 and clears the banner.
	test.Tap(extendBtn)
	if extendedThread != "thr_budget" || extendedBudget != 809445 {
		t.Fatalf("SetThreadBudget = (%q, %d), want (\"thr_budget\", 809445)", extendedThread, extendedBudget)
	}

	placed = nil
	collectPlaced(detail, fyne.NewPos(0, 0), &placed)
	for _, p := range placed {
		if b, ok := p.obj.(*widget.Button); ok && b.Text == "+400k tokens" {
			t.Error("budget warning button '+400k tokens' still visible after extending budget")
		}
	}

	// ForkActiveThread calls ForkThread and switches to thr_forked.
	if err := tv.ForkActiveThread(); err != nil {
		t.Fatalf("ForkActiveThread: %v", err)
	}
	if forkedFrom != "thr_budget" || tv.ActiveThreadID() != "thr_forked" {
		t.Fatalf("ForkActiveThread: forkedFrom=%q active=%q, want thr_budget -> thr_forked", forkedFrom, tv.ActiveThreadID())
	}
}
