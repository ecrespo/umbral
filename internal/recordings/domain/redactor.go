package domain

import (
	"regexp"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// DefaultOverlapBytes holds trailing bytes between PTY chunks so a secret split
// across two 32 KiB reads is still matched and redacted before hitting disk (REQ-REC-002).
const DefaultOverlapBytes = 512

// ansiSGRRe matches ANSI CSI SGR color/style escapes (`\x1b[...m`) that can appear
// inside colored terminal output and split a secret token.
var ansiSGRRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// RedactFunc scrubs secrets from text and returns the redacted text plus the number of matches.
type RedactFunc func(string) (string, int)

// DefaultRedactFunc adapts security/domain.Redact as a RedactFunc.
func DefaultRedactFunc(text string) (string, int) {
	r := secdomain.Redact(text)
	total := 0
	for _, n := range r.Counts {
		total += n
	}
	return r.Text, total
}

// StreamRedactor buffers a small sliding overlap across PTY chunks so secrets
// split at chunk boundaries or wrapped in ANSI SGR color codes are scrubbed
// before being written to `.cast` (REQ-REC-002).
type StreamRedactor struct {
	redact  RedactFunc
	overlap int
	tail    string
}

// NewStreamRedactor creates a StreamRedactor using redact (DefaultRedactFunc if nil).
func NewStreamRedactor(redact RedactFunc, overlap int) *StreamRedactor {
	if redact == nil {
		redact = DefaultRedactFunc
	}
	if overlap <= 0 {
		overlap = DefaultOverlapBytes
	}
	return &StreamRedactor{redact: redact, overlap: overlap}
}

// Push feeds a new chunk and returns the safe redacted prefix that can be emitted now.
func (s *StreamRedactor) Push(chunk string) (string, int) {
	if chunk == "" {
		return "", 0
	}
	combined := s.tail + chunk
	scrubbed, count := s.scrubANSIAware(combined)
	if len(scrubbed) <= s.overlap {
		s.tail = scrubbed
		return "", count
	}
	cut := len(scrubbed) - s.overlap
	// Avoid splitting an ANSI escape sequence or multi-byte UTF-8 rune at cut.
	for cut > 0 && (scrubbed[cut]&0xc0) == 0x80 {
		cut--
	}
	if idx := strings.LastIndexByte(scrubbed[:cut], '\x1b'); idx >= 0 && cut-idx < 16 {
		cut = idx
	}
	emit := scrubbed[:cut]
	s.tail = scrubbed[cut:]
	return emit, count
}

// Flush drains any remaining buffered tail bytes at pause or stop.
func (s *StreamRedactor) Flush() (string, int) {
	if s.tail == "" {
		return "", 0
	}
	scrubbed, count := s.scrubANSIAware(s.tail)
	s.tail = ""
	return scrubbed, count
}

// scrubANSIAware runs the redactor on raw text, and if stripping ANSI SGR sequences
// reveals an additional secret that was broken up by color codes, returns the
// scrubbed plain version so no secret leaks through colored output.
func (s *StreamRedactor) scrubANSIAware(raw string) (string, int) {
	out, count := s.redact(raw)
	if !strings.Contains(out, "\x1b[") {
		return out, count
	}
	stripped := ansiSGRRe.ReplaceAllString(out, "")
	if stripped == out {
		return out, count
	}
	plainOut, plainCount := s.redact(stripped)
	if plainCount > 0 {
		return plainOut, count + plainCount
	}
	return out, count
}
