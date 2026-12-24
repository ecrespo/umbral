package fyneapp

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Standard inline image thumbnail dimensions rendered beneath chat history messages
// (DD-043, REQ-DSK-022).
const (
	ChatThumbWidth  float32 = 96
	ChatThumbHeight float32 = 72
)

var inlineMediaAttachmentBlockRe = regexp.MustCompile(`(?s)<attachment\s+kind="(?:image|audio|video)"[^>]*>.*?</attachment>`)

// StripInlineMediaAttachmentTags removes daemon-rendered <attachment kind="image|audio|video">
// XML wrapper blocks from a reloaded user message when visual/media attachments are rendered as
// inline thumbnails or cards (DD-043, REQ-DSK-022).
func StripInlineMediaAttachmentTags(text string, atts []MessageAttachment) string {
	if text == "" || len(atts) == 0 {
		return text
	}
	hasVisual := false
	for _, a := range atts {
		switch a.Kind {
		case ctxKindImage, "audio", "video":
			hasVisual = true
		}
	}
	if !hasVisual {
		return text
	}
	cleaned := inlineMediaAttachmentBlockRe.ReplaceAllString(text, "")
	return strings.TrimSpace(cleaned)
}

// tappableOverlay is an invisible tap target placed on top of a thumbnail canvas.Image so
// clicking anywhere on the thumbnail opens the lightbox without adding button chrome.
type tappableOverlay struct {
	widget.BaseWidget
	onTap func()
}

func newTappableOverlay(onTap func()) *tappableOverlay {
	t := &tappableOverlay{onTap: onTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tappableOverlay) Tapped(*fyne.PointEvent) {
	if t.onTap != nil {
		t.onTap()
	}
}

func (t *tappableOverlay) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewWithoutLayout())
}

// BuildChatImageThumbnail builds a 96x72 clickable thumbnail for an image attachment in chat
// history, falling back to a labeled chip when the file no longer exists on disk (REQ-DSK-022).
func BuildChatImageThumbnail(path, fallbackLabel string, onOpen func()) fyne.CanvasObject {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		img := canvas.NewImageFromFile(path)
		img.FillMode = canvas.ImageFillContain
		img.ScaleMode = canvas.ImageScaleSmooth
		img.SetMinSize(fyne.NewSize(ChatThumbWidth, ChatThumbHeight))
		return container.NewStack(img, newTappableOverlay(onOpen))
	}
	label := SanitizeLine(fallbackLabel, 32)
	if label == "" {
		label = SanitizeLine(filepath.Base(path), 32)
	}
	btn := widget.NewButton("🖼 "+label+" (missing)", nil)
	btn.Importance = widget.LowImportance
	btn.Disable()
	return btn
}

// BuildImageLightboxContent builds the modal preview content for an image attachment: metadata
// header, full-size contained preview, and a Save as… action button (REQ-DSK-022).
func BuildImageLightboxContent(path, label string, onSave func()) fyne.CanvasObject {
	title := SanitizeLine(label, 80)
	if title == "" {
		title = SanitizeLine(filepath.Base(path), 80)
	}
	meta := title
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		meta = fmt.Sprintf("%s · %s", title, formatHumanBytes(info.Size()))
	}
	hdr := widget.NewLabelWithStyle(meta, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	hdr.Wrapping = fyne.TextWrapWord

	img := canvas.NewImageFromFile(path)
	img.FillMode = canvas.ImageFillContain
	img.ScaleMode = canvas.ImageScaleSmooth
	img.SetMinSize(fyne.NewSize(520, 360))

	saveBtn := widget.NewButton("Save as…", onSave)
	saveBtn.Importance = widget.HighImportance
	footer := container.NewHBox(saveBtn)
	return container.NewBorder(hdr, footer, nil, nil, img)
}

// ShowImageLightbox displays a modal preview dialog for path with a native Save as… export flow.
func ShowImageLightbox(win fyne.Window, path, label string, status *StatusBar) {
	if win == nil {
		return
	}
	title := SanitizeLine(label, 64)
	if title == "" {
		title = SanitizeLine(filepath.Base(path), 64)
	}
	content := BuildImageLightboxContent(path, title, func() {
		ShowSaveFileDialog(win, path, filepath.Base(path), status)
	})
	d := dialog.NewCustom(title, "Close", content, win)
	d.Resize(fyne.NewSize(620, 480))
	d.Show()
}

// ShowSaveFileDialog opens a native Save As dialog pre-populated with suggestedName and copies
// srcPath to the user's chosen destination (REQ-DSK-022, REQ-DSK-023, REQ-DSK-024).
func ShowSaveFileDialog(win fyne.Window, srcPath, suggestedName string, status *StatusBar) {
	if win == nil {
		return
	}
	d := dialog.NewFileSave(func(wc fyne.URIWriteCloser, err error) {
		if err != nil {
			if status != nil {
				status.ShowError(err)
			}
			return
		}
		if wc == nil {
			return
		}
		defer func() { _ = wc.Close() }()
		if copyErr := copyFileToWriter(srcPath, wc); copyErr != nil {
			if status != nil {
				status.ShowError(copyErr)
			}
			return
		}
		if status != nil {
			status.SetStatus("Saved: " + SanitizeLine(wc.URI().Name(), 80))
		}
	}, win)
	safeName := SanitizeLine(filepath.Base(suggestedName), 120)
	if safeName != "" && safeName != "." && safeName != string(filepath.Separator) {
		d.SetFileName(safeName)
	}
	d.Show()
}

// CopyFileToPath copies a regular file from src to dst with 0600 permissions.
func CopyFileToPath(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("source %q is not a regular file", src)
	}
	in, err := os.Open(src) // #nosec G304 -- user-initiated file export from validated attachment/artifact path
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- user-selected export destination
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyFileToWriter(src string, dst io.Writer) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("source %q is not a regular file", src)
	}
	in, err := os.Open(src) // #nosec G304 -- user-initiated export from validated attachment/artifact path
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	_, err = io.Copy(dst, in)
	return err
}

func formatHumanBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024.0)
	default:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1024.0*1024.0))
	}
}

// BuildChatAudioCard builds a native voice/audio message bubble with Play/Stop vector toggle,
// real-time highlighted waveform strip, live elapsed/total time readout, and Save as… export
// (DD-043, REQ-DSK-023).
func BuildChatAudioCard(path, label string, player *AudioPlayer, win fyne.Window, status *StatusBar) fyne.CanvasObject {
	title := SanitizeLine(label, 28)
	if title == "" {
		title = SanitizeLine(filepath.Base(path), 28)
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		btn := widget.NewButtonWithIcon(title+" (missing)", theme.VolumeMuteIcon(), nil)
		btn.Importance = widget.LowImportance
		btn.Disable()
		return btn
	}
	totalDur := ProbeMediaDuration(path)
	sizeText := formatHumanBytes(info.Size())
	isVoiceNote := strings.HasPrefix(strings.ToLower(filepath.Base(path)), "voice-")
	shortTitle := SanitizeLine(title, 16)
	formatTimeMeta := func(elapsed time.Duration) string {
		if totalDur > 0 {
			if isVoiceNote {
				return fmt.Sprintf("%s / %s · %s", FormatMediaDuration(elapsed), FormatMediaDuration(totalDur), sizeText)
			}
			return fmt.Sprintf("%s / %s · %s", FormatMediaDuration(elapsed), FormatMediaDuration(totalDur), shortTitle)
		}
		if elapsed > 0 {
			return fmt.Sprintf("%s · %s", FormatMediaDuration(elapsed), sizeText)
		}
		if isVoiceNote {
			return sizeText
		}
		return fmt.Sprintf("%s · %s", shortTitle, sizeText)
	}

	idleBorder := color.NRGBA{R: 0x38, G: 0x32, B: 0x6b, A: 0xff}
	bubbleBg := canvas.NewRectangle(color.NRGBA{R: 0x1a, G: 0x16, B: 0x42, A: 0xff})
	bubbleBg.CornerRadius = 10
	bubbleBg.StrokeColor = idleBorder
	bubbleBg.StrokeWidth = 1

	wave := NewAudioWaveform(SampleAudioWaveform(path, defaultWaveformBars))
	metaLbl := widget.NewLabel(formatTimeMeta(0))
	metaLbl.TextStyle = fyne.TextStyle{Monospace: true}
	metaLbl.Truncation = fyne.TextTruncateEllipsis

	playBtn := widget.NewButtonWithIcon("Play", theme.MediaPlayIcon(), nil)
	playBtn.Importance = widget.HighImportance

	applyVisualState := func(playing bool, elapsed time.Duration) {
		if playing {
			playBtn.SetIcon(theme.MediaStopIcon())
			playBtn.SetText("Stop")
			playBtn.Importance = widget.DangerImportance
			playBtn.Refresh()
			bubbleBg.StrokeColor = colorAccent
			bubbleBg.Refresh()
			if totalDur > 0 {
				wave.SetProgress(float64(elapsed) / float64(totalDur))
			} else {
				// Pulse progress smoothly when total duration is unknown.
				wave.SetProgress(float64((int(elapsed.Milliseconds()/200)%defaultWaveformBars)+1) / float64(defaultWaveformBars))
			}
			metaLbl.SetText(formatTimeMeta(elapsed))
		} else {
			playBtn.SetIcon(theme.MediaPlayIcon())
			playBtn.SetText("Play")
			playBtn.Importance = widget.HighImportance
			playBtn.Refresh()
			bubbleBg.StrokeColor = idleBorder
			bubbleBg.Refresh()
			wave.SetProgress(0)
			metaLbl.SetText(formatTimeMeta(0))
		}
	}

	if player != nil && player.IsPlaying(path) {
		applyVisualState(true, 0)
	}

	playBtn.OnTapped = func() {
		if player == nil {
			return
		}
		if player.IsPlaying(path) {
			player.Stop()
			return
		}
		if playErr := player.Play(path, func(playing bool, elapsed time.Duration) {
			fyne.Do(func() {
				applyVisualState(playing, elapsed)
			})
		}); playErr != nil && status != nil {
			status.ShowError(playErr)
		}
	}

	saveBtn := widget.NewButtonWithIcon("Save as…", theme.DownloadIcon(), func() {
		ShowSaveFileDialog(win, path, filepath.Base(path), status)
	})
	saveBtn.Importance = widget.LowImportance

	center := container.NewVBox(wave, metaLbl)
	row := container.NewBorder(nil, nil, playBtn, saveBtn, center)
	return container.NewStack(bubbleBg, container.NewPadded(row))
}

// BuildChatVideoCard builds an inline chat video card with cached first-frame poster thumbnail
// (or styled fallback), duration badge, Play (ffplay/OS player), and Save as… export
// (DD-043, REQ-DSK-023).
func BuildChatVideoCard(path, label string, win fyne.Window, status *StatusBar) fyne.CanvasObject {
	title := SanitizeLine(label, 36)
	if title == "" {
		title = SanitizeLine(filepath.Base(path), 36)
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		btn := widget.NewButtonWithIcon(title+" (missing)", theme.MediaVideoIcon(), nil)
		btn.Importance = widget.LowImportance
		btn.Disable()
		return btn
	}
	totalDur := ProbeMediaDuration(path)
	metaText := fmt.Sprintf("%s · %s", title, formatHumanBytes(info.Size()))
	if totalDur > 0 {
		metaText = fmt.Sprintf("%s · %s", title, FormatMediaDuration(totalDur))
	}
	openVideo := func() {
		if openErr := OpenVideoPlayer(path); openErr != nil && status != nil {
			status.ShowError(openErr)
		}
	}
	var visual fyne.CanvasObject
	if posterPath, posterErr := ExtractVideoPoster(path); posterErr == nil && posterPath != "" {
		img := canvas.NewImageFromFile(posterPath)
		img.FillMode = canvas.ImageFillContain
		img.ScaleMode = canvas.ImageScaleSmooth
		img.SetMinSize(fyne.NewSize(VideoPosterWidth, VideoPosterHeight))
		visual = container.NewStack(img, newTappableOverlay(openVideo))
	} else {
		visual = widget.NewLabelWithStyle("Video", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	metaLbl := widget.NewLabel(metaText)
	playBtn := widget.NewButtonWithIcon("Play", theme.MediaPlayIcon(), openVideo)
	playBtn.Importance = widget.HighImportance
	saveBtn := widget.NewButtonWithIcon("Save as…", theme.DownloadIcon(), func() {
		ShowSaveFileDialog(win, path, filepath.Base(path), status)
	})
	saveBtn.Importance = widget.LowImportance
	return container.NewVBox(visual, metaLbl, container.NewHBox(playBtn, saveBtn))
}
