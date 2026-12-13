package fyneapp_test

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestChatMessagesExposeCopyButtonsAndCopyCleanText_REQ_DSK_009(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	defer w.Close()

	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_copy",
					"title":"reflex repos",
					"mode":"auto-edit",
					"state":"idle",
					"attention_state":"idle",
					"cwd":"/tmp/reflex",
					"budget_tokens":400000,
					"tokens_used":1200,
					"messages":[
						{"id":"m1","role":"user","content":"Update reflex-hairline and reflex-assistant-ui"},
						{"id":"m2","role":"assistant","content":"Updated both repos cleanly."}
					]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	tv.SetWindow(w)
	if err := tv.OpenThread("thr_copy"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}
	tv.HandleToolCall(json.RawMessage(`{"id":"tc_1","thread_id":"thr_copy","tool":"run_command","status":"ok","args":{"command":"git status"},"result_summary":"exit 0"}`))

	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var copyBtns []*widget.Button
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "Copy" {
			copyBtns = append(copyBtns, btn)
		}
	}
	if len(copyBtns) < 3 {
		t.Fatalf("expected Copy button on every chat section (user, assistant, tool), got %d", len(copyBtns))
	}

	// Tap Copy on user prompt: clipboard receives clean prompt text without "user: " prefix.
	test.Tap(copyBtns[0])
	if got := a.Clipboard().Content(); got != "Update reflex-hairline and reflex-assistant-ui" {
		t.Fatalf("copied user prompt = %q, want clean prompt text", got)
	}
	if !strings.Contains(sb.StatusText(), "Copied") {
		t.Fatalf("expected status feedback after copy, got %q", sb.StatusText())
	}

	// Tap Copy on assistant reply.
	test.Tap(copyBtns[1])
	if got := a.Clipboard().Content(); got != "Updated both repos cleanly." {
		t.Fatalf("copied assistant reply = %q", got)
	}

	// Tap Copy on tool call row.
	test.Tap(copyBtns[2])
	if got := a.Clipboard().Content(); !strings.Contains(got, "git status") {
		t.Fatalf("copied tool row = %q, want command preview", got)
	}
}

func TestComposerPasteAttachesClipboardImageAndFiles_REQ_CTX_007(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_paste",
					"title":"paste test",
					"mode":"normal",
					"state":"idle",
					"attention_state":"idle",
					"cwd":"/tmp",
					"budget_tokens":400000,
					"tokens_used":0,
					"messages":[]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_paste"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// 1. Pasting raw PNG bytes from clipboard saves a temp image and attaches an "image" chip.
	fakePNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	tv.SetClipboardAttachmentReader(func() (fyneapp.ClipboardAttachment, bool) {
		return fyneapp.ClipboardAttachment{
			ImageMIME:  "image/png",
			ImageBytes: fakePNG,
		}, true
	})
	if handled := tv.TryPasteAttachment(); !handled {
		t.Fatal("expected TryPasteAttachment to handle clipboard PNG image")
	}
	pending := tv.PendingAttachments()
	if len(pending) != 1 || pending[0].Kind != "image" || !strings.HasSuffix(pending[0].Ref, ".png") {
		t.Fatalf("expected 1 pasted image attachment, got %+v", pending)
	}
	if data, err := os.ReadFile(pending[0].Ref); err != nil || len(data) != len(fakePNG) {
		t.Fatalf("pasted image file missing or corrupt: len=%d err=%v", len(data), err)
	}
	t.Cleanup(func() { _ = os.Remove(pending[0].Ref) })

	// 2. Pasting file paths (image, regular file, and directory) attaches each with the right kind.
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "ui.jpg")
	docPath := filepath.Join(tmp, "README.md")
	dirPath := filepath.Join(tmp, "subrepo")
	if err := os.WriteFile(imgPath, []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docPath, []byte("# hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dirPath, 0o700); err != nil {
		t.Fatal(err)
	}

	tv.ClearPendingAttachments()
	tv.SetClipboardAttachmentReader(func() (fyneapp.ClipboardAttachment, bool) {
		return fyneapp.ClipboardAttachment{
			Paths: []string{imgPath, docPath, dirPath},
		}, true
	})
	if handled := tv.TryPasteAttachment(); !handled {
		t.Fatal("expected TryPasteAttachment to handle clipboard file paths")
	}
	pending = tv.PendingAttachments()
	if len(pending) != 3 ||
		pending[0].Kind != "image" || pending[0].Ref != imgPath ||
		pending[1].Kind != "file" || pending[1].Ref != docPath ||
		pending[2].Kind != "dir" || pending[2].Ref != dirPath {
		t.Fatalf("unexpected pasted path attachments: %+v", pending)
	}

	// 3. Plain text clipboard returns handled=false so normal text paste proceeds untouched.
	tv.SetClipboardAttachmentReader(func() (fyneapp.ClipboardAttachment, bool) {
		return fyneapp.ClipboardAttachment{}, false
	})
	if handled := tv.TryPasteAttachment(); handled {
		t.Fatal("expected plain text clipboard to return handled=false")
	}
}

func TestQueueAndSteerFollowUpPromptWhileTurnRunning_REQ_DSK_009(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	var (
		mu          sync.Mutex
		sentTexts   []string
		cancelCalls int
		turnRunning = true
	)
	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_run",
					"title":"reflex repos",
					"mode":"auto-edit",
					"state":"running",
					"attention_state":"working",
					"cwd":"/tmp/reflex",
					"budget_tokens":400000,
					"tokens_used":12000,
					"messages":[{"id":"m1","role":"user","content":"update deps"}]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
			"thread.cancel": func(json.RawMessage) (json.RawMessage, error) {
				mu.Lock()
				cancelCalls++
				turnRunning = false
				mu.Unlock()
				return json.RawMessage(`{}`), nil
			},
			"thread.send": func(raw json.RawMessage) (json.RawMessage, error) {
				mu.Lock()
				defer mu.Unlock()
				if turnRunning {
					return nil, errors.New("CONFLICT: a turn is running")
				}
				var p struct {
					Text string `json:"text"`
				}
				_ = json.Unmarshal(raw, &p)
				sentTexts = append(sentTexts, p.Text)
				return json.RawMessage(`{"turn_id":"trn_next"}`), nil
			},
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_run"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// 1. Sending while running queues the message immediately with NO error and shows "⚡ Send now".
	if err := tv.SendPrompt("recuerda usar uv"); err != nil {
		t.Fatalf("SendPrompt while running should queue without error, got %v", err)
	}
	if queued := tv.QueuedPrompts(); len(queued) != 1 || queued[0] != "recuerda usar uv" {
		t.Fatalf("QueuedPrompts = %v, want [recuerda usar uv]", queued)
	}

	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var steerBtn *widget.Button
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok && btn.Text == "⚡ Send now" {
			steerBtn = btn
			break
		}
	}
	if steerBtn == nil {
		t.Fatal(`expected "⚡ Send now" button in queued follow-up strip`)
	}

	// 2. Clicking "⚡ Send now" cancels the running turn and dispatches the queued message once
	// HandleTurnFinished(cancelled) arrives.
	test.Tap(steerBtn)
	mu.Lock()
	gotCancels := cancelCalls
	mu.Unlock()
	if gotCancels != 1 {
		t.Fatalf("expected 1 thread.cancel call on SteerNow, got %d", gotCancels)
	}

	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_run","stop_reason":"cancelled"}`))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(sentTexts)
		mu.Unlock()
		if n > 0 && len(tv.QueuedPrompts()) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	gotSent := append([]string(nil), sentTexts...)
	mu.Unlock()
	if len(gotSent) != 1 || gotSent[0] != "recuerda usar uv" {
		t.Fatalf("expected queued prompt dispatched immediately after steer cancel, got %v", gotSent)
	}
	if len(tv.QueuedPrompts()) != 0 {
		t.Fatalf("expected queue cleared after dispatch, got %v", tv.QueuedPrompts())
	}
}

func TestCollapsiblePlanKeepsChatVisible_REQ_HRN_006(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_plan",
					"title":"big plan",
					"mode":"auto-edit",
					"state":"idle",
					"attention_state":"idle",
					"cwd":"/tmp",
					"budget_tokens":400000,
					"tokens_used":1000,
					"plan":[
						{"id":"1","title":"Step one","status":"done"},
						{"id":"2","title":"Step two active","status":"in_progress"},
						{"id":"3","title":"Step three hidden","status":"pending"},
						{"id":"4","title":"Step four hidden","status":"pending"}
					],
					"messages":[{"id":"m1","role":"assistant","content":"ready"}]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_plan"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// Collapsed by default: shows compact Plan (1/4) summary + "▾ Show" button, hiding pending steps.
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var showBtn *widget.Button
	sawSummary, sawHiddenStep := false, false
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *widget.Button:
			if obj.Text == "▾ Show" {
				showBtn = obj
			}
		case *widget.Label:
			if strings.Contains(obj.Text, "Plan (1/4)") && strings.Contains(obj.Text, "Step two active") {
				sawSummary = true
			}
			if strings.Contains(obj.Text, "Step four hidden") {
				sawHiddenStep = true
			}
		}
	}
	if showBtn == nil || !sawSummary || sawHiddenStep {
		t.Fatalf("collapsed state: showBtn=%v sawSummary=%v sawHiddenStep=%v", showBtn != nil, sawSummary, sawHiddenStep)
	}

	// Expanding shows all steps and switches toggle button to "▴ Hide".
	test.Tap(showBtn)
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var hideBtn *widget.Button
	sawHiddenStep = false
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *widget.Button:
			if obj.Text == "▴ Hide" {
				hideBtn = obj
			}
		case *widget.Label:
			if strings.Contains(obj.Text, "Step four hidden") {
				sawHiddenStep = true
			}
		}
	}
	if hideBtn == nil || !sawHiddenStep {
		t.Fatalf("expanded state: hideBtn=%v sawHiddenStep=%v", hideBtn != nil, sawHiddenStep)
	}
}

func TestImageChipsRenderCanvasThumbnailWithRemoveButton_REQ_CTX_007(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	br := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{
					"id":"thr_thumb",
					"title":"thumb test",
					"mode":"normal",
					"state":"idle",
					"attention_state":"idle",
					"cwd":"/tmp",
					"budget_tokens":400000,
					"tokens_used":0,
					"messages":[]
				}`), nil
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
		},
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(br, sb)
	if err := tv.OpenThread("thr_thumb"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	imgPath := filepath.Join(t.TempDir(), "paste-170400-001.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	if err := tv.AddPendingAttachment("image", imgPath); err != nil {
		t.Fatalf("AddPendingAttachment: %v", err)
	}

	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var foundThumb *canvas.Image
	var removeBtn *widget.Button
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *canvas.Image:
			if obj.File == imgPath {
				foundThumb = obj
			}
		case *widget.Button:
			if strings.Contains(obj.Text, "paste-170400-001.png") {
				t.Fatalf("expected thumbnail chip instead of filename button, got %q", obj.Text)
			}
			if obj.Text == "×" {
				removeBtn = obj
			}
		}
	}
	if foundThumb == nil || removeBtn == nil {
		t.Fatalf("expected canvas.Image thumbnail (%v) and × remove button (%v)", foundThumb != nil, removeBtn != nil)
	}
	test.Tap(removeBtn)
	if got := tv.PendingAttachments(); len(got) != 0 {
		t.Fatalf("expected image chip removed after tapping ×, got %+v", got)
	}
}
