package domain

import (
	"bytes"
	"strings"
	"testing"
)

func samplePNG() []byte {
	return []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
}

func sampleJPEG() []byte {
	return []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}
}

func sampleGIF() []byte {
	return []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
}

func sampleWEBP() []byte {
	return []byte("RIFF\x18\x00\x00\x00WEBPVP8 \x0c\x00\x00\x00\x00\x00\x00\x00")
}

// TestImageAttachmentSniffingAndRender_REQ_CTX_007 verifies PNG/JPEG/WebP/GIF magic-byte
// acceptance, SVG/text/oversize rejection, and safe text rendering (T-MW-05, REQ-CTX-007).
func TestImageAttachmentSniffingAndRender_REQ_CTX_007(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"png", samplePNG(), "image/png"},
		{"jpeg", sampleJPEG(), "image/jpeg"},
		{"gif", sampleGIF(), "image/gif"},
		{"webp", sampleWEBP(), "image/webp"},
	} {
		att, err := NewImageAttachment("shot."+tc.name, tc.data)
		if err != nil {
			t.Fatalf("%s: NewImageAttachment error: %v", tc.name, err)
		}
		if att.Kind != KindImage || att.MimeType != tc.want || !bytes.Equal(att.ImageData, tc.data) {
			t.Fatalf("%s: got kind=%q mime=%q len=%d", tc.name, att.Kind, att.MimeType, len(att.ImageData))
		}
		rendered := att.Render()
		if !strings.Contains(rendered, `kind="image"`) || !strings.Contains(rendered, tc.want) {
			t.Errorf("%s: rendered = %q", tc.name, rendered)
		}
	}

	// Reject SVG, plain text, empty, and >MaxImageBytes.
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{"xml_svg", []byte(`<?xml version="1.0"?><SVG viewBox="0 0 10 10"></SVG>`)},
		{"text", []byte("hello world")},
		{"empty", nil},
		{"too_large", append(samplePNG(), make([]byte, MaxImageBytes)...)},
	} {
		if _, err := NewImageAttachment("bad", tc.data); err == nil {
			t.Errorf("%s: expected error, got nil", tc.name)
		}
	}
}
