package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// ANSI 24-bit TrueColor escape constants matching the Umbral brand palette
// (threshold indigo #1E1A52 / #2B2670 / #5A53B8 and warm gold #FFC65A).
const (
	sgrReset = "\x1b[0m"
	sgrBold  = "\x1b[1m"
	sgrDim   = "\x1b[2m"

	fgWhite  = "\x1b[38;2;248;250;252m"
	fgText   = "\x1b[38;2;226;232;240m"
	fgMuted  = "\x1b[38;2;148;163;184m"
	fgGold   = "\x1b[38;2;255;198;90m"
	fgIndigo = "\x1b[38;2;129;140;248m"
	fgArch   = "\x1b[38;2;90;83;184m"
	fgCyan   = "\x1b[38;2;56;189;248m"
	fgGreen  = "\x1b[38;2;74;222;128m"
	fgRed    = "\x1b[38;2;248;113;113m"
	fgAmber  = "\x1b[38;2;251;191;36m"
	fgDark   = "\x1b[38;2;15;23;42m"
	fgDiv    = "\x1b[38;2;71;85;105m"

	bgBar      = "\x1b[48;2;30;26;82m"  // #1E1A52 deep Umbral indigo
	bgTabAct   = "\x1b[48;2;90;83;184m" // #5A53B8 active tab pill
	bgPanelHdr = "\x1b[48;2;43;38;112m" // #2B2670 panel header / selection
	bgStatus   = "\x1b[48;2;24;24;37m"  // #181825 dark status bar
	bgBadgeSh  = "\x1b[48;2;59;130;246m"
	bgBadgeAg  = "\x1b[48;2;124;58;237m"
	bgBadgeApr = "\x1b[48;2;245;158;11m"
	bgBadgeHld = "\x1b[48;2;220;38;38m"
	bgBadgeNtf = "\x1b[48;2;8;145;178m"
)

// welcomeBannerHeight is the vertical footprint of the startup Umbral logo banner.
const welcomeBannerHeight = 6

func detectHostOS() string {
	arch := runtime.GOOS + "/" + runtime.GOARCH
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile("/etc/os-release"); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "PRETTY_NAME=") {
					name := strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"'`)
					if name != "" {
						return name + " (" + arch + ")"
					}
				}
			}
		}
	}
	return arch
}

func (m *Model) hostOSLabel() string {
	if m.hostOS != "" {
		return m.hostOS
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

func (m *Model) activeModelLabel() string {
	if m.selectedModel != "" {
		return oneLine(m.selectedModel)
	}
	return "auto (models.toml)"
}

func (m *Model) welcomeHeight() int {
	if !m.showWelcome || m.height < 16 || m.width < 56 {
		return 0
	}
	return welcomeBannerHeight
}

func (m *Model) bodyHeight() int {
	h := m.height - 2 - m.welcomeHeight()
	if h < 1 {
		return 1
	}
	return h
}

func (m *Model) windowTitle() string {
	if p := m.focusedPane(); p != nil && p.cwd != "" {
		return "Umbral Code — " + oneLine(p.cwd)
	}
	return "Umbral Code"
}

func tabDirLabel(t *tab) string {
	if t == nil || len(t.panes) == 0 {
		return ""
	}
	idx := t.focused
	if idx < 0 || idx >= len(t.panes) {
		idx = 0
	}
	cwd := oneLine(t.panes[idx].cwd)
	if cwd == "" {
		return ""
	}
	base := filepath.Base(cwd)
	if base == "." || base == "/" || base == "" {
		return cwd
	}
	return base
}

func tabOSCBadge(t *tab) string {
	if t == nil || len(t.panes) == 0 {
		return ""
	}
	var statusIcon, progressTag string
	for _, p := range t.panes {
		if statusIcon == "" || p.attentionState == stateBlocked {
			switch p.attentionState {
			case stateBlocked:
				statusIcon = "⚠"
			case stateWorking:
				if statusIcon != "⚠" {
					statusIcon = "●"
				}
			case stateDone:
				if statusIcon == "" {
					statusIcon = "✓"
				}
			}
		}
		if progressTag == "" && p.progressState != "" && p.progressState != progressStateOff {
			switch p.progressState {
			case "normal":
				progressTag = fmt.Sprintf("%d%%", p.progressPercent)
			case "error":
				progressTag = fmt.Sprintf("!%d%%", p.progressPercent)
			case "indeterminate":
				progressTag = "⏳"
			case "paused":
				progressTag = fmt.Sprintf("⏸%d%%", p.progressPercent)
			}
		}
	}
	switch {
	case statusIcon != "" && progressTag != "":
		return statusIcon + " " + progressTag
	case statusIcon != "":
		return statusIcon
	default:
		return progressTag
	}
}

// renderStyledTabBar renders the full-width top chrome with the Umbral brand mark, styled
// tab pills showing each tab's directory, and live connection/panel indicators.
func (m *Model) renderStyledTabBar() string {
	width := max(m.width, 20)
	var left strings.Builder
	left.WriteString(bgBar + sgrBold + fgGold + " >_ " + fgWhite + "umbral" + sgrReset + bgBar + fgMuted + " │ " + sgrReset)

	if len(m.tabs) == 0 {
		left.WriteString(bgBar + fgMuted + "no sessions" + sgrReset)
	} else {
		for i, t := range m.tabs {
			if i > 0 {
				left.WriteString(bgBar + " " + sgrReset)
			}
			dir := tabDirLabel(t)
			label := fmt.Sprintf("[%d]", i+1)
			if dir != "" {
				label = fmt.Sprintf("[%d] %s", i+1, truncate(dir, 18))
			}
			if osc := tabOSCBadge(t); osc != "" {
				label += " " + osc
			}
			if i == m.current {
				left.WriteString(bgTabAct + sgrBold + fgWhite + " " + label + " " + sgrReset)
			} else {
				left.WriteString(bgBar + fgMuted + " " + label + " " + sgrReset)
			}
		}
	}

	var right strings.Builder
	if m.selectedModel != "" {
		right.WriteString(bgBar + fgGold + truncate(oneLine(m.selectedModel), 28) + " " + sgrReset + bgBar + fgMuted + "│ " + sgrReset)
	}
	if t := m.focusedTab(); t != nil && len(t.panes) > 1 {
		right.WriteString(bgBar + fgIndigo + fmt.Sprintf("split:%d/%d ", t.focused+1, len(t.panes)) + sgrReset)
	}
	if m.showBlocks {
		right.WriteString(bgBar + fgCyan + "blocks " + sgrReset)
	}
	if m.agent.open {
		right.WriteString(bgBar + fgGold + "agent " + sgrReset)
	}
	if badge := m.recordingBadgeText(); badge != "" {
		right.WriteString(bgBar + sgrBold + fgRed + badge + " " + sgrReset)
	}
	if m.disconnected {
		right.WriteString(bgBar + sgrBold + fgRed + "○ disconnected " + sgrReset)
	} else {
		right.WriteString(bgBar + fgGreen + "● live " + sgrReset)
	}

	leftStr := left.String()
	rightStr := right.String()
	lw := ansi.StringWidth(leftStr)
	rw := ansi.StringWidth(rightStr)

	if lw+rw >= width {
		avail := max(width-rw, 0)
		return fitCellWidth(leftStr, avail, bgBar) + fitCellWidth(rightStr, width-avail, bgBar)
	}
	gap := width - lw - rw
	return leftStr + bgBar + strings.Repeat(" ", gap) + sgrReset + rightStr
}

// renderWelcomeBanner draws the startup Umbral threshold arch card (Claude Code / agy style).
// Auto-dismisses when the user sends their first command or opens a split/panel.
func (m *Model) renderWelcomeBanner() []string {
	width := max(m.width, 56)
	inner := width - 2
	cwd := "~"
	if p := m.focusedPane(); p != nil && p.cwd != "" {
		cwd = oneLine(p.cwd)
	}

	border := func(s string) string { return fgArch + s + sgrReset }
	top := border("╭" + strings.Repeat("─", inner) + "╮")
	bot := border("╰" + strings.Repeat("─", inner) + "╯")

	row := func(art, info string) string {
		content := " " + art + "   " + info
		return border("│") + fitCellWidth(content, inner, "") + border("│")
	}

	r1 := row(
		fgArch+" ╭───╮ "+sgrReset,
		sgrBold+fgWhite+"Umbral Code"+sgrReset+fgMuted+" · local-first agentic terminal · "+sgrReset+fgIndigo+m.hostOSLabel()+sgrReset,
	)
	r2 := row(
		fgArch+" │"+fgGold+sgrBold+" >_"+sgrReset+fgArch+"│ "+sgrReset,
		fgMuted+"cwd: "+sgrReset+fgCyan+cwd+sgrReset,
	)
	prov, mdl := splitProviderModel(m.selectedModel)
	modelDesc := fgGold + m.activeModelLabel() + sgrReset
	if prov != "" && mdl != "" {
		modelDesc = fgIndigo + prov + sgrReset + fgMuted + " / " + sgrReset + sgrBold + fgGold + mdl + sgrReset
	}
	r3 := row(
		fgIndigo+"━┻━━━┻━"+sgrReset,
		fgMuted+"model: "+sgrReset+modelDesc+fgMuted+"  ("+sgrReset+fgGold+"alt+m"+sgrReset+fgMuted+" switch · "+sgrReset+fgGold+"alt+p"+sgrReset+fgMuted+" providers)"+sgrReset,
	)
	r4 := row(
		"       ",
		fgGold+"f2/ctrl+space"+sgrReset+fgMuted+" agent · "+
			fgGold+"alt+m"+sgrReset+fgMuted+" models · "+
			fgGold+"alt+e"+sgrReset+fgMuted+" mcp/skills · "+
			fgGold+"alt+p"+sgrReset+fgMuted+" providers · "+
			fgGold+"alt+t"+sgrReset+fgMuted+" traces · "+
			fgGold+"ctrl+b"+sgrReset+fgMuted+" blocks"+sgrReset,
	)
	return []string{top, r1, r2, r3, r4, bot}
}

// renderStyledStatusBar wraps the already-sanitized renderStatus() text inside a styled
// full-width footer bar with a semantic mode badge.
func (m *Model) renderStyledStatusBar() string {
	width := max(m.width, 20)
	text := m.renderStatus() // guaranteed sanitized (T-HRD-38)

	var badge string
	switch {
	case m.status != "":
		badge = bgBadgeNtf + sgrBold + fgWhite + " NOTICE " + sgrReset
	case m.held != nil:
		badge = bgBadgeHld + sgrBold + fgWhite + " HELD " + sgrReset
	case len(m.agent.approvals) > 0:
		badge = bgBadgeApr + sgrBold + fgDark + " APPROVAL " + sgrReset
	case m.agent.mode:
		badge = bgBadgeAg + sgrBold + fgWhite + " AGENT " + sgrReset
	default:
		badge = bgBadgeSh + sgrBold + fgWhite + " SHELL " + sgrReset
	}

	bw := ansi.StringWidth(badge)
	restW := max(width-bw, 0)
	body := bgStatus + fgText + " " + text + sgrReset
	return badge + fitCellWidth(body, restW, bgStatus)
}

// styleBlockRows adds visual hierarchy to the already-sanitized rows from renderBlockList().
func styleBlockRows(rows []string, width int) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		switch {
		case i == 0:
			out[i] = fitCellWidth(bgPanelHdr+sgrBold+fgIndigo+" "+r+sgrReset, width, bgPanelHdr)
		case strings.HasPrefix(r, "> "):
			out[i] = fitCellWidth(bgPanelHdr+sgrBold+fgGold+r+sgrReset, width, bgPanelHdr)
		default:
			styled := r
			// Highlight exit code column (chars 2..5) without altering the text.
			if len(r) >= 6 {
				code := strings.TrimSpace(r[2:5])
				switch {
				case code == "0":
					styled = r[:2] + fgGreen + r[2:5] + sgrReset + fgText + r[5:] + sgrReset
				case code != "" && code != "·":
					styled = r[:2] + fgRed + r[2:5] + sgrReset + fgText + r[5:] + sgrReset
				default:
					styled = fgMuted + r + sgrReset
				}
			}
			out[i] = fitCellWidth(styled, width, "")
		}
	}
	return out
}

// styleAgentRows applies subtle semantic ANSI styling to the rendered agent panel rows while
// keeping every plain-text substring intact for readability and existing tests.
func styleAgentRows(rows []string, width int) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		switch {
		case i == 0 && strings.HasPrefix(r, "agent · "):
			accent := fgGreen
			switch {
			case strings.Contains(r, "waiting for you"):
				accent = fgAmber
			case strings.Contains(r, "thinking"), strings.Contains(r, "working"):
				accent = fgCyan
			}
			out[i] = fitCellWidth(bgPanelHdr+sgrBold+accent+r+sgrReset, width, bgPanelHdr)
		case strings.HasPrefix(r, "───"):
			out[i] = fitCellWidth(fgArch+r+sgrReset, width, "")
		case strings.HasPrefix(r, "you: "):
			out[i] = fitCellWidth(sgrBold+fgCyan+"you: "+sgrReset+fgWhite+r[len("you: "):]+sgrReset, width, "")
		case strings.HasPrefix(r, "⚙ "):
			out[i] = fitCellWidth(fgAmber+r+sgrReset, width, "")
		case strings.HasPrefix(r, "approve "):
			out[i] = fitCellWidth(sgrBold+fgAmber+r+sgrReset, width, "")
		case strings.HasPrefix(r, "> "):
			out[i] = fitCellWidth(sgrBold+fgGold+"> "+sgrReset+fgWhite+r[2:]+sgrReset, width, "")
		case strings.HasPrefix(r, "+") && !strings.HasPrefix(r, "+++"):
			out[i] = fitCellWidth(fgGreen+r+sgrReset, width, "")
		case strings.HasPrefix(r, "-") && !strings.HasPrefix(r, "---"):
			out[i] = fitCellWidth(fgRed+r+sgrReset, width, "")
		case strings.HasPrefix(r, "plan:"):
			out[i] = fitCellWidth(sgrBold+fgIndigo+r+sgrReset, width, "")
		case strings.HasPrefix(r, "  [x] "):
			out[i] = fitCellWidth(fgGreen+r+sgrReset, width, "")
		case strings.HasPrefix(r, "  [~] "):
			out[i] = fitCellWidth(fgAmber+r+sgrReset, width, "")
		case strings.HasPrefix(r, "— "):
			out[i] = fitCellWidth(fgMuted+r+sgrReset, width, "")
		default:
			out[i] = r
		}
	}
	return out
}

// agentEmptyArt returns a compact Umbral arch logo card shown inside an empty agent panel.
func agentEmptyArt(width int, model, hostOS string) []string {
	if width < 24 {
		return nil
	}
	if model == "" {
		model = "auto (models.toml)"
	}
	return []string{
		"",
		fgArch + "  ╭───╮  " + sgrBold + fgWhite + "Umbral Code Agent" + sgrReset,
		fgArch + "  │" + fgGold + sgrBold + " >_" + sgrReset + fgArch + "│  " + fgGold + truncate(oneLine(model), max(width-11, 8)) + sgrReset,
		fgIndigo + " ━┻━━━┻━ " + fgMuted + truncate(oneLine(hostOS), max(width-11, 8)) + sgrReset,
		"         " + fgCyan + "alt+m models · alt+p providers · alt+t traces" + sgrReset,
	}
}

// fitCellWidth truncates or right-pads s (which may contain ANSI escapes and wide emojis)
// to exactly width terminal cells, appending SGR reset so colors never bleed across columns.
func fitCellWidth(s string, width int, padBg string) string {
	if width <= 0 {
		return ""
	}
	w := ansi.StringWidth(s)
	if w > width {
		s = ansi.Truncate(s, width, "") + sgrReset
		w = ansi.StringWidth(s)
	}
	if w < width {
		pad := strings.Repeat(" ", width-w)
		if padBg != "" {
			s += padBg + pad + sgrReset
		} else {
			s += pad
		}
	}
	return s
}

// joinStyledColumns places rendered columns side by side with exact visual widths and crisp
// 1-column vertical dividers (`│`), safe against ANSI SGR codes and wide characters.
func joinStyledColumns(columns [][]string, widths []int, height, focusCol int) string {
	if height < 1 {
		height = 1
	}
	var b strings.Builder
	for row := range height {
		for i, col := range columns {
			if i > 0 {
				divColor := fgDiv
				if i == focusCol || i-1 == focusCol {
					divColor = fgIndigo
				}
				b.WriteString(divColor + "│" + sgrReset)
			}
			line := ""
			if row < len(col) {
				line = col[row]
			}
			w := 0
			if i < len(widths) {
				w = widths[i]
			}
			if i < len(columns)-1 {
				b.WriteString(fitCellWidth(line, w, ""))
			} else if w > 0 && ansi.StringWidth(line) > w {
				b.WriteString(ansi.Truncate(line, w, "") + sgrReset)
			} else {
				b.WriteString(line)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}
