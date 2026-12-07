package domain

import (
	"encoding/json"
	"fmt"
	"math"
)

// AsciicastHeader is the JSON header line of an asciicast v2 `.cast` file (REQ-REC-001, Art. 8).
type AsciicastHeader struct {
	Version   int               `json:"version"`
	Width     int               `json:"width"`
	Height    int               `json:"height"`
	Timestamp int64             `json:"timestamp"`
	Title     string            `json:"title,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
}

// EncodeCastHeader encodes an asciicast v2 header followed by a newline.
func EncodeCastHeader(cols, rows int, startedAtMs int64, title string) ([]byte, error) {
	hdr := AsciicastHeader{
		Version:   2,
		Width:     cols,
		Height:    rows,
		Timestamp: startedAtMs / 1000,
		Title:     title,
		Env:       map[string]string{"TERM": "xterm-256color"},
	}
	b, err := json.Marshal(hdr)
	if err != nil {
		return nil, fmt.Errorf("recordings: encode cast header: %w", err)
	}
	return append(b, '\n'), nil
}

// EncodeCastEvent encodes one asciicast v2 event tuple `[delta_sec, code, data]\n`.
// code is "o" (output), "r" (resize "CxR"), or "m" (marker).
func EncodeCastEvent(deltaSec float64, code, data string) ([]byte, error) {
	if deltaSec < 0 || math.IsNaN(deltaSec) || math.IsInf(deltaSec, 0) {
		deltaSec = 0
	}
	rounded := math.Round(deltaSec*1_000_000) / 1_000_000
	b, err := json.Marshal([]any{rounded, code, data})
	if err != nil {
		return nil, fmt.Errorf("recordings: encode cast event: %w", err)
	}
	return append(b, '\n'), nil
}

// EncodeAgentEvent encodes one AgentEvent as a single JSONL line.
func EncodeAgentEvent(ev AgentEvent) ([]byte, error) {
	if ev.T < 0 || math.IsNaN(ev.T) || math.IsInf(ev.T, 0) {
		ev.T = 0
	}
	ev.T = math.Round(ev.T*1_000_000) / 1_000_000
	b, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("recordings: encode agent event: %w", err)
	}
	return append(b, '\n'), nil
}
