package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func TestRenderMarkdownTableHeadingsAndInline_REQ_TUI_014(t *testing.T) {
	t.Parallel()

	src := strings.Join([]string{
		"## Updated versions",
		"| Component | Version | Source |",
		"|---|---|---|",
		"| **Reflex** | `>=0.12.1` | `pyproject.toml`, `requirements.txt` |",
		"| **Ant Design (antd)** | `^6.7.5` | `base.py` (`ANTD_VERSION`) |",
		"",
		"### Tests",
		"- [x] **20 tests** passing (`test_event_specs.py`)",
		"- [ ] Pending release tag `v0.3.0`",
		"> Check [PR #2](https://github.com/ecrespo/reflex-ant-design/pull/2) before tagging.",
		"",
		"```python",
		"def ok(x):",
		"    return x * 2",
		"```",
	}, "\n")

	lines := renderMarkdown(src, 80, true)
	joined := strings.Join(lines, "\n")
	plain := ansi.Strip(joined)

	// No raw markdown syntax artifacts left in rendered output.
	for _, raw := range []string{"## Updated", "|---|---|---|", "**Reflex**", "**20 tests**", "```python"} {
		if strings.Contains(plain, raw) {
			t.Fatalf("raw markdown syntax %q leaked into rendered output:\n%s", raw, plain)
		}
	}

	// Box-drawing table structure, heading text, list markers, code block header, and link URL preserved.
	for _, want := range []string{
		"Updated versions",
		"┌", "┬", "┐", "├", "┼", "┤", "└", "┴", "┘",
		"Component", "Reflex", ">=0.12.1", "Ant Design (antd)",
		"✓", "20 tests", "○", "Pending release tag",
		"PR #2", "https://github.com/ecrespo/reflex-ant-design/pull/2",
		"python", "    return x * 2",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("rendered markdown missing %q:\n%s", want, plain)
		}
	}

	// Every rendered line fits strictly within width=80 terminal cells.
	for i, ln := range lines {
		if w := ansi.StringWidth(ln); w > 80 {
			t.Fatalf("line %d exceeds width 80 (got %d): %q", i, w, ansi.Strip(ln))
		}
	}

	// Narrow terminal width wraps table cells cleanly without overflowing.
	narrow := renderMarkdown(src, 44, true)
	for i, ln := range narrow {
		if w := ansi.StringWidth(ln); w > 44 {
			t.Fatalf("narrow line %d exceeds width 44 (got %d): %q", i, w, ansi.Strip(ln))
		}
	}

	// Unclosed streaming code fence renders cleanly without dropping content.
	streaming := renderMarkdown("Here is code:\n```go\nfmt.Println(\"hi\")", 60, true)
	streamPlain := ansi.Strip(strings.Join(streaming, "\n"))
	if !strings.Contains(streamPlain, "go") || !strings.Contains(streamPlain, `fmt.Println("hi")`) {
		t.Fatalf("unclosed streaming fence dropped content:\n%s", streamPlain)
	}

	// Arithmetic asterisks stay untouched (not turned into italics).
	mathPlain := ansi.Strip(strings.Join(renderMarkdown("Compute 2 * 3 * 4 = 24", 60, true), "\n"))
	if !strings.Contains(mathPlain, "2 * 3 * 4 = 24") {
		t.Fatalf("math asterisks mangled: %q", mathPlain)
	}
}

func TestAgentPanelRendersMarkdownAndPreservesRawCopy_REQ_TUI_014(t *testing.T) {
	h := newHarness(t)
	h.m.richChrome = true
	h.openSession()
	h.step(ctrlSpace())
	h.typeText("show summary")
	h.step(keyPress(t, "enter"))

	rawMD := "## Summary\n| Tool | Status |\n|---|---|\n| **pytest** | `20 passed` |"
	h.event(ports.Event{Kind: ports.EventThreadDelta, ThreadID: "thr_fake", Text: rawMD})
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", StopReason: "end_turn"})

	viewPlain := ansi.Strip(h.m.View().Content)
	if !strings.Contains(viewPlain, "┌") || !strings.Contains(viewPlain, "pytest") || strings.Contains(viewPlain, "|---|---|") {
		t.Fatalf("expected rendered markdown table in agent view:\n%s", viewPlain)
	}

	// Raw markdown entry text must remain intact for /copy.
	var stored string
	for _, e := range h.m.agent.entries {
		if e.kind == entryAgent {
			stored += e.text
		}
	}
	if stored != rawMD {
		t.Fatalf("stored raw entry text mutated: got %q, want %q", stored, rawMD)
	}
}
