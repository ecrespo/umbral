package fyneapp

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

// InspectorSnapshot is the read-only diagnostic snapshot rendered by the Desktop Terminal &
// Protocol Inspector modal (REQ-DSK-016, DD-036).
type InspectorSnapshot struct {
	PaneID          string
	SessionID       string
	CWD             string
	AttentionState  string
	StateSource     string
	ProgressState   string
	ProgressPercent int
	ListeningPorts  []int
	ScreenCols      int
	ScreenRows      int
	ActiveForwards  []desktop.SSHForwardView
	DaemonVersion   string
	DaemonStatus    string
}

type systemStatusInspect struct {
	DaemonVersion string `json:"daemon_version"`
	Status        string `json:"status"`
}

// InspectFocusedPane builds a read-only Terminal & Protocol Inspector snapshot for the
// focused pane, active SSH forwards, and daemon health (REQ-DSK-016).
func (s *Shell) InspectFocusedPane() InspectorSnapshot {
	snap := InspectorSnapshot{
		AttentionState: stateUnknown,
		ProgressState:  "none",
		DaemonStatus:   stateUnknown,
	}
	if s.workspace != nil {
		wsSnap := s.workspace.Snapshot()
		focusedID := s.workspace.FocusedPaneID()
		snap.PaneID = focusedID
		for _, p := range wsSnap.Panes {
			if p.ID == focusedID {
				snap.SessionID = p.SessionID
				snap.CWD = p.CWD
				if p.AttentionState != "" {
					snap.AttentionState = p.AttentionState
				}
				snap.StateSource = p.StateSource
				if p.ProgressState != "" {
					snap.ProgressState = p.ProgressState
				}
				if p.ProgressPercent != nil {
					snap.ProgressPercent = *p.ProgressPercent
				}
				snap.ListeningPorts = append([]int(nil), p.ListeningPorts...)
				break
			}
		}
		if snap.SessionID != "" {
			if term := s.workspace.Terminal(snap.SessionID); term != nil {
				term.mu.RLock()
				snap.ScreenCols = term.lastCols
				snap.ScreenRows = term.lastRows
				if snap.ScreenRows == 0 {
					snap.ScreenRows = len(term.frame.Rows)
				}
				term.mu.RUnlock()
			}
		}
	}
	if s.recBridge != nil {
		if fwds, err := s.recBridge.SSHForwardList(""); err == nil {
			snap.ActiveForwards = fwds
		}
		var st systemStatusInspect
		if err := callJSON(s.recBridge, "system.status", map[string]any{}, &st); err == nil {
			snap.DaemonVersion = st.DaemonVersion
			if st.Status != "" {
				snap.DaemonStatus = st.Status
			} else {
				snap.DaemonStatus = "ok"
			}
		}
	}
	return snap
}

// FormatInspectorSummary renders an InspectorSnapshot as clean read-only text (REQ-DSK-016).
func FormatInspectorSummary(in InspectorSnapshot) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Pane:             %s\n", fallbackDash(in.PaneID))
	fmt.Fprintf(&b, "Session:          %s\n", fallbackDash(in.SessionID))
	fmt.Fprintf(&b, "CWD:              %s\n", fallbackDash(SanitizeLine(in.CWD, 120)))
	fmt.Fprintf(&b, "VT Frame Size:    %dx%d\n", in.ScreenCols, in.ScreenRows)
	fmt.Fprintf(&b, "OSC 7501 State:   %s (source: %s)\n", fallbackDash(in.AttentionState), fallbackDash(in.StateSource))
	fmt.Fprintf(&b, "OSC 9;4 Progress: %s (%d%%)\n", fallbackDash(in.ProgressState), in.ProgressPercent)
	if len(in.ListeningPorts) == 0 {
		b.WriteString("Listening Ports:  none\n")
	} else {
		parts := make([]string, 0, len(in.ListeningPorts))
		for _, p := range in.ListeningPorts {
			parts = append(parts, fmt.Sprintf(":%d", p))
		}
		fmt.Fprintf(&b, "Listening Ports:  %s\n", strings.Join(parts, ", "))
	}
	if len(in.ActiveForwards) == 0 {
		b.WriteString("SSH Forwards:     none\n")
	} else {
		b.WriteString("SSH Forwards:\n")
		for _, f := range in.ActiveForwards {
			fmt.Fprintf(&b, "  - %s: %s -> %s (%s:%d) [%s]\n",
				f.ID, f.LocalAddr, f.Host, f.RemoteHost, f.RemotePort, f.State)
		}
	}
	fmt.Fprintf(&b, "Daemon Health:    %s (version: %s)\n", fallbackDash(in.DaemonStatus), fallbackDash(in.DaemonVersion))
	return b.String()
}

// ShowTerminalInspector displays the read-only Terminal & Protocol Inspector modal (REQ-DSK-016).
func (s *Shell) ShowTerminalInspector() {
	if s.window == nil {
		return
	}
	snap := s.InspectFocusedPane()
	lbl := widget.NewLabel(FormatInspectorSummary(snap))
	lbl.Wrapping = fyne.TextWrapWord
	scroll := container.NewVScroll(lbl)
	scroll.SetMinSize(fyne.NewSize(520, 280))
	d := dialog.NewCustom("Terminal & Protocol Inspector", "Close", scroll, s.window)
	d.Resize(fyne.NewSize(580, 360))
	d.Show()
}

func fallbackDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
