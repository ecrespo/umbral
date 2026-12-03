package fyneapp_test

import (
	"image/color"
	"sync"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	deskports "github.com/ecrespo/umbral/internal/desktop/ports"
)

func TestTerminalWidgetRendersVTFrame_REQ_DSK_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	term := fyneapp.NewTerminal(fyneapp.TerminalConfig{SessionID: "ses_test1"})
	w := a.NewWindow("test")
	w.SetContent(term)
	w.Resize(fyne.NewSize(800, 400))

	frame := deskports.Frame{
		Cols: 80,
		Fg:   "#e8e6ff",
		Bg:   "#100d2e",
		Cursor: deskports.Cursor{
			X:       5,
			Y:       1,
			Visible: true,
		},
		Rows: [][]deskports.Run{
			{
				{Text: "hello ", Fg: "#5ad19a", Bold: true},
				{Text: "world", Fg: "#ffb443", Bg: "#2b2670", Italic: true, Underline: true},
			},
			{
				{Text: "smoke-42", Faint: true},
			},
		},
	}

	term.SetFrame(frame)
	// Flush renderer layout in headless test environment.
	renderer := test.WidgetRenderer(term)
	renderer.Layout(fyne.NewSize(800, 400))
	renderer.Refresh()

	if got := term.PlainText(); got != "hello world\nsmoke-42" {
		t.Fatalf("PlainText() = %q, want %q", got, "hello world\nsmoke-42")
	}

	objs := renderer.Objects()
	if len(objs) < 4 {
		t.Fatalf("expected background, run objects, and cursor; got %d objects", len(objs))
	}

	// Background rectangle carries frame Bg.
	bgRect, ok := objs[0].(*canvas.Rectangle)
	if !ok {
		t.Fatalf("objs[0] = %T, want *canvas.Rectangle", objs[0])
	}
	wantBg := color.NRGBA{R: 0x10, G: 0x0d, B: 0x2e, A: 0xff}
	if got := color.NRGBAModel.Convert(bgRect.FillColor).(color.NRGBA); got != wantBg {
		t.Fatalf("background color = %#v, want %#v", got, wantBg)
	}

	// Verify styled text runs, highlight rectangle, underline, and visible cursor.
	var sawBoldHello, sawItalicWorld, sawHighlight, sawUnderline, sawCursor bool
	wantHelloFg := color.NRGBA{R: 0x5a, G: 0xd1, B: 0x9a, A: 0xff}
	wantWorldBg := color.NRGBA{R: 0x2b, G: 0x26, B: 0x70, A: 0xff}
	for _, o := range objs[1:] {
		switch v := o.(type) {
		case *canvas.Text:
			if v.Text == "hello " && v.TextStyle.Bold && v.TextStyle.Monospace {
				if color.NRGBAModel.Convert(v.Color).(color.NRGBA) == wantHelloFg {
					sawBoldHello = true
				}
			}
			if v.Text == "world" && v.TextStyle.Italic && v.TextStyle.Monospace {
				sawItalicWorld = true
			}
		case *canvas.Rectangle:
			if v.FillColor != nil && color.NRGBAModel.Convert(v.FillColor).(color.NRGBA) == wantWorldBg {
				sawHighlight = true
			}
			if v.StrokeColor != nil && v.Visible() && v.Position().X > 0 && v.Position().Y > 0 {
				sawCursor = true
			}
		case *canvas.Line:
			sawUnderline = true
		}
	}
	if !sawBoldHello {
		t.Error("expected bold monospace run 'hello ' with #5ad19a foreground")
	}
	if !sawItalicWorld {
		t.Error("expected italic monospace run 'world'")
	}
	if !sawHighlight {
		t.Error("expected background highlight rectangle #2b2670 for 'world'")
	}
	if !sawUnderline {
		t.Error("expected underline canvas.Line for underlined run")
	}
	if !sawCursor {
		t.Error("expected visible cursor rectangle at (5, 1)")
	}

	// Hiding cursor removes visible cursor rectangle.
	frame.Cursor.Visible = false
	term.SetFrame(frame)
	renderer.Refresh()
	for _, o := range renderer.Objects()[1:] {
		if r, ok := o.(*canvas.Rectangle); ok && r.StrokeColor != nil && r.Visible() {
			t.Fatal("cursor rectangle should be hidden when Cursor.Visible is false")
		}
	}

	// Concurrent SetFrame calls from background goroutines must be race-free.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 15 {
				f := frame
				f.Cursor.X = uint16((id + i) % 40)
				term.SetFrame(f)
			}
		}(g)
	}
	wg.Wait()
}

func TestTerminalWidgetEncodesKeysAndResize_REQ_DSK_004(t *testing.T) {
	keyCases := []struct {
		name       string
		key        fyne.KeyName
		mods       fyne.KeyModifier
		wantData   string
		wantAction fyneapp.KeyAction
	}{
		{"enter", fyne.KeyReturn, 0, "\r", fyneapp.KeyActionNone},
		{"kp_enter", fyne.KeyEnter, 0, "\r", fyneapp.KeyActionNone},
		{"backspace", fyne.KeyBackspace, 0, "\x7f", fyneapp.KeyActionNone},
		{"tab", fyne.KeyTab, 0, "\t", fyneapp.KeyActionNone},
		{"escape", fyne.KeyEscape, 0, "\x1b", fyneapp.KeyActionNone},
		{"up", fyne.KeyUp, 0, "\x1b[A", fyneapp.KeyActionNone},
		{"down", fyne.KeyDown, 0, "\x1b[B", fyneapp.KeyActionNone},
		{"right", fyne.KeyRight, 0, "\x1b[C", fyneapp.KeyActionNone},
		{"left", fyne.KeyLeft, 0, "\x1b[D", fyneapp.KeyActionNone},
		{"home", fyne.KeyHome, 0, "\x1b[H", fyneapp.KeyActionNone},
		{"end", fyne.KeyEnd, 0, "\x1b[F", fyneapp.KeyActionNone},
		{"delete", fyne.KeyDelete, 0, "\x1b[3~", fyneapp.KeyActionNone},
		{"page_up", fyne.KeyPageUp, 0, "\x1b[5~", fyneapp.KeyActionNone},
		{"page_down", fyne.KeyPageDown, 0, "\x1b[6~", fyneapp.KeyActionNone},
		{"insert", fyne.KeyInsert, 0, "\x1b[2~", fyneapp.KeyActionNone},
		{"f1", fyne.KeyF1, 0, "\x1bOP", fyneapp.KeyActionNone},
		{"f12", fyne.KeyF12, 0, "\x1b[24~", fyneapp.KeyActionNone},
		{"ctrl_c", fyne.KeyC, fyne.KeyModifierControl, "\x03", fyneapp.KeyActionNone},
		{"ctrl_d", fyne.KeyD, fyne.KeyModifierControl, "\x04", fyneapp.KeyActionNone},
		{"ctrl_z", fyne.KeyZ, fyne.KeyModifierControl, "\x1a", fyneapp.KeyActionNone},
		{"ctrl_lbracket", fyne.KeyLeftBracket, fyne.KeyModifierControl, "\x1b", fyneapp.KeyActionNone},
		{"ctrl_space", fyne.KeySpace, fyne.KeyModifierControl, "\x00", fyneapp.KeyActionNone},
		{"alt_x", fyne.KeyX, fyne.KeyModifierAlt, "\x1bx", fyneapp.KeyActionNone},
		{"ctrl_shift_c_copy", fyne.KeyC, fyne.KeyModifierControl | fyne.KeyModifierShift, "", fyneapp.KeyActionCopy},
		{"ctrl_shift_v_paste", fyne.KeyV, fyne.KeyModifierControl | fyne.KeyModifierShift, "", fyneapp.KeyActionPaste},
		{"ctrl_rbracket_takeover", fyne.KeyRightBracket, fyne.KeyModifierControl, "", fyneapp.KeyActionTakeOver},
	}

	for _, tc := range keyCases {
		t.Run(tc.name, func(t *testing.T) {
			gotData, gotAction := fyneapp.EncodeKey(tc.key, tc.mods)
			if gotData != tc.wantData || gotAction != tc.wantAction {
				t.Fatalf("EncodeKey(%v, %v) = (%q, %v), want (%q, %v)",
					tc.key, tc.mods, gotData, gotAction, tc.wantData, tc.wantAction)
			}
		})
	}

	// Live widget interaction: UTF-8 rune, Enter, Ctrl+C, Ctrl+] take-over, paste/copy, and resize dedup.
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var inputs []string
	type dim struct{ cols, rows int }
	var resizes []dim
	var takeOvers int

	cb := test.NewClipboard()
	cb.SetContent("pasted line")

	term := fyneapp.NewTerminal(fyneapp.TerminalConfig{
		SessionID: "ses_keys",
		OnInput: func(sid, data string) {
			if sid != "ses_keys" {
				t.Errorf("OnInput session = %q, want ses_keys", sid)
			}
			inputs = append(inputs, data)
		},
		OnResize: func(sid string, cols, rows int) {
			if sid != "ses_keys" {
				t.Errorf("OnResize session = %q, want ses_keys", sid)
			}
			resizes = append(resizes, dim{cols, rows})
		},
		OnTakeOver: func(sid string) {
			if sid != "ses_keys" {
				t.Errorf("OnTakeOver session = %q, want ses_keys", sid)
			}
			takeOvers++
		},
		Clipboard: func() fyne.Clipboard { return cb },
	})

	term.SetFrame(deskports.Frame{
		Cols: 80,
		Rows: [][]deskports.Run{{{Text: "copy-me"}}},
	})

	// Type UTF-8 rune and Enter.
	term.TypedRune('ñ')
	term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})

	// Simulate Ctrl+C via Keyable (KeyDown LeftControl, KeyDown C, KeyUp C, KeyUp LeftControl).
	term.KeyDown(&fyne.KeyEvent{Name: desktop.KeyControlLeft})
	term.KeyDown(&fyne.KeyEvent{Name: fyne.KeyC})
	term.KeyUp(&fyne.KeyEvent{Name: fyne.KeyC})
	// Simulate Ctrl+] take-over while Control is still held.
	term.KeyDown(&fyne.KeyEvent{Name: fyne.KeyRightBracket})
	term.KeyUp(&fyne.KeyEvent{Name: fyne.KeyRightBracket})
	term.KeyUp(&fyne.KeyEvent{Name: desktop.KeyControlLeft})

	// Paste and Copy shortcuts.
	term.TypedShortcut(&fyne.ShortcutPaste{Clipboard: cb})
	term.TypedShortcut(&fyne.ShortcutCopy{Clipboard: cb})

	wantInputs := []string{"ñ", "\r", "\x03", "pasted line"}
	if len(inputs) != len(wantInputs) {
		t.Fatalf("inputs = %q, want %q", inputs, wantInputs)
	}
	for i := range wantInputs {
		if inputs[i] != wantInputs[i] {
			t.Fatalf("inputs[%d] = %q, want %q", i, inputs[i], wantInputs[i])
		}
	}
	if takeOvers != 1 {
		t.Fatalf("takeOvers = %d, want 1", takeOvers)
	}
	if got := cb.Content(); got != "copy-me" {
		t.Fatalf("clipboard after copy = %q, want %q", got, "copy-me")
	}

	// Resize computes (cols, rows) and deduplicates identical grid dimensions.
	renderer := test.WidgetRenderer(term)
	renderer.Layout(fyne.NewSize(800, 400))
	renderer.Layout(fyne.NewSize(801, 401)) // sub-cell delta: same cols/rows
	renderer.Layout(fyne.NewSize(1000, 500))
	if len(resizes) != 2 {
		t.Fatalf("resizes = %v (len %d), want exactly 2 distinct grid resizes", resizes, len(resizes))
	}
	if resizes[0].cols < 20 || resizes[0].rows < 10 {
		t.Fatalf("initial grid too small: %+v", resizes[0])
	}
	if resizes[1].cols <= resizes[0].cols || resizes[1].rows <= resizes[0].rows {
		t.Fatalf("second grid %+v should be larger than first %+v", resizes[1], resizes[0])
	}
}
