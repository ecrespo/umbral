package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

const (
	defaultReadPaneBlocks  = 3
	maxReadPaneBlocks      = 5
	maxReadPaneScreenBytes = 16 << 10
	maxReadPaneBlockBytes  = 4 << 10
)

// readPaneTool is the confined read-only `read_pane` built-in tool (DD-042, REQ-AGT-019).
// It reads ONLY terminal panes explicitly linked to the calling thread in `thread_panes`,
// scrubs every field through Umbral's redaction rules (Art. 4), and always marks its result
// Tainted (REQ-SEC-034, Art. 5).
type readPaneTool struct {
	panes  ports.PaneReader
	redact func(string) string
}

type readPaneInput struct {
	PaneID       string `json:"pane_id"`
	RecentBlocks *int   `json:"recent_blocks,omitempty"`
}

func (readPaneTool) Spec() domain.Spec {
	return domain.Spec{
		Name: "read_pane",
		Description: "Read the current terminal screen and recent command blocks of a user terminal pane " +
			"explicitly bound to this thread (listed under <bound_terminals>). Read-only; never writes to user panes.",
		Risk: secdomain.RiskReadOnly,
		InputSchema: object([]string{"pane_id"}, map[string]any{
			"pane_id": nonEmpty("Identifier of a terminal pane bound to this thread (e.g. w1:p1)."),
			"recent_blocks": map[string]any{
				kType:        tInteger,
				kDescription: "Number of recent command blocks to include (0-5, default 3).",
				kMinimum:     0,
				kMaximum:     maxReadPaneBlocks,
			},
		}),
	}
}

func (readPaneTool) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in readPaneInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	return secdomain.Action{
		ThreadID:  env.ThreadID,
		Tool:      "read_pane",
		Risk:      secdomain.RiskReadOnly,
		Target:    "pane:" + strings.TrimSpace(in.PaneID),
		Cwd:       env.Cwd,
		WriteRoot: env.WriteRoot,
	}, nil
}

func (readPaneTool) Summary(input json.RawMessage) string {
	var in readPaneInput
	_ = json.Unmarshal(input, &in)
	return "read_pane " + strings.TrimSpace(in.PaneID)
}

func (t readPaneTool) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	if t.panes == nil {
		return domain.Result{}, errors.New("read_pane: bound pane reader is not configured")
	}
	var in readPaneInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	paneID := strings.TrimSpace(in.PaneID)
	if paneID == "" {
		return domain.Result{}, fmt.Errorf("%w: pane_id is required", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(env.ThreadID) == "" {
		return domain.Result{}, fmt.Errorf("%w: thread context is required", domain.ErrNotAuthorized)
	}

	maxBlocks := defaultReadPaneBlocks
	if in.RecentBlocks != nil {
		maxBlocks = *in.RecentBlocks
		if maxBlocks < 0 {
			maxBlocks = 0
		}
		if maxBlocks > maxReadPaneBlocks {
			maxBlocks = maxReadPaneBlocks
		}
	}

	snap, err := t.panes.ReadBoundPane(ctx, env.ThreadID, paneID, maxBlocks)
	if err != nil {
		return domain.Result{}, err
	}

	scrub := func(s string) string {
		out := secdomain.Redact(s).Text
		if t.redact != nil {
			out = t.redact(out)
		}
		return out
	}

	screenText, screenTrunc := tailUTF8(scrub(snap.ScreenText), maxReadPaneScreenBytes)
	title := scrub(snap.Title)
	cwd := scrub(snap.Cwd)

	var b strings.Builder
	fmt.Fprintf(&b, "Bound terminal pane %s", snap.PaneID)
	if snap.TabID != "" {
		fmt.Fprintf(&b, " (tab=%s", snap.TabID)
		if snap.Role != "" {
			fmt.Fprintf(&b, ", role=%s", snap.Role)
		}
		b.WriteByte(')')
	}
	b.WriteByte('\n')
	if title != "" {
		fmt.Fprintf(&b, "Title: %s\n", title)
	}
	if cwd != "" {
		fmt.Fprintf(&b, "Cwd: %s\n", cwd)
	}
	b.WriteString("\n--- Screen ---\n")
	if screenTrunc {
		b.WriteString("[truncated: showing tail of screen]\n")
	}
	if strings.TrimSpace(screenText) == "" {
		b.WriteString("(empty screen)\n")
	} else {
		b.WriteString(screenText)
		if !strings.HasSuffix(screenText, "\n") {
			b.WriteByte('\n')
		}
	}

	if len(snap.RecentBlocks) > 0 {
		b.WriteString("\n--- Recent blocks ---\n")
		for i, blk := range snap.RecentBlocks {
			cmd := scrub(strings.TrimSpace(blk.Command))
			exitStr := "running"
			if blk.ExitCode != nil {
				exitStr = fmt.Sprintf("exit=%d", *blk.ExitCode)
			}
			fmt.Fprintf(&b, "\n[%d] (%s) $ %s\n", i+1, exitStr, cmd)
			out, outTrunc := tailUTF8(scrub(blk.Plain), maxReadPaneBlockBytes)
			if outTrunc {
				b.WriteString("[truncated: showing tail of block output]\n")
			}
			if strings.TrimSpace(out) != "" {
				b.WriteString(out)
				if !strings.HasSuffix(out, "\n") {
					b.WriteByte('\n')
				}
			}
		}
	}

	return domain.Result{
		Summary: fmt.Sprintf("read_pane %s (%d recent blocks)", snap.PaneID, len(snap.RecentBlocks)),
		Text:    b.String(),
		Tainted: true,
	}, nil
}

// tailUTF8 keeps at most maxBytes from the end of s on a valid UTF-8 rune boundary.
func tailUTF8(s string, maxBytes int) (string, bool) {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s, false
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:], true
}
