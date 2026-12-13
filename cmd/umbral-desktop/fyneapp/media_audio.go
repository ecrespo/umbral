package fyneapp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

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
	cmd  *exec.Cmd
	once sync.Once
	done chan struct{}
	err  error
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
)

func startExecMediaProcess(spec MediaCommandSpec) (MediaProcess, error) {
	cmd := exec.CommandContext(context.Background(), spec.Name, spec.Args...) // #nosec G204 -- spec comes from fixed runtime-detected media tool list
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &execMediaProcess{cmd: cmd, done: make(chan struct{})}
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
		// Send graceful interrupt first so WAV/media recorders finalize RIFF headers before exit.
		_ = p.cmd.Process.Signal(os.Interrupt)
		select {
		case <-p.done:
			return
		case <-time.After(1200 * time.Millisecond):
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
	bin, err := exec.LookPath("ffprobe")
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
	switch runtime.GOOS {
	case osLinux:
		if p, err := exec.LookPath("pw-record"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{"--format", "s16", "--rate", "16000", "--channels", "1", outPath}}, nil
		}
		if p, err := exec.LookPath("arecord"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{"-q", "-f", "S16_LE", "-r", "16000", "-c", "1", outPath}}, nil
		}
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			return ffmpegRecordSpec(p, "pulse", mediaInputDefault, outPath), nil
		}
		return MediaCommandSpec{}, errors.New("no microphone recorder found (install pipewire-utils, alsa-utils, or ffmpeg)")
	case osDarwin:
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			return ffmpegRecordSpec(p, "avfoundation", ":0", outPath), nil
		}
		return MediaCommandSpec{}, errors.New("no microphone recorder found (install ffmpeg)")
	case osWindows:
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			return ffmpegRecordSpec(p, "dshow", "audio="+mediaInputDefault, outPath), nil
		}
		return MediaCommandSpec{}, errors.New("no microphone recorder found (install ffmpeg)")
	default:
		return MediaCommandSpec{}, fmt.Errorf("voice recording is not supported on %s", runtime.GOOS)
	}
}

// DetectAudioPlayerCommand returns the best local background audio playback command available
// on this OS (DD-043, REQ-DSK-023).
func DetectAudioPlayerCommand(path string) (MediaCommandSpec, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch runtime.GOOS {
	case osLinux:
		if ext == ".wav" {
			if p, err := exec.LookPath("pw-play"); err == nil {
				return MediaCommandSpec{Name: p, Args: []string{path}}, nil
			}
			if p, err := exec.LookPath("paplay"); err == nil {
				return MediaCommandSpec{Name: p, Args: []string{path}}, nil
			}
			if p, err := exec.LookPath("aplay"); err == nil {
				return MediaCommandSpec{Name: p, Args: []string{"-q", path}}, nil
			}
		}
		if p, err := exec.LookPath("ffplay"); err == nil {
			return ffplayAudioSpec(p, path), nil
		}
		if p, err := exec.LookPath("pw-play"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{path}}, nil
		}
		if p, err := exec.LookPath("paplay"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{path}}, nil
		}
		return MediaCommandSpec{}, errors.New("no audio player found (install pipewire-utils or ffmpeg)")
	case osDarwin:
		if p, err := exec.LookPath("afplay"); err == nil {
			return MediaCommandSpec{Name: p, Args: []string{path}}, nil
		}
		if p, err := exec.LookPath("ffplay"); err == nil {
			return ffplayAudioSpec(p, path), nil
		}
		return MediaCommandSpec{}, errors.New("no audio player found (afplay or ffmpeg)")
	case osWindows:
		if p, err := exec.LookPath("ffplay"); err == nil {
			return ffplayAudioSpec(p, path), nil
		}
		if ext == ".wav" {
			if p, err := exec.LookPath("powershell"); err == nil {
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
	info, err := os.Stat(outPath)
	if err != nil {
		return "", fmt.Errorf("recording file was not created: %w", err)
	}
	if info.Size() <= 44 {
		_ = os.Remove(outPath)
		return "", errors.New("recording is empty")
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
