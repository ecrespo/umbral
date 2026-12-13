package fyneapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// Standard inline video poster thumbnail dimensions rendered in chat cards (DD-043, REQ-DSK-023).
const (
	VideoPosterWidth  float32 = 160
	VideoPosterHeight float32 = 96
)

// ExtractVideoPoster returns a cached PNG poster thumbnail for videoPath using ffmpeg
// (-protocol_whitelist file,pipe for Art. 4 offline confinement).
func ExtractVideoPoster(videoPath string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return ExtractVideoPosterWithRunner(videoPath, filepath.Join(base, "umbral", "thumbs"), runFFmpegPosterExtract)
}

// ExtractVideoPosterWithRunner extracts or reuses a cached first-frame poster PNG for
// videoPath using an injected extractor callback for deterministic tests.
func ExtractVideoPosterWithRunner(videoPath, thumbDir string, extract func(videoPath, outPNG string) error) (string, error) {
	info, err := os.Stat(videoPath)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("video %q is not a regular file", videoPath)
	}
	if err := os.MkdirAll(thumbDir, 0o700); err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", videoPath, info.Size(), info.ModTime().UnixNano())))
	outPNG := filepath.Join(thumbDir, hex.EncodeToString(key[:16])+".png")
	if st, err := os.Stat(outPNG); err == nil && st.Mode().IsRegular() && st.Size() > 0 {
		return outPNG, nil
	}
	tmpPNG := outPNG + ".tmp.png"
	if err := extract(videoPath, tmpPNG); err != nil {
		_ = os.Remove(tmpPNG)
		return "", err
	}
	if st, err := os.Stat(tmpPNG); err != nil || st.Size() == 0 {
		_ = os.Remove(tmpPNG)
		return "", errors.New("poster extractor produced empty output")
	}
	_ = os.Chmod(tmpPNG, 0o600)
	if err := os.Rename(tmpPNG, outPNG); err != nil {
		_ = os.Remove(tmpPNG)
		return "", err
	}
	return outPNG, nil
}

func runFFmpegPosterExtract(videoPath, outPNG string) error {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return err
	}
	// Try 1 second in first (avoids black fade-in frames); fall back to frame 0 for short clips.
	for _, seek := range []string{"00:00:01", "00:00:00"} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, bin,
			"-y", "-loglevel", ffmpegLogLevelError,
			"-protocol_whitelist", mediaProtoLocal,
			"-ss", seek,
			"-i", videoPath,
			"-vframes", "1",
			"-vf", "scale=320:-2",
			outPNG,
		) // #nosec G204 -- local ffmpeg poster extraction with file,pipe protocol whitelist
		runErr := cmd.Run()
		cancel()
		if runErr == nil {
			if st, statErr := os.Stat(outPNG); statErr == nil && st.Size() > 0 {
				return nil
			}
		}
	}
	return errors.New("ffmpeg could not extract poster frame")
}

// OpenVideoPlayer launches ffplay (if installed) or the OS default media player to play a
// validated regular local video file (DD-043, REQ-DSK-023).
func OpenVideoPlayer(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("video %q is not a regular file", path)
	}
	if bin, err := exec.LookPath("ffplay"); err == nil {
		title := SanitizeLine(filepath.Base(path), 64)
		cmd := exec.CommandContext(context.Background(), bin,
			ffplayFlagAutoexit,
			"-loglevel", ffmpegLogLevelError,
			"-protocol_whitelist", mediaProtoLocal,
			"-window_title", title,
			path,
		) // #nosec G204 -- ffplay launched on validated local regular file with file,pipe whitelist
		if startErr := cmd.Start(); startErr == nil {
			go func() { _ = cmd.Wait() }()
			return nil
		}
	}
	return OpenLocalPathWithOS(path)
}

// OpenLocalPathWithOS opens a validated local regular file using the host OS default handler
// (xdg-open on Linux, open on macOS, cmd start on Windows).
func OpenLocalPathWithOS(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("file %q is not a regular file", path)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case osLinux:
		cmd = exec.CommandContext(context.Background(), "xdg-open", path) // #nosec G204 -- user-initiated OS open on validated local regular file
	case osDarwin:
		cmd = exec.CommandContext(context.Background(), "open", path) // #nosec G204 -- user-initiated OS open on validated local regular file
	case osWindows:
		cmd = exec.CommandContext(context.Background(), "cmd", "/c", "start", "", path) // #nosec G204 -- user-initiated OS open on validated local regular file
	default:
		return fmt.Errorf("opening local files is not supported on %s", runtime.GOOS)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
