package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type hookFormField int

const (
	hfName hookFormField = iota
	hfEvent
	hfMatcher
	hfType
	hfBody
	hfFieldCount
)

type hooksManagerView struct {
	loading  bool
	err      error
	notice   string
	hooks    []ports.HookView
	selected int

	confirmTrust bool
	lastTest     *ports.HookTestResult

	creating   bool
	formFocus  hookFormField
	formFields [hfFieldCount][]rune
	formScope  string
}

type (
	hooksLoadedMsg struct {
		hooks []ports.HookView
		err   error
	}
	hookActionMsg struct {
		notice string
		err    error
		reload bool
	}
	hookTestDoneMsg struct {
		res ports.HookTestResult
		err error
	}
)

// HooksManagerOpen reports whether the `/hooks` overlay is open (REQ-TUI-013).
func (m *Model) HooksManagerOpen() bool { return m.agent.hooksMgr != nil }

func (m *Model) openHooksManagerView() tea.Cmd {
	m.closeAllAgentOverlays()
	m.agent.hooksMgr = &hooksManagerView{loading: true}
	return m.loadHooksCmd()
}

func (m *Model) loadHooksCmd() tea.Cmd {
	cli, ok := m.daemon.(ports.HookClient)
	if !ok {
		return func() tea.Msg {
			return hooksLoadedMsg{err: errors.New("daemon client does not support hook.*")}
		}
	}
	repo := m.activeRepoRoot()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := cli.ListHooks(ctx, repo, true)
		return hooksLoadedMsg{hooks: list, err: err}
	}
}

func (m *Model) hooksLoaded(msg hooksLoadedMsg) {
	v := m.agent.hooksMgr
	if v == nil {
		return
	}
	v.loading = false
	v.err = msg.err
	v.hooks = msg.hooks
	if v.selected >= len(v.hooks) && len(v.hooks) > 0 {
		v.selected = len(v.hooks) - 1
	}
}

func (m *Model) hookActionDone(msg hookActionMsg) tea.Cmd {
	v := m.agent.hooksMgr
	if v != nil {
		v.loading = false
		v.confirmTrust = false
		if msg.err != nil {
			v.err = msg.err
			v.notice = ""
		} else {
			v.err = nil
			v.notice = msg.notice
			v.creating = false
		}
	}
	if msg.err != nil {
		m.status = msg.err.Error()
		return nil
	}
	if msg.notice != "" {
		m.status = msg.notice
	}
	if msg.reload {
		return m.loadHooksCmd()
	}
	return nil
}

func (m *Model) hookTestDone(msg hookTestDoneMsg) {
	v := m.agent.hooksMgr
	if v == nil {
		return
	}
	v.loading = false
	if msg.err != nil {
		v.err = msg.err
		v.lastTest = nil
		return
	}
	v.err = nil
	res := msg.res
	v.lastTest = &res
}

func (m *Model) handleHooksManagerKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.hooksMgr
	if v == nil {
		return nil
	}
	if v.creating {
		return m.handleHookCreateFormKey(msg)
	}
	if v.confirmTrust {
		switch msg.String() {
		case "y", "Y":
			v.confirmTrust = false
			if v.selected >= 0 && v.selected < len(v.hooks) {
				h := v.hooks[v.selected]
				cli, ok := m.daemon.(ports.HookClient)
				if !ok {
					return nil
				}
				return func() tea.Msg {
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					_, err := cli.TrustHook(ctx, h.ID, h.SHA256)
					return hookActionMsg{notice: fmt.Sprintf("trusted hook %s (%s)", h.Name, h.SHA256), err: err, reload: err == nil}
				}
			}
			return nil
		case "n", "N", keyEsc:
			v.confirmTrust = false
			return nil
		}
		return nil
	}

	switch msg.String() {
	case keyEsc, "q":
		m.agent.hooksMgr = nil
		return nil
	case keyUp, "k":
		if v.selected > 0 {
			v.selected--
			v.lastTest = nil
		}
		return nil
	case keyDown, "j":
		if v.selected+1 < len(v.hooks) {
			v.selected++
			v.lastTest = nil
		}
		return nil
	case "r":
		v.loading = true
		v.err = nil
		return m.loadHooksCmd()
	case "t":
		if v.selected >= 0 && v.selected < len(v.hooks) {
			v.confirmTrust = true
			v.err = nil
		}
		return nil
	case "x":
		if v.selected >= 0 && v.selected < len(v.hooks) {
			h := v.hooks[v.selected]
			cli, ok := m.daemon.(ports.HookClient)
			if !ok {
				return nil
			}
			thrID := m.agent.threadID
			if thrID == "" {
				thrID = "thr_dryrun"
			}
			cwd := m.activeRepoRoot()
			v.loading = true
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				res, err := cli.TestHook(ctx, h.ID, "edit_file", thrID, cwd)
				return hookTestDoneMsg{res: res, err: err}
			}
		}
		return nil
	case "n":
		v.creating = true
		v.formFocus = hfName
		v.formScope = scopeUser
		v.formFields = [hfFieldCount][]rune{}
		v.formFields[hfEvent] = []rune("PreToolUse")
		v.formFields[hfMatcher] = []rune("*")
		v.formFields[hfType] = []rune("command")
		v.err = nil
		return nil
	case "e":
		if v.selected >= 0 && v.selected < len(v.hooks) {
			h := v.hooks[v.selected]
			cli, ok := m.daemon.(ports.HookClient)
			if !ok {
				return nil
			}
			next := !h.Enabled
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_, err := cli.SetHookEnabled(ctx, h.ID, next)
				state := stateEnabled
				if !next {
					state = stateDisabled
				}
				return hookActionMsg{notice: fmt.Sprintf("hook %s %s", h.Name, state), err: err, reload: err == nil}
			}
		}
		return nil
	case "d":
		if v.selected >= 0 && v.selected < len(v.hooks) {
			h := v.hooks[v.selected]
			cli, ok := m.daemon.(ports.HookClient)
			if !ok {
				return nil
			}
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_, err := cli.DeleteHook(ctx, h.ID)
				return hookActionMsg{notice: fmt.Sprintf("deleted hook %s", h.Name), err: err, reload: err == nil}
			}
		}
		return nil
	}
	return nil
}

func (m *Model) handleHookCreateFormKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.hooksMgr
	switch msg.String() {
	case keyEsc:
		v.creating = false
		return nil
	case keyTab, keyDown:
		v.formFocus = (v.formFocus + 1) % hfFieldCount
		return nil
	case keyShiftTab, keyUp:
		v.formFocus = (v.formFocus + hfFieldCount - 1) % hfFieldCount
		return nil
	case keyCtrlS:
		if v.formScope == scopeUser {
			v.formScope = scopeProject
		} else {
			v.formScope = scopeUser
		}
		return nil
	case keyEnter:
		if v.formFocus < hfFieldCount-1 {
			v.formFocus++
			return nil
		}
		return m.submitCreateHook()
	case keyBackspace:
		cur := v.formFields[v.formFocus]
		if len(cur) > 0 {
			v.formFields[v.formFocus] = cur[:len(cur)-1]
		}
		return nil
	default:
		if msg.Text != "" {
			v.formFields[v.formFocus] = append(v.formFields[v.formFocus], []rune(msg.Text)...)
		}
		return nil
	}
}

func (m *Model) submitCreateHook() tea.Cmd {
	v := m.agent.hooksMgr
	cli, ok := m.daemon.(ports.HookClient)
	if !ok {
		return nil
	}
	name := strings.TrimSpace(string(v.formFields[hfName]))
	event := strings.TrimSpace(string(v.formFields[hfEvent]))
	ht := strings.TrimSpace(string(v.formFields[hfType]))
	body := strings.TrimSpace(string(v.formFields[hfBody]))
	if name == "" || event == "" || body == "" {
		v.err = errors.New("name, event, and command/prompt/plugin are required")
		return nil
	}
	req := ports.HookCreate{
		Scope:       v.formScope,
		RepoRoot:    m.activeRepoRoot(),
		Name:        name,
		Event:       event,
		Matcher:     strings.TrimSpace(string(v.formFields[hfMatcher])),
		HandlerType: ht,
		TimeoutMs:   10000,
	}
	switch ht {
	case "prompt":
		req.PromptTemplate = body
	case "wasm":
		req.WasmPlugin = body
	default:
		req.HandlerType = "command"
		req.Command = body
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		created, err := cli.CreateHook(ctx, req)
		return hookActionMsg{notice: fmt.Sprintf("created hook %s (%s)", created.Name, created.TrustState), err: err, reload: err == nil}
	}
}

func (m *Model) renderHooksManagerLines(width, height int) []string {
	v := m.agent.hooksMgr
	if v == nil {
		return nil
	}
	lines := []string{
		"└ Declarative Lifecycle Hooks (SHA-256 Trust Pinning)",
		"",
	}
	if v.loading {
		lines = append(lines, "  Loading hooks…", "", "  [Esc] Close")
		return fitLines(lines, height)
	}
	if v.err != nil {
		lines = append(lines, "  Error: "+oneLine(v.err.Error()))
	}
	if v.notice != "" {
		lines = append(lines, "  "+oneLine(v.notice))
	}
	if v.creating {
		labels := [hfFieldCount]string{"Name", "Event (PreToolUse|PostToolUse|Stop|...)", "Matcher (glob|regex)", "Type (command|prompt|wasm)", "Command / Prompt / Wasm Plugin"}
		lines = append(lines, fmt.Sprintf("  Create Lifecycle Hook  [scope=%s Ctrl+S]", v.formScope), "")
		for i := range hfFieldCount {
			prefix := "  "
			if i == v.formFocus {
				prefix = "> "
			}
			lines = append(lines, fmt.Sprintf("%s%-40s %s", prefix, labels[i]+":", oneLine(string(v.formFields[i]))))
		}
		lines = append(lines, "", "  [Tab/↑/↓] Next field   [Enter] Advance/Submit   [Esc] Cancel")
		return fitLines(lines, height)
	}
	if len(v.hooks) == 0 {
		lines = append(lines, "  No hooks configured.")
	} else {
		for i, h := range v.hooks {
			cursor := "  "
			if i == v.selected {
				cursor = "▸ "
			}
			badge := "[" + strings.ToUpper(h.TrustState) + "]"
			if !h.Enabled {
				badge += " [OFF]"
			}
			lines = append(lines, truncateRunes(fmt.Sprintf("%s%-18s %-16s %-8s %-8s %s",
				cursor, oneLine(h.Name), oneLine(h.Event), oneLine(h.Scope), oneLine(h.HandlerType), badge), width))
		}
		if v.selected >= 0 && v.selected < len(v.hooks) {
			h := v.hooks[v.selected]
			lines = append(lines, "", "  ── Selected: "+oneLine(h.Name)+" ──")
			lines = append(lines, fmt.Sprintf("  Matcher: %s   FailMode: %s   Timeout: %dms", oneLine(h.Matcher), oneLine(h.FailMode), h.TimeoutMs))
			if h.Command != "" {
				lines = append(lines, "  Command: "+oneLine(h.Command))
			}
			if h.PromptTemplate != "" {
				lines = append(lines, "  Prompt:  "+oneLine(h.PromptTemplate))
			}
			lines = append(lines, "  SHA-256: "+oneLine(h.SHA256))
			if v.confirmTrust {
				lines = append(lines, "", "  CONFIRM TRUST? Pin this exact SHA-256 digest? [y] Trust   [n/Esc] Cancel")
			}
			if v.lastTest != nil {
				lines = append(lines, "", fmt.Sprintf("  Dry-Run: decision=%s blocked=%t exit=%d (%dms) %s",
					oneLine(v.lastTest.Decision), v.lastTest.Blocked, v.lastTest.ExitCode, v.lastTest.DurationMs, oneLine(v.lastTest.Reason)))
			}
		}
	}
	lines = append(lines, "", "  [t] Trust SHA-256   [x] Dry-run Test   [n] New   [e] Enable/Disable   [d] Delete   [r] Refresh   [Esc] Close")
	return fitLines(lines, height)
}
