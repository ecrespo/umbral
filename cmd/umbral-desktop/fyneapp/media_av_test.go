package fyneapp_test

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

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

func TestDesktopChatVoiceNoteAudioPlaybackAndVideoPosterCard_REQ_DSK_023(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	win := test.NewWindow(nil)
	defer win.Close()

	dir := t.TempDir()
	wavPath := writeTestWAVWithDuration(t, dir, "note.wav", 4)
	mp4Path := filepath.Join(dir, "walkthrough.mp4")
	if err := os.WriteFile(mp4Path, []byte("\x00\x00\x00\x14ftypisom\x00\x00\x02\x00demo"), 0o600); err != nil {
		t.Fatalf("write mp4: %v", err)
	}

	var sentAttachments []map[string]any
	fb := &fakeBridge{
		handlers: map[string]func(json.RawMessage) (json.RawMessage, error){
			"thread.get": func(json.RawMessage) (json.RawMessage, error) {
				return json.Marshal(map[string]any{
					"id":    "thr_av1",
					"title": "Audio & Video thread",
					"state": "idle",
					"messages": []map[string]any{
						{
							"role": "user",
							"content": "Listen and watch\n\n" +
								`<attachment kind="audio" ref="` + wavPath + `" bytes="3244" mime_type="audio/wav">` + "\n[audio attached]\n</attachment>",
							"attachments": []map[string]any{
								{"kind": "audio", "ref": wavPath, "bytes": 3244},
								{"kind": "video", "ref": mp4Path, "bytes": 24},
							},
						},
					},
				})
			},
			"thread.focus": func(json.RawMessage) (json.RawMessage, error) {
				return json.RawMessage(`{}`), nil
			},
			"thread.send": func(raw json.RawMessage) (json.RawMessage, error) {
				var req struct {
					Attachments []map[string]any `json:"attachments"`
				}
				_ = json.Unmarshal(raw, &req)
				sentAttachments = req.Attachments
				return json.RawMessage(`{"turn_id":"trn_av"}`), nil
			},
		},
	}

	recDir := filepath.Join(dir, "rec")
	rec := fyneapp.NewVoiceRecorderWithRunner(recDir, func(outPath string) (fyneapp.MediaCommandSpec, error) {
		return fyneapp.MediaCommandSpec{Name: "fake-rec", Args: []string{outPath}}, nil
	}, func(spec fyneapp.MediaCommandSpec) (fyneapp.MediaProcess, error) {
		out := spec.Args[0]
		return newFakeMediaProc(func() {
			data, _ := os.ReadFile(wavPath)
			_ = os.WriteFile(out, data, 0o600)
		}), nil
	})
	var playCount int
	player := fyneapp.NewAudioPlayerWithRunner(func(p string) (fyneapp.MediaCommandSpec, error) {
		return fyneapp.MediaCommandSpec{Name: "fake-play", Args: []string{p}}, nil
	}, func(fyneapp.MediaCommandSpec) (fyneapp.MediaProcess, error) {
		playCount++
		return newFakeMediaProc(nil), nil
	})

	tv := fyneapp.NewThreadsView(fb, fyneapp.NewStatusBar("0.1.0-test"))
	tv.SetWindow(win)
	tv.SetMediaControllers(rec, player)
	defer tv.StopMedia()

	if err := tv.OpenThread("thr_av1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	// Verify inline audio Play button and video Play + Save as… buttons are rendered in chat history.
	var placed []placedObject
	collectPlaced(tv.Object(), fyne.NewPos(0, 0), &placed)
	var playBtns []*widget.Button
	var saveBtns int
	for _, p := range placed {
		if btn, ok := p.obj.(*widget.Button); ok {
			if strings.Contains(btn.Text, "Play") {
				playBtns = append(playBtns, btn)
			}
			if strings.Contains(btn.Text, "Save as") {
				saveBtns++
			}
		}
	}
	if len(playBtns) < 2 {
		t.Fatalf("expected >=2 Play buttons (audio + video), got %d", len(playBtns))
	}
	if saveBtns < 2 {
		t.Fatalf("expected >=2 Save as buttons (audio + video), got %d", saveBtns)
	}

	// Tapping the inline audio Play button starts AudioPlayer.
	test.Tap(playBtns[0])
	if playCount != 1 || !player.IsPlaying(wavPath) {
		t.Fatalf("expected audio playback started: playCount=%d playing=%q", playCount, player.PlayingPath())
	}
	tv.StopMedia()
	if player.PlayingPath() != "" {
		t.Fatalf("StopMedia did not stop AudioPlayer: %q", player.PlayingPath())
	}

	// Voice recording toggle: Start -> Stop attaches WAV to pendingAttachments -> SendPrompt sends audio-only turn!
	if err := tv.ToggleVoiceRecording(); err != nil {
		t.Fatalf("ToggleVoiceRecording(start): %v", err)
	}
	if !rec.IsRecording() {
		t.Fatal("expected voice recorder active")
	}
	if err := tv.ToggleVoiceRecording(); err != nil {
		t.Fatalf("ToggleVoiceRecording(stop): %v", err)
	}
	pending := tv.PendingAttachments()
	if len(pending) != 1 || pending[0].Kind != "audio" {
		t.Fatalf("pending after voice stop = %+v, want 1 audio attachment", pending)
	}
	if err := tv.SendPrompt(""); err != nil {
		t.Fatalf("SendPrompt(voice-only): %v", err)
	}
	if len(sentAttachments) != 1 || sentAttachments[0]["kind"] != "audio" {
		t.Fatalf("sentAttachments = %+v, want audio attachment", sentAttachments)
	}

	// Drag-and-drop / classifier recognizes audio and video extensions.
	if got := fyneapp.ClassifyDroppedPath(wavPath); got != "audio" {
		t.Fatalf("ClassifyDroppedPath(wav) = %q, want audio", got)
	}
	if got := fyneapp.ClassifyDroppedPath(mp4Path); got != "video" {
		t.Fatalf("ClassifyDroppedPath(mp4) = %q, want video", got)
	}
}
