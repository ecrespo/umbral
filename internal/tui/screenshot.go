package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	maxClipboardImageBytes = 20 << 20 // 20 MiB safety cap for clipboard screenshots
	extPNG                 = ".png"
	extJPG                 = ".jpg"
	extWEBP                = ".webp"
	extGIF                 = ".gif"
)

// resolveImagePath checks whether raw (from drag-and-drop paste, file:// URI, or /img arg)
// points to an existing local image file (.png, .jpg, .jpeg, .webp, .gif).
func resolveImagePath(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return "", false
	}
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Scheme == ctxPickKindFile {
			s = u.Path
		}
	}
	// Strip surrounding shell quotes commonly emitted by terminal drag-and-drop.
	if len(s) >= 2 && ((s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"')) {
		s = s[1 : len(s)-1]
	}
	// Unescape backslash-escaped spaces from drag-and-drop (e.g. "Screenshot\ 2026.png").
	if strings.Contains(s, `\ `) {
		s = strings.ReplaceAll(s, `\ `, " ")
	}
	if strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			s = filepath.Join(home, s[2:])
		}
	}
	if !isSupportedImageExt(s) {
		return "", false
	}
	abs, err := filepath.Abs(s)
	if err != nil {
		return "", false
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", false
	}
	return abs, true
}

func isSupportedImageExt(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case extPNG, extJPG, ".jpeg", extWEBP, extGIF:
		return true
	default:
		return false
	}
}

func detectImageExt(data []byte) (string, bool) {
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return extPNG, true
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return extJPG, true
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return extWEBP, true
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return extGIF, true
	default:
		return "", false
	}
}

func (m *Model) queueImageAttachment(path string) {
	for _, existing := range m.agent.pendingAttachments {
		if existing.Kind == ctxPickKindImage && existing.Ref == path {
			m.status = "image already attached: " + filepath.Base(path)
			return
		}
	}
	m.agent.pendingAttachments = append(m.agent.pendingAttachments, ports.Attachment{
		Kind: ctxPickKindImage,
		Ref:  path,
	})
	m.status = "attached image: " + filepath.Base(path)
}

func (m *Model) popLastAttachment() {
	n := len(m.agent.pendingAttachments)
	if n == 0 {
		m.status = "no pending attachments to remove"
		return
	}
	removed := m.agent.pendingAttachments[n-1]
	m.agent.pendingAttachments = m.agent.pendingAttachments[:n-1]
	m.status = "removed attachment: " + filepath.Base(removed.Ref)
}

func (m *Model) clearPendingAttachments() {
	n := len(m.agent.pendingAttachments)
	if n == 0 {
		m.status = "no pending attachments to clear"
		return
	}
	m.agent.pendingAttachments = nil
	m.status = fmt.Sprintf("cleared %d pending attachment(s)", n)
}

// attachClipboardImage reads an image from the OS clipboard, writes it to Umbral's private
// screenshot cache (0600), and queues it as a pending image attachment for the next message.
func (m *Model) attachClipboardImage() bool {
	reader := m.clipboardImageRead
	if reader == nil {
		reader = readSystemClipboardImage
	}
	data, ext, err := reader()
	if err != nil {
		m.status = "clipboard image: " + err.Error() + " (or use /screenshot for latest saved file)"
		return false
	}
	if len(data) == 0 {
		m.status = "no image in clipboard (use /screenshot for latest saved file, or drag a PNG/JPG here)"
		return false
	}
	if len(data) > maxClipboardImageBytes {
		m.status = "clipboard image exceeds 20 MiB limit"
		return false
	}
	return m.saveAndQueueImageBytes(data, ext)
}

func (m *Model) saveAndQueueImageBytes(data []byte, fallbackExt string) bool {
	if len(data) == 0 {
		return false
	}
	if len(data) > maxClipboardImageBytes {
		m.status = "clipboard image exceeds 20 MiB limit"
		return false
	}
	ext := fallbackExt
	if detected, ok := detectImageExt(data); ok {
		ext = detected
	} else if ext == "" {
		m.status = "clipboard contents are not a supported image (png/jpg/webp/gif)"
		return false
	}
	dir := m.screenshotCacheDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		m.status = "save clipboard image failed: " + err.Error()
		return false
	}
	pattern := fmt.Sprintf("clip-%s-*%s", time.Now().Format("20060102-150405"), ext)
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		m.status = "save clipboard image failed: " + err.Error()
		return false
	}
	dst := f.Name()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(dst)
		m.status = "save clipboard image failed: " + err.Error()
		return false
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(dst)
		m.status = "save clipboard image failed: " + err.Error()
		return false
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(dst)
		m.status = "save clipboard image failed: " + err.Error()
		return false
	}
	m.queueImageAttachment(dst)
	return true
}

// attachLatestScreenshot locates the newest image file in standard OS screenshot directories
// and queues it as a pending image attachment.
func (m *Model) attachLatestScreenshot() bool {
	dirs := m.screenshotDirs
	if len(dirs) == 0 {
		dirs = defaultScreenshotDirs()
	}
	var (
		bestPath string
		bestMod  time.Time
	)
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if de.IsDir() || !isSupportedImageExt(de.Name()) {
				continue
			}
			info, err := de.Info()
			if err != nil || info.Size() == 0 {
				continue
			}
			if bestPath == "" || info.ModTime().After(bestMod) {
				bestPath = filepath.Join(dir, de.Name())
				bestMod = info.ModTime()
			}
		}
	}
	if bestPath == "" {
		m.status = "no saved screenshot found (use Alt+V to paste from clipboard or /img <path>)"
		return false
	}
	m.queueImageAttachment(bestPath)
	return true
}

// handleImageSlash implements /img [path|last], /image [path|last], /paste-image, and /screenshot.
func (m *Model) handleImageSlash(cmd, arg string) {
	arg = strings.TrimSpace(arg)
	switch {
	case cmd == "/screenshot" || strings.EqualFold(arg, "last") || strings.EqualFold(arg, "latest"):
		m.attachLatestScreenshot()
	case arg == "":
		m.attachClipboardImage()
	default:
		if abs, ok := resolveImagePath(arg); ok {
			m.queueImageAttachment(abs)
			return
		}
		m.status = "image file not found or unsupported format (.png/.jpg/.webp/.gif): " + truncate(oneLine(arg), 80)
	}
}

func (m *Model) screenshotCacheDir() string {
	if m.screenshotCache != "" {
		return m.screenshotCache
	}
	if base := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); base != "" {
		return filepath.Join(base, "umbral", "screenshots")
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "umbral", "screenshots")
	}
	return filepath.Join(os.TempDir(), "umbral-screenshots")
}

func defaultScreenshotDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	candidates := []string{
		filepath.Join(home, "Pictures", "Screenshots"),
		filepath.Join(home, "Pictures"),
		filepath.Join(home, "Imágenes", "Capturas de pantalla"),
		filepath.Join(home, "Imágenes"),
		filepath.Join(home, "Desktop"),
		filepath.Join(home, "Escritorio"),
	}
	if xdgPics := strings.TrimSpace(os.Getenv("XDG_PICTURES_DIR")); xdgPics != "" && filepath.IsAbs(xdgPics) {
		candidates = append([]string{filepath.Join(xdgPics, "Screenshots"), xdgPics}, candidates...)
	}
	var out []string
	seen := map[string]bool{}
	for _, c := range candidates {
		clean := filepath.Clean(c)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if info, err := os.Stat(clean); err == nil && info.IsDir() { // #nosec G703 -- local user pictures/screenshots directory
			out = append(out, clean)
		}
	}
	return out
}

func readSystemClipboardImage() ([]byte, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case goosDarwin:
		if commandExists("pngpaste") {
			out, err := exec.CommandContext(ctx, "pngpaste", "-").Output() // #nosec G204 -- hardcoded macOS clipboard utility
			if err == nil && len(out) > 0 {
				return out, extPNG, nil
			}
		}
		tmp, err := os.CreateTemp("", "umbral-clip-*.png")
		if err != nil {
			return nil, "", err
		}
		tmpPath := tmp.Name()
		_ = tmp.Close()
		defer func() { _ = os.Remove(tmpPath) }()
		script := fmt.Sprintf(`set f to open for access POSIX file %q with write permission
try
  set d to the clipboard as «class PNGf»
  set eof f to 0
  write d to f
end try
close access f`, tmpPath)
		if err := exec.CommandContext(ctx, "osascript", "-e", script).Run(); err != nil { // #nosec G204 -- hardcoded macOS osascript
			return nil, "", errors.New("no image in clipboard")
		}
		data, err := os.ReadFile(tmpPath) // #nosec G304 -- just created temp file
		if err != nil || len(data) == 0 {
			return nil, "", errors.New("no image in clipboard")
		}
		return data, extPNG, nil

	case goosWindows:
		tmp, err := os.CreateTemp("", "umbral-clip-*.png")
		if err != nil {
			return nil, "", err
		}
		tmpPath := tmp.Name()
		_ = tmp.Close()
		defer func() { _ = os.Remove(tmpPath) }()
		ps := fmt.Sprintf(`Add-Type -AssemblyName System.Windows.Forms; $img=[System.Windows.Forms.Clipboard]::GetImage(); if ($img -ne $null) { $img.Save('%s', [System.Drawing.Imaging.ImageFormat]::Png) }`, strings.ReplaceAll(tmpPath, "'", "''"))
		if err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", ps).Run(); err != nil { // #nosec G204 -- hardcoded Windows powershell
			return nil, "", errors.New("no image in clipboard")
		}
		data, err := os.ReadFile(tmpPath) // #nosec G304 -- just created temp file
		if err != nil || len(data) == 0 {
			return nil, "", errors.New("no image in clipboard")
		}
		return data, extPNG, nil

	default:
		const (
			flagType   = "--type"
			binWlPaste = "wl-paste"
		)
		type imgAttempt struct {
			argv []string
			ext  string
		}
		attempts := []imgAttempt{
			{argv: []string{binWlPaste, flagType, "image/png"}, ext: extPNG},
			{argv: []string{binWlPaste, flagType, "image/jpeg"}, ext: extJPG},
			{argv: []string{binWlPaste, flagType, "image/webp"}, ext: extWEBP},
			{argv: []string{"xclip", "-selection", clipSelection, "-t", "image/png", "-o"}, ext: extPNG},
			{argv: []string{"xclip", "-selection", clipSelection, "-t", "image/jpeg", "-o"}, ext: extJPG},
		}
		foundTool := false
		for _, a := range attempts {
			if !commandExists(a.argv[0]) {
				continue
			}
			foundTool = true
			out, err := exec.CommandContext(ctx, a.argv[0], a.argv[1:]...).Output() // #nosec G204 -- hardcoded Linux clipboard utilities
			if err == nil && len(out) > 0 {
				if det, ok := detectImageExt(out); ok {
					return out, det, nil
				}
			}
		}
		if !foundTool {
			return nil, "", errors.New("install wl-paste (Wayland) or xclip (X11)")
		}
		return nil, "", errors.New("no image in clipboard")
	}
}
