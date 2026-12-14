package domain

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Attachment bounds (REQ-CTX-005, REQ-CTX-007, REQ-CTX-010).
const (
	// MaxAttachmentBytes is REQ-CTX-005's limit: past it a text attachment is truncated.
	MaxAttachmentBytes = 256 << 10
	// MaxImageBytes is REQ-CTX-007's single-image size bound (10 MiB).
	MaxImageBytes = 10 << 20
	// MaxTurnImages is REQ-CTX-007's image count limit per turn.
	MaxTurnImages = 4
	// MaxTurnImageTotalBytes is REQ-CTX-007's cumulative decoded image size limit per turn (16 MiB).
	MaxTurnImageTotalBytes = 16 << 20
	// MaxAudioBytes is REQ-CTX-010's single-audio size bound (20 MiB).
	MaxAudioBytes = 20 << 20
	// MaxTurnAudio is REQ-CTX-010's audio count limit per turn.
	MaxTurnAudio = 2
	// MaxVideoBytes is REQ-CTX-010's single-video size bound (32 MiB).
	MaxVideoBytes = 32 << 20
	// MaxTurnVideo is REQ-CTX-010's video count limit per turn.
	MaxTurnVideo = 1
	// MaxTurnMediaTotalBytes is REQ-CTX-010's combined binary media payload limit per turn (40 MiB).
	MaxTurnMediaTotalBytes = 40 << 20
)

// Media attachment validation errors (REQ-CTX-007, REQ-CTX-010).
var (
	ErrUnsupportedImage = errors.New("unsupported image attachment")
	ErrUnsupportedAudio = errors.New("unsupported audio attachment")
	ErrUnsupportedVideo = errors.New("unsupported video attachment")
)

// Kind is what an attachment refers to (API §4 Message, `attachments[].kind`).
type Kind string

// The attachment kinds.
const (
	KindFile  Kind = "file"
	KindDir   Kind = "dir"
	KindBlock Kind = "block"
	KindStdin Kind = "stdin"
	KindImage Kind = "image"
	KindAudio Kind = "audio"
	KindVideo Kind = "video"
)

// Ref is an attachment as a message names it: a path for a file or a directory, relative to
// the thread's cwd, or a block id.
type Ref struct {
	Kind Kind
	Ref  string
}

// Attachment is an attachment's content, ready for the prompt, and what `attachments_json`
// records of it.
type Attachment struct {
	Kind    Kind
	Ref     string
	Content string
	// Bytes is the attachment's whole size, read or not.
	Bytes int64
	// TruncatedBytes is how many of those bytes the prompt leaves out.
	TruncatedBytes int64
	// Binary is set when the content was not text and none of it is included.
	Binary bool
	// Unread is set when the client stopped reading before the end, as `umb ai` does past
	// 1 MiB of stdin: more followed, and no one counted it.
	Unread bool
	// MimeType and ImageData/MediaData are populated for KindImage, KindAudio, and KindVideo
	// attachments (REQ-CTX-007, REQ-CTX-010).
	MimeType  string
	ImageData []byte
	MediaData []byte
}

// SniffImageMIME validates raw image bytes via magic-byte inspection, accepting only
// image/png, image/jpeg, image/webp, and image/gif within MaxImageBytes and explicitly
// rejecting SVG and unsupported binaries (REQ-CTX-007).
func SniffImageMIME(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("%w: empty image data", ErrUnsupportedImage)
	}
	if len(data) > MaxImageBytes {
		return "", fmt.Errorf("%w: image exceeds %d MiB limit", ErrUnsupportedImage, MaxImageBytes>>20)
	}
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	if bytes.Contains(bytes.ToLower(head), []byte("<svg")) {
		return "", fmt.Errorf("%w: SVG images are not allowed", ErrUnsupportedImage)
	}
	mime := http.DetectContentType(head)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return mime, nil
	default:
		return "", fmt.Errorf("%w: unsupported MIME type %q (allowed: png, jpeg, webp, gif)", ErrUnsupportedImage, mime)
	}
}

// NewImageAttachment validates data via SniffImageMIME and builds a KindImage Attachment.
func NewImageAttachment(ref string, data []byte) (Attachment, error) {
	mime, err := SniffImageMIME(data)
	if err != nil {
		return Attachment{}, err
	}
	if ref == "" {
		ref = "image"
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	return Attachment{
		Kind:      KindImage,
		Ref:       ref,
		MimeType:  mime,
		ImageData: cp,
		MediaData: cp,
		Bytes:     int64(len(cp)),
	}, nil
}

// SniffAudioMIME validates raw audio bytes via magic-byte inspection, accepting WAV, MP3,
// OGG, FLAC, M4A/MP4 audio, and WebM audio within MaxAudioBytes (REQ-CTX-010).
func SniffAudioMIME(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("%w: empty audio data", ErrUnsupportedAudio)
	}
	if len(data) > MaxAudioBytes {
		return "", fmt.Errorf("%w: audio exceeds %d MiB limit", ErrUnsupportedAudio, MaxAudioBytes>>20)
	}
	switch {
	case len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE")):
		return "audio/wav", nil
	case len(data) >= 4 && bytes.Equal(data[0:4], []byte("OggS")):
		return "audio/ogg", nil
	case len(data) >= 4 && bytes.Equal(data[0:4], []byte("fLaC")):
		return "audio/flac", nil
	case len(data) >= 3 && bytes.Equal(data[0:3], []byte("ID3")):
		return "audio/mpeg", nil
	case len(data) >= 2 && data[0] == 0xFF && (data[1]&0xE0) == 0xE0:
		return "audio/mpeg", nil
	case len(data) >= 4 && bytes.Equal(data[0:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "audio/webm", nil
	case len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")):
		brand := string(data[8:12])
		switch brand {
		case "M4A ", "M4B ", "mp42", "isom", "dash", "mp41":
			return "audio/mp4", nil
		}
	}
	return "", fmt.Errorf("%w: unsupported audio format (allowed: wav, mp3, ogg, flac, m4a, webm)", ErrUnsupportedAudio)
}

// NewAudioAttachment validates data via SniffAudioMIME and builds a KindAudio Attachment (REQ-CTX-010).
func NewAudioAttachment(ref string, data []byte) (Attachment, error) {
	mime, err := SniffAudioMIME(data)
	if err != nil {
		return Attachment{}, err
	}
	if ref == "" {
		ref = "audio"
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	return Attachment{
		Kind:      KindAudio,
		Ref:       ref,
		MimeType:  mime,
		MediaData: cp,
		Bytes:     int64(len(cp)),
	}, nil
}

// SniffVideoMIME validates raw video bytes via magic-byte inspection, accepting MP4, WebM,
// and QuickTime MOV within MaxVideoBytes (REQ-CTX-010).
func SniffVideoMIME(data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("%w: empty video data", ErrUnsupportedVideo)
	}
	if len(data) > MaxVideoBytes {
		return "", fmt.Errorf("%w: video exceeds %d MiB limit", ErrUnsupportedVideo, MaxVideoBytes>>20)
	}
	switch {
	case len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")):
		brand := string(data[8:12])
		if brand == "qt  " {
			return "video/quicktime", nil
		}
		switch brand {
		case "isom", "iso2", "mp41", "mp42", "avc1", "M4V ", "dash", "msnv":
			return "video/mp4", nil
		}
	case len(data) >= 4 && bytes.Equal(data[0:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "video/webm", nil
	}
	return "", fmt.Errorf("%w: unsupported video format (allowed: mp4, webm, mov)", ErrUnsupportedVideo)
}

// NewVideoAttachment validates data via SniffVideoMIME and builds a KindVideo Attachment (REQ-CTX-010).
func NewVideoAttachment(ref string, data []byte) (Attachment, error) {
	mime, err := SniffVideoMIME(data)
	if err != nil {
		return Attachment{}, err
	}
	if ref == "" {
		ref = "video"
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	return Attachment{
		Kind:      KindVideo,
		Ref:       ref,
		MimeType:  mime,
		MediaData: cp,
		Bytes:     int64(len(cp)),
	}, nil
}

// NewStdinAttachment is what `umb ai` piped (REQ-CLI-001): capped like any attachment, and
// marked when the client stopped reading before the end.
func NewStdinAttachment(data []byte, unread bool) Attachment {
	a := NewAttachment(KindStdin, "stdin", data, int64(len(data)))
	a.Unread = unread
	return a
}

// NewAttachment builds an attachment from the first bytes of its content and its whole size,
// which may be larger than what was read. It keeps at most MaxAttachmentBytes, cut on a rune
// boundary, and counts the rest as omitted (REQ-CTX-005). Content with a NUL byte is binary
// and none of it is kept.
func NewAttachment(kind Kind, ref string, content []byte, total int64) Attachment {
	total = max(total, int64(len(content)))
	a := Attachment{Kind: kind, Ref: ref, Bytes: total}
	if bytes.IndexByte(content, 0) >= 0 {
		a.Binary = true
		a.TruncatedBytes = total
		return a
	}
	kept := cut(content, MaxAttachmentBytes)
	a.Content = string(kept)
	a.TruncatedBytes = total - int64(len(kept))
	return a
}

// cut returns at most limit bytes of b, never ending inside a UTF-8 sequence.
func cut(b []byte, limit int) []byte {
	if len(b) <= limit {
		return b
	}
	b = b[:limit]
	for i := 0; i < utf8.UTFMax && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size != 1 {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}

// Render is the attachment as the user message carries it.
func (a Attachment) Render() string {
	var s strings.Builder
	if a.Kind == KindImage || a.Kind == KindAudio || a.Kind == KindVideo {
		fmt.Fprintf(&s, "<attachment kind=%q ref=%q bytes=\"%d\" mime_type=%q>\n", a.Kind, a.Ref, a.Bytes, a.MimeType)
		switch a.Kind {
		case KindImage:
			s.WriteString("[image attached for multimodal vision model]\n")
		case KindAudio:
			s.WriteString("[audio attached for multimodal model]\n")
		case KindVideo:
			s.WriteString("[video attached for multimodal model]\n")
		}
		s.WriteString("</attachment>")
		return s.String()
	}
	fmt.Fprintf(&s, "<attachment kind=%q ref=%q bytes=\"%d\">\n", a.Kind, a.Ref, a.Bytes)
	switch {
	case a.Binary:
		fmt.Fprintf(&s, "[binary content: %d bytes omitted]\n", a.TruncatedBytes)
	default:
		s.WriteString(a.Content)
		if !strings.HasSuffix(a.Content, "\n") {
			s.WriteString("\n")
		}
		if a.TruncatedBytes > 0 {
			fmt.Fprintf(&s, "[truncated: %d bytes omitted]\n", a.TruncatedBytes)
		}
	}
	if a.Unread {
		fmt.Fprintf(&s, "[the client stopped reading stdin after %d bytes; the rest was never read]\n", a.Bytes)
	}
	s.WriteString("</attachment>")
	return s.String()
}
