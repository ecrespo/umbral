package fyneapp_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func writeRichTestPNG(t *testing.T, dir, name string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for y := range 12 {
		for x := range 16 {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", p, err)
	}
	return p
}

func TestDesktopChatHistoryImageThumbnailsAndLightbox_REQ_DSK_022(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	win := test.NewWindow(nil)
	defer win.Close()

	dir := t.TempDir()
	img1 := writeRichTestPNG(t, dir, "preview-1.png")
	img2 := writeRichTestPNG(t, dir, "sent-2.png")
	missingImg := filepath.Join(dir, "deleted-shot.png")

	fb := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.Marshal(map[string]any{
					"id":    "thr_img1",
					"title": "Images thread",
					"state": "idle",
					"messages": []map[string]any{
						{
							"role": "user",
							"content": "Check these screenshots\n\n" +
								`<attachment kind="image" ref="` + img1 + `" bytes="128" mime_type="image/png">` + "\n[image attached]\n</attachment>",
							"attachments": []map[string]any{
								{"kind": "image", "ref": img1, "bytes": 128},
								{"kind": "image", "ref": missingImg, "bytes": 64},
							},
						},
					},
				})
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
			"thread.send": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{"turn_id":"trn_1"}`), nil
			},
		},
	}

	tv := fyneapp.NewThreadsView(fb, fyneapp.NewStatusBar("0.1.0-test"))
	tv.SetWindow(win)
	if err := tv.OpenThread("thr_img1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	msgs := tv.Messages()
	if len(msgs) != 1 {
		t.Fatalf("len(msgs) = %d, want 1", len(msgs))
	}
	if strings.Contains(msgs[0].Text, "<attachment") {
		t.Fatalf("reloaded user message leaked raw <attachment> XML tag: %q", msgs[0].Text)
	}
	if strings.TrimSpace(msgs[0].Text) != "Check these screenshots" {
		t.Fatalf("reloaded user message text = %q, want %q", msgs[0].Text, "Check these screenshots")
	}
	if len(msgs[0].Attachments) != 2 {
		t.Fatalf("reloaded attachments = %d, want 2", len(msgs[0].Attachments))
	}

	// Verify canvas.Image thumbnail (96x72) and missing-file fallback chip in chat history.
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var foundThumb, foundFallback bool
	for _, p := range placed {
		if im, ok := p.obj.(*canvas.Image); ok && im.File == img1 {
			sz := im.MinSize()
			if sz.Width == fyneapp.ChatThumbWidth && sz.Height == fyneapp.ChatThumbHeight {
				foundThumb = true
			}
		}
		if btn, ok := p.obj.(*widget.Button); ok && strings.Contains(btn.Text, "deleted-shot.png") {
			foundFallback = true
		}
	}
	if !foundThumb {
		t.Fatalf("expected 96x72 canvas.Image thumbnail for %s in chat history", img1)
	}
	if !foundFallback {
		t.Fatalf("expected fallback chip for missing image %s in chat history", missingImg)
	}

	// Optimistic send with a pending image must also show the thumbnail immediately in chat history.
	if err := tv.AddPendingAttachment("image", img2); err != nil {
		t.Fatalf("AddPendingAttachment: %v", err)
	}
	if err := tv.SendPrompt("Second shot"); err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	msgs = tv.Messages()
	if len(msgs) != 2 || len(msgs[1].Attachments) != 1 || msgs[1].Attachments[0].Ref != img2 {
		t.Fatalf("optimistic message attachments = %+v, want [%s]", msgs, img2)
	}
	placed = nil
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var foundOptimisticThumb bool
	for _, p := range placed {
		if im, ok := p.obj.(*canvas.Image); ok && im.File == img2 {
			foundOptimisticThumb = true
		}
	}
	if !foundOptimisticThumb {
		t.Fatalf("expected thumbnail for optimistically sent image %s", img2)
	}

	// Lightbox content builds full preview + Save As action; CopyFileToPath copies bytes cleanly.
	var saveTriggered bool
	lb := fyneapp.BuildImageLightboxContent(img1, "preview-1.png", func() { saveTriggered = true })
	placed = nil
	collectPlaced(lb, fyne.NewPos(0, 0), &placed)
	var lbHasImg, lbHasSave bool
	for _, p := range placed {
		if im, ok := p.obj.(*canvas.Image); ok && im.File == img1 {
			lbHasImg = true
		}
		if btn, ok := p.obj.(*widget.Button); ok && strings.Contains(strings.ToLower(btn.Text), "save") {
			lbHasSave = true
			test.Tap(btn)
		}
	}
	if !lbHasImg || !lbHasSave || !saveTriggered {
		t.Fatalf("lightbox check failed: img=%v save=%v triggered=%v", lbHasImg, lbHasSave, saveTriggered)
	}

	dst := filepath.Join(dir, "exported.png")
	if err := fyneapp.CopyFileToPath(img1, dst); err != nil {
		t.Fatalf("CopyFileToPath: %v", err)
	}
	origBytes, _ := os.ReadFile(img1)
	copyBytes, _ := os.ReadFile(dst)
	if !bytes.Equal(origBytes, copyBytes) {
		t.Fatalf("exported image bytes mismatch")
	}
}
