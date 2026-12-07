// Package ports declares what the sessions module publishes to the rest of the daemon and
// what it needs from the outside world.
//
// Everything above the module, the api layer and later the agent runtime, depends on these
// interfaces rather than on the PTY or the emulator. That is what keeps libghostty and
// creack/pty confined to one directory each, and what makes the Q-01 risk, bindings with
// no stable API, containable.
package ports

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/ecrespo/umbral/internal/sessions/domain"
)

// Sessions is the module's inbound port: what a client can ask of it.
//
// The api layer holds this interface and never the concrete service, so that api cannot
// reach past it into the PTY.
type Sessions interface {
	// Create launches a shell in a PTY (REQ-TERM-001).
	Create(ctx context.Context, params domain.CreateParams) (domain.Session, error)
	// List reports every session the daemon knows, alive or exited.
	List(ctx context.Context) ([]domain.Session, error)
	// Get reports one session, or domain.ErrNotFound.
	Get(ctx context.Context, id string) (domain.Session, error)
	// Input writes to the session's PTY on behalf of writer, refusing with
	// domain.ErrInputLocked when the lock belongs to someone else (REQ-TERM-008).
	Input(ctx context.Context, id string, data []byte, writer domain.InputOwner) error
	// Resize applies a new size to the PTY and the emulator (REQ-TERM-007).
	Resize(ctx context.Context, id string, size domain.Size) error
	// SetInputOwner hands the write lock to the agent or back to the human (DD-003).
	SetInputOwner(ctx context.Context, id string, owner domain.InputOwner) error
	// Close sends SIGHUP and, after a grace period, SIGKILL (API Spec §5.9).
	Close(ctx context.Context, id string) error
	// Snapshot renders the current screen as replayable VT (REQ-TERM-004), and reports
	// the cursor and the sequence number the snapshot is current as of.
	//
	// The sequence number is what makes the subscription gapless: the client is told the
	// snapshot already contains everything up to `seq`, and live delivery starts at
	// `seq + 1` (API Spec §5.5).
	Snapshot(ctx context.Context, id string) (Snapshot, error)
}

// Snapshot is a session's screen at a moment, with the sequence number that anchors the
// live stream to it.
type Snapshot struct {
	// Data is replayable VT (REQ-TERM-004).
	Data []byte
	// CursorX and CursorY are the cursor's cell.
	CursorX uint16
	CursorY uint16
	// Seq is the last output chunk already reflected in Data.
	Seq uint64
}

// Bootstrapper injects shell integration into a session's argv and environment
// (REQ-BLK-005).
//
// A shell it does not support is not an error the caller should propagate: the session
// starts without integration and REQ-BLK-003 marks it `integration: none`, which is the
// degraded mode DD-002 describes.
//
// dir is the directory holding the files the shell reads at start, "" when there is none: a
// confined shell must be allowed to read it.
type Bootstrapper interface {
	Prepare(shellPath string) (args, env []string, dir string, cleanup func() error, err error)
}

// ShellConfiner says whether a shell of a thread's runs inside the sandbox, and launches it
// there: the thread's own shell (REQ-SBX-006) and a hosted agent's terminals (REQ-SBX-007).
// The sandbox is `cmd/umbrald`'s to wire: this module knows only that a shell's command line
// may be replaced by one that confines it.
type ShellConfiner interface {
	// Enforces reports whether a sandbox confines on this system now. Where it does not,
	// no shell is confined and `full-auto` runs as it did, disclosed.
	Enforces() bool
	// FullAuto reports whether the thread's record says its next turn decides under
	// `full-auto`. The service confines a shell when this or the calling turn's own mark
	// (domain.WithFullAuto) says so — never by where the shell starts, which a command can
	// change. Where the record cannot be read the answer is yes, and Confine then refuses.
	FullAuto(ctx context.Context, threadID string) bool
	// Confine returns argv as the command line that runs it confined to the thread's
	// worktree, and the variables the confined shell needs. read are the directories of
	// the daemon's the shell must still read. cleanup, when not nil, removes what was made
	// for this shell alone and is called once the shell has ended, or was never started.
	// An error means the shell cannot be confined, and it is not started.
	Confine(ctx context.Context, threadID string, read, argv []string) (confined, env []string, cleanup func() error, err error)
}

// PTY is a pseudo-terminal the daemon owns.
type PTY interface {
	io.ReadWriteCloser
	// Resize tells the kernel the window changed, which is what makes the shell
	// redraw and what SIGWINCH-aware programs react to.
	Resize(size domain.Size) error
	// Wait blocks until the child exits and reports its exit code.
	Wait() (exitCode int, err error)
	// Signal sends a signal to the child's process group.
	Signal(sig SignalKind) error
	// Pid is the child's process id, 0 before it started.
	Pid() int
	// Pause wakes a Read in progress, which returns ErrPaused, and makes every Read return it
	// until Resume. Nothing is read meanwhile, so the child's output waits in the kernel: this
	// is how a handoff stops the old daemon reading before the new one starts (REQ-HND-001).
	Pause() error
	// Resume undoes Pause.
	Resume() error
	// File is the PTY's master, which a handoff passes to the next daemon.
	File() *os.File
}

// ErrPaused is a Read stopped by Pause.
var ErrPaused = errors.New("sessions: the PTY is paused")

// ErrExitUnknown is a Wait on an adopted PTY: the child ended, and its exit code went to the
// daemon that started it (delta `2026-10-pty-handoff`, decision 6).
var ErrExitUnknown = errors.New("sessions: the exit code went to the previous daemon")

// SignalKind is the small set of signals the sessions module sends, named here so the
// domain and the service never import syscall.
type SignalKind int

const (
	// SignalHangup asks the shell to exit, the polite half of session.close.
	SignalHangup SignalKind = iota
	// SignalKill is the deadline enforcement three seconds later.
	SignalKill
	// SignalTermForeground sends SIGTERM to what the shell is running — the process group of
	// every child of the shell, the foreground command and background jobs alike — and SIGINT
	// to the shell, which ends a loop of builtins without ending the shell. It is the first
	// half of the agent's cancel (REQ-AGT-007, Tech §3 step 3).
	SignalTermForeground
	// SignalKillForeground is the second half, 300 ms later: SIGKILL to the same groups.
	SignalKillForeground
)

// PTYFactory opens a PTY running the given command. It is a function rather than an
// interface because there is exactly one thing to do with it.
type PTYFactory func(spec PTYSpec) (PTY, error)

// RemotePTYOpener opens an interactive SSH PTY for a non-local execution_target such as
// "ssh:<name>" (DD-032, REQ-RMT-005). Wired in cmd/umbrald so sessions never imports internal/ssh.
type RemotePTYOpener func(ctx context.Context, target string, cols, rows uint16, env map[string]string) (PTY, error)

// PTYAdopter takes over a PTY another daemon started, from its master and its child's pid
// (REQ-HND-001).
type PTYAdopter func(master *os.File, pid int) (PTY, error)

// ScannerResumer builds a scanner in the state another daemon's was in, from what its State
// method returned (REQ-HND-001).
type ScannerResumer func(state []byte) (Scanner, error)

// PTYSpec is everything needed to launch a shell under a PTY.
type PTYSpec struct {
	// Path is the shell executable.
	Path string
	// Args are the arguments after argv[0], including any shell-integration bootstrap.
	Args []string
	// Env is the complete environment for the child.
	Env []string
	// Dir is the working directory.
	Dir string
	// Size is the initial window size.
	Size domain.Size
}

// Emulator is the VT state of one session. The daemon owns it and clients render from the
// bytes it produces (DD-001).
type Emulator interface {
	// Write feeds PTY output into the emulator.
	Write(p []byte) (int, error)
	// Resize changes the screen dimensions.
	Resize(size domain.Size) error
	// Snapshot renders the screen as replayable VT (REQ-TERM-004).
	Snapshot() ([]byte, error)
	// PlainText renders the screen without escape sequences (REQ-BLK-007).
	PlainText() (string, error)
	// Cursor reports the cursor's cell, which `session.subscribe` returns alongside the
	// snapshot so a client can place its own cursor without parsing the VT it just got.
	Cursor() (x, y uint16, err error)
	// OpenLine is the text of the cursor's row up to the cursor, trailing blanks kept, when
	// that row is the last one written and the cursor is past its first column: a line still
	// being written, such as a prompt. It is "" otherwise (block.wait_output, REQ-AUT-003).
	OpenLine() (string, error)
	// EncodeKey is the bytes a named key sends in the terminal's current modes — application
	// cursor keys, the keypad mode, the Kitty keyboard flags (REQ-FTU-001).
	EncodeKey(key domain.Key) ([]byte, error)
	// Close releases the emulator.
	Close() error
}

// ReplyFunc carries a terminal's answer to a program's query back to the PTY.
//
// The emulator, not the program, is the one that knows the answer to "what terminal are
// you" or "what is the cursor at", so the reply originates inside the emulator and has to
// travel outwards. It bypasses the input lock deliberately: this is the terminal
// answering, not a person typing, and REQ-TERM-008 is about people.
type ReplyFunc func(data []byte)

// EmulatorFactory builds an emulator for a given size.
//
// reply is how the emulator answers device queries. A session whose replies go nowhere
// looks broken to any program that asks the terminal a question: fish waits two seconds
// for a Primary Device Attributes answer and then permanently disables features, and a
// program querying the cursor position waits forever.
type EmulatorFactory func(size domain.Size, reply ReplyFunc) (Emulator, error)

// Scanner reads shell-integration markers out of one session's output stream
// (REQ-BLK-001, REQ-BLK-002, REQ-BLK-004).
//
// It is a port rather than a function in the service because the sequences it recognises
// are the other half of the bootstrap scripts: the two have to change together, and both
// live in the shellinteg adapter.
//
// The events it returns, and the bytes inside them, are only valid until the next call.
type Scanner interface {
	Scan(chunk []byte) []domain.Event
}

// ScannerFactory builds a scanner for one session. Each session needs its own, because a
// scanner carries the state of a sequence split across two PTY reads.
type ScannerFactory func() Scanner

// BlockStore persists blocks and their output (Data Model §2.2 and §2.3).
//
// Every method takes a context, and the one it is given is the session's own lifetime
// rather than any request's: a block outlives the call that started its command, and a
// chunk written half way through a build belongs to no request at all.
type BlockStore interface {
	// Create writes a new block's row (REQ-BLK-001).
	Create(ctx context.Context, block domain.Block) error
	// AppendChunk stores one run of raw output, compressed (Data Model §2.3). seq orders
	// the chunks within the block.
	AppendChunk(ctx context.Context, blockID string, seq int64, raw []byte) error
	// SetState records a state change on an open block (REQ-BLK-004).
	SetState(ctx context.Context, blockID string, state domain.BlockState) error
	// Finish closes the block, storing its exit code, its counters and the plain-text
	// transcript the agent and FTS5 read (REQ-BLK-002, REQ-BLK-007).
	Finish(ctx context.Context, block domain.Block, plain string) error
}

// Blocks is the module's second inbound port: reading the history back (API Spec §5.10
// through §5.12).
//
// It is separate from Sessions because the two have different lifetimes and different
// clients. A session is live state the daemon owns; a block is a row that outlives every
// session, and `umb` is allowed to read blocks without being allowed to drive terminals
// (API Spec §2).
type Blocks interface {
	// List pages through the history, newest first (API Spec §5.10).
	List(ctx context.Context, filter domain.BlockFilter) (domain.BlockPage, error)
	// Get returns one block, and optionally its output. The id may be domain.BlockLast,
	// which resolves to the most recent closed block (REQ-CLI-002).
	Get(ctx context.Context, id, sessionID string, include domain.Include) (domain.Block, domain.BlockOutput, error)
	// Search runs an FTS5 query over commands and transcripts (REQ-BLK-006).
	Search(ctx context.Context, query domain.SearchQuery) (domain.SearchPage, error)
}

// BlockReader is the outbound half: the queries the store knows how to answer.
//
// It is a separate interface from BlockStore so that the writing path and the reading path
// can be substituted apart, and because everything here is safe to run concurrently with a
// session that is still producing output.
type BlockReader interface {
	// List answers a filtered, paged query (API Spec §5.10).
	List(ctx context.Context, filter domain.BlockFilter) (domain.BlockPage, error)
	// Get returns one block by id.
	Get(ctx context.Context, id string) (domain.Block, error)
	// Last returns the most recent closed block, of one session when sessionID is set and
	// of the whole history otherwise (REQ-CLI-002).
	Last(ctx context.Context, sessionID string) (domain.Block, error)
	// Plain returns a block's transcript (REQ-BLK-007).
	Plain(ctx context.Context, id string) (string, error)
	// Raw reassembles a block's stored chunks, stopping at limit bytes and reporting
	// whether it stopped early.
	Raw(ctx context.Context, id string, limit int) (data []byte, truncated bool, err error)
	// Search runs the FTS5 query (REQ-BLK-006).
	Search(ctx context.Context, query domain.SearchQuery) (domain.SearchPage, error)
}

// AgentTerminal runs the agent's commands in its thread's PTY (REQ-AGT-003): the tools
// module's run_command reaches the sessions module through it and nothing else.
type AgentTerminal interface {
	RunForThread(ctx context.Context, threadID, cwd, command string) (domain.AgentRun, error)
}

// AgentKeys drives the thread's PTY key by key (REQ-FTU-001): the tools module's
// terminal_interact reaches the sessions module through it. It is the PTY run_command uses.
type AgentKeys interface {
	// InteractState is how keys would be read now, without starting a PTY; a call is decided
	// on it, and SendKeys refuses one decided on a state that no longer holds.
	InteractState(threadID, cwd string) domain.InteractState
	SendKeys(ctx context.Context, threadID, cwd string, keys []domain.Key, expect domain.InteractState) (domain.Plan, error)
	ReadScreen(ctx context.Context, threadID, cwd string) (domain.Screen, error)
	WaitFor(ctx context.Context, threadID, cwd string, cond domain.WaitCondition) (domain.WaitOutcome, error)
}

// TerminalOwner moves a thread's PTY between the agent and the user (REQ-FTU-002).
type TerminalOwner interface {
	// TakeOver gives the user the thread's PTY's input and returns its session; holder is
	// the connection taking it.
	TakeOver(ctx context.Context, threadID, holder string) (string, error)
	// HandBack gives it back to the agent; a terminal not taken over is left as it is.
	HandBack(ctx context.Context, threadID string) error
	// Release hands back every terminal holder took over, when it goes away.
	Release(ctx context.Context, holder string)
}
