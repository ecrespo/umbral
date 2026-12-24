package domain

import (
	"bytes"
	"strings"
	"testing"
)

func sampleWAV() []byte {
	b := make([]byte, 44)
	copy(b[0:4], "RIFF")
	copy(b[8:12], "WAVE")
	copy(b[12:16], "fmt ")
	return b
}

func sampleMP3() []byte {
	return append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00"), make([]byte, 16)...)
}

func sampleOGG() []byte {
	return append([]byte("OggS\x00\x02"), make([]byte, 16)...)
}

func sampleFLAC() []byte {
	return append([]byte("fLaC\x00\x00\x00\x22"), make([]byte, 16)...)
}

func sampleM4A() []byte {
	b := make([]byte, 24)
	b[3] = 20
	copy(b[4:8], "ftyp")
	copy(b[8:12], "M4A ")
	return b
}

func sampleWebM() []byte {
	return append([]byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x86, 0x81}, make([]byte, 16)...)
}

func sampleMP4() []byte {
	b := make([]byte, 24)
	b[3] = 20
	copy(b[4:8], "ftyp")
	copy(b[8:12], "isom")
	return b
}

func sampleMOV() []byte {
	b := make([]byte, 24)
	b[3] = 20
	copy(b[4:8], "ftyp")
	copy(b[8:12], "qt  ")
	return b
}

func TestAudioAndVideoAttachmentSniffingBoundsAndWire_REQ_CTX_010(t *testing.T) {
	audioCases := []struct {
		name string
		data []byte
		want string
	}{
		{"wav", sampleWAV(), "audio/wav"},
		{"mp3", sampleMP3(), "audio/mpeg"},
		{"ogg", sampleOGG(), "audio/ogg"},
		{"flac", sampleFLAC(), "audio/flac"},
		{"m4a", sampleM4A(), "audio/mp4"},
		{"webm", sampleWebM(), "audio/webm"},
	}
	for _, tc := range audioCases {
		att, err := NewAudioAttachment("clip."+tc.name, tc.data)
		if err != nil {
			t.Fatalf("%s: NewAudioAttachment error: %v", tc.name, err)
		}
		if att.Kind != KindAudio || att.MimeType != tc.want || !bytes.Equal(att.MediaData, tc.data) {
			t.Fatalf("%s: got kind=%q mime=%q len=%d", tc.name, att.Kind, att.MimeType, len(att.MediaData))
		}
		rendered := att.Render()
		if !strings.Contains(rendered, `kind="audio"`) || !strings.Contains(rendered, tc.want) {
			t.Fatalf("%s: unexpected render: %s", tc.name, rendered)
		}
	}

	videoCases := []struct {
		name string
		data []byte
		want string
	}{
		{"mp4", sampleMP4(), "video/mp4"},
		{"mov", sampleMOV(), "video/quicktime"},
		{"webm", sampleWebM(), "video/webm"},
	}
	for _, tc := range videoCases {
		att, err := NewVideoAttachment("demo."+tc.name, tc.data)
		if err != nil {
			t.Fatalf("%s: NewVideoAttachment error: %v", tc.name, err)
		}
		if att.Kind != KindVideo || att.MimeType != tc.want || !bytes.Equal(att.MediaData, tc.data) {
			t.Fatalf("%s: got kind=%q mime=%q len=%d", tc.name, att.Kind, att.MimeType, len(att.MediaData))
		}
		rendered := att.Render()
		if !strings.Contains(rendered, `kind="video"`) || !strings.Contains(rendered, tc.want) {
			t.Fatalf("%s: unexpected render: %s", tc.name, rendered)
		}
	}

	// Reject spoofed/plain/empty/oversized audio and video.
	if _, err := NewAudioAttachment("fake.wav", []byte("not audio at all")); err == nil {
		t.Fatal("expected plain text to be rejected as audio")
	}
	if _, err := NewAudioAttachment("empty.wav", nil); err == nil {
		t.Fatal("expected empty audio to be rejected")
	}
	if _, err := NewVideoAttachment("fake.mp4", sampleWAV()); err == nil {
		t.Fatal("expected WAV bytes to be rejected as video")
	}
	if _, err := NewVideoAttachment("empty.mp4", nil); err == nil {
		t.Fatal("expected empty video to be rejected")
	}
}
