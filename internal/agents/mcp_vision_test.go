package agents

import (
	"bytes"
	"context"
	"strings"
	"testing"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
)

type visionScriptedModels struct {
	*scripted
	visionOK bool
}

func (v *visionScriptedModels) SupportsVision(context.Context, string, string) bool {
	return v.visionOK
}

var _ ports.VisionModels = (*visionScriptedModels)(nil)

// TestMCPImageContentPropagatesAfterToolBatchAndRespectsVisionSupport_REQ_MCP_001 verifies:
//  1. Multimodal images returned by a tool (e.g. Playwright MCP browser_take_screenshot) are
//     attached to a follow-up RoleUser message AFTER all RoleTool results from that step and
//     set req.Vision=true on the next model call.
//  2. When the thread's configured model does not support vision, binary images are skipped
//     gracefully and the turn completes using the text placeholder without setting req.Vision.
func TestMCPImageContentPropagatesAfterToolBatchAndRespectsVisionSupport_REQ_MCP_001(t *testing.T) {
	t.Parallel()

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	shotName := "mcp_playwright_browser_take_screenshot"
	makeShotTool := func() *fakeTool {
		return &fakeTool{
			risk:     secdomain.RiskReadOnly,
			optional: true,
			runFn: func(context.Context, toolsdomain.Env, toolsdomain.Call, toolsdomain.Grant) (toolsdomain.Result, error) {
				return toolsdomain.Result{
					Summary: "captured screenshot",
					Text:    "[image image/png, 8 bytes]",
					Images: []llm.ImagePart{{
						Filename:  "mcp_playwright_browser_take_screenshot_1.png",
						MediaType: "image/png",
						Data:      pngBytes,
					}},
				}, nil
			},
		}
	}

	twoCalls := []llm.Event{
		{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "tc_img", Name: shotName, Input: `{}`}},
		{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "tc_txt", Name: "read_file", Input: `{"path":"README.md"}`}},
		{Kind: llm.EventDone, Usage: llm.Usage{InputTokens: 20, OutputTokens: 10}},
	}

	// Case 1: vision-capable model receives both RoleTool messages first, then the visual RoleUser message.
	rVision := newRig(t, twoCalls, answer("I see the login button rendered cleanly."))
	rVision.tools.tools[shotName] = makeShotTool()
	rVision.rt.cfg.Models = &visionScriptedModels{scripted: rVision.models, visionOK: true}
	th1 := rVision.thread(t, domain.CreateParams{})
	_, end1 := rVision.send(t, th1.ID, "take a screenshot and inspect it", "")
	if end1.StopReason != domain.StopEndTurn {
		t.Fatalf("vision turn stop = %s, want end_turn", end1.StopReason)
	}
	reqs1 := rVision.models.requests()
	if len(reqs1) != 2 {
		t.Fatalf("vision requests = %d, want 2", len(reqs1))
	}
	step2 := reqs1[1].Request
	if !step2.Vision {
		t.Fatal("expected step 2 Request.Vision = true after MCP ImageContent")
	}
	msgs := step2.Messages
	if len(msgs) < 4 {
		t.Fatalf("step 2 messages too short: %+v", msgs)
	}
	n := len(msgs)
	if msgs[n-3].Role != llm.RoleTool || msgs[n-2].Role != llm.RoleTool || msgs[n-1].Role != llm.RoleUser {
		t.Fatalf("expected [RoleTool, RoleTool, RoleUser(Images)] at tail, got roles [%s, %s, %s]",
			msgs[n-3].Role, msgs[n-2].Role, msgs[n-1].Role)
	}
	if len(msgs[n-1].Images) != 1 || !bytes.Equal(msgs[n-1].Images[0].Data, pngBytes) ||
		!strings.Contains(msgs[n-1].Text, shotName) {
		t.Fatalf("visual follow-up message = %+v", msgs[n-1])
	}

	// Case 2: text-only model skips binary images and completes cleanly with text placeholder only.
	rTextOnly := newRig(t, twoCalls, answer("Screenshot saved; text summary confirms capture."))
	rTextOnly.tools.tools[shotName] = makeShotTool()
	rTextOnly.rt.cfg.Models = &visionScriptedModels{scripted: rTextOnly.models, visionOK: false}
	th2 := rTextOnly.thread(t, domain.CreateParams{})
	_, end2 := rTextOnly.send(t, th2.ID, "take a screenshot", "")
	if end2.StopReason != domain.StopEndTurn {
		t.Fatalf("text-only turn stop = %s, want end_turn", end2.StopReason)
	}
	reqs2 := rTextOnly.models.requests()
	if len(reqs2) != 2 {
		t.Fatalf("text-only requests = %d, want 2", len(reqs2))
	}
	if reqs2[1].Request.Vision {
		t.Fatal("expected Request.Vision = false for text-only model")
	}
	for _, m := range reqs2[1].Request.Messages {
		if len(m.Images) > 0 {
			t.Fatalf("text-only model must not receive binary Images: %+v", m)
		}
	}
}

// TestProfileAllowsToolCombinesBuiltinToolsAndMCPServers_REQ_AGP_005 verifies that a profile
// declaring both `tools` (built-in allowlist) and `mcp_servers` (such as built-in `web-qa`
// with `mcp_servers: [playwright]`) allows Playwright MCP tools and listed built-in tools
// while denying unlisted built-in tools, other MCP servers, and explicit `disallowed_tools`.
func TestProfileAllowsToolCombinesBuiltinToolsAndMCPServers_REQ_AGP_005(t *testing.T) {
	t.Parallel()

	webQA := &agentdefsdomain.Profile{
		Name:            "web-qa",
		Tools:           []string{"read_file", "run_command"},
		MCPServers:      []string{"playwright"},
		DisallowedTools: []string{"mcp_playwright_browser_evaluate"},
	}
	explorer := &agentdefsdomain.Profile{
		Name:  "explorer",
		Tools: []string{"read_file", "grep"},
	}

	for _, tc := range []struct {
		prof *agentdefsdomain.Profile
		tool string
		want bool
	}{
		{webQA, "read_file", true},
		{webQA, "run_command", true},
		{webQA, "write_file", false},
		{webQA, "mcp_playwright_browser_snapshot", true},
		{webQA, "mcp_playwright_browser_take_screenshot", true},
		{webQA, "mcp_playwright_browser_evaluate", false},
		{webQA, "mcp_gitlab_list_issues", false},
		{explorer, "read_file", true},
		{explorer, "mcp_playwright_browser_snapshot", false},
	} {
		if got := profileAllowsTool(tc.prof, tc.tool); got != tc.want {
			t.Errorf("profileAllowsTool(%s, %q) = %v, want %v", tc.prof.Name, tc.tool, got, tc.want)
		}
	}
}
