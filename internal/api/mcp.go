package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	mcpdomain "github.com/ecrespo/umbral/internal/mcp/domain"
	mcpports "github.com/ecrespo/umbral/internal/mcp/ports"
)

// McpServer is API Spec §4's McpServer.
type McpServer struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Transport string   `json:"transport"`
	Trust     string   `json:"trust"`
	State     string   `json:"state"`
	Tools     []string `json:"tools"`
	// Held are the tools the server offers that are not offered to the model until the user
	// trusts it (T-HRD-31).
	Held      []string `json:"held"`
	LastError *string  `json:"last_error"`
}

func toWireMcpServer(s mcpdomain.Server) McpServer {
	tools, held := s.Tools, s.Held
	if tools == nil {
		tools = []string{}
	}
	if held == nil {
		held = []string{}
	}
	return McpServer{
		ID: s.ID, Name: s.Name, Transport: string(s.Transport), Trust: string(s.Trust), State: string(s.State),
		Tools: tools, Held: held, LastError: emptyAsNull(s.LastError),
	}
}

// mcpServerStatePayload is `mcp.server_state` (API §6, REQ-MCP-003).
type mcpServerStatePayload struct {
	Name      string  `json:"name"`
	State     string  `json:"state"`
	LastError *string `json:"last_error"`
}

func mcpServers(c *conn) (mcpports.Servers, error) {
	if c.server.cfg.MCP == nil {
		return nil, fmt.Errorf("%w: the MCP client is not wired in", ErrNotImplemented)
	}
	return c.server.cfg.MCP, nil
}

func hasMCP(cfg Config) bool { return cfg.MCP != nil }

// mcpMethods is §5.27. §2 gives them to every client kind that may edit the tree, `umb mcp`
// included (REQ-CLI-008).
func mcpMethods() map[string]method {
	return map[string]method{
		"mcp.server.list":   {handle: handleMcpList, kinds: treeClients, params: emptyResult{}, result: mcpListResult{}},
		"mcp.server.add":    {handle: handleMcpAdd, userOnly: true, kinds: treeClients, params: mcpAddParams{}, result: McpServer{}},
		"mcp.server.remove": {handle: handleMcpRemove, userOnly: true, kinds: treeClients, params: mcpRemoveParams{}, result: emptyResult{}},
		// What a server offers is read before it is trusted; trusting it is the user's alone, so
		// an agent's terminal is refused it (T-HRD-31).
		"mcp.server.tools": {handle: handleMcpTools, kinds: treeClients, params: mcpRemoveParams{}, result: mcpToolsResult{}},
		"mcp.server.trust": {handle: handleMcpTrust, userOnly: true, kinds: treeClients, params: mcpTrustParams{}, result: McpServer{}},
	}
}

// McpTool is one tool as `mcp.server.tools` shows it: the server's own name, description and
// input schema, as the model would read them.
type McpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

type mcpToolsResult struct {
	Name   string    `json:"name"`
	Digest string    `json:"digest"`
	Tools  []McpTool `json:"tools"`
}

func handleMcpTools(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := mcpServers(c)
	if err != nil {
		return nil, err
	}
	var p mcpRemoveParams
	if err := decode(raw, &p, "mcp.server.tools"); err != nil {
		return nil, err
	}
	if p.Name == "" {
		return nil, ValidationError("name is required", ErrorField{Field: remoteNameField, Issue: requiredTag})
	}
	listing, err := svc.Tools(ctx, p.Name)
	if err != nil {
		return nil, err
	}
	out := mcpToolsResult{Name: p.Name, Digest: listing.Digest, Tools: make([]McpTool, 0, len(listing.Tools))}
	for _, t := range listing.Tools {
		schema := t.InputSchema
		if schema == nil {
			schema = map[string]any{}
		}
		out.Tools = append(out.Tools, McpTool{Name: t.Name, Description: t.Description, InputSchema: schema})
	}
	return out, nil
}

type mcpTrustParams struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

func handleMcpTrust(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := mcpServers(c)
	if err != nil {
		return nil, err
	}
	var p mcpTrustParams
	if err := decode(raw, &p, "mcp.server.trust"); err != nil {
		return nil, err
	}
	switch {
	case p.Name == "":
		return nil, ValidationError("name is required", ErrorField{Field: remoteNameField, Issue: requiredTag})
	case p.Digest == "":
		return nil, ValidationError("digest is required: the one mcp.server.tools showed", ErrorField{Field: "digest", Issue: requiredTag})
	}
	s, err := svc.Trust(ctx, p.Name, p.Digest)
	if err != nil {
		return nil, err
	}
	return toWireMcpServer(s), nil
}

type mcpListResult struct {
	Items []McpServer `json:"items"`
}

func handleMcpList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := mcpServers(c)
	if err != nil {
		return nil, err
	}
	var p emptyResult
	if err := decode(raw, &p, "mcp.server.list"); err != nil {
		return nil, err
	}
	list, err := svc.List(ctx)
	if err != nil {
		return nil, err
	}
	out := mcpListResult{Items: make([]McpServer, 0, len(list))}
	for _, s := range list {
		out.Items = append(out.Items, toWireMcpServer(s))
	}
	return out, nil
}

type mcpAddParams struct {
	Name      string            `json:"name"`
	Transport string            `json:"transport"`
	Command   string            `json:"command" api:"optional"`
	Args      []string          `json:"args" api:"optional"`
	URL       string            `json:"url" api:"optional"`
	EnvRefs   map[string]string `json:"env_refs" api:"optional"`
	Trust     string            `json:"trust" api:"optional"`
}

func handleMcpAdd(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := mcpServers(c)
	if err != nil {
		return nil, err
	}
	var p mcpAddParams
	if err := decode(raw, &p, "mcp.server.add"); err != nil {
		return nil, err
	}
	// A server added from the CLI is always untrusted (REQ-CLI-008). The daemon holds that,
	// so a script speaking JSON-RPC as a cli client cannot add a trusted one.
	if c.clientKind == ClientCLI && p.Trust != "" && p.Trust != string(mcpdomain.TrustUntrusted) {
		return nil, fmt.Errorf("%w: a server added by a cli client is untrusted", mcpdomain.ErrValidation)
	}
	s, err := svc.Add(ctx, mcpdomain.AddParams{
		Name: p.Name, Transport: mcpdomain.Transport(p.Transport), Command: p.Command, Args: p.Args, URL: p.URL,
		EnvRefs: p.EnvRefs, Trust: mcpdomain.Trust(p.Trust),
	})
	if err != nil {
		return nil, err
	}
	return toWireMcpServer(s), nil
}

type mcpRemoveParams struct {
	Name string `json:"name"`
}

func handleMcpRemove(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := mcpServers(c)
	if err != nil {
		return nil, err
	}
	var p mcpRemoveParams
	if err := decode(raw, &p, "mcp.server.remove"); err != nil {
		return nil, err
	}
	if p.Name == "" {
		return nil, ValidationError("name is required", ErrorField{Field: "name", Issue: requiredTag})
	}
	if err := svc.Remove(ctx, p.Name); err != nil {
		return nil, err
	}
	return emptyResult{}, nil
}

// mcpDomainError maps the MCP module's sentinels onto §3.
func mcpDomainError(err error) (int, string, bool) {
	switch {
	case errors.Is(err, mcpdomain.ErrNotFound):
		return codeNotFound, domainNotFound, true
	case errors.Is(err, mcpdomain.ErrValidation):
		return codeValidationError, domainValidationError, true
	case errors.Is(err, mcpdomain.ErrConfigInvalid):
		return codeConfigInvalid, domainConfigInvalid, true
	case errors.Is(err, mcpdomain.ErrConflict):
		return codeConflict, domainConflict, true
	case errors.Is(err, mcpdomain.ErrUnavailable):
		// A server not connected has no tools to show or trust yet: the state conflicts.
		return codeConflict, domainConflict, true
	default:
		return 0, "", false
	}
}
