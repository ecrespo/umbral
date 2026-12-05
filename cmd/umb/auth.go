package main

import (
	"bufio"
	"context"
	"flag"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
)

// oauthPollInterval controls how often `umb auth login` polls auth.oauth.status.
var oauthPollInterval = 250 * time.Millisecond

type authFlowView struct {
	FlowID          string `json:"flow_id"`
	ProviderID      string `json:"provider_id"`
	Flow            string `json:"flow"`
	State           string `json:"state"`
	AuthURL         string `json:"auth_url,omitempty"`
	VerificationURI string `json:"verification_uri,omitempty"`
	UserCode        string `json:"user_code,omitempty"`
	ExpiresAtMs     int64  `json:"expires_at_ms,omitempty"`
	Error           string `json:"error,omitempty"`
}

type providerAuthView struct {
	ProviderID    string `json:"provider_id"`
	Type          string `json:"type"`
	Kind          string `json:"kind"`
	KeyringPath   string `json:"keyring_path,omitempty"`
	Authenticated bool   `json:"authenticated"`
	ExpiresAtMs   int64  `json:"expires_at_ms,omitempty"`
	HasRefresh    bool   `json:"has_refresh,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

type authStatusResp struct {
	Providers []providerAuthView `json:"providers"`
}

type authSetKeyReq struct {
	ProviderID string `json:"provider_id"`
	Secret     string `json:"secret"`
}

type authProviderReq struct {
	ProviderID string `json:"provider_id"`
}

type authFlowReq struct {
	FlowID string `json:"flow_id"`
}

const subAuthStatus = "status"

// cmdAuth implements `umb auth set-key|delete-key|login|status|logout` (REQ-CLI-010,
// REQ-SEC-019, REQ-SEC-020). Secrets are read only from a no-echo TTY prompt or --stdin,
// never from command-line arguments.
func cmdAuth(ctx context.Context, args []string, stdin io.Reader, stdout, stderr *printer) int {
	const usageText = "umb auth: set-key PROVIDER [--stdin] | delete-key PROVIDER | login PROVIDER [--no-browser] [--timeout D] | status [--json] | logout PROVIDER"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "set-key":
		return cmdAuthSetKey(ctx, rest, stdin, stdout, stderr)
	case "delete-key":
		return cmdAuthProviderOp(ctx, "auth.delete_key", "removed API key for", rest, stdout, stderr)
	case "logout":
		return cmdAuthProviderOp(ctx, "auth.logout", "logged out", rest, stdout, stderr)
	case subAuthStatus:
		return cmdAuthStatus(ctx, rest, stdout, stderr)
	case "login":
		return cmdAuthLogin(ctx, rest, stdout, stderr)
	default:
		stderr.printf("umb auth: unknown subcommand %q\n%s\n", sub, usageText)
		return exitFailure
	}
}

func cmdAuthSetKey(ctx context.Context, args []string, stdin io.Reader, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb auth set-key", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	fromStdin := fs.Bool("stdin", false, "read the API key from stdin instead of prompting")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) == 0 {
		stderr.println("umb auth set-key: expected PROVIDER (key is read from TTY or --stdin, never as an argument)")
		return exitFailure
	}
	if len(pos) > 1 {
		stderr.println("umb auth set-key: refusing extra positional argument; never pass a secret on the command line (use --stdin or the interactive prompt)")
		return exitFailure
	}
	providerID := pos[0]

	secret, err := readSecretInput(providerID, *fromStdin, stdin, stderr)
	if err != nil {
		stderr.printf("umb auth set-key: %v\n", err)
		return exitFailure
	}
	if secret == "" {
		stderr.println("umb auth set-key: secret must not be empty")
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := c.Call(callCtx, "auth.set_key", authSetKeyReq{
		ProviderID: providerID,
		Secret:     secret,
	}, nil); err != nil {
		return callFailed(stderr, "auth.set_key", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, struct {
			ProviderID string `json:"provider_id"`
			Stored     bool   `json:"stored"`
		}{ProviderID: providerID, Stored: true})
	}
	stdout.printf("stored API key for %s in the OS keyring\n", printable(providerID))
	return exitOK
}

func readSecretInput(providerID string, fromStdin bool, stdin io.Reader, stderr *printer) (string, error) {
	if !fromStdin {
		if f, ok := stdin.(*os.File); ok && term.IsTerminal(f.Fd()) {
			stderr.printf("Enter API key for %s: ", printable(providerID))
			b, err := term.ReadPassword(f.Fd())
			stderr.println("")
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(string(b)), nil
		}
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func cmdAuthProviderOp(ctx context.Context, method, verb string, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb "+method, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.printf("umb %s: expected PROVIDER\n", method)
		return exitFailure
	}
	providerID := pos[0]

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := c.Call(callCtx, method, authProviderReq{ProviderID: providerID}, nil); err != nil {
		return callFailed(stderr, method, err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, struct {
			ProviderID string `json:"provider_id"`
			OK         bool   `json:"ok"`
		}{ProviderID: providerID, OK: true})
	}
	stdout.printf("%s %s\n", verb, printable(providerID))
	return exitOK
}

func cmdAuthStatus(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb auth status", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	var resp authStatusResp
	if err := c.Call(callCtx, "auth.status", nil, &resp); err != nil {
		return callFailed(stderr, "auth.status", err)
	}
	if f.asJSON {
		return printJSON(stdout, stderr, resp)
	}
	if len(resp.Providers) == 0 {
		stdout.println("no providers configured")
		return exitOK
	}
	for _, p := range resp.Providers {
		state := "unauthenticated"
		if p.Authenticated {
			state = "authenticated"
		}
		extra := ""
		if p.Reason != "" {
			extra = " (" + printable(p.Reason) + ")"
		} else if p.ExpiresAtMs > 0 {
			extra = " (expires " + time.UnixMilli(p.ExpiresAtMs).UTC().Format(time.RFC3339) + ")"
		}
		stdout.printf("%-16s %-12s %-8s %s%s\n",
			printable(p.ProviderID), printable(p.Type), printable(p.Kind), state, extra)
	}
	return exitOK
}

func cmdAuthLogin(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb auth login", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	noBrowser := fs.Bool("no-browser", false, "do not launch the system browser automatically")
	timeout := fs.Duration("timeout", 5*time.Minute, "how long to wait for OAuth completion")
	pos, more, err := parseInterleaved(fs, args)
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)
	if len(pos) != 1 {
		stderr.println("umb auth login: expected PROVIDER")
		return exitFailure
	}
	providerID := pos[0]

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	startCtx, startCancel := context.WithTimeout(ctx, callTimeout)
	var flow authFlowView
	err = c.Call(startCtx, "auth.oauth.start", authProviderReq{ProviderID: providerID}, &flow)
	startCancel()
	if err != nil {
		return callFailed(stderr, "auth.oauth.start", err)
	}

	if flow.UserCode != "" {
		stderr.printf("Open %s and enter code: %s\n", printable(flow.VerificationURI), printable(flow.UserCode))
	} else if flow.AuthURL != "" {
		stderr.printf("Open this URL to authorize %s:\n  %s\n", printable(providerID), printable(flow.AuthURL))
		if !*noBrowser && os.Getenv("UMBRAL_NO_BROWSER") != "1" {
			openBrowser(ctx, flow.AuthURL)
		}
	}

	waitCtx, waitCancel := context.WithTimeout(ctx, *timeout)
	defer waitCancel()

	ticker := time.NewTicker(oauthPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-waitCtx.Done():
			cancelCtx, cc := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			_ = c.Call(cancelCtx, "auth.oauth.cancel", authFlowReq{FlowID: flow.FlowID}, nil)
			cc()
			stderr.printf("umb auth login: timed out or cancelled waiting for %s\n", printable(providerID))
			return exitFailure
		case <-ticker.C:
			pollCtx, pc := context.WithTimeout(waitCtx, callTimeout)
			var cur authFlowView
			err := c.Call(pollCtx, "auth.oauth.status", authFlowReq{FlowID: flow.FlowID}, &cur)
			pc()
			if err != nil {
				return callFailed(stderr, "auth.oauth.status", err)
			}
			switch cur.State {
			case "pending":
				continue
			case "completed":
				if f.asJSON {
					return printJSON(stdout, stderr, cur)
				}
				stdout.printf("authenticated %s via OAuth (%s)\n", printable(providerID), printable(cur.Flow))
				return exitOK
			default:
				if f.asJSON {
					_ = printJSON(stdout, stderr, cur)
					return exitFailure
				}
				stderr.printf("umb auth login: %s (%s)\n", printable(cur.State), printable(cur.Error))
				return exitFailure
			}
		}
	}
}

func openBrowser(ctx context.Context, rawURL string) {
	if !strings.HasPrefix(rawURL, "https://") && !strings.HasPrefix(rawURL, "http://127.0.0.1") {
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", rawURL) //nolint:gosec // G204: rawURL is validated to https:// or loopback and comes from umbrald
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", rawURL) //nolint:gosec // G204: rawURL is validated to https:// or loopback and comes from umbrald
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", rawURL) //nolint:gosec // G204: rawURL is validated to https:// or loopback and comes from umbrald
	}
	_ = cmd.Start()
}
