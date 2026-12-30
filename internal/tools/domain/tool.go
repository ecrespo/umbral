// Package domain is the domain layer of the tools module, which owns the tool registry and
// the built-in file, search and network tools: what a tool declares, what a call carries and
// what it returns. It imports nothing outside the standard library and other modules' domain
// (Art. 3).
package domain

import (
	"encoding/json"
	"errors"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// Spec is what a tool declares to the model and to the policy engine (REQ-AGT-002): a name, a
// description, a JSON Schema for its input and a risk class.
type Spec struct {
	Name        string
	Description string
	Risk        secdomain.Risk
	// ReadOnlyCalls lets the tool decide a call that only reads as ReadOnly: terminal_interact's
	// read_screen and wait_for type nothing (delta `2026-10-terminal-interact`, decision 3). The
	// tool is still listed, and exposed, by Risk.
	ReadOnlyCalls bool
	// InputSchema is a JSON Schema object (draft 2020-12).
	InputSchema map[string]any
}

// Env is where a call runs: the thread's working directory and write root. Relative paths
// resolve against Cwd.
type Env struct {
	ThreadID  string
	Cwd       string
	WriteRoot string
	// WriteRoots holds additional explicitly write-approved workspace folder roots
	// (REQ-WS-011). Only folders with write_approved=true are populated here.
	WriteRoots []string
	// FullAuto says the turn that makes this call decides under `full-auto`, as it read once
	// at its start. A tool that runs commands tells the terminal, which confines the shell
	// where a sandbox enforces (REQ-SBX-006): what the policy let run unasked and what the
	// kernel bounds are then decided from the same reading.
	FullAuto bool
	// Tainted reports whether the turn has read untrusted external content (REQ-SEC-006),
	// enabling automatic sandbox escalation for `run_command` in `auto` mode (REQ-SBX-011).
	Tainted bool
	// Target is set by the registry to the target the grant was checked against, with its
	// links resolved at that check. A writer writes there and resolves nothing again, so a
	// link swapped in since fails the write instead of redirecting it.
	Target string
	// ProgramInput is the grant's action's: its Target is keys to a program, not a shell
	// line (terminal_interact).
	ProgramInput bool
	// ExecutionTarget selects where file, search, and shell tools execute: "" or "local"
	// runs on this machine, while "ssh:<name>" routes through TargetExecutor on that direct
	// SSH host (DD-032, REQ-RMT-006).
	ExecutionTarget string
}

// IsRemote reports whether the tool call targets a remote execution host rather than local.
func (e Env) IsRemote() bool {
	return e.ExecutionTarget != "" && e.ExecutionTarget != "local"
}

// Result is what a tool returns to the model. Summary is the one line `tool_calls.
// result_summary` keeps; Text is what the model reads. Tainted marks content from outside the
// user's machine and control (REQ-SEC-006): the turn that reads it asks before Exec and
// Network tools.
type Result struct {
	Summary string
	Text    string
	BlockID string
	Tainted bool
	// Images carries validated raster images returned by multimodal tools (such as MCP
	// `ImageContent` screenshots) for vision-capable LLM turns.
	Images []llmdomain.ImagePart
}

// TaintedError is a failure whose text came from outside the user's machine and control — a
// server's redirect URL quoted by an HTTP client's error — so the turn that reads it is tainted
// as by a Result's Tainted, while the call is still recorded as failed (T-HRD-32). Make one
// with Taint; IsTainted reads it by value or by pointer.
type TaintedError struct{ Err error }

func (e TaintedError) Error() string { return e.Err.Error() }
func (e TaintedError) Unwrap() error { return e.Err }

// Taint marks err as carrying outside text; nil stays nil.
func Taint(err error) error {
	if err == nil {
		return nil
	}
	return TaintedError{Err: err}
}

// IsTainted reports whether err, or an error it wraps, carries outside text.
func IsTainted(err error) bool {
	var te TaintedError
	var pte *TaintedError
	return errors.As(err, &te) || errors.As(err, &pte)
}

// Grant is the policy decision a call runs under, and the action it was decided on. The
// registry recomputes the call's action and refuses the call unless it is that one and the
// decision allows it: a grant cannot be carried to another call, nor survive a target that
// moved — a symlink swapped while the user read the approval (AGENTS.md: no tool outside
// security.Decide()). Approved is the user's answer to an `ask`.
type Grant struct {
	Action   secdomain.Action
	Decision secdomain.Decision
	Approved bool
	// Hunks are the ids of the hunks of the call's diff the user accepted, nil when the call
	// was approved whole (delta `2026-10-hunks-file-tree`, decision 4).
	Hunks []string
}

// Allows reports whether the grant lets the call run: the policy allowed it, or it asked and
// the user approved.
func (g Grant) Allows() bool {
	switch g.Decision.Verdict {
	case secdomain.VerdictAllow:
		return true
	case secdomain.VerdictAsk:
		return g.Approved
	default:
		return false
	}
}

// Call is one tool call the model made.
type Call struct {
	Tool  string
	Input json.RawMessage
}

var (
	// ErrUnknownTool is a call to a tool the registry does not have.
	ErrUnknownTool = errors.New("unknown tool")
	// ErrInvalidInput is input its tool's schema refuses (`tool_calls.status = invalid_args`).
	ErrInvalidInput = errors.New("invalid tool input")
	// ErrNotAuthorized is a call whose grant does not allow it, or was decided on another
	// action.
	ErrNotAuthorized = errors.New("the policy does not allow this call")
	// ErrInvalidEnv is a call whose working directory or write root is not an absolute path:
	// a relative one would resolve against the daemon's own directory, which nobody approved.
	ErrInvalidEnv = errors.New("the call's working directory and write root must be absolute")
)
