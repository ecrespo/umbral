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

func TestTerminalAcceptsTabClearAndHistoryArrows_REQ_DSK_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var inputs []string
	var forwardedShortcuts []string
	term := fyneapp.NewTerminal(fyneapp.TerminalConfig{
		SessionID: "ses_term_keys",
		OnInput: func(_, data string) {
			inputs = append(inputs, data)
		},
		OnShortcut: func(s fyne.Shortcut) {
			forwardedShortcuts = append(forwardedShortcuts, s.ShortcutName())
		},
	})
	w := a.NewWindow("test")
	w.SetContent(term)
	w.Canvas().Focus(term)

	// 1. Tab must be captured by Terminal (fyne.Tabbable) instead of moving focus away.
	tabbable, ok := any(term).(fyne.Tabbable)
	if !ok || !tabbable.AcceptsTab() {
		t.Fatalf("Terminal must implement fyne.Tabbable and return AcceptsTab() == true")
	}
	term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyTab})
	// Shift+Tab sends reverse-tab (kcbt).
	term.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyTab})
	term.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})

	// 2. Ctrl+L (KeyDown followed by GLFW TypedShortcut) sends \x0c exactly once.
	term.KeyDown(&fyne.KeyEvent{Name: desktop.KeyControlLeft})
	term.KeyDown(&fyne.KeyEvent{Name: fyne.KeyL})
	term.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyL, Modifier: fyne.KeyModifierControl})
	term.KeyUp(&fyne.KeyEvent{Name: fyne.KeyL})
	term.KeyUp(&fyne.KeyEvent{Name: desktop.KeyControlLeft})

	// 3. Ctrl+L via TypedShortcut alone (e.g. key repeat or Ctrl pressed before focus) still sends \x0c.
	term.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyL, Modifier: fyne.KeyModifierControl})

	// 4. Cmd+L (macOS Super+L) sends \x0c exactly once (both KeyDown+TypedShortcut and TypedShortcut alone).
	term.KeyDown(&fyne.KeyEvent{Name: desktop.KeySuperLeft})
	term.KeyDown(&fyne.KeyEvent{Name: fyne.KeyL})
	term.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyL, Modifier: fyne.KeyModifierSuper})
	term.KeyUp(&fyne.KeyEvent{Name: fyne.KeyL})
	term.KeyUp(&fyne.KeyEvent{Name: desktop.KeySuperLeft})
	term.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyL, Modifier: fyne.KeyModifierSuper})

	// 5. Up/Down arrows emit normal CSI sequences when AppCursorKeys is false.
	term.SetFrame(deskports.Frame{Cols: 80, AppCursorKeys: false})
	term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
	term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})

	// 6. Up/Down arrows emit SS3 application cursor sequences when DECCKM (AppCursorKeys) is active.
	term.SetFrame(deskports.Frame{Cols: 80, AppCursorKeys: true})
	term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
	term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})

	// 7. App-level canvas shortcuts (Cmd+K, Ctrl+Shift+D) must forward to canvas without leaking PTY bytes.
	term.KeyDown(&fyne.KeyEvent{Name: desktop.KeySuperLeft})
	term.KeyDown(&fyne.KeyEvent{Name: fyne.KeyK})
	term.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierSuper})
	term.KeyUp(&fyne.KeyEvent{Name: fyne.KeyK})
	term.KeyUp(&fyne.KeyEvent{Name: desktop.KeySuperLeft})

	term.KeyDown(&fyne.KeyEvent{Name: desktop.KeyControlLeft})
	term.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	term.KeyDown(&fyne.KeyEvent{Name: fyne.KeyD})
	term.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyD, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift})
	term.KeyUp(&fyne.KeyEvent{Name: fyne.KeyD})
	term.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	term.KeyUp(&fyne.KeyEvent{Name: desktop.KeyControlLeft})

	wantInputs := []string{
		"\t", "\x1b[Z",
		"\x0c", "\x0c",
		"\x0c", "\x0c",
		"\x1b[A", "\x1b[B",
		"\x1bOA", "\x1bOB",
	}
	if len(inputs) != len(wantInputs) {
		t.Fatalf("inputs = %q (len %d), want %q (len %d)", inputs, len(inputs), wantInputs, len(wantInputs))
	}
	for i := range wantInputs {
		if inputs[i] != wantInputs[i] {
			t.Fatalf("inputs[%d] = %q, want %q (all=%q)", i, inputs[i], wantInputs[i], inputs)
		}
	}
	if len(forwardedShortcuts) != 2 ||
		forwardedShortcuts[0] != (&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierSuper}).ShortcutName() ||
		forwardedShortcuts[1] != (&desktop.CustomShortcut{KeyName: fyne.KeyD, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift}).ShortcutName() {
		t.Fatalf("forwardedShortcuts = %v, want [Super+K Control+Shift+D]", forwardedShortcuts)
	}
}

func TestTerminalSecondaryTapContextMenuAndClipboardFallback_REQ_DSK_004(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var inputs []string
	// Intentionally leave Clipboard nil (matching WorkspaceView.ensureTerminal) to prove
	// Terminal falls back to fyne.CurrentApp().Clipboard() for both right-click Paste and Ctrl+Shift+V.
	term := fyneapp.NewTerminal(fyneapp.TerminalConfig{
		SessionID: "ses_ctx_menu",
		OnInput: func(_, data string) {
			inputs = append(inputs, data)
		},
	})
	term.SetFrame(deskports.Frame{
		Cols: 80,
		Rows: [][]deskports.Run{{{Text: "visible prompt"}}},
	})
	w := a.NewWindow("term-ctx-menu")
	w.SetContent(term)
	w.Resize(fyne.NewSize(800, 400))

	// 1. Terminal implements fyne.SecondaryTappable and opens a context menu popup on right-click.
	sec, ok := any(term).(fyne.SecondaryTappable)
	if !ok {
		t.Fatalf("Terminal must implement fyne.SecondaryTappable for right-click context menu")
	}
	a.Clipboard().SetContent("cd /tmp/qa-uc-dsk-03")
	sec.TappedSecondary(&fyne.PointEvent{
		Position:         fyne.NewPos(40, 40),
		AbsolutePosition: fyne.NewPos(40, 40),
	})
	if w.Canvas().Overlays().Top() == nil {
		t.Fatalf("expected right-click on Terminal to open a context menu popup")
	}

	// 2. Context menu Paste, Copy, and Clear actions work with app clipboard fallback.
	items := term.ContextMenuItems()
	var pasteItem, copyItem, clearItem *fyne.MenuItem
	for _, it := range items {
		switch it.Label {
		case "Paste":
			pasteItem = it
		case "Copy":
			copyItem = it
		case "Clear":
			clearItem = it
		}
	}
	if pasteItem == nil || copyItem == nil || clearItem == nil {
		t.Fatalf("context menu items missing Paste/Copy/Clear: %+v", items)
	}
	pasteItem.Action()
	clearItem.Action()
	copyItem.Action()

	// 3. Ctrl+Shift+V keyboard shortcut also uses the app clipboard fallback when Config.Clipboard is nil.
	a.Clipboard().SetContent("git status")
	term.TypedShortcut(&desktop.CustomShortcut{
		KeyName:  fyne.KeyV,
		Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift,
	})

	if len(inputs) != 3 || inputs[0] != "cd /tmp/qa-uc-dsk-03" || inputs[1] != "\x0c" || inputs[2] != "git status" {
		t.Fatalf("inputs = %q, want [cd /tmp/qa-uc-dsk-03, \\x0c, git status]", inputs)
	}
	// Copy replaced clipboard before step 3; verify CopyVisibleText sets it cleanly now.
	copyItem.Action()
	if got := a.Clipboard().Content(); got != "visible prompt" {
		t.Fatalf("clipboard after Copy = %q, want %q", got, "visible prompt")
	}
}

func TestTerminalDragSelectionCopyDoubleClickAndWheelScroll_REQ_DSK_004(t *testing.T) {
	a := test.NewTempApp(t)
	fyneapp.ConfigureApp(a)

	var scrolls []int
	cb := test.NewClipboard()
	term := fyneapp.NewTerminal(fyneapp.TerminalConfig{
		SessionID: "ses_sel",
		OnScroll: func(sid string, delta int) {
			if sid != "ses_sel" {
				t.Errorf("OnScroll sid = %q, want ses_sel", sid)
			}
			scrolls = append(scrolls, delta)
		},
		Clipboard: func() fyne.Clipboard { return cb },
	})
	term.SetFrame(deskports.Frame{
		Cols: 80,
		Rows: [][]deskports.Run{
			{{Text: "echo hello-world from umbral"}},
			{{Text: "git status --short"}},
		},
	})
	w := a.NewWindow("term-sel")
	w.SetContent(term)
	w.Resize(fyne.NewSize(800, 400))

	// 1. Interfaces: Scrollable, Draggable, Mouseable, DoubleTappable.
	sc, ok := any(term).(fyne.Scrollable)
	if !ok {
		t.Fatal("Terminal must implement fyne.Scrollable")
	}
	dr, ok := any(term).(fyne.Draggable)
	if !ok {
		t.Fatal("Terminal must implement fyne.Draggable")
	}
	ms, ok := any(term).(desktop.Mouseable)
	if !ok {
		t.Fatal("Terminal must implement desktop.Mouseable")
	}
	dt, ok := any(term).(fyne.DoubleTappable)
	if !ok {
		t.Fatal("Terminal must implement fyne.DoubleTappable")
	}

	// 2. Mouse wheel scroll up emits negative delta; wheel down emits positive delta.
	sc.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.Delta{DY: 10}})
	sc.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.Delta{DY: -10}})
	if len(scrolls) != 2 || scrolls[0] >= 0 || scrolls[1] <= 0 {
		t.Fatalf("scroll deltas = %v, want [negative, positive]", scrolls)
	}

	// 3. Drag-select "hello-world" on row 0 (cols 5..15) and copy selection (not full screen).
	cw, ch := term.CellSize()
	cellPos := func(row, col int) fyne.Position {
		return fyne.NewPos(4+float32(col)*cw+cw/2, 4+float32(row)*ch+ch/2)
	}
	ms.MouseDown(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 5)},
		Button:     desktop.MouseButtonPrimary,
	})
	dr.Dragged(&fyne.DragEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 15)},
	})
	dr.DragEnd()
	ms.MouseUp(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 15)},
		Button:     desktop.MouseButtonPrimary,
	})

	if got := term.SelectedText(); got != "hello-world" {
		t.Fatalf("SelectedText() = %q, want %q", got, "hello-world")
	}
	term.TypedShortcut(&desktop.CustomShortcut{
		KeyName:  fyne.KeyC,
		Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift,
	})
	if got := cb.Content(); got != "hello-world" {
		t.Fatalf("clipboard after Ctrl+Shift+C = %q, want %q", got, "hello-world")
	}

	// 4. Multi-line backwards drag selection works cleanly.
	ms.MouseDown(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(1, 9)},
		Button:     desktop.MouseButtonPrimary,
	})
	dr.Dragged(&fyne.DragEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 22)},
	})
	dr.DragEnd()
	if got := term.SelectedText(); got != "umbral\ngit status" {
		t.Fatalf("backwards multiline SelectedText() = %q, want %q", got, "umbral\ngit status")
	}

	// 5. Double-click selects word under cursor ("status" on row 1, col 6).
	dt.DoubleTapped(&fyne.PointEvent{Position: cellPos(1, 6)})
	if got := term.SelectedText(); got != "status" {
		t.Fatalf("DoubleTapped SelectedText() = %q, want %q", got, "status")
	}

	// 6. Plain click clears selection.
	term.Tapped(&fyne.PointEvent{Position: cellPos(0, 0)})
	if got := term.SelectedText(); got != "" {
		t.Fatalf("SelectedText() after Tapped = %q, want empty", got)
	}
}

func TestTerminalMiddleClickPastesLeftClickSelectionAndClipboardFallback_REQ_DSK_004(t *testing.T) {
	a := test.NewTempApp(t)
	fyneapp.ConfigureApp(a)

	var inputsA, inputsB []string
	cb := test.NewClipboard()
	cb.SetContent("from-os-clipboard")

	termA := fyneapp.NewTerminal(fyneapp.TerminalConfig{
		SessionID: "ses_a",
		OnInput:   func(_, data string) { inputsA = append(inputsA, data) },
		Clipboard: func() fyne.Clipboard { return cb },
	})
	termB := fyneapp.NewTerminal(fyneapp.TerminalConfig{
		SessionID: "ses_b",
		OnInput:   func(_, data string) { inputsB = append(inputsB, data) },
		Clipboard: func() fyne.Clipboard { return cb },
	})
	termA.SetFrame(deskports.Frame{
		Cols: 80,
		Rows: [][]deskports.Run{{{Text: "kubectl get pods -n qa"}}},
	})
	termB.SetFrame(deskports.Frame{
		Cols: 80,
		Rows: [][]deskports.Run{{{Text: "$ "}}},
	})

	cw, ch := termA.CellSize()
	cellPos := func(row, col int) fyne.Position {
		return fyne.NewPos(4+float32(col)*cw+cw/2, 4+float32(row)*ch+ch/2)
	}

	// 1. Left-click drag selection in termA ("kubectl get pods", cols 0..15).
	termA.MouseDown(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 0)},
		Button:     desktop.MouseButtonPrimary,
	})
	termA.Dragged(&fyne.DragEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 15)},
	})
	termA.DragEnd()
	termA.MouseUp(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 15)},
		Button:     desktop.MouseButtonPrimary,
	})

	// 2. Middle-click (MouseButtonTertiary) in termA pastes the selected text directly into PTY.
	termA.MouseDown(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 20)},
		Button:     desktop.MouseButtonTertiary,
	})
	if len(inputsA) != 1 || inputsA[0] != "kubectl get pods" {
		t.Fatalf("termA middle-click inputs = %q, want [kubectl get pods]", inputsA)
	}

	// 3. Middle-click in another pane (termB) pastes the shared primary selection from termA.
	termB.MouseDown(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 2)},
		Button:     desktop.MouseButtonTertiary,
	})
	if len(inputsB) != 1 || inputsB[0] != "kubectl get pods" {
		t.Fatalf("termB cross-pane middle-click inputs = %q, want [kubectl get pods]", inputsB)
	}

	// 4. Clearing shared primary selection falls back to OS clipboard on middle-click.
	fyneapp.ResetPrimarySelectionForTest()
	termA.ClearSelection()
	termB.MouseDown(&desktop.MouseEvent{
		PointEvent: fyne.PointEvent{Position: cellPos(0, 2)},
		Button:     desktop.MouseButtonTertiary,
	})
	if len(inputsB) != 2 || inputsB[1] != "from-os-clipboard" {
		t.Fatalf("termB fallback middle-click inputs = %q, want [..., from-os-clipboard]", inputsB)
	}
}
