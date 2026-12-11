package domain

import (
	"strconv"
	"strings"
	"unicode"
)

const (
	// MaxOSCStatusPayloadBytes bounds the raw payload accepted for OSC 7501 sequences so a
	// misbehaving process cannot force unbounded allocations (REQ-INT-007).
	MaxOSCStatusPayloadBytes = 1024
	// MaxOSCProgressPayloadBytes bounds the raw payload accepted for OSC 9;4 sequences (REQ-INT-008).
	MaxOSCProgressPayloadBytes = 64
	// MaxOSCMessageRunes matches integrations' message limit (REQ-INT-007).
	MaxOSCMessageRunes = 240
	// MaxOSCAgentRunes matches integrations' agent name limit (REQ-INT-007).
	MaxOSCAgentRunes = 80
)

// ProgramStatus is a parsed OSC 7501 Program Status Protocol report (REQ-INT-007, DD-035).
type ProgramStatus struct {
	State   string
	Message string
	Agent   string
	Clear   bool
}

// ProgressState is the normalized state of an OSC 9;4 progress bar sequence (REQ-INT-008, DD-035).
type ProgressState string

// Supported OSC 9;4 progress states normalized for the daemon wire schema (REQ-INT-008).
const (
	ProgressNone          ProgressState = "none"
	ProgressNormal        ProgressState = "normal"
	ProgressError         ProgressState = "error"
	ProgressIndeterminate ProgressState = "indeterminate"
	ProgressPaused        ProgressState = "paused"
)

// Progress is a parsed OSC 9;4 progress bar report (REQ-INT-008, DD-035).
type Progress struct {
	State   ProgressState
	Percent int
}

// ParseOSC7501 parses the payload after `7501;` from an OSC 7501 sequence (REQ-INT-007).
//
// It accepts both semicolon-separated `key=value` pairs (`state=working;message=...;agent=...`)
// and bare state tokens (`working`, `blocked`, `done`, `idle`, `error`, `clear`, `none`).
// Malformed or oversized payloads return ok=false so the caller safely ignores them.
func ParseOSC7501(rest string) (ProgramStatus, bool) {
	if len(rest) > MaxOSCStatusPayloadBytes {
		return ProgramStatus{}, false
	}
	trimmed := strings.TrimSpace(rest)
	if trimmed == "" {
		return ProgramStatus{Clear: true}, true
	}

	var out ProgramStatus
	if !strings.Contains(trimmed, "=") && !strings.Contains(trimmed, ";") {
		return normalizeOSC7501State(out, trimmed)
	}

	var rawState string
	for part := range strings.SplitSeq(trimmed, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, val, ok := strings.Cut(part, "=")
		if !ok {
			if rawState == "" {
				rawState = part
			}
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "state", "status":
			rawState = strings.TrimSpace(val)
		case "message", "msg", "text":
			out.Message = sanitizeOSCText(val, MaxOSCMessageRunes)
		case "agent", "program", "app":
			out.Agent = sanitizeOSCText(val, MaxOSCAgentRunes)
		}
	}
	return normalizeOSC7501State(out, rawState)
}

func normalizeOSC7501State(out ProgramStatus, rawState string) (ProgramStatus, bool) {
	switch strings.ToLower(strings.TrimSpace(rawState)) {
	case "idle", "working", "blocked", "done", "error":
		out.State = strings.ToLower(strings.TrimSpace(rawState))
		return out, true
	case "clear", "none":
		return ProgramStatus{Clear: true}, true
	default:
		return ProgramStatus{}, false
	}
}

// ParseOSC94 parses the payload after `9;4;` from an OSC 9;4 progress sequence (REQ-INT-008).
func ParseOSC94(rest string) (Progress, bool) {
	if rest == "" || len(rest) > MaxOSCProgressPayloadBytes {
		return Progress{}, false
	}
	stStr, tail, hasTail := strings.Cut(rest, ";")
	var pctStr string
	if hasTail {
		pctStr, _, _ = strings.Cut(tail, ";")
	}

	var state ProgressState
	switch strings.TrimSpace(stStr) {
	case "0":
		return Progress{State: ProgressNone, Percent: 0}, true
	case "1":
		state = ProgressNormal
	case "2":
		state = ProgressError
	case "3":
		return Progress{State: ProgressIndeterminate, Percent: 0}, true
	case "4":
		state = ProgressPaused
	default:
		return Progress{}, false
	}

	pct := 0
	if trimmedPct := strings.TrimSpace(pctStr); trimmedPct != "" {
		v, err := strconv.Atoi(trimmedPct)
		if err != nil {
			return Progress{}, false
		}
		if v < 0 {
			v = 0
		} else if v > 100 {
			v = 100
		}
		pct = v
	}
	return Progress{State: state, Percent: pct}, true
}

func sanitizeOSCText(s string, maxRunes int) string {
	var b strings.Builder
	b.Grow(min(len(s), maxRunes))
	count := 0
	for _, r := range s {
		if count >= maxRunes {
			break
		}
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
			count++
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			continue
		default:
			b.WriteRune(r)
			count++
		}
	}
	return strings.TrimSpace(b.String())
}
