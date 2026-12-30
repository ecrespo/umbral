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
	bgBadgeSt  = "\x1b[48;2;14;116;144m"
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

// headerHeight returns how many rows are permanently anchored at the top of the terminal.
// Rich chrome uses a compact 2-line persistent header (brand + mode tabs on row 0; shell
// tabs + CWD + live indicators on row 1) when height allows, and plain mode uses 1 line.
func (m *Model) headerHeight() int {
	if m.richChrome && m.height >= 8 {
		return 2
	}
	return 1
}

// welcomeHeight returns the vertical footprint of the startup Umbral Code logo card
// (6 rows while m.showWelcome is true and the window is tall/wide enough).
func (m *Model) welcomeHeight() int {
	if !m.showWelcome || m.height < 18 || m.width < 56 {
		return 0
	}
	return welcomeBannerHeight
}

func (m *Model) bodyHeight() int {
	h := m.height - m.headerHeight() - m.welcomeHeight() - 1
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
			case statusError:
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

// renderStyledHeader renders the permanent fixed top chrome (1 or 2 rows depending on
// height): row 0 shows the Umbral Code brand, clickable mode pills ([SHELL] [AGENT] [SETUP]),
// active model, approval alert, and connection state; row 1 shows clickable shell tabs,
// active working directory, and scroll/split/recording badges (REQ-TUI-014).
func (m *Model) renderStyledHeader() string {
	row0 := m.renderStyledHeaderRow0()
	if m.headerHeight() < 2 {
		return row0
	}
	return row0 + "\n" + m.renderStyledHeaderRow1()
}

// renderStyledTabBar is an alias for renderStyledHeader kept for compatibility with existing
// tests checking top-bar OSC and recording badges.
func (m *Model) renderStyledTabBar() string { return m.renderStyledHeader() }

func (m *Model) renderStyledHeaderRow0() string {
	width := max(m.width, 20)
	mode := m.ActiveMode()

	var left strings.Builder
	left.WriteString(bgBar + sgrBold + fgGold + " >_ " + fgWhite + "Umbral Code" + sgrReset + bgBar + fgMuted + " │ " + sgrReset)

	modeSpecs := []struct {
		id    string
		label string
		bg    string
	}{
		{modeNameShell, modeLabelShell, bgBadgeSh},
		{modeNameAgent, modeLabelAgent, bgBadgeAg},
		{modeNameSetup, modeLabelSetup, bgBadgeSt},
	}
	for i, spec := range modeSpecs {
		if i > 0 {
			left.WriteString(bgBar + " " + sgrReset)
		}
		if spec.id == mode {
			left.WriteString(spec.bg + sgrBold + fgWhite + " " + spec.label + " " + sgrReset)
		} else {
			left.WriteString(bgBar + fgMuted + " " + spec.label + " " + sgrReset)
		}
	}

	var right strings.Builder
	if m.selectedModel != "" {
		right.WriteString(bgBar + fgGold + truncate(oneLine(m.selectedModel), 28) + " " + sgrReset + bgBar + fgMuted + "│ " + sgrReset)
	}
	if n := len(m.agent.approvals); n > 0 {
		right.WriteString(bgBadgeApr + sgrBold + fgDark + fmt.Sprintf(" ⚠ %d apr ", n) + sgrReset + bgBar + " " + sgrReset)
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

func (m *Model) renderStyledHeaderRow1() string {
	width := max(m.width, 20)
	var left strings.Builder
	left.WriteString(bgPanelHdr + " " + sgrReset)
	if len(m.tabs) == 0 {
		left.WriteString(bgPanelHdr + fgMuted + "no sessions" + sgrReset)
	} else {
		for i, t := range m.tabs {
			if i > 0 {
				left.WriteString(bgPanelHdr + " " + sgrReset)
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
				left.WriteString(bgPanelHdr + fgMuted + " " + label + " " + sgrReset)
			}
		}
	}

	cwd := m.sessionStartCWD()
	if cwd != "" {
		left.WriteString(bgPanelHdr + fgMuted + " │ " + sgrReset + bgPanelHdr + fgCyan + oneLine(cwd) + sgrReset)
	}

	var right strings.Builder
	if off := m.focusedShellScrollOffset(); off > 0 && m.ActiveMode() == modeNameShell {
		right.WriteString(bgPanelHdr + sgrBold + fgAmber + fmt.Sprintf("↑ %d ", off) + sgrReset)
	}
	if t := m.focusedTab(); t != nil && len(t.panes) > 1 {
		right.WriteString(bgPanelHdr + fgIndigo + fmt.Sprintf("split:%d/%d ", t.focused+1, len(t.panes)) + sgrReset)
	}
	if m.showBlocks {
		right.WriteString(bgPanelHdr + fgCyan + "blocks " + sgrReset)
	}
	if m.agent.running {
		right.WriteString(bgPanelHdr + fgCyan + "agent:working " + sgrReset)
	}
	if _, _, pct, ok := m.activeThreadTokenSummary(); ok {
		tokColor := fgGreen
		switch {
		case pct >= 90:
			tokColor = fgRed
		case pct >= 75:
			tokColor = fgAmber
		}
		right.WriteString(bgPanelHdr + sgrBold + tokColor + fmt.Sprintf("%d%% tok ", pct) + sgrReset)
	}

	leftStr := left.String()
	rightStr := right.String()
	lw := ansi.StringWidth(leftStr)
	rw := ansi.StringWidth(rightStr)

	if lw+rw >= width {
		avail := max(width-rw, 0)
		return fitCellWidth(leftStr, avail, bgPanelHdr) + fitCellWidth(rightStr, width-avail, bgPanelHdr)
	}
	gap := width - lw - rw
	return leftStr + bgPanelHdr + strings.Repeat(" ", gap) + sgrReset + rightStr
}

// headerClickRegions computes exact cell hitboxes for clickable mode pills and shell tabs
// in the fixed top header (pure read-only, matching renderStyledHeader / renderTabBar).
func (m *Model) headerClickRegions() []clickRegion {
	var regs []clickRegion
	if !m.richChrome {
		col := 0
		for i, spec := range []struct {
			kind  clickKind
			label string
		}{
			{clickModeShell, modeLabelShell},
			{clickModeAgent, modeLabelAgent},
			{clickModeSetup, modeLabelSetup},
		} {
			if i > 0 {
				col++
			}
			w := len(spec.label) + 2
			regs = append(regs, clickRegion{row: 0, x0: col, x1: col + w, kind: spec.kind})
			col += w
		}
		col += 3 // " | "
		for i := range m.tabs {
			if i > 0 {
				col++
			}
			w := len(fmt.Sprintf("[%d]", i+1))
			regs = append(regs, clickRegion{row: 0, x0: col, x1: col + w, kind: clickShellTab, index: i})
			col += w
		}
		return regs
	}

	// Row 0: " >_ Umbral Code │ " is 18 cells wide.
	col := ansi.StringWidth(" >_ Umbral Code │ ")
	for i, spec := range []struct {
		kind  clickKind
		label string
	}{
		{clickModeShell, "SHELL"},
		{clickModeAgent, "AGENT"},
		{clickModeSetup, "SETUP"},
	} {
		if i > 0 {
			col++
		}
		w := len(spec.label) + 2
		regs = append(regs, clickRegion{row: 0, x0: col, x1: col + w, kind: spec.kind})
		col += w
	}

	if m.headerHeight() >= 2 {
		col = 1 // leading space on row 1
		for i, t := range m.tabs {
			if i > 0 {
				col++
			}
			dir := tabDirLabel(t)
			label := fmt.Sprintf("[%d]", i+1)
			if dir != "" {
				label = fmt.Sprintf("[%d] %s", i+1, truncate(dir, 18))
			}
			if osc := tabOSCBadge(t); osc != "" {
				label += " " + osc
			}
			w := ansi.StringWidth(" " + label + " ")
			regs = append(regs, clickRegion{row: 1, x0: col, x1: col + w, kind: clickShellTab, index: i})
			col += w
		}
	}
	return regs
}

// umbralArchLogo returns the 4-row x 12-cell 24-bit TrueColor rendering of the Umbral
// glowing threshold-arch emblem (deep indigo portal, golden-amber interior gradient,
// bold dark-indigo ">_" prompt, and threshold sill with warm floor reflection).
func umbralArchLogo() [4]string {
	const (
		fgArchTop   = "\x1b[38;2;75;70;181m"   // #4B46B5 outer arch highlight
		fgArchMid   = "\x1b[38;2;46;41;138m"   // #2E298A upper pillar
		fgArchDark  = "\x1b[38;2;31;27;104m"   // #1F1B68 lower pillar
		fgSillTop   = "\x1b[38;2;91;86;196m"   // #5B56C4 sill bevel
		fgSillGlow  = "\x1b[38;2;245;185;76m"  // #F5B94C warm floor reflection
		fgSillEdge  = "\x1b[38;2;235;164;62m"  // #EBA43E reflection edge
		fgGlowHi    = "\x1b[38;2;255;182;66m"  // #FFB642 upper interior glow
		fgPromptInk = "\x1b[38;2;22;18;64m"    // #161240 dark indigo prompt ink
		bgArchMid   = "\x1b[48;2;46;41;138m"   // #2E298A
		bgGlowTop   = "\x1b[48;2;255;160;44m"  // #FFA02C top arch interior
		bgGlowMid   = "\x1b[48;2;255;206;99m"  // #FFCE63 mid interior glow
		bgGlowBot   = "\x1b[48;2;255;227;145m" // #FFE391 bright lower doorway
		bgSillBase  = "\x1b[48;2;21;17;62m"    // #15113E deep navy sill base
	)
	return [4]string{
		" " + fgArchTop + "▄" + fgArchMid + "█" + fgArchTop + bgArchMid + "▀" +
			fgArchMid + bgGlowTop + "▀▀▀▀" +
			fgArchTop + bgArchMid + "▀" + sgrReset + fgArchMid + "█" + fgArchTop + "▄" + sgrReset + " ",
		" " + fgArchMid + "██" + fgGlowHi + bgGlowMid + "▀▀▀▀▀▀" + sgrReset + fgArchMid + "██" + sgrReset + " ",
		" " + fgArchDark + "██" + bgGlowBot + sgrBold + fgPromptInk + "  >_  " + sgrReset + fgArchDark + "██" + sgrReset + " ",
		bgSillBase + fgSillTop + "▀▀" + fgSillEdge + "▀" + fgSillGlow + "▀▀▀▀▀▀" + fgSillEdge + "▀" + fgSillTop + "▀▀" + sgrReset,
	}
}

// renderWelcomeBanner draws the startup Umbral threshold arch card with host OS,
// working directory, active provider/model, and key hints. Auto-dismisses on the first
// command or mode switch while the 2-line fixed top header remains permanently anchored.
func (m *Model) renderWelcomeBanner() []string {
	width := max(m.width, 56)
	inner := width - 2
	cwd := m.sessionStartCWD()
	if cwd == "" {
		cwd = "~"
	} else {
		cwd = oneLine(cwd)
	}

	border := func(s string) string { return fgArch + s + sgrReset }
	top := border("╭" + strings.Repeat("─", inner) + "╮")
	bot := border("╰" + strings.Repeat("─", inner) + "╯")

	row := func(art, info string) string {
		content := " " + art + "   " + info
		return border("│") + fitCellWidth(content, inner, "") + border("│")
	}

	logo := umbralArchLogo()
	r1 := row(
		logo[0],
		sgrBold+fgWhite+"Umbral Code"+sgrReset+fgMuted+" · local-first agentic terminal · "+sgrReset+fgIndigo+m.hostOSLabel()+sgrReset,
	)
	r2 := row(
		logo[1],
		fgMuted+"cwd: "+sgrReset+fgCyan+cwd+sgrReset,
	)
	prov, mdl := splitProviderModel(m.selectedModel)
	modelDesc := fgGold + m.activeModelLabel() + sgrReset
	if prov != "" && mdl != "" {
		modelDesc = fgIndigo + prov + sgrReset + fgMuted + " / " + sgrReset + sgrBold + fgGold + mdl + sgrReset
	}
	if m.projectModels != nil && m.projectModels.HasOverride {
		modelDesc += " " + fgGreen + "[project]" + sgrReset
	}
	r3 := row(
		logo[2],
		fgMuted+"model: "+sgrReset+modelDesc+m.welcomeRow3Hint(),
	)
	r4 := row(
		logo[3],
		m.welcomeRow4Hint(),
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
	case m.macKeymap && m.macLeader:
		badge = bgBadgeApr + sgrBold + fgDark + " CTRL+K " + sgrReset
	case m.status != "":
		badge = bgBadgeNtf + sgrBold + fgWhite + " NOTICE " + sgrReset
	case m.held != nil:
		badge = bgBadgeHld + sgrBold + fgWhite + " HELD " + sgrReset
	case len(m.agent.approvals) > 0:
		badge = bgBadgeApr + sgrBold + fgDark + " APPROVAL " + sgrReset
	case m.isSetupMode():
		badge = bgBadgeSt + sgrBold + fgWhite + " SETUP " + sgrReset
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
		if strings.Contains(r, "\x1b[") {
			out[i] = fitCellWidth(r, width, "")
			continue
		}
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
		case strings.HasPrefix(r, "⚠ Budget at "):
			out[i] = fitCellWidth(bgPanelHdr+sgrBold+fgAmber+r+sgrReset, width, bgPanelHdr)
		case strings.Contains(r, "⚠ ") && strings.Contains(r, "approval"):
			out[i] = fitCellWidth(sgrBold+fgAmber+r+sgrReset, width, "")
		case strings.HasPrefix(r, "  ↳ ") || strings.HasPrefix(r, "> ↳ "):
			accent := fgCyan
			if strings.HasPrefix(r, "> ") {
				out[i] = fitCellWidth(bgPanelHdr+sgrBold+fgGold+r+sgrReset, width, bgPanelHdr)
			} else {
				out[i] = fitCellWidth(accent+r+sgrReset, width, "")
			}
		case strings.HasPrefix(r, "approve "):
			out[i] = fitCellWidth(sgrBold+fgAmber+r+sgrReset, width, "")
		case strings.HasPrefix(r, "> "):
			out[i] = fitCellWidth(sgrBold+fgGold+"> "+sgrReset+fgWhite+r[2:]+sgrReset, width, "")
		case strings.HasPrefix(r, "↑ scrolled up"):
			out[i] = fitCellWidth(bgPanelHdr+sgrBold+fgAmber+r+sgrReset, width, bgPanelHdr)
		case strings.HasPrefix(r, "+") && !strings.HasPrefix(r, "+++"):
			out[i] = fitCellWidth(fgGreen+r+sgrReset, width, "")
		case strings.HasPrefix(r, "-") && !strings.HasPrefix(r, "--") && !strings.HasPrefix(r, "- "):
			out[i] = fitCellWidth(fgRed+r+sgrReset, width, "")
		case strings.HasPrefix(r, "plan:"):
			out[i] = fitCellWidth(sgrBold+fgIndigo+r+sgrReset, width, "")
		case strings.HasPrefix(r, "  [x] "):
			out[i] = fitCellWidth(fgGreen+r+sgrReset, width, "")
		case strings.HasPrefix(r, "  [~] "):
			out[i] = fitCellWidth(fgAmber+r+sgrReset, width, "")
		case strings.HasPrefix(r, "— error: "):
			out[i] = fitCellWidth(fgRed+r+sgrReset, width, "")
		case strings.HasPrefix(r, "— "):
			out[i] = fitCellWidth(fgMuted+r+sgrReset, width, "")
		default:
			out[i] = r
		}
	}
	return out
}

// agentEmptyArt returns a compact Umbral arch logo card shown inside an empty agent panel.
func agentEmptyArt(width int, model, hostOS, hint string) []string {
	if width < 24 {
		return nil
	}
	if model == "" {
		model = "auto (models.toml)"
	}
	if hint == "" {
		hint = "alt+m models · alt+p providers · alt+t traces"
	}
	logo := umbralArchLogo()
	infoW := max(width-16, 8)
	return []string{
		"",
		" " + logo[0] + "   " + sgrBold + fgWhite + "Umbral Code Agent" + sgrReset,
		" " + logo[1] + "   " + fgGold + truncate(oneLine(model), infoW) + sgrReset,
		" " + logo[2] + "   " + fgMuted + truncate(oneLine(hostOS), infoW) + sgrReset,
		" " + logo[3] + "   " + fgCyan + truncate(hint, infoW) + sgrReset,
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
