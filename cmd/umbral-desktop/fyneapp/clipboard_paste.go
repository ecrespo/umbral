package fyneapp

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	clipboardReadTimeout = 2 * time.Second
	maxPastedImageBytes  = 20 << 20 // 20 MiB safety cap
	mimeImagePNG         = "image/png"
	extPNG               = ".png"
	extJPG               = ".jpg"
	extWebP              = ".webp"
	extGIF               = ".gif"
	extWAV               = ".wav"
	extWebM              = ".webm"
)

// ClipboardAttachment represents non-text media or file entries found on the OS clipboard.
type ClipboardAttachment struct {
	Paths      []string
	ImageMIME  string
	ImageBytes []byte
}

func readSystemClipboardAttachment() (ClipboardAttachment, bool) {
	switch runtime.GOOS {
	case "linux":
		return readLinuxClipboardAttachment()
	case "darwin":
		return readDarwinClipboardAttachment()
	case "windows":
		return readWindowsClipboardAttachment()
	default:
		return ClipboardAttachment{}, false
	}
}

func readLinuxClipboardAttachment() (ClipboardAttachment, bool) {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, err := exec.LookPath("wl-paste"); err == nil {
			if att, ok := readLinuxClipboardTool("wl-paste", []string{"--list-types"}, func(mime string) []string {
				return []string{"--no-newline", "--type", mime}
			}); ok {
				return att, true
			}
		}
	}
	if _, err := exec.LookPath("xclip"); err == nil {
		return readLinuxClipboardTool("xclip", []string{"-selection", "clipboard", "-o", "-t", "TARGETS"}, func(mime string) []string {
			return []string{"-selection", "clipboard", "-o", "-t", mime}
		})
	}
	return ClipboardAttachment{}, false
}

func readLinuxClipboardTool(bin string, listArgs []string, readArgs func(mime string) []string) (ClipboardAttachment, bool) {
	rawTypes, err := runClipboardCmd(bin, listArgs...)
	if err != nil {
		return ClipboardAttachment{}, false
	}
	types := make(map[string]bool)
	for _, line := range strings.Split(string(rawTypes), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			types[t] = true
		}
	}
	if types["text/uri-list"] {
		if raw, err := runClipboardCmd(bin, readArgs("text/uri-list")...); err == nil {
			if paths := parseFileURIList(string(raw)); len(paths) > 0 {
				return ClipboardAttachment{Paths: paths}, true
			}
		}
	}
	for _, mime := range []string{mimeImagePNG, "image/jpeg", "image/webp"} {
		if !types[mime] {
			continue
		}
		if raw, err := runClipboardCmd(bin, readArgs(mime)...); err == nil && len(raw) > 0 && len(raw) <= maxPastedImageBytes {
			return ClipboardAttachment{ImageMIME: mime, ImageBytes: raw}, true
		}
	}
	return ClipboardAttachment{}, false
}

func readDarwinClipboardAttachment() (ClipboardAttachment, bool) {
	if _, err := exec.LookPath("osascript"); err != nil {
		return ClipboardAttachment{}, false
	}
	info, err := runClipboardCmd("osascript", "-e", "clipboard info")
	if err != nil {
		return ClipboardAttachment{}, false
	}
	infoStr := string(info)
	if strings.Contains(infoStr, "«class furl»") {
		if out, err := runClipboardCmd("osascript", "-e", "POSIX path of (the clipboard as «class furl»)"); err == nil {
			if p := strings.TrimSpace(string(out)); p != "" {
				return ClipboardAttachment{Paths: []string{p}}, true
			}
		}
	}
	if strings.Contains(infoStr, "«class PNGf»") {
		tmp := filepath.Join(os.TempDir(), fmt.Sprintf("umbral-clip-%d.png", time.Now().UnixNano()))
		script := fmt.Sprintf(`set f to open for access POSIX file %q with write permission
write (the clipboard as «class PNGf») to f
close access f`, tmp)
		if _, err := runClipboardCmd("osascript", "-e", script); err == nil {
			defer func() { _ = os.Remove(tmp) }()
			// #nosec G304 -- tmp is generated directly under os.TempDir() above.
			if data, err := os.ReadFile(tmp); err == nil && len(data) > 0 && len(data) <= maxPastedImageBytes {
				return ClipboardAttachment{ImageMIME: mimeImagePNG, ImageBytes: data}, true
			}
		}
	}
	return ClipboardAttachment{}, false
}

func readWindowsClipboardAttachment() (ClipboardAttachment, bool) {
	if _, err := exec.LookPath("powershell"); err != nil {
		return ClipboardAttachment{}, false
	}
	if out, err := runClipboardCmd("powershell", "-NoProfile", "-NonInteractive", "-Command",
		"Get-Clipboard -Format FileDropList | ForEach-Object { $_.FullName }"); err == nil {
		var paths []string
		for _, line := range strings.Split(string(out), "\n") {
			if p := strings.TrimSpace(line); p != "" {
				paths = append(paths, p)
			}
		}
		if len(paths) > 0 {
			return ClipboardAttachment{Paths: paths}, true
		}
	}
	return ClipboardAttachment{}, false
}

func runClipboardCmd(bin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), clipboardReadTimeout)
	defer cancel()
	// #nosec G204 -- bin is always a hardcoded OS clipboard utility (wl-paste/xclip/osascript/powershell).
	cmd := exec.CommandContext(ctx, bin, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func parseFileURIList(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" {
			continue
		}
		p, err := url.PathUnescape(u.Path)
		if err != nil || p == "" {
			continue
		}
		if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		out = append(out, filepath.FromSlash(p))
	}
	return out
}

var mimeImageExts = map[string]string{
	mimeImagePNG: extPNG,
	"image/jpeg": extJPG,
	"image/jpg":  extJPG,
	"image/webp": extWebP,
	"image/gif":  extGIF,
}

func savePastedImage(mime string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("pasted image is empty")
	}
	ext := mimeImageExts[strings.ToLower(strings.TrimSpace(mime))]
	if ext == "" {
		ext = extPNG
	}
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "umbral", "pasted")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	now := time.Now()
	path := filepath.Join(dir, fmt.Sprintf("paste-%s-%03d%s", now.Format("150405"), now.Nanosecond()/1_000_000, ext))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func classifyPathAttachmentKind(path string) (string, bool) {
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	switch ClassifyDroppedPath(path) {
	case ctxKindFolder:
		return ctxKindDir, true
	case ctxKindImage:
		return ctxKindImage, true
	case ctxKindAudio:
		return ctxKindAudio, true
	case ctxKindVideo:
		return ctxKindVideo, true
	default:
		return ctxKindFile, true
	}
}
