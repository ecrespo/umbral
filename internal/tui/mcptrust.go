package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// The trust view (REQ-SEC-006, delta `2026-12-mcp-trust-pin` decision 7): a server's tools
// are held until the user trusts the digest of what they were shown. ctrl+w shows the next
// server with held tools — every tool's name, description and input schema, without their
// control characters, and the digest — in the panel's body; ctrl+v trusts that digest. Both
// are chords, and neither sits beside an approval's (ctrl+y, r, l, x): a letter typed into the
// panel's input, enter, or a slip toward an approval must never trust a server.
//
// What is trusted is what was drawn: the renderer records the digest it showed and whether
// the listing fitted whole, measured in terminal cells, and ctrl+v sends that digest only when
// it did. A listing too big for the panel is trusted with `umb mcp trust NAME`, which prints
// it whole. A ctrl+v held down is not repeated, and a listing shown again because the trust
// was refused is not trusted until ctrl+w shows it afresh: a keypress aimed at the old tools
// must not trust the new ones.

// trustView is the open trust view: the server, its listing once read, and what the last
// frame showed of it.
type trustView struct {
	server  string
	listing *ports.McpListing
	// note says why the listing is shown again, or why it could not be read.
	note string
	// shown is the digest the last frame drew, "" before one did; shownAll is whether every
	// tool fitted in it.
	shown    string
	shownAll bool
	// armed is false once a trust was refused: the listing shown again is read, and ctrl+w
	// arms it.
	armed bool
}

type (
	mcpToolsLoadedMsg struct {
		name    string
		listing ports.McpListing
		err     error
	}
	mcpTrustedMsg struct {
		name string
		err  error
	}
)

// nextHeldServer is ctrl+w: the trust view on the server with held tools after the one shown,
// in the extensions view's order.
func (m *Model) nextHeldServer() tea.Cmd {
	a := &m.agent
	var held []string
	for _, s := range a.servers {
		if len(s.Held) > 0 {
			held = append(held, s.Name)
		}
	}
	if len(held) == 0 {
		m.status = "no MCP server has tools held"
		return nil
	}
	next := held[0]
	if a.trust != nil && !a.trust.armed {
		// A refused trust left the view disarmed: ctrl+w shows that server afresh.
		next = a.trust.server
	} else if a.trust != nil {
		for i, name := range held {
			if name == a.trust.server {
				next = held[(i+1)%len(held)]
				break
			}
		}
	}
	a.trust = &trustView{server: next, armed: true}
	return m.loadMcpToolsCmd(next)
}

func (m *Model) loadMcpToolsCmd(name string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()

		listing, err := daemon.McpTools(ctx, name)
		return mcpToolsLoadedMsg{name: name, listing: listing, err: err}
	}
}

// mcpToolsLoaded shows a listing, unless the view was closed or moved on meanwhile. Nothing
// is trustable until a frame has drawn it.
func (m *Model) mcpToolsLoaded(msg mcpToolsLoadedMsg) {
	t := m.agent.trust
	if t == nil || t.server != msg.name {
		return
	}
	t.shown, t.shownAll = "", false
	if msg.err != nil {
		t.listing = nil
		t.note = "the tools could not be read: " + msg.err.Error()
		return
	}
	t.listing = &msg.listing
}

// trustShown is ctrl+v: trust the digest the last frame drew, when it drew every tool.
func (m *Model) trustShown() tea.Cmd {
	t := m.agent.trust
	switch {
	case !t.armed:
		m.status = "the tools changed: read them, then ctrl+w and ctrl+v to trust them"
		return nil
	case t.shown == "":
		m.status = "the tools are not shown yet"
		return nil
	case !t.shownAll:
		m.status = "the tools do not fit the panel: umb mcp trust " + oneLine(t.server) + " shows them whole"
		return nil
	}
	daemon, name, digest := m.daemon, t.server, t.shown
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()

		return mcpTrustedMsg{name: name, err: daemon.TrustMcp(ctx, name, digest)}
	}
}

// mcpTrusted settles a trust: done closes the view, and a listing that changed since it was
// shown is read and shown again, trusting nothing.
func (m *Model) mcpTrusted(msg mcpTrustedMsg) tea.Cmd {
	a := &m.agent
	open := a.trust != nil && a.trust.server == msg.name
	switch {
	case errors.Is(msg.err, ports.ErrMcpToolsChanged):
		if !open {
			m.status = "trust " + oneLine(msg.name) + ": the tools changed, nothing was trusted"
			return nil
		}
		a.trust.listing, a.trust.shown, a.trust.shownAll, a.trust.armed = nil, "", false, false
		a.trust.note = "the tools changed since they were shown: nothing was trusted; read them, then ctrl+w to show them afresh"
		return m.loadMcpToolsCmd(msg.name)
	case msg.err != nil:
		m.status = "trust " + oneLine(msg.name) + ": " + msg.err.Error()
		return nil
	}
	if open {
		a.trust = nil
	}
	m.status = "trusted " + oneLine(msg.name) + ": its tools reach the model"
	return m.loadServersCmd()
}

// trustLines are the trust view's rows: what is asked, the digest and the keys first, so a cut
// keeps them, then every tool.
func (m *Model) trustLines(width int) []string {
	t := m.agent.trust
	rows := []string{strings.Repeat("─", width)}
	add := func(s string) { rows = append(rows, wrap(s, width)...) }
	if t.note != "" {
		add(oneLine(t.note))
	}
	if t.listing == nil {
		add("trust " + oneLine(t.server) + "? reading its tools…")
		add("ctrl+w next held server · esc close")
		return rows
	}
	add(fmt.Sprintf("trust %s? its %s reach the model once trusted", oneLine(t.server), tools(len(t.listing.Tools))))
	add("digest " + oneLine(t.listing.Digest))
	if t.armed {
		add("ctrl+v trust these tools · ctrl+w next held server · esc close")
	} else {
		add("ctrl+w show them afresh to trust them · esc close")
	}
	for _, tool := range t.listing.Tools {
		add("• " + oneLine(tool.Name) + ": " + oneLine(tool.Description))
		if tool.InputSchema != "" {
			add("  schema " + oneLine(tool.InputSchema))
		}
	}
	return rows
}

// fitTrustLines cuts the trust view to room rows and records what the frame shows of it.
func (m *Model) fitTrustLines(rows []string, room, width int) []string {
	t := m.agent.trust
	// A row is measured in cells: wide characters can fill twice the panel's width in runes,
	// and what the renderer clips past the edge was not shown.
	t.shownAll = len(rows) <= room && !slices.ContainsFunc(rows, func(r string) bool { return ansi.StringWidth(r) > width })
	if t.listing != nil {
		t.shown = t.listing.Digest
	}
	if t.shownAll {
		return rows
	}
	if room < 1 {
		return nil
	}
	cut := min(len(rows), room-1)
	more := fmt.Sprintf("… %d more lines: umb mcp trust %s shows them whole", len(rows)-cut, oneLine(t.server))
	if cut == len(rows) {
		more = "… wider than the panel: umb mcp trust " + oneLine(t.server) + " shows it whole"
	}
	return append(rows[:cut:cut], more)
}

// tools counts n tools in words.
func tools(n int) string {
	if n == 1 {
		return "1 tool"
	}
	return fmt.Sprintf("%d tools", n)
}
