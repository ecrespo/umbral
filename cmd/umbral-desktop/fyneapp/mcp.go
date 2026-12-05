package fyneapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const (
	mcpTrustButtonLabel = "Trust these tools"
	mcpShowButtonLabel  = "Show tools"
)

// McpServerInfo describes one configured MCP server from `mcp.server.list`.
type McpServerInfo struct {
	Name      string   `json:"name"`
	State     string   `json:"state"`
	Trust     string   `json:"trust"`
	LastError string   `json:"last_error"`
	Held      []string `json:"held"`
}

// MCPView renders the MCP servers tab with digest-pinned tool review and trust (REQ-SEC-006).
type MCPView struct {
	bridge  BridgeClient
	status  *StatusBar
	onBadge func(int)

	root        *fyne.Container
	listBox     *fyne.Container
	nameEntry   *widget.Entry
	targetEntry *widget.Entry

	servers     []McpServerInfo
	heldCount   int
	openServer  string
	shownDigest map[string]string
	shownTools  map[string][]desktop.McpTool
	toolsBoxes  map[string]*fyne.Container
}

// NewMCPView builds an MCPView backed by bridge.
func NewMCPView(bridge BridgeClient, status *StatusBar) *MCPView {
	v := &MCPView{
		bridge:      bridge,
		status:      status,
		listBox:     container.NewVBox(),
		nameEntry:   widget.NewEntry(),
		targetEntry: widget.NewEntry(),
		shownDigest: make(map[string]string),
		shownTools:  make(map[string][]desktop.McpTool),
		toolsBoxes:  make(map[string]*fyne.Container),
	}
	v.nameEntry.SetPlaceHolder("server name (e.g. files)")
	v.targetEntry.SetPlaceHolder("npx -y @pkg/mcp or https://host/mcp")
	addBtn := widget.NewButton("Add MCP", func() {
		if err := v.AddServer(v.nameEntry.Text, v.targetEntry.Text); err == nil {
			v.nameEntry.SetText("")
			v.targetEntry.SetText("")
		}
	})
	addBar := container.NewVBox(
		v.nameEntry,
		container.NewBorder(nil, nil, nil, addBtn, v.targetEntry),
		widget.NewSeparator(),
	)
	header := container.NewVBox(
		container.NewBorder(
			nil, nil,
			widget.NewLabelWithStyle("MCP Servers", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewButton("Refresh", func() { _ = v.Refresh() }),
		),
		addBar,
	)
	v.root = container.NewBorder(header, nil, nil, nil, container.NewVScroll(v.listBox))
	return v
}

// SetOnBadge registers a callback notified whenever the number of held MCP servers changes.
func (v *MCPView) SetOnBadge(fn func(int)) {
	v.onBadge = fn
}

// Object returns the root canvas object for the MCP tab.
func (v *MCPView) Object() fyne.CanvasObject { return v.root }

// Servers returns the most recently fetched list of MCP servers.
func (v *MCPView) Servers() []McpServerInfo {
	out := make([]McpServerInfo, len(v.servers))
	copy(out, v.servers)
	return out
}

// HeldCount returns the number of MCP servers currently holding untrusted tools.
func (v *MCPView) HeldCount() int { return v.heldCount }

// OpenServer returns the name of the server whose tool listing is currently displayed, or "".
func (v *MCPView) OpenServer() string { return v.openServer }

// ShownDigest returns the currently displayed tool-set digest for server name, or "".
func (v *MCPView) ShownDigest(name string) string { return v.shownDigest[name] }

// ShownTools returns the sanitized tools currently displayed for server name.
func (v *MCPView) ShownTools(name string) []desktop.McpTool {
	src := v.shownTools[name]
	out := make([]desktop.McpTool, len(src))
	copy(out, src)
	return out
}

// ToolsBoxObjects returns the canvas objects rendered inside server name's tool-review box.
func (v *MCPView) ToolsBoxObjects(name string) []fyne.CanvasObject {
	box := v.toolsBoxes[name]
	if box == nil {
		return nil
	}
	out := make([]fyne.CanvasObject, len(box.Objects))
	copy(out, box.Objects)
	return out
}

// Refresh loads `mcp.server.list`, updates the held badge count, and redraws server rows.
func (v *MCPView) Refresh() error {
	var resp struct {
		Items []McpServerInfo `json:"items"`
	}
	if err := callJSON(v.bridge, "mcp.server.list", nil, &resp); err != nil {
		if v.status != nil {
			v.status.SetStatus("mcp list failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}

	held := 0
	for _, srv := range resp.Items {
		if len(srv.Held) > 0 {
			held++
		}
	}

	v.servers = resp.Items
	v.heldCount = held
	v.openServer = ""
	v.shownDigest = make(map[string]string)
	v.shownTools = make(map[string][]desktop.McpTool)
	v.toolsBoxes = make(map[string]*fyne.Container)

	v.listBox.Objects = nil
	if len(resp.Items) == 0 {
		v.listBox.Add(widget.NewLabel("No MCP servers configured."))
	} else {
		for _, srv := range resp.Items {
			v.listBox.Add(v.buildServerRow(srv))
		}
	}
	v.listBox.Refresh()

	if v.onBadge != nil {
		v.onBadge(held)
	}
	return nil
}

func (v *MCPView) buildServerRow(srv McpServerInfo) fyne.CanvasObject {
	name := srv.Name
	title := fmt.Sprintf("%s · %s · %s", SanitizeLine(srv.Name, 0), SanitizeLine(srv.State, 0), SanitizeLine(srv.Trust, 0))
	if len(srv.Held) > 0 {
		title = fmt.Sprintf("%s (%d held)", title, len(srv.Held))
	}
	titleLbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	titleLbl.Wrapping = fyne.TextWrapWord

	showBtn := widget.NewButton(mcpShowButtonLabel, func() {
		_ = v.ShowTools(name)
	})
	removeBtn := widget.NewButton("Remove", func() {
		_ = v.RemoveServer(name)
	})
	actions := container.NewHBox(showBtn, removeBtn)
	row := container.NewVBox(container.NewBorder(nil, nil, nil, actions, titleLbl))
	if srv.LastError != "" {
		errLbl := widget.NewLabel("Error: " + SanitizeLine(srv.LastError, 0))
		errLbl.Wrapping = fyne.TextWrapWord
		row.Add(errLbl)
	}

	toolsBox := container.NewVBox()
	v.toolsBoxes[name] = toolsBox
	row.Add(toolsBox)
	row.Add(widget.NewSeparator())
	return row
}

func (v *MCPView) clearShownServer(name string) {
	delete(v.shownDigest, name)
	delete(v.shownTools, name)
	if v.openServer == name {
		v.openServer = ""
	}
	if box := v.toolsBoxes[name]; box != nil {
		box.Objects = nil
		box.Refresh()
	}
}

// ShowTools fetches the server's advertised tools and digest, renders them sanitized,
// and arms "Trust these tools" as the last control after every tool.
func (v *MCPView) ShowTools(name string) error {
	if v.openServer != "" && v.openServer != name {
		v.clearShownServer(v.openServer)
	}
	v.clearShownServer(name)

	box := v.toolsBoxes[name]
	if box == nil {
		box = container.NewVBox()
		v.toolsBoxes[name] = box
	}

	listing, err := v.bridge.McpTools(name)
	if err != nil {
		errLbl := widget.NewLabel("Failed to load tools: " + SanitizeLine(err.Error(), 0))
		errLbl.Wrapping = fyne.TextWrapWord
		box.Objects = []fyne.CanvasObject{errLbl}
		box.Refresh()
		if v.status != nil {
			v.status.SetStatus("mcp tools failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}

	sanitized := make([]desktop.McpTool, len(listing.Tools))
	for i, t := range listing.Tools {
		sanitized[i] = desktop.McpTool{
			Name:        SanitizeLine(t.Name, 0),
			Description: SanitizeMultiline(t.Description),
			InputSchema: SanitizeMultiline(t.InputSchema),
		}
	}

	v.shownDigest[name] = listing.Digest
	v.shownTools[name] = sanitized
	v.openServer = name

	digestLbl := widget.NewLabel(fmt.Sprintf("Digest: %s (%d tools)", SanitizeLine(listing.Digest, 0), len(sanitized)))
	digestLbl.Wrapping = fyne.TextWrapWord

	objs := make([]fyne.CanvasObject, 0, len(sanitized)+2)
	objs = append(objs, digestLbl)
	for _, t := range sanitized {
		toolBox := container.NewVBox()
		nameLbl := widget.NewLabelWithStyle(t.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		nameLbl.Wrapping = fyne.TextWrapWord
		toolBox.Add(nameLbl)
		if t.Description != "" {
			descLbl := widget.NewLabel(t.Description)
			descLbl.Wrapping = fyne.TextWrapWord
			toolBox.Add(descLbl)
		}
		if t.InputSchema != "" {
			schemaLbl := widget.NewLabelWithStyle(t.InputSchema, fyne.TextAlignLeading, fyne.TextStyle{Monospace: true})
			schemaLbl.Wrapping = fyne.TextWrapWord
			toolBox.Add(schemaLbl)
		}
		objs = append(objs, toolBox)
	}

	// Security invariant (REQ-SEC-006 / T-HRD-40): the Trust button MUST appear strictly
	// after the last tool so the user has the entire listing above the consent control.
	trustBtn := widget.NewButton(mcpTrustButtonLabel, func() {
		_ = v.Trust(name)
	})
	trustBtn.Importance = widget.HighImportance
	objs = append(objs, trustBtn)

	box.Objects = objs
	box.Refresh()
	v.listBox.Refresh()
	return nil
}

// Trust submits the exact digest previously rendered by ShowTools for server name.
// Refuses locally with desktop.ErrNotShown if no digest is currently displayed, and
// clears the listing on CONFLICT or error so a fresh ShowTools is mandatory.
func (v *MCPView) Trust(name string) error {
	digest := v.shownDigest[name]
	if digest == "" {
		return desktop.ErrNotShown
	}
	// Single-use per displayed reading: consume the digest before the RPC so retries
	// cannot reuse a stale digest without a fresh ShowTools.
	delete(v.shownDigest, name)

	_, err := v.bridge.TrustMcp(name, digest)
	if err != nil {
		delete(v.shownTools, name)
		if v.openServer == name {
			v.openServer = ""
		}
		msg := "Trust failed: " + SanitizeLine(err.Error(), 120)
		if errors.Is(err, desktop.ErrMcpToolsChanged) {
			msg = "MCP tools changed while reviewing — click Show tools to inspect the updated listing."
		}
		if box := v.toolsBoxes[name]; box != nil {
			lbl := widget.NewLabel(msg)
			lbl.Wrapping = fyne.TextWrapWord
			box.Objects = []fyne.CanvasObject{lbl}
			box.Refresh()
		}
		if v.status != nil {
			v.status.SetStatus(msg)
		}
		return err
	}

	delete(v.shownTools, name)
	if v.openServer == name {
		v.openServer = ""
	}
	if v.status != nil {
		v.status.SetStatus("trusted " + SanitizeLine(name, 0))
	}
	return v.Refresh()
}

// AddServer registers a new untrusted MCP server (stdio command or streamable-http URL)
// and refreshes the list so its tools can be reviewed and trusted via ShowTools/Trust.
func (v *MCPView) AddServer(name, target string) error {
	p, err := parseMcpTarget(name, target)
	if err != nil {
		if v.status != nil {
			v.status.SetStatus("mcp add: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	if v.bridge == nil {
		return nil
	}
	if err := v.bridge.AddMcpServer(p); err != nil {
		if v.status != nil {
			v.status.SetStatus("mcp add failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	if v.status != nil {
		v.status.SetStatus("added MCP " + SanitizeLine(p.Name, 0) + " (untrusted — review tools to enable)")
	}
	return v.Refresh()
}

// RemoveServer deletes a configured MCP server and refreshes the list.
func (v *MCPView) RemoveServer(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("server name is required")
	}
	if v.bridge == nil {
		return nil
	}
	if err := v.bridge.RemoveMcpServer(name); err != nil {
		if v.status != nil {
			v.status.SetStatus("mcp remove failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	v.clearShownServer(name)
	if v.status != nil {
		v.status.SetStatus("removed MCP " + SanitizeLine(name, 0))
	}
	return v.Refresh()
}

func parseMcpTarget(name, target string) (desktop.McpAddParams, error) {
	name = strings.TrimSpace(name)
	target = strings.TrimSpace(target)
	if name == "" {
		return desktop.McpAddParams{}, errors.New("server name is required")
	}
	if target == "" {
		return desktop.McpAddParams{}, errors.New("command or URL is required")
	}
	if strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "http://") {
		return desktop.McpAddParams{
			Name:      name,
			Transport: "streamable-http",
			URL:       target,
		}, nil
	}
	fields := splitShellArgs(target)
	if len(fields) == 0 {
		return desktop.McpAddParams{}, errors.New("command is required")
	}
	return desktop.McpAddParams{
		Name:      name,
		Transport: "stdio",
		Command:   fields[0],
		Args:      fields[1:],
	}, nil
}

func splitShellArgs(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// HandleServerState processes a daemon `mcp.server_state` notification.
// Notifications for a neighbor server while another server's tools are open for review
// are ignored so the open digest-pinned listing is not wiped underneath the user.
func (v *MCPView) HandleServerState(raw json.RawMessage) {
	var p struct {
		Name      string `json:"name"`
		State     string `json:"state"`
		LastError string `json:"last_error"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return
	}
	if v.openServer != "" && p.Name != v.openServer {
		return
	}
	_ = v.Refresh()
}
