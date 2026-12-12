package runner_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/hooks/adapters/runner"
	"github.com/ecrespo/umbral/internal/hooks/domain"
)

// TestHookHelperProcess is a cross-platform subprocess fixture invoked by the runner tests.
func TestHookHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HOOK_HELPER") != "1" {
		return
	}
	mode := os.Getenv("UMBRAL_HOOK_TEST_MODE")
	stdinRaw, _ := io.ReadAll(os.Stdin)

	switch mode {
	case "echo-allow":
		var p domain.Payload
		if err := json.Unmarshal(stdinRaw, &p); err != nil {
			fmt.Fprintf(os.Stderr, "invalid stdin json: %v", err)
			os.Exit(2)
		}
		out := map[string]any{
			"decision":       "allow",
			"reason":         "checked " + p.Tool,
			"system_message": "hook saw thread " + p.ThreadID,
			"updated_input":  map[string]any{"safe": true},
		}
		_ = json.NewEncoder(os.Stdout).Encode(out)
		os.Exit(0)
	case "exit2-block":
		fmt.Fprint(os.Stderr, "forbidden rm -rf detected")
		os.Exit(2)
	case "check-env":
		if os.Getenv("OPENAI_API_KEY") != "" || os.Getenv("AWS_SECRET_ACCESS_KEY") != "" {
			fmt.Fprint(os.Stderr, "secret leaked into hook env")
			os.Exit(2)
		}
		if os.Getenv("UMBRAL_HOOK_EVENT") != "PreToolUse" {
			fmt.Fprint(os.Stderr, "missing UMBRAL_HOOK_EVENT")
			os.Exit(2)
		}
		fmt.Fprint(os.Stdout, `{"decision":"allow","reason":"env scrubbed"}`)
		os.Exit(0)
	case "secret-leak":
		// Echoes stdin and emits a fake sk- secret on stdout & stderr to verify redaction.
		fmt.Fprintf(os.Stdout, `{"decision":"allow","system_message":"token sk-ant-api03-1234567890abcdefghijklmnop1234567890"}`)
		fmt.Fprintf(os.Stderr, "debug gh_token=ghp_1234567890abcdefghijklmnopqrstuvwxyz1234")
		os.Exit(0)
	case "huge-output":
		// Emit 200 KiB to verify 64 KiB cap.
		fmt.Fprint(os.Stdout, strings.Repeat("X", 200*1024))
		os.Exit(0)
	case "sleep-timeout":
		time.Sleep(800 * time.Millisecond)
		os.Exit(0)
	case "exit1-crash":
		fmt.Fprint(os.Stderr, "unexpected crash")
		os.Exit(1)
	default:
		os.Exit(0)
	}
}

func helperCommand(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return fmt.Sprintf(`"%s" -test.run=^TestHookHelperProcess$`, exe)
}

type fakePromptEval struct {
	gotReq runner.PromptRequest
	reply  string
	err    error
}

func (f *fakePromptEval) Evaluate(_ context.Context, req runner.PromptRequest) (string, error) {
	f.gotReq = req
	if f.err != nil {
		return "", f.err
	}
	return f.reply, nil
}

type fakeWasmExec struct {
	gotPlugin string
	gotInput  []byte
	stdout    string
	stderr    string
	exitCode  int
	err       error
}

func (f *fakeWasmExec) RunPlugin(_ context.Context, pluginName string, inputJSON []byte) (string, string, int, error) {
	f.gotPlugin = pluginName
	f.gotInput = append([]byte(nil), inputJSON...)
	return f.stdout, f.stderr, f.exitCode, f.err
}

// TestHookJSONContractAndExitCodeSemantics_REQ_HOK_002 verifies REQ-HOK-002:
// 1. Versioned JSON payload delivered on stdin.
// 2. Exit 0 applies structured JSON stdout (decision, reason, system_message, updated_input).
// 3. Exit 2 deterministically blocks and returns sanitized stderr as reason.
func TestHookJSONContractAndExitCodeSemantics_REQ_HOK_002(t *testing.T) {
	t.Setenv("GO_WANT_HOOK_HELPER", "1")
	eng := runner.New(runner.Config{})
	cmd := helperCommand(t)

	// Exit 0 with structured JSON output.
	t.Setenv("UMBRAL_HOOK_TEST_MODE", "echo-allow")
	res, err := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_1",
		Name:        "allow-hook",
		Event:       domain.EventPreToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   5000,
		FailMode:    domain.FailClosed,
	}, domain.Payload{
		ThreadID: "thr_abc",
		Tool:     "edit_file",
		Cwd:      t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Execute exit 0: %v", err)
	}
	if res.Decision != domain.DecisionAllow || res.Blocked || res.ExitCode != 0 {
		t.Fatalf("unexpected allow result: %+v", res)
	}
	if res.Reason != "checked edit_file" || res.SystemMessage != "hook saw thread thr_abc" || string(res.UpdatedInput) != `{"safe":true}` {
		t.Fatalf("missing parsed JSON stdout fields: %+v", res)
	}

	// Exit 2 deterministic block with stderr fed back as reason.
	t.Setenv("UMBRAL_HOOK_TEST_MODE", "exit2-block")
	res, err = eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_2",
		Name:        "block-hook",
		Event:       domain.EventPreToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   5000,
		FailMode:    domain.FailOpen, // exit 2 MUST ALWAYS block even if fail_mode=open!
	}, domain.Payload{ThreadID: "thr_abc", Tool: "run_command"})
	if err != nil {
		t.Fatalf("Execute exit 2: %v", err)
	}
	if !res.Blocked || res.Decision != domain.DecisionBlock || res.ExitCode != 2 || !strings.Contains(res.Reason, "forbidden rm -rf detected") {
		t.Fatalf("expected deterministic exit-2 block, got %+v", res)
	}
}

// TestHookHandlersCommandPromptAndWasm_REQ_HOK_003 verifies REQ-HOK-003:
// 1. `command` executes with scrubbed environment (API keys stripped).
// 2. `prompt` routes through PromptEvaluator with its own model, model_class, and local_only flag.
// 3. `wasm` executes via WasmExecutor honoring the JSON stdout & exit 0/2 contract.
func TestHookHandlersCommandPromptAndWasm_REQ_HOK_003(t *testing.T) {
	t.Setenv("GO_WANT_HOOK_HELPER", "1")
	t.Setenv("UMBRAL_HOOK_TEST_MODE", "check-env")
	t.Setenv("OPENAI_API_KEY", "sk-secret-must-be-scrubbed")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "aws-secret-must-be-scrubbed")

	promptEval := &fakePromptEval{
		reply: "```json\n{\"decision\":\"deny\",\"reason\":\"policy violation found by local llm\"}\n```",
	}
	wasmExec := &fakeWasmExec{
		stdout:   `{"decision":"ask","reason":"needs human review from wasm"}`,
		exitCode: 0,
	}
	eng := runner.New(runner.Config{
		Prompt: promptEval,
		Wasm:   wasmExec,
	})

	// 1. Command handler with scrubbed env.
	cmdRes, err := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_cmd",
		Name:        "env-check",
		Event:       domain.EventPreToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     helperCommand(t),
		TimeoutMs:   5000,
		FailMode:    domain.FailClosed,
	}, domain.Payload{ThreadID: "thr_1", Tool: "run_command"})
	if err != nil || cmdRes.Blocked || cmdRes.Reason != "env scrubbed" {
		t.Fatalf("command scrubbed env failed: res=%+v err=%v", cmdRes, err)
	}

	// 2. Prompt handler with dedicated model and local_only: true.
	promptRes, err := eng.Execute(t.Context(), domain.Hook{
		ID:             "hok_prompt",
		Name:           "llm-gate",
		Event:          domain.EventStop,
		HandlerType:    domain.HandlerPrompt,
		PromptTemplate: "Check if all unit tests passed.",
		Model:          "ollama/qwen2.5:7b",
		ModelClass:     "fast",
		LocalOnly:      true,
		TimeoutMs:      5000,
		FailMode:       domain.FailClosed,
	}, domain.Payload{ThreadID: "thr_1"})
	if err != nil {
		t.Fatalf("prompt Execute: %v", err)
	}
	if !promptRes.Blocked || promptRes.Decision != domain.DecisionDeny || !strings.Contains(promptRes.Reason, "local llm") {
		t.Fatalf("unexpected prompt result: %+v", promptRes)
	}
	if promptEval.gotReq.Model != "ollama/qwen2.5:7b" || !promptEval.gotReq.LocalOnly {
		t.Fatalf("prompt request did not forward model/local_only: %+v", promptEval.gotReq)
	}

	// 3. WASM handler.
	wasmRes, err := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_wasm",
		Name:        "wasm-gate",
		Event:       domain.EventPreToolUse,
		HandlerType: domain.HandlerWasm,
		WasmPlugin:  "policy-checker",
		TimeoutMs:   5000,
		FailMode:    domain.FailClosed,
	}, domain.Payload{ThreadID: "thr_1", Tool: "write_file"})
	if err != nil {
		t.Fatalf("wasm Execute: %v", err)
	}
	if wasmRes.Decision != domain.DecisionAsk || wasmExec.gotPlugin != "policy-checker" || len(wasmExec.gotInput) == 0 {
		t.Fatalf("unexpected wasm result: %+v plugin=%q", wasmRes, wasmExec.gotPlugin)
	}
}

// TestHookRedactionTimeoutsAndFailModes_REQ_HOK_006 verifies REQ-HOK-006:
// 1. Secrets in stdout/stderr/system_message are scrubbed through security.Redactor.
// 2. Output is capped at 64 KiB.
// 3. Timeouts and non-2 exit codes block on fail_mode=closed and allow on fail_mode=open.
func TestHookRedactionTimeoutsAndFailModes_REQ_HOK_006(t *testing.T) {
	t.Setenv("GO_WANT_HOOK_HELPER", "1")
	eng := runner.New(runner.Config{})
	cmd := helperCommand(t)

	// 1. Secret redaction.
	t.Setenv("UMBRAL_HOOK_TEST_MODE", "secret-leak")
	redRes, err := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_red",
		Name:        "redact-check",
		Event:       domain.EventPostToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   5000,
		FailMode:    domain.FailOpen,
	}, domain.Payload{ThreadID: "thr_1"})
	if err != nil {
		t.Fatalf("redact Execute: %v", err)
	}
	if strings.Contains(redRes.StdoutRedacted, "sk-ant-api03-1234567890") || strings.Contains(redRes.SystemMessage, "sk-ant-api03-1234567890") {
		t.Fatalf("Anthropic secret leaked unredacted: %+v", redRes)
	}
	if strings.Contains(redRes.StderrRedacted, "ghp_1234567890") {
		t.Fatalf("GitHub PAT leaked unredacted: %+v", redRes)
	}

	// 2. 64 KiB output cap.
	t.Setenv("UMBRAL_HOOK_TEST_MODE", "huge-output")
	capRes, err := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_cap",
		Name:        "cap-check",
		Event:       domain.EventPostToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   5000,
		FailMode:    domain.FailOpen,
	}, domain.Payload{ThreadID: "thr_1"})
	if err != nil {
		t.Fatalf("cap Execute: %v", err)
	}
	if len(capRes.StdoutRedacted) > domain.MaxOutputBytes {
		t.Fatalf("stdout exceeded 64 KiB cap: got %d", len(capRes.StdoutRedacted))
	}

	// 3. Timeout with fail_mode=closed blocks; fail_mode=open allows.
	t.Setenv("UMBRAL_HOOK_TEST_MODE", "sleep-timeout")
	toClosed, toErr := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_to_closed",
		Name:        "timeout-closed",
		Event:       domain.EventPreToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   150,
		FailMode:    domain.FailClosed,
	}, domain.Payload{ThreadID: "thr_1"})
	if !errors.Is(toErr, context.DeadlineExceeded) || !toClosed.Blocked {
		t.Fatalf("expected timeout block on fail_mode=closed, res=%+v err=%v", toClosed, toErr)
	}

	toOpen, _ := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_to_open",
		Name:        "timeout-open",
		Event:       domain.EventPostToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   150,
		FailMode:    domain.FailOpen,
	}, domain.Payload{ThreadID: "thr_1"})
	if toOpen.Blocked || toOpen.Decision != domain.DecisionAllow {
		t.Fatalf("expected allow on timeout with fail_mode=open, res=%+v", toOpen)
	}

	// 4. Non-2 exit code (exit 1): closed blocks, open allows.
	t.Setenv("UMBRAL_HOOK_TEST_MODE", "exit1-crash")
	cClosed, _ := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_c1",
		Name:        "crash-closed",
		Event:       domain.EventPreToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   5000,
		FailMode:    domain.FailClosed,
	}, domain.Payload{ThreadID: "thr_1"})
	if !cClosed.Blocked {
		t.Fatalf("expected exit 1 block on fail_mode=closed, got %+v", cClosed)
	}

	cOpen, _ := eng.Execute(t.Context(), domain.Hook{
		ID:          "hok_c2",
		Name:        "crash-open",
		Event:       domain.EventPostToolUse,
		HandlerType: domain.HandlerCommand,
		Command:     cmd,
		TimeoutMs:   5000,
		FailMode:    domain.FailOpen,
	}, domain.Payload{ThreadID: "thr_1"})
	if cOpen.Blocked || cOpen.Decision != domain.DecisionAllow {
		t.Fatalf("expected exit 1 allow on fail_mode=open, got %+v", cOpen)
	}
}
