package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	keyAltR           = "alt+r"
	recStateRecording = "recording"
	recStatePaused    = "paused"
)

type recordingUpdatedMsg struct {
	rec ports.Recording
	err error
}

// RecordingActive reports whether a session recording is currently active or paused (REQ-REC-004).
func (m *Model) RecordingActive() bool {
	return m.activeRecID != "" && (m.activeRecState == recStateRecording || m.activeRecState == recStatePaused)
}

// ActiveRecordingID returns the active recording's ID, or "" if idle.
func (m *Model) ActiveRecordingID() string { return m.activeRecID }

func (m *Model) toggleRecordingCmd() tea.Cmd {
	if m.RecordingActive() {
		return m.stopRecordingCmd(m.activeRecID)
	}
	return m.startRecordingCmd("")
}

func (m *Model) startRecordingCmd(title string) tea.Cmd {
	mgr, ok := m.daemon.(ports.RecordingManager)
	if !ok {
		m.status = "session recording is not supported by this daemon"
		return nil
	}
	var sessionID string
	if p := m.focusedPane(); p != nil {
		sessionID = p.sessionID
	}
	threadID := m.agent.threadID
	wsID := m.agent.workspace
	if title == "" {
		title = "TUI session " + time.Now().Format("2006-01-02 15:04")
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		rec, err := mgr.RecordingStart(ctx, sessionID, threadID, wsID, title)
		return recordingUpdatedMsg{rec: rec, err: err}
	}
}

func (m *Model) stopRecordingCmd(id string) tea.Cmd {
	mgr, ok := m.daemon.(ports.RecordingManager)
	if !ok {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		rec, err := mgr.RecordingStop(ctx, id)
		return recordingUpdatedMsg{rec: rec, err: err}
	}
}

func (m *Model) pauseOrResumeRecordingCmd(pause bool) tea.Cmd {
	mgr, ok := m.daemon.(ports.RecordingManager)
	if !ok || m.activeRecID == "" {
		return nil
	}
	id := m.activeRecID
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		var (
			rec ports.Recording
			err error
		)
		if pause {
			rec, err = mgr.RecordingPause(ctx, id)
		} else {
			rec, err = mgr.RecordingResume(ctx, id)
		}
		return recordingUpdatedMsg{rec: rec, err: err}
	}
}

func (m *Model) recordingUpdated(msg recordingUpdatedMsg) {
	if msg.err != nil {
		m.status = "record: " + oneLine(msg.err.Error())
		return
	}
	switch msg.rec.State {
	case recStateRecording, recStatePaused:
		m.activeRecID = msg.rec.ID
		m.activeRecState = msg.rec.State
		m.status = fmt.Sprintf("recording %s (%s)", oneLine(msg.rec.ID), oneLine(msg.rec.State))
	default:
		m.activeRecID = ""
		m.activeRecState = ""
		m.status = fmt.Sprintf("recording stopped: %s (%.1fs, %d redactions)",
			oneLine(msg.rec.ID), float64(msg.rec.DurationMS)/1000.0, msg.rec.RedactionCount)
	}
}

func (m *Model) handleRecordSlashCommand(rest string) tea.Cmd {
	fields := strings.Fields(rest)
	action := "toggle"
	if len(fields) > 0 {
		action = strings.ToLower(fields[0])
	}
	switch action {
	case "toggle":
		return m.toggleRecordingCmd()
	case "start":
		title := ""
		if len(fields) > 1 {
			title = strings.Join(fields[1:], " ")
		}
		return m.startRecordingCmd(title)
	case "stop":
		if m.activeRecID == "" {
			m.status = "no active recording"
			return nil
		}
		return m.stopRecordingCmd(m.activeRecID)
	case "pause":
		return m.pauseOrResumeRecordingCmd(true)
	case "resume":
		return m.pauseOrResumeRecordingCmd(false)
	case "status":
		if m.RecordingActive() {
			m.status = fmt.Sprintf("recording active: %s (%s)", m.activeRecID, m.activeRecState)
		} else {
			m.status = "no active recording (press alt+r or /record start)"
		}
		return nil
	default:
		m.status = "usage: /record [start [title]|stop|pause|resume|status]"
		return nil
	}
}

func (m *Model) recordingBadgeText() string {
	if !m.RecordingActive() {
		return ""
	}
	if m.activeRecState == recStatePaused {
		return "‖ REC"
	}
	return "● REC"
}
