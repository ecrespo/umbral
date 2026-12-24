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

func TestDesktopVoiceMicButtonBesideSendCancelWithVectorIcon_REQ_DSK_023(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()
	wavFixture := writeTestWAVWithDuration(t, homeDir, "mic-fixture.wav", 3)

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"demo"}]}`), nil
	}
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_mic","title":"Mic test","state":"idle","mode":"normal","cwd":"` + homeDir + `","messages":[]}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	w.Resize(fyne.NewSize(1280, 720))
	shell.MountWorkspace(w, fb, homeDir)
	tv := shell.ThreadsView()

	rec := fyneapp.NewVoiceRecorderWithRunner(filepath.Join(homeDir, "rec"), func(outPath string) (fyneapp.MediaCommandSpec, error) {
		return fyneapp.MediaCommandSpec{Name: "fake-rec", Args: []string{outPath}}, nil
	}, func(spec fyneapp.MediaCommandSpec) (fyneapp.MediaProcess, error) {
		out := spec.Args[0]
		return newFakeMediaProc(func() {
			data, _ := os.ReadFile(wavFixture)
			_ = os.WriteFile(out, data, 0o600)
		}), nil
	})
	tv.SetMediaControllers(rec, nil)
	defer tv.StopMedia()

	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1): %v", err)
	}
	if err := tv.OpenThread("thr_mic"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	const viewW, viewH float32 = 460, 620
	detail := tv.DetailLayout()
	w.SetContent(detail)
	w.Resize(fyne.NewSize(viewW, viewH))
	detail.Refresh()

	micBtn := tv.VoiceButton()
	if micBtn == nil {
		t.Fatal("ThreadsView.VoiceButton() returned nil")
	}
	if micBtn.Icon == nil {
		t.Fatalf("VoiceButton must use a vector icon resource (not missing emoji glyph), got Icon=nil Text=%q", micBtn.Text)
	}
	if strings.Contains(micBtn.Text, "🎙") {
		t.Fatalf("VoiceButton should not rely on emoji glyph %q", micBtn.Text)
	}

	var placed []placedObject
	collectPlaced(detail, fyne.NewPos(0, 0), &placed)

	var promptPlaced, micPlaced, sendPlaced *placedObject
	promptWidget := tv.PromptEntry()
	for i := range placed {
		if any(placed[i].obj) == any(promptWidget) {
			promptPlaced = &placed[i]
		}
		if any(placed[i].obj) == any(micBtn) {
			micPlaced = &placed[i]
		}
		if b, ok := placed[i].obj.(*widget.Button); ok && b.Text == "Send" {
			sendPlaced = &placed[i]
		}
	}
	if promptPlaced == nil || micPlaced == nil || sendPlaced == nil {
		t.Fatalf("missing composer widgets: prompt=%v mic=%v send=%v", promptPlaced != nil, micPlaced != nil, sendPlaced != nil)
	}

	// Microphone button must sit right beside the chat prompt and Send/Cancel buttons, inside the viewport.
	promptRight := promptPlaced.pos.X + promptPlaced.obj.Size().Width
	promptBottom := promptPlaced.pos.Y + promptPlaced.obj.Size().Height
	if micPlaced.pos.X < promptRight-2 {
		t.Errorf("mic button X=%.1f must be to the right of prompt entry (right=%.1f)", micPlaced.pos.X, promptRight)
	}
	if micPlaced.pos.Y >= promptBottom {
		t.Errorf("mic button Y=%.1f must sit beside prompt/Send/Cancel (promptBottom=%.1f), not in bottom bar", micPlaced.pos.Y, promptBottom)
	}
	if micPlaced.pos.Y+micPlaced.obj.Size().Height > viewH+2 {
		t.Errorf("mic button bottom Y=%.1f exceeds viewport height %.1f", micPlaced.pos.Y+micPlaced.obj.Size().Height, viewH)
	}

	// Tap mic button: starts recording, switches to DangerImportance + Stop icon, shows cancel button.
	test.Tap(micBtn)
	if !rec.IsRecording() {
		t.Fatal("tapping VoiceButton did not start recording")
	}
	if micBtn.Importance != widget.DangerImportance {
		t.Errorf("VoiceButton Importance while recording = %v, want DangerImportance", micBtn.Importance)
	}
	if cancelBtn := tv.VoiceCancelButton(); cancelBtn == nil || !cancelBtn.Visible() {
		t.Error("VoiceCancelButton must be visible while recording")
	}

	// Tap mic button again: stops recording, attaches WAV chip, and restores idle microphone icon.
	test.Tap(micBtn)
	if rec.IsRecording() {
		t.Fatal("second tap on VoiceButton did not stop recording")
	}
	if micBtn.Icon == nil || micBtn.Text != "" {
		t.Errorf("VoiceButton after stop: Icon=%v Text=%q, want vector mic icon with empty text", micBtn.Icon, micBtn.Text)
	}
	if pending := tv.PendingAttachments(); len(pending) != 1 || pending[0].Kind != "audio" {
		t.Fatalf("pending attachments = %+v, want 1 audio WAV chip", pending)
	}
}

func TestDetectVoiceRecorderCommandCrossPlatform_REQ_DSK_023(t *testing.T) {
	t.Parallel()

	// 1. Linux prefers pw-record, falls back to arecord, then ffmpeg pulse.
	spec, err := fyneapp.DetectVoiceRecorderCommandForOS("linux", "/tmp/a.wav", func(name string) (string, error) {
		if name == "pw-record" {
			return "/usr/bin/pw-record", nil
		}
		return "", os.ErrNotExist
	}, nil)
	if err != nil || spec.Name != "/usr/bin/pw-record" {
		t.Fatalf("linux pw-record = (%+v, %v)", spec, err)
	}

	spec, err = fyneapp.DetectVoiceRecorderCommandForOS("linux", "/tmp/a.wav", func(name string) (string, error) {
		if name == "arecord" {
			return "/usr/bin/arecord", nil
		}
		return "", os.ErrNotExist
	}, nil)
	if err != nil || spec.Name != "/usr/bin/arecord" {
		t.Fatalf("linux arecord = (%+v, %v)", spec, err)
	}

	spec, err = fyneapp.DetectVoiceRecorderCommandForOS("linux", "/tmp/a.wav", func(name string) (string, error) {
		if name == "ffmpeg" {
			return "/usr/bin/ffmpeg", nil
		}
		return "", os.ErrNotExist
	}, nil)
	if err != nil || spec.Name != "/usr/bin/ffmpeg" || !strings.Contains(strings.Join(spec.Args, " "), "-f pulse -i default") {
		t.Fatalf("linux ffmpeg pulse = (%+v, %v)", spec, err)
	}

	// 2. macOS uses avfoundation with :default so the system default microphone is captured.
	spec, err = fyneapp.DetectVoiceRecorderCommandForOS("darwin", "/tmp/a.wav", func(name string) (string, error) {
		if name == "ffmpeg" {
			return "/opt/homebrew/bin/ffmpeg", nil
		}
		return "", os.ErrNotExist
	}, nil)
	if err != nil || spec.Name != "/opt/homebrew/bin/ffmpeg" || !strings.Contains(strings.Join(spec.Args, " "), "-f avfoundation -i :default") {
		t.Fatalf("darwin avfoundation = (%+v, %v)", spec, err)
	}

	// 3. Windows resolves the actual DirectShow microphone name instead of invalid audio=default.
	const modernDShow = `[dshow @ 000001] "Integrated Webcam" (video)
[dshow @ 000001]   Alternative name "@device_pnp_..."
[dshow @ 000001] "Microphone Array (Realtek(R) Audio)" (audio)
[dshow @ 000001]   Alternative name "@device_cm_..."`
	if got := fyneapp.ParseWindowsDShowAudioDevice(modernDShow); got != "Microphone Array (Realtek(R) Audio)" {
		t.Fatalf("ParseWindowsDShowAudioDevice(modern) = %q, want Microphone Array (Realtek(R) Audio)", got)
	}

	const legacyDShow = `[dshow @ 000001] DirectShow video devices
[dshow @ 000001]  "USB Camera"
[dshow @ 000001] DirectShow audio devices
[dshow @ 000001]  "USB Condenser Mic"`
	if got := fyneapp.ParseWindowsDShowAudioDevice(legacyDShow); got != "USB Condenser Mic" {
		t.Fatalf("ParseWindowsDShowAudioDevice(legacy) = %q, want USB Condenser Mic", got)
	}

	spec, err = fyneapp.DetectVoiceRecorderCommandForOS("windows", `C:\tmp\a.wav`, func(name string) (string, error) {
		if name == "ffmpeg" {
			return `C:\ffmpeg\bin\ffmpeg.exe`, nil
		}
		return "", os.ErrNotExist
	}, func(string) string {
		return "Microphone Array (Realtek(R) Audio)"
	})
	if err != nil || spec.Name != `C:\ffmpeg\bin\ffmpeg.exe` || !strings.Contains(strings.Join(spec.Args, " "), "-f dshow -i audio=Microphone Array (Realtek(R) Audio)") {
		t.Fatalf("windows dshow = (%+v, %v)", spec, err)
	}

	// Windows returns an actionable error when no microphone is exposed via DirectShow.
	if _, err := fyneapp.DetectVoiceRecorderCommandForOS("windows", `C:\tmp\a.wav`, func(name string) (string, error) {
		if name == "ffmpeg" {
			return `C:\ffmpeg\bin\ffmpeg.exe`, nil
		}
		return "", os.ErrNotExist
	}, func(string) string { return "" }); err == nil {
		t.Fatal("expected error on Windows when no DirectShow audio device is found")
	}
}

func TestChatAudioMessageBubbleWaveformAndPlaybackProgress_REQ_DSK_023(t *testing.T) {
	a := test.NewTempApp(t)
	w := a.NewWindow("audio-bubble")
	dir := t.TempDir()

	// Build a real 16-bit PCM WAV (1s, 16 kHz mono): first half quiet, second half loud.
	const sampleRate = 16000
	const totalSamples = sampleRate
	dataBytes := totalSamples * 2
	buf := make([]byte, 44+dataBytes)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataBytes))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], sampleRate*2)
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataBytes))
	for i := range totalSamples {
		var sample int16 = 500 // quiet first half
		if i >= totalSamples/2 {
			sample = 24000 // loud second half
		}
		if i%2 == 1 {
			sample = -sample
		}
		binary.LittleEndian.PutUint16(buf[44+i*2:44+i*2+2], uint16(sample))
	}
	wavPath := filepath.Join(dir, "voice-msg.wav")
	if err := os.WriteFile(wavPath, buf, 0o600); err != nil {
		t.Fatalf("write wav: %v", err)
	}

	// 1. SampleAudioWaveform reads actual WAV PCM peaks (loud half > quiet half).
	bars := fyneapp.SampleAudioWaveform(wavPath, 24)
	if len(bars) != 24 {
		t.Fatalf("SampleAudioWaveform len = %d, want 24", len(bars))
	}
	var quietAvg, loudAvg float32
	for i, v := range bars {
		if v < 0.14 || v > 1.01 {
			t.Fatalf("bars[%d] = %v out of [0.15, 1.0]", i, v)
		}
		if i < 12 {
			quietAvg += v
		} else {
			loudAvg += v
		}
	}
	if loudAvg <= quietAvg*2 {
		t.Fatalf("expected loud half bars (sum=%.2f) much taller than quiet half (sum=%.2f)", loudAvg, quietAvg)
	}

	// Non-WAV fallback still yields 24 deterministic normalized bars.
	mp3Path := filepath.Join(dir, "sample.mp3")
	if err := os.WriteFile(mp3Path, []byte("ID3\x04\x00\x00dummy-mp3-data"), 0o600); err != nil {
		t.Fatalf("write mp3: %v", err)
	}
	mp3Bars := fyneapp.SampleAudioWaveform(mp3Path, 24)
	if len(mp3Bars) != 24 {
		t.Fatalf("mp3 waveform len = %d, want 24", len(mp3Bars))
	}

	// 2. BuildChatAudioCard renders a playable audio message bubble with vector Play/Stop icon,
	// live AudioWaveform progress, MM:SS / MM:SS readout, and vector Download Save as… button.
	player := fyneapp.NewAudioPlayerWithRunner(func(p string) (fyneapp.MediaCommandSpec, error) {
		return fyneapp.MediaCommandSpec{Name: "fake-play", Args: []string{p}}, nil
	}, func(fyneapp.MediaCommandSpec) (fyneapp.MediaProcess, error) {
		return newFakeMediaProc(nil), nil
	})
	defer player.Stop()

	card := fyneapp.BuildChatAudioCard(wavPath, "voice-msg.wav", player, w, fyneapp.NewStatusBar("test"))
	w.SetContent(card)
	w.Resize(fyne.NewSize(380, 120))
	card.Refresh()

	var placed []placedObject
	collectPlaced(card, fyne.NewPos(0, 0), &placed)

	var playBtn, saveBtn *widget.Button
	var wave *fyneapp.AudioWaveform
	var sawTimeReadout bool
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *widget.Button:
			if strings.Contains(obj.Text, "Play") {
				playBtn = obj
			}
			if strings.Contains(obj.Text, "Save as") {
				saveBtn = obj
			}
		case *fyneapp.AudioWaveform:
			wave = obj
		case *widget.Label:
			if strings.Contains(obj.Text, "00:00 / 00:01") {
				sawTimeReadout = true
			}
		}
	}
	if playBtn == nil || playBtn.Icon == nil {
		t.Fatalf("expected Play button with vector icon in audio bubble, got %+v", playBtn)
	}
	if saveBtn == nil || saveBtn.Icon == nil {
		t.Fatalf("expected Save as button with vector icon in audio bubble, got %+v", saveBtn)
	}
	if wave == nil {
		t.Fatal("expected *fyneapp.AudioWaveform inside chat audio message bubble")
	}
	if !sawTimeReadout {
		t.Error("expected initial time readout '00:00 / 00:01' inside chat audio message bubble")
	}

	// Tap Play: starts playback and switches button to Stop + DangerImportance.
	test.Tap(playBtn)
	if !player.IsPlaying(wavPath) {
		t.Fatal("tapping audio bubble Play button did not start playback")
	}
	if playBtn.Importance != widget.DangerImportance || !strings.Contains(playBtn.Text, "Stop") {
		t.Errorf("playing button = (%q, imp=%v), want Stop + DangerImportance", playBtn.Text, playBtn.Importance)
	}

	// Tap Stop: stops playback and resets waveform progress to 0 + Play button.
	test.Tap(playBtn)
	if player.IsPlaying(wavPath) {
		t.Fatal("tapping audio bubble Stop button did not stop playback")
	}
	if wave.Progress() != 0 {
		t.Errorf("waveform progress after stop = %v, want 0", wave.Progress())
	}
	if !strings.Contains(playBtn.Text, "Play") {
		t.Errorf("button text after stop = %q, want Play", playBtn.Text)
	}
}

func TestComposerSendWithRecordingOrAttachmentOnly_REQ_DSK_023(t *testing.T) {
	a := test.NewTempApp(t)
	homeDir := t.TempDir()
	wavFixture := writeTestWAVWithDuration(t, homeDir, "voice-send.wav", 3)

	type sentTurn struct {
		text        string
		attachments []map[string]any
	}
	var sent []sentTurn

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w1"},"workspaces":[{"id":"w1","label":"demo"}]}`), nil
	}
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_vsend","title":"Voice UX","state":"idle","mode":"normal","cwd":"` + homeDir + `","messages":[]}`), nil
	}
	fb.handlers["thread.send"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var req struct {
			Text        string           `json:"text"`
			Attachments []map[string]any `json:"attachments"`
		}
		_ = json.Unmarshal(raw, &req)
		sent = append(sent, sentTurn{text: req.Text, attachments: req.Attachments})
		return json.RawMessage(`{"turn_id":"trn_1"}`), nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	w.Resize(fyne.NewSize(1280, 720))
	shell.MountWorkspace(w, fb, homeDir)
	tv := shell.ThreadsView()

	rec := fyneapp.NewVoiceRecorderWithRunner(filepath.Join(homeDir, "rec"), func(outPath string) (fyneapp.MediaCommandSpec, error) {
		return fyneapp.MediaCommandSpec{Name: "fake-rec", Args: []string{outPath}}, nil
	}, func(spec fyneapp.MediaCommandSpec) (fyneapp.MediaProcess, error) {
		out := spec.Args[0]
		return newFakeMediaProc(func() {
			data, _ := os.ReadFile(wavFixture)
			_ = os.WriteFile(out, data, 0o600)
		}), nil
	})
	tv.SetMediaControllers(rec, nil)
	defer tv.StopMedia()

	if err := tv.Refresh("w1"); err != nil {
		t.Fatalf("Refresh(w1): %v", err)
	}
	if err := tv.OpenThread("thr_vsend"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	detail := tv.DetailLayout()
	w.SetContent(detail)
	w.Resize(fyne.NewSize(460, 620))
	detail.Refresh()

	var sendBtn *widget.Button
	var placed []placedObject
	collectPlaced(detail, fyne.NewPos(0, 0), &placed)
	for _, p := range placed {
		if b, ok := p.obj.(*widget.Button); ok && b.Text == "Send" {
			sendBtn = b
			break
		}
	}
	if sendBtn == nil {
		t.Fatal("Send button not found in composer")
	}

	// Flow 1 (1-click send while recording): start mic -> tap Send with empty text -> stops & sends immediately.
	test.Tap(tv.VoiceButton())
	if !rec.IsRecording() {
		t.Fatal("expected recording active after tapping mic")
	}
	test.Tap(sendBtn)
	if rec.IsRecording() {
		t.Fatal("tapping Send while recording must stop the recording")
	}
	if len(sent) != 1 || len(sent[0].attachments) != 1 || sent[0].attachments[0]["kind"] != "audio" {
		t.Fatalf("sent after 1-click Send while recording = %+v, want 1 audio turn", sent)
	}
	if sent[0].text == "" {
		t.Fatal("expected non-empty model instruction text sent over wire for audio-only turn")
	}

	// Verify chat renders the playable AudioWaveform bubble cleanly without synthetic placeholder text.
	placed = nil
	collectPlaced(detail, fyne.NewPos(0, 0), &placed)
	var sawWave bool
	for _, p := range placed {
		switch obj := p.obj.(type) {
		case *fyneapp.AudioWaveform:
			sawWave = true
		case *widget.Label:
			if strings.Contains(obj.Text, "See attached media") || strings.Contains(obj.Text, "Listen to the attached voice note") {
				t.Errorf("chat bubble should not display synthetic placeholder text %q", obj.Text)
			}
		}
	}
	if !sawWave {
		t.Error("expected playable AudioWaveform bubble in chat immediately after sending voice note")
	}

	// Flow 2 (stop to preview, then tap Send with empty text): start -> stop -> Send works without typing.
	test.Tap(tv.VoiceButton())
	test.Tap(tv.VoiceButton()) // Stop to preview
	if pending := tv.PendingAttachments(); len(pending) != 1 {
		t.Fatalf("expected 1 pending audio preview chip, got %d", len(pending))
	}
	test.Tap(sendBtn)
	if len(sent) != 2 || len(sent[1].attachments) != 1 || sent[1].attachments[0]["kind"] != "audio" {
		t.Fatalf("sent after Stop + Send (empty text) = %+v, want 2nd audio turn", sent)
	}
}
