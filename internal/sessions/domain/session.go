// Package domain holds the pure types and rules of the sessions module: what a session is,
// what sizes are legal and who is allowed to type into one.
//
// It imports nothing outside the standard library (Art. 3), which is what lets the policy
// here be tested without a PTY, a database or a terminal.
package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Sentinel errors. The api layer maps them to JSON-RPC codes with errors.Is, so the rule
// and its wire representation stay in different packages (Tech Design §5.4).
var (
	// ErrNotFound reports an unknown session id.
	ErrNotFound = errors.New("sessions: not found")
	// ErrExited reports an operation on a session whose shell has already gone.
	ErrExited = errors.New("sessions: session has exited")
	// ErrInputLocked reports input refused because the lock belongs to someone else
	// (REQ-TERM-008).
	ErrInputLocked = errors.New("sessions: input is locked")
	// ErrValidation reports parameters the contract rejects.
	ErrValidation = errors.New("sessions: invalid parameters")
)

// State is a session's lifecycle state (Data Model §2.1).
type State string

const (
	// StateAlive means the PTY is open and the shell is running.
	StateAlive State = "alive"
	// StateExited means the shell has gone. The blocks stay (REQ-TERM-005).
	StateExited State = "exited"
)

// Integration reports whether shell integration was detected (REQ-BLK-003).
type Integration string

const (
	// IntegrationPending means no OSC sequence has arrived yet and the five-second
	// window has not closed.
	IntegrationPending Integration = "pending"
	// IntegrationOSC133 means the shell is emitting the sequences blocks derive from.
	IntegrationOSC133 Integration = "osc133"
	// IntegrationNone means the window closed with no sequences; output still flows,
	// but no blocks are created.
	IntegrationNone Integration = "none"
)

// InputOwner is who currently holds the write lock on a session's PTY (DD-003).
type InputOwner string

const (
	// InputOwnerHuman is the default: a person types into the session.
	InputOwnerHuman InputOwner = "human"
	// InputOwnerAgent means the agent is driving this PTY, and human input is refused
	// with INPUT_LOCKED (REQ-TERM-008).
	InputOwnerAgent InputOwner = "agent"
)

// Size limits from API Spec §5.3 and the Data Model CHECK constraints. They are here
// rather than only in SQL so a bad size is refused before it reaches a forkpty call.
const (
	MinCols = 20
	MaxCols = 1000
	MinRows = 5
	MaxRows = 500
)

// MaxScrollbackLines is how much history a snapshot may carry (REQ-TERM-004, API Spec
// §5.5). It lives here because it is a promise the product makes, not a property of
// whichever emulator happens to be behind the port.
const MaxScrollbackLines = 10_000

// MaxInputBytes is the per-message input limit from API Spec §5.7.
const MaxInputBytes = 64 << 10

// MaxEnvKeys is the environment limit from API Spec §5.3.
const MaxEnvKeys = 64

// Size is a terminal's dimensions in cells.
type Size struct {
	Cols uint16
	Rows uint16
}

// Validate reports whether the size is inside the contract's range.
func (s Size) Validate() error {
	if s.Cols < MinCols || s.Cols > MaxCols {
		return fmt.Errorf("%w: cols is %d, must be between %d and %d",
			ErrValidation, s.Cols, MinCols, MaxCols)
	}
	if s.Rows < MinRows || s.Rows > MaxRows {
		return fmt.Errorf("%w: rows is %d, must be between %d and %d",
			ErrValidation, s.Rows, MinRows, MaxRows)
	}
	return nil
}

// Session is one PTY session, as stored (Data Model §2.1) and as published (API Spec §4).
type Session struct {
	ID              string
	Shell           string
	CWD             string
	Size            Size
	State           State
	Integration     Integration
	InputOwner      InputOwner
	OwnerThreadID   string
	ExecutionTarget string
	ExitCode        *int
	CreatedAt       time.Time
	ExitedAt        *time.Time
}

// EffectiveExecutionTarget returns the canonical execution target ("local" when unset).
func (s Session) EffectiveExecutionTarget() string {
	if strings.TrimSpace(s.ExecutionTarget) == "" {
		return "local"
	}
	return s.ExecutionTarget
}

// CanAcceptInputFrom reports whether a writer may type into this session, and why not.
//
// This is the whole of REQ-TERM-008: a human whose session has been taken over by the
// agent is refused before a single byte reaches the PTY, because a stray keystroke landing
// in the middle of an agent's command is exactly the confusion the lock exists to prevent.
func (s Session) CanAcceptInputFrom(writer InputOwner) error {
	if s.State == StateExited {
		return fmt.Errorf("%w: %s", ErrExited, s.ID)
	}
	if s.InputOwner != writer {
		return fmt.Errorf("%w: session %s belongs to %s, not %s",
			ErrInputLocked, s.ID, s.InputOwner, writer)
	}
	return nil
}

// PaneLocation is the workspace, tab and pane a session is launched in.
type PaneLocation struct {
	WorkspaceID string
	TabID       string
	PaneID      string
}

// CreateParams is a validated `session.create` request (API Spec §5.3).
type CreateParams struct {
	Shell string
	CWD   string
	Env   map[string]string
	Size  Size
	// Command is a program to run instead of the shell, as argv (API Spec §4's `Layout`
	// carries one per pane, e.g. `["sh","-c","go test ./..."]`). It is what REQ-WS-005
	// means by "reproduces … commands".
	//
	// A session with a command gets no shell integration and therefore no blocks: the
	// bootstrap works by sourcing a file into bash, zsh or fish, and there is nothing to
	// source into an arbitrary program. That is a property of what was asked for, not a
	// failure, and REQ-BLK-003 already describes the resulting `integration: none`.
	Command          []string
	ShellIntegration bool
	// Pane is where the session is launched, for REQ-INT-001's UMBRAL_WORKSPACE_ID,
	// UMBRAL_TAB_ID and UMBRAL_PANE_ID. A thread's PTY belongs to no pane and leaves it
	// empty, and those three variables are then absent.
	Pane PaneLocation
	// OwnerThreadID makes the session a thread's PTY (REQ-AGT-003): its input belongs to the
	// agent from the start, and `sessions.owner_thread_id` records whose it is.
	OwnerThreadID string
	// Confined launches the thread's own shell inside the sandbox (REQ-SBX-006). The service
	// sets it, for a thread's PTY and nothing else; no client can ask for it.
	Confined bool
	// TypeAtPrompt is written into the session once its shell shows a prompt, without a
	// trailing newline, so it sits on the command line as if the user had typed it.
	//
	// REQ-TERM-011 is why it exists: a restored pane, or one built by `layout.apply`,
	// must show its stored command without running it, and the confirmation is the user
	// pressing Enter. It lives here rather than in the workspaces module because this is
	// where the PTY and the shell-integration markers are — the tree has no business
	// knowing when a prompt appeared, and `ports.Terminals` says in as many words that a
	// pane never writes input.
	//
	// Writing before the prompt loses the bytes to the terminal discipline, so the session
	// waits for the first OSC 133 prompt marker; a shell with no integration never sends
	// one, so the wait has a deadline and the text is typed anyway. A command that appears
	// early is a better failure than one that never appears.
	TypeAtPrompt []byte
	// ReplayScreen is a VT stream written into the session's emulator before the shell
	// produces anything, so a restored pane comes back showing what it showed before
	// (REQ-TERM-010).
	//
	// It goes to the emulator and never to the PTY: these are bytes the *terminal* once
	// printed, and writing them to the shell's input would hand a program's output back to
	// it as if a user had typed it. The distinction is the whole difference between
	// restoring a screen and replaying a session.
	ReplayScreen []byte
	// ExecutionTarget selects where the session runs ("local" default or "ssh:<name>", DD-032).
	ExecutionTarget string
}

// MaxCommandArgs caps a pane's launch argv. The API sets no number; one is set here because
// the argv crosses the socket, is stored in `panes.command_json` and is replayed by
// `layout.apply`, and an unbounded list is three places to put an unbounded string.
const MaxCommandArgs = 64

// Validate checks the parameters the daemon can judge without touching the filesystem.
// Whether the shell is executable and the directory exists is an adapter's job, since
// those are questions about the world rather than about the contract.
func (p CreateParams) Validate() error {
	if err := p.Size.Validate(); err != nil {
		return err
	}
	if len(p.Env) > MaxEnvKeys {
		return fmt.Errorf("%w: env has %d keys, at most %d are allowed",
			ErrValidation, len(p.Env), MaxEnvKeys)
	}
	for key := range p.Env {
		if key == "" {
			return fmt.Errorf("%w: env contains an empty key", ErrValidation)
		}
	}
	if len(p.Command) > MaxCommandArgs {
		return fmt.Errorf("%w: command has %d arguments, at most %d are allowed",
			ErrValidation, len(p.Command), MaxCommandArgs)
	}
	if len(p.Command) > 0 && p.Command[0] == "" {
		return fmt.Errorf("%w: command names no program", ErrValidation)
	}
	if p.OwnerThreadID != "" && !strings.HasPrefix(p.OwnerThreadID, "thr_") {
		return fmt.Errorf("%w: owner thread %q is not a thread id", ErrValidation, p.OwnerThreadID)
	}
	if p.ExecutionTarget != "" && p.ExecutionTarget != "local" {
		if !strings.HasPrefix(p.ExecutionTarget, "ssh:") || len(p.ExecutionTarget) <= len("ssh:") {
			return fmt.Errorf("%w: execution_target %q must be 'local' or 'ssh:<name>'", ErrValidation, p.ExecutionTarget)
		}
	}
	return nil
}

// AgentRun is one command the agent ran in its thread's PTY (REQ-AGT-003): the block that
// recorded it, closed, and the plain text of its output.
type AgentRun struct {
	Block  Block
	Output string
	// Persisted is false when the block's row could not be written or closed: the command
	// ran and its result is real, but Block.ID names no row, and a caller must not store a
	// reference to it (Analyze C-01).
	Persisted bool
}

// ValidateAgentCommand checks a command the agent asks to run. It must be one line: the
// shell would start one block per line, and only the first would be the one waited for.
func ValidateAgentCommand(command string) error {
	switch {
	case strings.TrimSpace(command) == "":
		return fmt.Errorf("%w: the command is empty", ErrValidation)
	case strings.ContainsAny(command, "\r\n"):
		return fmt.Errorf("%w: the command is more than one line; join the lines with && or ;", ErrValidation)
	case strings.IndexFunc(command, unicode.IsControl) >= 0:
		// The line is typed into the shell's line editor, which acts on a control character even
		// inside quotes (Ctrl-U erases the line so far): what ran would not be what was decided.
		return fmt.Errorf("%w: the command holds a control character; write it with printf escapes instead", ErrValidation)
	case len(command)+1 > MaxInputBytes:
		return fmt.Errorf("%w: the command is %d bytes, at most %d are allowed", ErrValidation, len(command), MaxInputBytes-1)
	}
	return nil
}

// ValidateInput checks one `session.input` payload against the per-message limit.
func ValidateInput(data []byte) error {
	if len(data) > MaxInputBytes {
		return fmt.Errorf("%w: input is %d bytes, at most %d are allowed per message",
			ErrValidation, len(data), MaxInputBytes)
	}
	return nil
}
