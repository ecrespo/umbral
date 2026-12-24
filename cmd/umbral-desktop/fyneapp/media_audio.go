package fyneapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// micIconSVG is a crisp theme-adaptive vector microphone icon (replaces missing emoji glyphs
// across Linux, macOS, and Windows fonts).
const micIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="#ffffff" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v2a7 7 0 0 1-14 0v-2"/><line x1="12" x2="12" y1="19" y2="22"/><line x1="8" x2="16" y1="22" y2="22"/></svg>`

var cachedMicIcon = theme.NewThemedResource(fyne.NewStaticResource("umbral-mic.svg", []byte(micIconSVG)))

func micIconResource() fyne.Resource { return cachedMicIcon }

// MediaCommandSpec describes a local OS media command (recorder or player).
type MediaCommandSpec struct {
	Name string
	Args []string
}

// MediaProcess abstracts a running local audio recorder or player subprocess for clean
// lifecycle ownership and deterministic unit tests without audio hardware (REQ-DSK-023).
type MediaProcess interface {
	Stop() error
	Wait() error
}

type execMediaProcess struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stderrMu sync.Mutex
	stderr   bytes.Buffer
	once     sync.Once
	done     chan struct{}
	err      error
}

type limitedBuffer struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
	max int
}

func (w *limitedBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if rem := w.max - w.buf.Len(); rem > 0 {
		if len(p) > rem {
			_, _ = w.buf.Write(p[:rem])
		} else {
			_, _ = w.buf.Write(p)
		}
	}
	return len(p), nil
}

const (
	osLinux             = "linux"
	osDarwin            = "darwin"
	osWindows           = "windows"
	ffmpegFlagChannels  = "-ac"
	ffplayFlagAutoexit  = "-autoexit"
	ffmpegLogLevelError = "error"
	mediaInputDefault   = "default"
	mediaProtoLocal     = "file,pipe"
	maxMediaStderrBytes = 4096
)

func isFFmpegBinary(name string) bool {
	base := strings.ToLower(filepath.Base(name))
	return base == "ffmpeg" || base == "ffmpeg.exe"
}

func startExecMediaProcess(spec MediaCommandSpec) (MediaProcess, error) {
	cmd := exec.CommandContext(context.Background(), spec.Name, spec.Args...) // #nosec G204 -- spec comes from fixed runtime-detected media tool list
	p := &execMediaProcess{cmd: cmd, done: make(chan struct{})}
	cmd.Stderr = &limitedBuffer{mu: &p.stderrMu, buf: &p.stderr, max: maxMediaStderrBytes}
	if isFFmpegBinary(spec.Name) {
		if stdin, err := cmd.StdinPipe(); err == nil {
			p.stdin = stdin
		}
	}
	if err := cmd.Start(); err != nil {
		if p.stdin != nil {
			_ = p.stdin.Close()
		}
		return nil, err
	}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *execMediaProcess) Stop() error {
	var stopErr error
	p.once.Do(func() {
		if p.cmd == nil || p.cmd.Process == nil {
			return
		}
		// Sending 'q\n' to ffmpeg stdin finalizes WAV RIFF headers cleanly on Linux, macOS, and Windows
		// (where os.Interrupt is unsupported by Go's os.Process.Signal).
		if p.stdin != nil {
			_, _ = io.WriteString(p.stdin, "q\n")
			_ = p.stdin.Close()
		}
		// Also send graceful interrupt on Unix for pw-record / arecord / afplay.
		if runtime.GOOS != osWindows {
			_ = p.cmd.Process.Signal(os.Interrupt)
		}
		select {
		case <-p.done:
			return
		case <-time.After(1500 * time.Millisecond):
			stopErr = p.cmd.Process.Kill()
			<-p.done
		}
	})
	return stopErr
}

func (p *execMediaProcess) Wait() error {
	<-p.done
	return p.err
}

func (p *execMediaProcess) Stderr() string {
	p.stderrMu.Lock()
	defer p.stderrMu.Unlock()
	return strings.TrimSpace(p.stderr.String())
}

// lookPathMedia resolves an external media binary via PATH first, then checks standard
// OS-specific install directories (e.g. /opt/homebrew/bin when Umbral.app is launched from
// macOS Finder/Dock without Homebrew on PATH, or WinGet/Chocolatey folders on Windows).
func lookPathMedia(name string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	var dirs []string
	var suffix string
	switch runtime.GOOS {
	case osDarwin:
		dirs = []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin", "/usr/bin"}
	case osLinux:
		dirs = []string{"/usr/bin", "/usr/local/bin", "/snap/bin"}
	case osWindows:
		suffix = ".exe"
		dirs = []string{`C:\ffmpeg\bin`, `C:\ProgramData\chocolatey\bin`}
		if pf := os.Getenv("ProgramFiles"); pf != "" {
			dirs = append(dirs, filepath.Join(pf, "ffmpeg", "bin"))
		}
		if pf86 := os.Getenv("ProgramFiles(x86)"); pf86 != "" {
			dirs = append(dirs, filepath.Join(pf86, "ffmpeg", "bin"))
		}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			dirs = append(dirs, filepath.Join(local, "Microsoft", "WinGet", "Links"))
		}
	}
	binName := filepath.Base(name)
	if suffix != "" && !strings.HasSuffix(strings.ToLower(binName), suffix) {
		binName += suffix
	}
	for _, dir := range dirs {
		cand := filepath.Clean(filepath.Join(dir, binName))
		if info, err := os.Stat(cand); err == nil && !info.IsDir() { // #nosec G703 -- probing fixed OS standard binary install directories for known media tool
			return cand, nil
		}
	}
	return "", exec.ErrNotFound
}

// ParseWAVDuration reads a RIFF/WAVE header in pure Go and returns its duration (REQ-DSK-023).
func ParseWAVDuration(path string) (time.Duration, bool) {
	f, err := os.Open(path) // #nosec G304 -- user-attached or recorded local audio path
	if err != nil {
		return 0, false
	}
	defer func() { _ = f.Close() }()

	header := make([]byte, 12)
	if _, err := io.ReadFull(f, header); err != nil {
		return 0, false
	}
	if !bytes.Equal(header[0:4], []byte("RIFF")) || !bytes.Equal(header[8:12], []byte("WAVE")) {
		return 0, false
	}

	var byteRate uint32
	var dataSize uint32
	chunkHdr := make([]byte, 8)
	for range 32 {
		if _, err := io.ReadFull(f, chunkHdr); err != nil {
			break
		}
		id := string(chunkHdr[0:4])
		size := binary.LittleEndian.Uint32(chunkHdr[4:8])
		switch id {
		case "fmt ":
			fmtSize := min(size, 64)
			buf := make([]byte, fmtSize)
			if _, err := io.ReadFull(f, buf); err != nil {
				return 0, false
			}
			if len(buf) >= 12 {
				byteRate = binary.LittleEndian.Uint32(buf[8:12])
			}
			if rem := int64(size) - int64(fmtSize); rem > 0 {
				if _, err := f.Seek(rem, io.SeekCurrent); err != nil {
					return 0, false
				}
			}
		case "data":
			dataSize = size
			if byteRate > 0 && dataSize > 0 {
				secs := float64(dataSize) / float64(byteRate)
				return time.Duration(secs * float64(time.Second)), true
			}
			return 0, false
		default:
			skip := int64(size)
			if skip%2 == 1 {
				skip++
			}
			if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
				return 0, false
			}
		}
	}
	if byteRate > 0 && dataSize > 0 {
		secs := float64(dataSize) / float64(byteRate)
		return time.Duration(secs * float64(time.Second)), true
	}
	return 0, false
}

// ProbeMediaDuration returns the duration of a local audio or video file using pure-Go WAV
// parsing first, then falling back to ffprobe when installed.
func ProbeMediaDuration(path string) time.Duration {
	if d, ok := ParseWAVDuration(path); ok {
		return d
	}
	bin, err := lookPathMedia("ffprobe")
	if err != nil {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin,
		"-v", ffmpegLogLevelError,
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	).Output() // #nosec G204 -- ffprobe on local media path with fixed flags
	if err != nil {
		return 0
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || secs <= 0 {
		return 0
	}
	return time.Duration(secs * float64(time.Second))
}

// FormatMediaDuration formats a media duration as MM:SS (or H:MM:SS when >= 1 hour).
func FormatMediaDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Round(time.Second).Seconds())
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func ffmpegRecordSpec(bin, format, input, outPath string) MediaCommandSpec {
	return MediaCommandSpec{
		Name: bin,
		Args: []string{"-y", "-loglevel", ffmpegLogLevelError, "-f", format, "-i", input, "-ar", "16000", ffmpegFlagChannels, "1", outPath},
	}
}

func ffplayAudioSpec(bin, path string) MediaCommandSpec {
	return MediaCommandSpec{
		Name: bin,
		Args: []string{"-nodisp", ffplayFlagAutoexit, "-loglevel", "quiet", "-protocol_whitelist", mediaProtoLocal, path},
	}
}

// DetectVoiceRecorderCommand returns the best local 16 kHz mono WAV recording command available
// on this OS without requiring CGo audio dependencies (DD-043, REQ-DSK-023).
func DetectVoiceRecorderCommand(outPath string) (MediaCommandSpec, error) {
	return DetectVoiceRecorderCommandForOS(runtime.GOOS, outPath, lookPathMedia, probeWindowsDShowAudioDevice)
}

// DetectVoiceRecorderCommandForOS builds a cross-platform 16 kHz mono WAV recording command
// for goos (linux, darwin, windows) using injected lookup/device-probe hooks for deterministic tests.
func DetectVoiceRecorderCommandForOS(
	goos, outPath string,
	lookPath func(string) (string, error),
	listWinDShow func(ffmpegBin string) string,
) (MediaCommandSpec, error) {
	if lookPath == nil {
		lookPath = lookPathMedia
	}
	switch goos {
	case osLinux:
		if p, err := lookPath("pw-record"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{"--format", "s16", "--rate", "16000", "--channels", "1", outPath}}, nil
		}
		if p, err := lookPath("arecord"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{"-q", "-f", "S16_LE", "-r", "16000", "-c", "1", outPath}}, nil
		}
		if p, err := lookPath("ffmpeg"); err == nil {
			return ffmpegRecordSpec(p, "pulse", mediaInputDefault, outPath), nil
		}
		return MediaCommandSpec{}, errors.New("no microphone recorder found (install pipewire-utils, alsa-utils, or ffmpeg)")
	case osDarwin:
		if p, err := lookPath("ffmpeg"); err == nil {
			// :default captures macOS's active system default audio input device.
			return ffmpegRecordSpec(p, "avfoundation", ":"+mediaInputDefault, outPath), nil
		}
		return MediaCommandSpec{}, errors.New("no microphone recorder found (install ffmpeg via Homebrew: brew install ffmpeg)")
	case osWindows:
		if p, err := lookPath("ffmpeg"); err == nil {
			var dev string
			if listWinDShow != nil {
				dev = strings.TrimSpace(listWinDShow(p))
			}
			if dev == "" {
				return MediaCommandSpec{}, errors.New("no Windows microphone found via DirectShow (check Settings > Privacy & security > Microphone)")
			}
			return ffmpegRecordSpec(p, "dshow", "audio="+dev, outPath), nil
		}
		return MediaCommandSpec{}, errors.New("no microphone recorder found (install ffmpeg: winget install Gyan.FFmpeg)")
	default:
		return MediaCommandSpec{}, fmt.Errorf("voice recording is not supported on %s", goos)
	}
}

// ParseWindowsDShowAudioDevice extracts the first Windows DirectShow audio input device name
// from `ffmpeg -hide_banner -list_devices true -f dshow -i dummy` output (supporting both modern
// `(audio)` tagged lines and legacy `DirectShow audio devices` sections).
func ParseWindowsDShowAudioDevice(output string) string {
	lines := strings.Split(output, "\n")
	// Pass 1: modern ffmpeg format: `[dshow @ ...] "Microphone Array (...)" (audio)`.
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.Contains(line, "(audio)") && !strings.Contains(line, "Alternative name") {
			if name := firstQuotedString(line); name != "" {
				return name
			}
		}
	}
	// Pass 2: legacy ffmpeg format with "DirectShow audio devices" header.
	inAudio := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.Contains(line, "DirectShow audio devices") {
			inAudio = true
			continue
		}
		if strings.Contains(line, "DirectShow video devices") {
			inAudio = false
			continue
		}
		if !inAudio || strings.Contains(line, "Alternative name") {
			continue
		}
		if name := firstQuotedString(line); name != "" {
			return name
		}
	}
	return ""
}

func firstQuotedString(s string) string {
	start := strings.IndexByte(s, '"')
	if start < 0 {
		return ""
	}
	rest := s[start+1:]
	end := strings.IndexByte(rest, '"')
	if end <= 0 {
		return ""
	}
	return rest[:end]
}

func probeWindowsDShowAudioDevice(ffmpegBin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, ffmpegBin,
		"-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy",
	).CombinedOutput() // #nosec G204 -- fixed ffmpeg DirectShow device enumeration flags
	return ParseWindowsDShowAudioDevice(string(out))
}

// DetectAudioPlayerCommand returns the best local background audio playback command available
// on this OS (DD-043, REQ-DSK-023).
func DetectAudioPlayerCommand(path string) (MediaCommandSpec, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch runtime.GOOS {
	case osLinux:
		if ext == extWAV {
			if p, err := lookPathMedia("pw-play"); err == nil {
				return MediaCommandSpec{Name: p, Args: []string{path}}, nil
			}
			if p, err := lookPathMedia("paplay"); err == nil {
				return MediaCommandSpec{Name: p, Args: []string{path}}, nil
			}
			if p, err := lookPathMedia("aplay"); err == nil {
				return MediaCommandSpec{Name: p, Args: []string{"-q", path}}, nil
			}
		}
		if p, err := lookPathMedia("ffplay"); err == nil {
			return ffplayAudioSpec(p, path), nil
		}
		if p, err := lookPathMedia("pw-play"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{path}}, nil
		}
		if p, err := lookPathMedia("paplay"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{path}}, nil
		}
		return MediaCommandSpec{}, errors.New("no audio player found (install pipewire-utils or ffmpeg)")
	case osDarwin:
		if p, err := lookPathMedia("afplay"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{path}}, nil
		}
		if p, err := lookPathMedia("ffplay"); err == nil {
			return ffplayAudioSpec(p, path), nil
		}
		return MediaCommandSpec{}, errors.New("no audio player found (afplay or ffmpeg)")
	case osWindows:
		if p, err := lookPathMedia("ffplay"); err == nil {
			return ffplayAudioSpec(p, path), nil
		}
		if ext == extWAV {
			if p, err := lookPathMedia("powershell"); err == nil {
				escaped := strings.ReplaceAll(path, "'", "''")
				return MediaCommandSpec{Name: p, Args: []string{"-NoProfile", "-Command", fmt.Sprintf("(New-Object Media.SoundPlayer '%s').PlaySync()", escaped)}}, nil
			}
		}
		return MediaCommandSpec{}, errors.New("no audio player found (install ffmpeg)")
	default:
		return MediaCommandSpec{}, fmt.Errorf("audio playback is not supported on %s", runtime.GOOS)
	}
}

// VoiceRecorder captures microphone voice notes to 16 kHz mono WAV under
// $XDG_CACHE_HOME/umbral/recordings/ (DD-043, REQ-DSK-023).
type VoiceRecorder struct {
	mu          sync.Mutex
	dir         string
	detect      func(outPath string) (MediaCommandSpec, error)
	startProc   func(MediaCommandSpec) (MediaProcess, error)
	proc        MediaProcess
	activePath  string
	startedAt   time.Time
	tickerStop  chan struct{}
	isRecording bool
}

// NewVoiceRecorder constructs a VoiceRecorder backed by OS-native recording tools.
func NewVoiceRecorder() *VoiceRecorder {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return NewVoiceRecorderWithRunner(filepath.Join(base, "umbral", "recordings"), DetectVoiceRecorderCommand, startExecMediaProcess)
}

// NewVoiceRecorderWithRunner constructs a VoiceRecorder with injected command detection and
// process runner for deterministic unit testing.
func NewVoiceRecorderWithRunner(dir string, detect func(string) (MediaCommandSpec, error), runner func(MediaCommandSpec) (MediaProcess, error)) *VoiceRecorder {
	return &VoiceRecorder{dir: dir, detect: detect, startProc: runner}
}

// Start begins recording a new WAV voice note and invokes onTick periodically with elapsed time.
func (r *VoiceRecorder) Start(onTick func(time.Duration)) (string, error) {
	r.mu.Lock()
	if r.isRecording {
		p := r.activePath
		r.mu.Unlock()
		return p, errors.New("recording already in progress")
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		r.mu.Unlock()
		return "", err
	}
	now := time.Now()
	outPath := filepath.Join(r.dir, fmt.Sprintf("voice-%s-%03d.wav", now.Format("150405"), now.Nanosecond()/1_000_000))
	spec, err := r.detect(outPath)
	if err != nil {
		r.mu.Unlock()
		return "", err
	}
	proc, err := r.startProc(spec)
	if err != nil {
		r.mu.Unlock()
		return "", err
	}
	stopCh := make(chan struct{})
	r.proc = proc
	r.activePath = outPath
	r.startedAt = now
	r.tickerStop = stopCh
	r.isRecording = true
	r.mu.Unlock()

	if onTick != nil {
		go func() {
			tk := time.NewTicker(250 * time.Millisecond)
			defer tk.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-tk.C:
					onTick(time.Since(now))
				}
			}
		}()
	}
	return outPath, nil
}

// Stop stops the active recording cleanly, restricts file permissions to 0600, and returns the
// recorded WAV path.
func (r *VoiceRecorder) Stop() (string, error) {
	r.mu.Lock()
	if !r.isRecording {
		r.mu.Unlock()
		return "", errors.New("no active recording")
	}
	proc := r.proc
	outPath := r.activePath
	stopCh := r.tickerStop
	r.proc = nil
	r.activePath = ""
	r.tickerStop = nil
	r.isRecording = false
	r.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if proc != nil {
		_ = proc.Stop()
	}
	var stderrDetail string
	if sp, ok := proc.(interface{ Stderr() string }); ok {
		stderrDetail = SanitizeLine(sp.Stderr(), 200)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		if stderrDetail != "" {
			return "", fmt.Errorf("recording failed: %s", stderrDetail)
		}
		return "", fmt.Errorf("recording file was not created: %w", err)
	}
	if info.Size() <= 44 {
		_ = os.Remove(outPath)
		if stderrDetail != "" {
			return "", fmt.Errorf("recording is empty: %s", stderrDetail)
		}
		return "", errors.New("recording is empty (check microphone permission in OS privacy settings)")
	}
	_ = os.Chmod(outPath, 0o600)
	return outPath, nil
}

// Cancel aborts any active recording and deletes its partial file.
func (r *VoiceRecorder) Cancel() {
	r.mu.Lock()
	if !r.isRecording {
		r.mu.Unlock()
		return
	}
	proc := r.proc
	outPath := r.activePath
	stopCh := r.tickerStop
	r.proc = nil
	r.activePath = ""
	r.tickerStop = nil
	r.isRecording = false
	r.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if proc != nil {
		_ = proc.Stop()
	}
	if outPath != "" {
		_ = os.Remove(outPath)
	}
}

// IsRecording reports whether a voice note is currently being captured.
func (r *VoiceRecorder) IsRecording() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.isRecording
}

// Elapsed returns how long the current recording has been running.
func (r *VoiceRecorder) Elapsed() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.isRecording {
		return 0
	}
	return time.Since(r.startedAt)
}

// AudioPlayer manages background inline audio playback with at most one active clip at a time
// and guaranteed subprocess cleanup on stop or shutdown (DD-043, REQ-DSK-023).
type AudioPlayer struct {
	mu         sync.Mutex
	detect     func(path string) (MediaCommandSpec, error)
	startProc  func(MediaCommandSpec) (MediaProcess, error)
	proc       MediaProcess
	playing    string
	gen        uint64
	stopTicker chan struct{}
	onState    func(playing bool, elapsed time.Duration)
}

// NewAudioPlayer constructs an AudioPlayer backed by OS-native audio playback tools.
func NewAudioPlayer() *AudioPlayer {
	return NewAudioPlayerWithRunner(DetectAudioPlayerCommand, startExecMediaProcess)
}

// NewAudioPlayerWithRunner constructs an AudioPlayer with injected command detection and
// process runner for deterministic unit testing.
func NewAudioPlayerWithRunner(detect func(string) (MediaCommandSpec, error), runner func(MediaCommandSpec) (MediaProcess, error)) *AudioPlayer {
	return &AudioPlayer{detect: detect, startProc: runner}
}

// Play stops any currently playing clip and starts playing path in the background.
func (p *AudioPlayer) Play(path string, onState func(playing bool, elapsed time.Duration)) error {
	p.Stop()
	spec, err := p.detect(path)
	if err != nil {
		return err
	}
	proc, err := p.startProc(spec)
	if err != nil {
		return err
	}
	started := time.Now()
	stopCh := make(chan struct{})

	p.mu.Lock()
	p.gen++
	gen := p.gen
	p.proc = proc
	p.playing = path
	p.stopTicker = stopCh
	p.onState = onState
	p.mu.Unlock()

	if onState != nil {
		onState(true, 0)
		go func() {
			tk := time.NewTicker(200 * time.Millisecond)
			defer tk.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-tk.C:
					onState(true, time.Since(started))
				}
			}
		}()
	}

	go func() {
		_ = proc.Wait()
		p.mu.Lock()
		if p.gen != gen {
			p.mu.Unlock()
			return
		}
		cb := p.onState
		tkStop := p.stopTicker
		p.proc = nil
		p.playing = ""
		p.stopTicker = nil
		p.onState = nil
		p.mu.Unlock()
		if tkStop != nil {
			close(tkStop)
		}
		if cb != nil {
			cb(false, 0)
		}
	}()
	return nil
}

// Stop terminates any active playback subprocess immediately.
func (p *AudioPlayer) Stop() {
	p.mu.Lock()
	proc := p.proc
	cb := p.onState
	tkStop := p.stopTicker
	p.gen++
	p.proc = nil
	p.playing = ""
	p.stopTicker = nil
	p.onState = nil
	p.mu.Unlock()

	if tkStop != nil {
		close(tkStop)
	}
	if proc != nil {
		_ = proc.Stop()
	}
	if cb != nil {
		cb(false, 0)
	}
}

// PlayingPath returns the path currently playing, or empty if idle.
func (p *AudioPlayer) PlayingPath() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing
}

// IsPlaying reports whether path is the currently playing audio clip.
func (p *AudioPlayer) IsPlaying(path string) bool {
	return path != "" && p.PlayingPath() == path
}

const (
	defaultWaveformBars      = 24
	waveformMinAmplitude     = float32(0.15)
	waveformDefaultWidth     = float32(176)
	waveformDefaultHeight    = float32(26)
	maxWaveformWAVSampleScan = 4 << 20 // cap PCM scan to 4 MiB for instant UI layout
)

// SampleAudioWaveform extracts normalized [0.15..1.0] amplitude bars for an audio file.
// For 16-bit PCM WAV files it reads real PCM sample peaks from the RIFF data chunk; for other
// audio formats (MP3, OGG, M4A, FLAC, WebM) it returns a deterministic speech-like waveform
// silhouette seeded by the file's path and size (DD-043, REQ-DSK-023).
func SampleAudioWaveform(path string, bars int) []float32 {
	if bars <= 0 {
		bars = defaultWaveformBars
	}
	if peaks, ok := sampleWAVWaveform(path, bars); ok {
		return peaks
	}
	return deterministicWaveform(path, bars)
}

func sampleWAVWaveform(path string, bars int) ([]float32, bool) {
	f, err := os.Open(path) // #nosec G304 -- validated local audio attachment path
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()

	header := make([]byte, 12)
	if _, err := io.ReadFull(f, header); err != nil {
		return nil, false
	}
	if !bytes.Equal(header[0:4], []byte("RIFF")) || !bytes.Equal(header[8:12], []byte("WAVE")) {
		return nil, false
	}

	var bitsPerSample uint16
	var audioFormat uint16
	chunkHdr := make([]byte, 8)
	for range 32 {
		if _, err := io.ReadFull(f, chunkHdr); err != nil {
			return nil, false
		}
		id := string(chunkHdr[0:4])
		size := binary.LittleEndian.Uint32(chunkHdr[4:8])
		switch id {
		case "fmt ":
			fmtSize := min(size, 64)
			buf := make([]byte, fmtSize)
			if _, err := io.ReadFull(f, buf); err != nil {
				return nil, false
			}
			if len(buf) >= 16 {
				audioFormat = binary.LittleEndian.Uint16(buf[0:2])
				bitsPerSample = binary.LittleEndian.Uint16(buf[14:16])
			}
			if rem := int64(size) - int64(fmtSize); rem > 0 {
				if _, err := f.Seek(rem, io.SeekCurrent); err != nil {
					return nil, false
				}
			}
		case "data":
			if audioFormat != 1 || bitsPerSample != 16 || size < 4 {
				return nil, false
			}
			readLen := min(int(size), maxWaveformWAVSampleScan)
			pcm := make([]byte, readLen)
			n, _ := io.ReadFull(f, pcm)
			n -= n % 2
			totalSamples := n / 2
			if totalSamples < bars {
				return nil, false
			}
			rawPeaks := make([]float64, bars)
			var maxPeak float64
			for b := range bars {
				start := (b * totalSamples) / bars
				end := ((b + 1) * totalSamples) / bars
				if end <= start {
					end = start + 1
				}
				step := max((end-start)/128, 1)
				var peak float64
				for s := start; s < end; s += step {
					v := int16(binary.LittleEndian.Uint16(pcm[s*2 : s*2+2])) // #nosec G115 -- signed 16-bit PCM sample decode
					amp := math.Abs(float64(v))
					if amp > peak {
						peak = amp
					}
				}
				rawPeaks[b] = peak
				if peak > maxPeak {
					maxPeak = peak
				}
			}
			if maxPeak <= 0 {
				return nil, false
			}
			out := make([]float32, bars)
			for i, p := range rawPeaks {
				norm := float32(p / maxPeak)
				if norm < waveformMinAmplitude {
					norm = waveformMinAmplitude
				}
				if norm > 1 {
					norm = 1
				}
				out[i] = norm
			}
			return out, true
		default:
			skip := int64(size)
			if skip%2 == 1 {
				skip++
			}
			if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
				return nil, false
			}
		}
	}
	return nil, false
}

func deterministicWaveform(path string, bars int) []float32 {
	var sz int64
	if info, err := os.Stat(path); err == nil {
		sz = info.Size()
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d", filepath.Base(path), sz)))
	out := make([]float32, bars)
	for i := range bars {
		b := sum[i%len(sum)]
		// Taper edges gently for a natural voice-message envelope.
		pos := float64(i) / float64(max(bars-1, 1))
		envelope := 0.55 + 0.45*math.Sin(pos*math.Pi)
		raw := 0.25 + (float64(b)/255.0)*0.75
		val := float32(raw * envelope)
		if val < waveformMinAmplitude {
			val = waveformMinAmplitude
		}
		if val > 1 {
			val = 1
		}
		out[i] = val
	}
	return out
}

// AudioWaveform is a compact native Fyne voice-message waveform strip with live playback
// progress highlighting in Umbral's accent color (DD-043, REQ-DSK-023).
type AudioWaveform struct {
	widget.BaseWidget
	mu       sync.RWMutex
	peaks    []float32
	progress float64
}

// NewAudioWaveform creates an AudioWaveform widget displaying normalized amplitude peaks.
func NewAudioWaveform(peaks []float32) *AudioWaveform {
	cp := make([]float32, len(peaks))
	copy(cp, peaks)
	if len(cp) == 0 {
		cp = deterministicWaveform("audio", defaultWaveformBars)
	}
	w := &AudioWaveform{peaks: cp}
	w.ExtendBaseWidget(w)
	return w
}

// SetProgress updates the playback progress fraction in [0..1] and repaints played bars.
func (w *AudioWaveform) SetProgress(p float64) {
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	w.mu.Lock()
	w.progress = p
	w.mu.Unlock()
	w.Refresh()
}

// Progress returns the current playback progress fraction in [0..1].
func (w *AudioWaveform) Progress() float64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.progress
}

// CreateRenderer builds the rounded-bar waveform renderer.
func (w *AudioWaveform) CreateRenderer() fyne.WidgetRenderer {
	w.mu.RLock()
	n := len(w.peaks)
	w.mu.RUnlock()
	bars := make([]*canvas.Rectangle, n)
	objs := make([]fyne.CanvasObject, n)
	for i := range n {
		r := canvas.NewRectangle(color.NRGBA{R: 0x7b, G: 0x77, B: 0xa8, A: 0xff})
		r.CornerRadius = 2
		bars[i] = r
		objs[i] = r
	}
	return &audioWaveformRenderer{wave: w, bars: bars, objs: objs}
}

type audioWaveformRenderer struct {
	wave *AudioWaveform
	bars []*canvas.Rectangle
	objs []fyne.CanvasObject
}

func (r *audioWaveformRenderer) MinSize() fyne.Size {
	return fyne.NewSize(waveformDefaultWidth, waveformDefaultHeight)
}

func (r *audioWaveformRenderer) Layout(size fyne.Size) {
	n := len(r.bars)
	if n == 0 || size.Width <= 0 || size.Height <= 0 {
		return
	}
	r.wave.mu.RLock()
	peaks := r.wave.peaks
	r.wave.mu.RUnlock()

	const gap float32 = 3
	barW := (size.Width - gap*float32(n-1)) / float32(n)
	if barW < 2 {
		barW = 2
	}
	for i, bar := range r.bars {
		amp := waveformMinAmplitude
		if i < len(peaks) && peaks[i] > amp {
			amp = peaks[i]
		}
		h := max(size.Height*amp, 4)
		x := float32(i) * (barW + gap)
		y := (size.Height - h) / 2
		bar.Move(fyne.NewPos(x, y))
		bar.Resize(fyne.NewSize(barW, h))
	}
}

func (r *audioWaveformRenderer) Refresh() {
	r.wave.mu.RLock()
	progress := r.wave.progress
	r.wave.mu.RUnlock()

	n := len(r.bars)
	litCount := int(math.Round(progress * float64(n)))
	if progress > 0 && litCount == 0 {
		litCount = 1
	}
	unplayed := color.NRGBA{R: 0x7b, G: 0x77, B: 0xa8, A: 0xff}
	for i, bar := range r.bars {
		if i < litCount {
			bar.FillColor = colorAccent
		} else {
			bar.FillColor = unplayed
		}
		bar.Refresh()
	}
}

func (r *audioWaveformRenderer) Objects() []fyne.CanvasObject { return r.objs }
func (r *audioWaveformRenderer) Destroy()                     {}
