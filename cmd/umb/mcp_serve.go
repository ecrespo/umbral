package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"strings"

	"github.com/ecrespo/umbral/internal/client"
	"github.com/ecrespo/umbral/internal/mcpserver"
	mcpdomain "github.com/ecrespo/umbral/internal/mcpserver/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

type clientDaemonCaller struct {
	c *client.Client
}

func (d clientDaemonCaller) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := d.c.Call(ctx, method, params, &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return json.RawMessage(`{}`), nil
	}
	return raw, nil
}

// cmdMcpServe runs Umbral as an MCP server over stdio (default, zero open TCP ports) or
// opt-in loopback-only Streamable HTTP with Bearer authentication (REQ-MCPS-001..003).
func cmdMcpServe(ctx context.Context, args []string, stdin io.Reader, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb mcp serve", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	httpAddr := fs.String("http", "", "opt-in Streamable HTTP loopback bind address (e.g. 127.0.0.1:7341); default is stdio")
	tokenEnv := fs.String("token-env", "", "optional environment variable holding the HTTP Bearer token (generated randomly if omitted)")
	if _, _, err := parseInterleaved(fs, args); err != nil {
		return exitFailure
	}

	addr := strings.TrimSpace(*httpAddr)
	if addr != "" {
		if err := mcpdomain.ValidateLoopbackAddr(addr); err != nil {
			stderr.printf("umb mcp serve: %v\n", err)
			return exitFailure
		}
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	srv, err := mcpserver.NewServer(mcpserver.Config{
		Backend:       clientDaemonCaller{c: c},
		Redact:        func(s string) string { return secdomain.Redact(s).Text },
		ServerVersion: buildVersion(),
	})
	if err != nil {
		stderr.printf("umb mcp serve: %v\n", err)
		return exitFailure
	}

	if addr != "" {
		tok := ""
		if envName := strings.TrimSpace(*tokenEnv); envName != "" {
			tok = strings.TrimSpace(os.Getenv(envName))
		}
		if tok == "" {
			var genErr error
			tok, genErr = mcpdomain.GenerateBearerToken()
			if genErr != nil {
				stderr.printf("umb mcp serve: %v\n", genErr)
				return exitFailure
			}
		}
		err := srv.ServeHTTP(ctx, addr, tok, func(bound string) {
			stderr.printf("umbral mcp server listening on http://%s/mcp (Authorization: Bearer %s)\n", bound, tok)
		})
		if err != nil {
			stderr.printf("umb mcp serve: %v\n", err)
			return exitFailure
		}
		return exitOK
	}

	if err := srv.ServeStdio(ctx, stdin, stdout.w); err != nil {
		stderr.printf("umb mcp serve: %v\n", err)
		return exitFailure
	}
	return exitOK
}
