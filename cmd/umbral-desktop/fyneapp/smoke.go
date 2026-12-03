package fyneapp

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

const (
	defaultSmokeTimeout = 90 * time.Second
	smokePollInterval   = 50 * time.Millisecond
)

// SmokeConfig configures the automated end-to-end smoke check (UMBRAL_DESKTOP_SMOKE /
// UMBRAL_DESKTOP_SMOKE_MCP) used by scripts/desktop_smoke.sh under xvfb.
type SmokeConfig struct {
	Marker  string
	MCPName string
	Timeout time.Duration
	OnLog   func(msg string)
}

// ValidateSmokeMarker ensures the smoke marker is non-empty ASCII digits and parses it.
func ValidateSmokeMarker(marker string) (uint64, error) {
	if marker == "" || strings.Trim(marker, "0123456789") != "" {
		return 0, fmt.Errorf("umbral-desktop: UMBRAL_DESKTOP_SMOKE is %q, want digits", marker)
	}
	v, err := strconv.ParseUint(marker, 10, 63)
	if err != nil {
		return 0, fmt.Errorf("umbral-desktop: parse UMBRAL_DESKTOP_SMOKE: %w", err)
	}
	return v, nil
}

// RunSmoke drives the live Fyne shell end-to-end against bridge: it types an arithmetic
// command into the focused terminal pane, verifies the shell's computed output is drawn in
// the native Terminal widget, and optionally shows and trusts a held MCP server via MCPView.
func RunSmoke(ctx context.Context, shell *Shell, bridge BridgeClient, cfg SmokeConfig) error {
	marker, err := ValidateSmokeMarker(cfg.Marker)
	if err != nil {
		return err
	}
	if shell == nil || shell.WorkspaceView() == nil {
		return errors.New("smoke: workspace view is not mounted")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultSmokeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	logFn := cfg.OnLog
	if logFn == nil {
		logFn = func(string) {}
	}

	ws := shell.WorkspaceView()
	sid, term, err := waitForFocusedTerminal(ctx, ws)
	if err != nil {
		return err
	}

	expected := fmt.Sprintf("smoke-%d", marker+1)
	cmd := fmt.Sprintf("echo smoke-$((%s+1))\r", cfg.Marker)
	if err := bridge.Input(sid, cmd); err != nil {
		return fmt.Errorf("smoke: send terminal input: %w", err)
	}

	if err := waitUntil(ctx, func() bool {
		return strings.Contains(term.PlainText(), expected)
	}); err != nil {
		return fmt.Errorf("smoke: timed out waiting for %q (pane shows %q)", expected, term.PlainText())
	}
	logFn("smoke: drawn")

	if cfg.MCPName != "" {
		if err := runSmokeMCP(ctx, shell.MCPView(), cfg.MCPName); err != nil {
			return err
		}
		logFn("smoke: mcp trusted")
	}
	return nil
}

func waitForFocusedTerminal(ctx context.Context, ws *WorkspaceView) (string, *Terminal, error) {
	var sid string
	var term *Terminal
	err := waitUntil(ctx, func() bool {
		sid = ws.FocusedSessionID()
		if sid == "" {
			return false
		}
		term = ws.Terminal(sid)
		return term != nil
	})
	if err != nil {
		return "", nil, errors.New("smoke: timed out waiting for an attached terminal pane")
	}
	return sid, term, nil
}

func runSmokeMCP(ctx context.Context, mv *MCPView, name string) error {
	if mv == nil {
		return errors.New("smoke: MCP view is not mounted")
	}

	// Wait until the daemon reports the server with held tools in the MCP tab.
	if err := waitUntil(ctx, func() bool {
		var held bool
		fyne.DoAndWait(func() {
			if err := mv.Refresh(); err != nil {
				return
			}
			for _, srv := range mv.Servers() {
				if srv.Name == name && len(srv.Held) > 0 {
					held = true
					return
				}
			}
		})
		return held
	}); err != nil {
		return fmt.Errorf("smoke: timed out waiting for held MCP server %q", name)
	}

	// Open its tool listing via ShowTools and verify the Trust button is last after rendered tools.
	var showErr error
	var trustBtn *widget.Button
	fyne.DoAndWait(func() {
		showErr = mv.ShowTools(name)
		if showErr != nil {
			return
		}
		if len(mv.ShownTools(name)) == 0 || mv.ShownDigest(name) == "" {
			showErr = fmt.Errorf("smoke: MCP server %q showed no tools or empty digest", name)
			return
		}
		objs := mv.ToolsBoxObjects(name)
		if len(objs) == 0 {
			showErr = fmt.Errorf("smoke: MCP server %q tools box is empty", name)
			return
		}
		btn, ok := objs[len(objs)-1].(*widget.Button)
		if !ok || btn.Text != mcpTrustButtonLabel || btn.OnTapped == nil {
			showErr = fmt.Errorf("smoke: last control in MCP tools box is not %q", mcpTrustButtonLabel)
			return
		}
		trustBtn = btn
	})
	if showErr != nil {
		return showErr
	}

	// Press "Trust these tools" through the widget's tap handler.
	fyne.DoAndWait(func() {
		trustBtn.OnTapped()
	})

	// Confirm the MCP tab now reads the server as trusted with zero held tools.
	if err := waitUntil(ctx, func() bool {
		var trusted bool
		fyne.DoAndWait(func() {
			for _, srv := range mv.Servers() {
				if srv.Name == name && srv.Trust == "trusted" && len(srv.Held) == 0 {
					trusted = true
					return
				}
			}
		})
		return trusted
	}); err != nil {
		return fmt.Errorf("smoke: MCP server %q was not trusted", name)
	}
	return nil
}

func waitUntil(ctx context.Context, pred func() bool) error {
	if pred() {
		return nil
	}
	ticker := time.NewTicker(smokePollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if pred() {
				return nil
			}
		}
	}
}
