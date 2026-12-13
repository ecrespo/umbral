package fyneapp_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func writeTestWAVWithDuration(t *testing.T, dir, name string, seconds int) string {
	t.Helper()
	sampleRate := uint32(16000)
	channels := uint16(1)
	bitsPerSample := uint16(16)
	byteRate := sampleRate * uint32(channels) * uint32(bitsPerSample/8)
	dataSize := byteRate * uint32(seconds)
	// Keep test file tiny by writing header claiming dataSize bytes or small actual payload.
	buf := make([]byte, 44+3200)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], 36+dataSize)
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], channels)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	binary.LittleEndian.PutUint16(buf[32:34], channels*(bitsPerSample/8))
	binary.LittleEndian.PutUint16(buf[34:36], bitsPerSample)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], dataSize)

	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf, 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", p, err)
	}
	return p
}

type fakeMediaProc struct {
	mu      sync.Mutex
	stopped bool
	done    chan struct{}
	onStop  func()
}

func newFakeMediaProc(onStop func()) *fakeMediaProc {
	return &fakeMediaProc{done: make(chan struct{}), onStop: onStop}
}

func (p *fakeMediaProc) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.stopped {
		p.stopped = true
		if p.onStop != nil {
			p.onStop()
		}
		close(p.done)
	}
	return nil
}

func (p *fakeMediaProc) Wait() error {
	<-p.done
	return nil
}

func TestDesktopVoiceRecorderAudioPlayerAndVideoPoster_REQ_DSK_023(t *testing.T) {
	dir := t.TempDir()
	wavPath := writeTestWAVWithDuration(t, dir, "clip.wav", 5)

	// 1. Pure-Go WAV duration parser reads 5s accurately with zero external tools.
	dur, ok := fyneapp.ParseWAVDuration(wavPath)
	if !ok || dur != 5*time.Second {
		t.Fatalf("ParseWAVDuration = (%v, %v), want (5s, true)", dur, ok)
	}
	if got := fyneapp.FormatMediaDuration(65 * time.Second); got != "01:05" {
		t.Fatalf("FormatMediaDuration(65s) = %q, want 01:05", got)
	}

	// 2. VoiceRecorder writes into recordings dir, stops cleanly, and Cancel deletes partial file.
	recDir := filepath.Join(dir, "recordings")
	var lastProc *fakeMediaProc
	rec := fyneapp.NewVoiceRecorderWithRunner(recDir, func(outPath string) (fyneapp.MediaCommandSpec, error) {
		return fyneapp.MediaCommandSpec{Name: "fake-rec", Args: []string{outPath}}, nil
	}, func(spec fyneapp.MediaCommandSpec) (fyneapp.MediaProcess, error) {
		out := spec.Args[0]
		lastProc = newFakeMediaProc(func() {
			// Simulate recorder finalizing a valid 2s WAV file on Stop.
			src := writeTestWAVWithDuration(t, dir, "finalized.wav", 2)
			data, _ := os.ReadFile(src)
			_ = os.WriteFile(out, data, 0o600)
		})
		return lastProc, nil
	})

	startedPath, err := rec.Start(nil)
	if err != nil {
		t.Fatalf("VoiceRecorder.Start: %v", err)
	}
	if !rec.IsRecording() {
		t.Fatal("expected IsRecording() == true after Start")
	}
	stoppedPath, err := rec.Stop()
	if err != nil {
		t.Fatalf("VoiceRecorder.Stop: %v", err)
	}
	if stoppedPath != startedPath {
		t.Fatalf("Stop path = %q, want %q", stoppedPath, startedPath)
	}
	if rec.IsRecording() {
		t.Fatal("expected IsRecording() == false after Stop")
	}
	if _, err := os.Stat(stoppedPath); err != nil {
		t.Fatalf("recorded WAV missing: %v", err)
	}

	// Cancel removes partial recording cleanly.
	cancelPath, err := rec.Start(nil)
	if err != nil {
		t.Fatalf("VoiceRecorder.Start(cancel): %v", err)
	}
	rec.Cancel()
	if rec.IsRecording() {
		t.Fatal("expected IsRecording() == false after Cancel")
	}
	if _, err := os.Stat(cancelPath); !os.IsNotExist(err) {
		t.Fatalf("expected cancelled recording %q to be deleted", cancelPath)
	}

	// 3. AudioPlayer allows at most one active clip at a time and stops previous clip cleanly.
	var mu sync.Mutex
	var procs []*fakeMediaProc
	player := fyneapp.NewAudioPlayerWithRunner(func(path string) (fyneapp.MediaCommandSpec, error) {
		return fyneapp.MediaCommandSpec{Name: "fake-play", Args: []string{path}}, nil
	}, func(fyneapp.MediaCommandSpec) (fyneapp.MediaProcess, error) {
		p := newFakeMediaProc(nil)
		mu.Lock()
		procs = append(procs, p)
		mu.Unlock()
		return p, nil
	})
	defer player.Stop()

	wav2 := writeTestWAVWithDuration(t, dir, "clip2.wav", 3)
	if err := player.Play(wavPath, nil); err != nil {
		t.Fatalf("AudioPlayer.Play(1): %v", err)
	}
	if !player.IsPlaying(wavPath) {
		t.Fatal("expected wavPath playing")
	}
	if err := player.Play(wav2, nil); err != nil {
		t.Fatalf("AudioPlayer.Play(2): %v", err)
	}
	if player.IsPlaying(wavPath) || !player.IsPlaying(wav2) {
		t.Fatalf("expected wav2 playing and wav1 stopped; playing=%q", player.PlayingPath())
	}
	mu.Lock()
	firstStopped := len(procs) == 2 && procs[0].stopped
	mu.Unlock()
	if !firstStopped {
		t.Fatal("expected first audio playback subprocess to be stopped before starting second")
	}
	player.Stop()
	if player.PlayingPath() != "" {
		t.Fatalf("expected empty PlayingPath after Stop, got %q", player.PlayingPath())
	}

	// 4. Video poster cache key & cached poster lookup work without invoking ffmpeg twice.
	vidPath := filepath.Join(dir, "demo.mp4")
	if err := os.WriteFile(vidPath, []byte("\x00\x00\x00\x14ftypisom\x00\x00\x02\x00demo"), 0o600); err != nil {
		t.Fatalf("write vid: %v", err)
	}
	thumbDir := filepath.Join(dir, "thumbs")
	extractCalls := 0
	poster1, err := fyneapp.ExtractVideoPosterWithRunner(vidPath, thumbDir, func(_, outPNG string) error {
		extractCalls++
		src := writeRichTestPNG(t, dir, "poster-gen.png")
		data, _ := os.ReadFile(src)
		return os.WriteFile(outPNG, data, 0o600)
	})
	if err != nil {
		t.Fatalf("ExtractVideoPosterWithRunner(1): %v", err)
	}
	poster2, err := fyneapp.ExtractVideoPosterWithRunner(vidPath, thumbDir, func(_, _ string) error {
		extractCalls++
		return nil
	})
	if err != nil {
		t.Fatalf("ExtractVideoPosterWithRunner(2): %v", err)
	}
	if poster1 != poster2 || extractCalls != 1 {
		t.Fatalf("expected cached video poster reuse: p1=%q p2=%q calls=%d", poster1, poster2, extractCalls)
	}
}
