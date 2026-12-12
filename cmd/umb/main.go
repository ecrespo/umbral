// Command umb is the Umbral command-line client. It talks JSON-RPC to umbrald over the
// local socket and autostarts the daemon when it is not running (REQ-CLI-003).
//
// Exit codes follow sysexits.h, because a CLI meant for scripts has to be distinguishable
// from the commands it reports on:
//
//	0   the command answered
//	1   the daemon answered with an error, or the request was wrong
//	69  EX_UNAVAILABLE: the daemon is not available and could not be started (REQ-CLI-003)
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/ecrespo/umbral/internal/client"
)

// version is stamped by the linker (`-X main.version=…`); the Taskfile passes it.
var version = "0.0.0-dev"

// Exit codes from sysexits.h. REQ-CLI-003 reserves 69 for "the daemon could not be
// started within the timeout"; a script distinguishes that from a command that ran and
// failed, which is exit 1.
const (
	exitOK          = 0
	exitFailure     = 1
	exitUnavailable = 69
)

// callTimeout bounds one request once the connection exists. It is separate from the
// 3 s autostart budget of REQ-CLI-003: connecting and answering are different waits, and
// a user who already has a daemon should not pay the start budget on every call.
const callTimeout = 10 * time.Second

func main() {
	client.Version = buildVersion()

	// A write to a closed stdout must come back as EPIPE, which the printer already treats
	// as "the reader has enough" (REQ-CLI-004). Without this, Go's runtime answers it with
	// SIGPIPE and the process dies of the signal before the printer sees anything, so
	// `umb api schema --json | head -c1` reported a failure. Asking for the signal is what
	// turns that default off (os/signal, "SIGPIPE"); nothing needs to read the channel.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)

	os.Exit(runIO(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is runIO with nothing on stdin. Only `umb ai` and the install confirmations of `umb skill`
// and `umb plugin` read the stdin they are given; `umb layout apply --from -` reads the
// process's own.
func run(args []string, stdout, stderr io.Writer) int {
	return runIO(args, strings.NewReader(""), stdout, stderr)
}

func runIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	out, errOut := newPrinter(stdout), newPrinter(stderr)
	if len(args) == 0 {
		usage(errOut)
		return exitFailure
	}

	// Ctrl-C has to reach the in-flight call rather than only the process, so a `umb`
	// waiting on a daemon that is wedged exits instead of hanging.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch args[0] {
	case "status":
		return finish(cmdStatus(ctx, args[1:], out, errOut), out, stderr)
	case "block":
		return finish(cmdBlock(ctx, args[1:], out, errOut), out, stderr)
	case "api":
		return finish(cmdAPI(args[1:], out, errOut), out, stderr)
	case "ai":
		return finish(cmdAI(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "limits":
		return finish(cmdLimits(ctx, args[1:], out, errOut), out, stderr)
	case "usage":
		return finish(cmdUsage(ctx, args[1:], out, errOut), out, stderr)
	case "notify":
		return finish(cmdNotify(ctx, args[1:], out, errOut), out, stderr)
	case "policy":
		return finish(cmdPolicy(ctx, args[1:], out, errOut), out, stderr)
	case "rules":
		return finish(cmdRules(ctx, args[1:], out, errOut), out, stderr)
	case "skill":
		return finish(cmdSkill(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "mcp":
		return finish(cmdMcp(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "plugin":
		return finish(cmdPlugin(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "remote":
		return finish(cmdRemote(ctx, args[1:], out, errOut), out, stderr)
	case "wait":
		return finish(cmdWait(ctx, args[1:], out, errOut), out, stderr)
	case "thread":
		return finish(cmdThread(ctx, args[1:], out, errOut), out, stderr)
	case "agent":
		return finish(cmdAgent(ctx, args[1:], out, errOut), out, stderr)
	case "hook":
		return finish(cmdHook(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "worktree":
		return finish(cmdWorktree(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "auth":
		return finish(cmdAuth(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "provider":
		return finish(cmdProvider(ctx, args[1:], out, errOut), out, stderr)
	case "model":
		return finish(cmdModel(ctx, args[1:], out, errOut), out, stderr)
	case "config":
		return finish(cmdConfig(ctx, args[1:], out, errOut), out, stderr)
	case "trace":
		return finish(cmdTrace(ctx, args[1:], out, errOut), out, stderr)
	case "eval":
		return finish(cmdEval(ctx, args[1:], out, errOut), out, stderr)
	case "trigger":
		return finish(cmdTrigger(ctx, args[1:], out, errOut), out, stderr)
	case "bg":
		return finish(cmdBackground(ctx, args[1:], out, errOut), out, stderr)
	case "acp":
		return finish(cmdACP(ctx, args[1:], stdin, out, errOut), out, stderr)
	case "record":
		return finish(cmdRecord(ctx, args[1:], out, errOut), out, stderr)
	case "ssh":
		return finish(cmdSSH(ctx, args[1:], out, errOut), out, stderr)
	case "forward":
		return finish(cmdForward(ctx, args[1:], out, errOut), out, stderr)
	case "index":
		return finish(cmdIndex(ctx, args[1:], out, errOut), out, stderr)
	case "onboarding":
		return finish(cmdOnboarding(ctx, args[1:], out, errOut), out, stderr)
	case famWorkspace, famTab, famPane, famLayout:
		return finish(cmdTree(ctx, args[0], args[1:], out, errOut), out, stderr)
	case "about":
		return finish(cmdAbout(args[1:], out, errOut), out, stderr)
	case "version", "--version", "-version":
		out.println(buildVersion())
		return finish(exitOK, out, stderr)
	case "help", "--help", "-h":
		usage(out)
		return finish(exitOK, out, stderr)
	default:
		errOut.printf("umb: unknown command %q\n\n", args[0])
		usage(errOut)
		return exitFailure
	}
}

func usage(p *printer) {
	p.print(`umb — Umbral command-line client

Usage:
  umb status [--json]            the daemon's health, providers and MCP servers
  umb block last [--json]        the last closed block of this session (REQ-CLI-002)
  umb ai PROMPT [--model M] [--timeout D]
                                 ask the agent, read-only, with stdin attached
                                 (REQ-CLI-001), e.g. go test 2>&1 | umb ai "why?"
  umb api schema --json          the protocol this binary speaks (REQ-API-004)
  umb limits [--json]            the frame limit and how close traffic comes to it
  umb limits set --max-message SIZE
                                 raise or lower it for new connections, e.g. 8MiB
  umb usage [--period today|7d|30d|all] [--json]
  umb about [--json]             application metadata, license, copyright and contact (REQ-CLI-011)
  umb record start|stop|list|export
                                 record terminal & agent sessions with secret redaction (REQ-REC-001)
                                 token usage and cost by provider and model (REQ-OBS-006)
  umb notify TITLE --source S [--body B] [--sound none|done|request]
                                 show the user a notification (REQ-NTF-001)
  umb policy explain --tool T --risk R (--mode M | --thread ID) [--tainted] [--] TARGET
                                 what the policy decides for an action, and why
                                 (REQ-SEC-009), e.g. --tool run_command --risk Exec -- rm -rf x;
                                 quote a command that needs shell quoting as one argument
  umb rules status|rollback|reset
  umb rules key list|add|remove|rotate
                                 signed rule bundles and their trust store (REQ-SEC-014);
                                 add and rotate need --confirm with the key's fingerprint
  umb skill install PATH [--yes] [--replace]
                                 show a skill's manifest and digest, confirm, install that
                                 digest (REQ-SKL-001); --yes when there is no terminal
  umb skill list|show NAME [--body]|enable NAME|disable NAME|remove NAME
                                 the installed skills for Umbral's agent (REQ-SKL-003)
  umb mcp add NAME (--stdio [--env NAME=keyring:PATH|env:VAR]… -- COMMAND [ARGS…] | --http URL)
  umb mcp list|remove NAME       MCP servers for the agent, always untrusted (REQ-CLI-008)
  umb mcp serve [--http 127.0.0.1:PORT]
                                 expose Umbral as an MCP server (stdio or loopback HTTP, REQ-MCPS-001)
  umb acp serve [--http 127.0.0.1:PORT]
                                 expose Umbral as an ACP server for external editors (REQ-ACPS-001)
  umb plugin install PATH [--yes] | inspect PATH
                                 show a plugin's manifest and digest, confirm, install that
                                 digest; its MCP servers are untrusted (REQ-PLG-001)
  umb plugin list|show NAME|remove NAME|run PLUGIN COMMAND [--pane ID]
                                 installed plugins; run splits the pane with a command
  umb remote add NAME ssh://[user@]host[:port] | list | remove NAME
                                 remote daemons reached over ssh, their workspaces
                                 shown as NAME: … (REQ-RMT-001)
  umb wait ls [--json]           every open wait: target, age, whether its thread stalled
  umb wait cancel WAIT_ID        end one wait; the turn or command it watched goes on
                                 (REQ-AUT-006, REQ-AUT-007)
  umb thread create [CWD] [--mode M] [--title T] [--model M] [--worktree] [--workspace W]
  umb thread send THREAD TEXT [--wait STATES] [--timeout D]
  umb thread wait THREAD --until STATES [--timeout D]
  umb thread get|cancel THREAD   drive a thread from a script, waiting without polling
                                 (REQ-CLI-009); STATES is idle,done,blocked,stopped
  umb agent explain PANE [--json]
                                 the third-party agent detected in a pane, the rule that
                                 matched and who decides its state (REQ-XAG-003)
  umb worktree list [--thread THREAD | --workspace W]
  umb worktree diff WORKTREE     a thread's worktree, file by file and hunk by hunk
  umb worktree merge WORKTREE [--message M] [--yes]
                                 land exactly the diff shown, as one commit (REQ-WT-004)
  umb worktree discard WORKTREE [--yes]
                                 drop the worktree and its branch (REQ-WT-005)
  umb trace list|show|annotate|export
                                 inspect, label and export redacted traces (REQ-TRC-002)
  umb trigger add|list|enable|disable|remove|runs
                                 manage opt-in Loop 3 local event triggers (REQ-TRG-001, REQ-TRG-002)
  umb bg submit|list|get|pause|resume|cancel
                                 manage worktree-isolated background agent jobs (REQ-BKG-001..003)
  umb eval dataset|run|results|compare
                                 curate datasets from traces and run offline evals (REQ-EVL-004)
  umb workspace create|list|focus|rename|close
  umb tab create|list|focus|rename|close
  umb pane split|list|get|focus|rename|close
  umb layout export|apply        the workspace tree, addressed as w1, w1:t2, w1:p3
                                 (REQ-CLI-005, REQ-CLI-006); "umb <family>" lists each
  umb auth set-key|delete-key|login|status|logout
  umb provider list|test         manage provider API keys and OAuth 2.0 sessions (REQ-CLI-010)
  umb model list|route           inspect discovered models and routing order
  umb config show|set|reload     inspect, update or live-reload config.toml and models.toml (REQ-CFG-007)
  umb onboarding status|skip     check or dismiss first-run onboarding state (REQ-ONB-002)
  umb index status|build|search|clear
                                 manage and query the local hybrid semantic code index (REQ-IDX-006)
  umb version

Flags common to every command:
  --socket PATH                  the daemon socket; default is the platform runtime dir
  --daemon-path PATH             the umbrald binary to autostart; default is PATH, then
                                 the directory holding this binary
  --no-autostart                 fail instead of starting umbrald when it is not running

Exit codes: 0 answered, 1 the request or the daemon reported an error,
69 the daemon is unavailable and could not be started.
`)
}

// commonFlags are the two every subcommand shares. They are registered per subcommand
// rather than globally so that `umb block last --json` parses, which a global flag set
// before the subcommand would not.
type commonFlags struct {
	socket      string
	daemonPath  string
	noAutostart bool
	asJSON      bool
}

func (f *commonFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.socket, "socket", "", "path to the daemon socket")
	fs.StringVar(&f.daemonPath, "daemon-path", "", "path to the umbrald binary to autostart")
	fs.BoolVar(&f.noAutostart, "no-autostart", false, "do not start umbrald if it is not running")
	fs.BoolVar(&f.asJSON, "json", false, "print the daemon's answer as JSON")
}

func (f *commonFlags) options() client.Options {
	return client.Options{
		SocketPath:  f.socket,
		DaemonPath:  f.daemonPath,
		NoAutostart: f.noAutostart,
	}
}

// connect turns the client's failure modes into the exit code the caller should use, so
// no subcommand has to know that 69 exists.
func connect(ctx context.Context, opts client.Options, stderr *printer) (*client.Client, int) {
	c, err := client.Connect(ctx, opts)
	if err == nil {
		return c, exitOK
	}
	stderr.printf("umb: %v\n", err)
	if errors.Is(err, client.ErrDaemonUnavailable) || errors.Is(err, client.ErrNoSocket) {
		return nil, exitUnavailable
	}
	return nil, exitFailure
}

type statusResult struct {
	DaemonVersion  string `json:"daemon_version"`
	UptimeMS       int64  `json:"uptime_ms"`
	SessionsAlive  int    `json:"sessions_alive"`
	ThreadsRunning int    `json:"threads_running"`
	Providers      []struct {
		ID     string `json:"id"`
		Health string `json:"health"`
		Reason string `json:"reason,omitempty"`
	} `json:"providers"`
	MCP []struct {
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"mcp"`
	Frames *framesResult `json:"frames,omitempty"`
	// Sandbox is absent from a daemon older than the sandbox (REQ-SBX-003).
	Sandbox *struct {
		State     string `json:"state"`
		Mechanism string `json:"mechanism,omitempty"`
		Reason    string `json:"reason,omitempty"`
	} `json:"sandbox,omitempty"`
}

func cmdStatus(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb status", flag.ContinueOnError)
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

	var result statusResult
	if err := c.Call(callCtx, "system.status", nil, &result); err != nil {
		return callFailed(stderr, "", err)
	}

	if f.asJSON {
		return printJSON(stdout, stderr, result)
	}

	stdout.printf("umbrald %s, up %s\n", result.DaemonVersion,
		(time.Duration(result.UptimeMS) * time.Millisecond).Round(time.Second))
	stdout.printf("sessions alive: %d\nthreads running: %d\n",
		result.SessionsAlive, result.ThreadsRunning)
	if sb := result.Sandbox; sb != nil {
		// Degraded is said where the user looks (Art. 5): unconfined is never silent.
		if sb.State == "enforcing" {
			stdout.printf("sandbox: enforcing (%s)\n", printable(sb.Mechanism))
		} else {
			stdout.printf("sandbox: %s (%s); hosted agents run unconfined\n", printable(sb.State), printable(sb.Reason))
		}
	}
	if len(result.Providers) > 0 {
		names := make([]string, 0, len(result.Providers))
		for _, p := range result.Providers {
			state := printable(p.Health)
			if p.Reason != "" {
				state += ": " + printable(p.Reason)
			}
			names = append(names, printable(p.ID)+" ("+state+")")
		}
		stdout.printf("providers: %s\n", strings.Join(names, ", "))
	}
	if len(result.MCP) > 0 {
		names := make([]string, 0, len(result.MCP))
		for _, m := range result.MCP {
			names = append(names, printable(m.Name)+" ("+printable(m.State)+")")
		}
		stdout.printf("mcp: %s\n", strings.Join(names, ", "))
	}
	// Absent from a daemon older than REQ-OBS-005, which is not the same as all zeros.
	if result.Frames != nil {
		stdout.println(result.Frames.line())
	}
	return exitOK
}

func cmdBlock(ctx context.Context, args []string, stdout, stderr *printer) int {
	if len(args) == 0 {
		stderr.println("umb block: expected a subcommand, e.g. `umb block last --json`")
		return exitFailure
	}
	switch args[0] {
	case "last":
		return cmdBlockLast(ctx, args[1:], stdout, stderr)
	default:
		stderr.printf("umb block: unknown subcommand %q\n", args[0])
		return exitFailure
	}
}

// block mirrors the API Spec §4 `Block` schema. It is spelled out rather than passed
// through as json.RawMessage so that a field the daemon stops sending shows up as a test
// failure here instead of as a silently absent key in whatever is parsing `--json`.
type block struct {
	ID              string  `json:"id"`
	SessionID       string  `json:"session_id"`
	Origin          string  `json:"origin"`
	ThreadID        *string `json:"thread_id"`
	Command         string  `json:"command"`
	CWD             string  `json:"cwd"`
	Host            string  `json:"host"`
	State           string  `json:"state"`
	ExitCode        *int    `json:"exit_code"`
	StartedAt       int64   `json:"started_at"`
	EndedAt         *int64  `json:"ended_at"`
	DurationMS      *int64  `json:"duration_ms"`
	OutputBytes     int64   `json:"output_bytes"`
	OutputTruncated bool    `json:"output_truncated"`
}

func cmdBlockLast(ctx context.Context, args []string, stdout, stderr *printer) int {
	fs := flag.NewFlagSet("umb block last", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	session := fs.String("session", "", "session id; default is $UMBRAL_SESSION_ID, or the whole history")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}

	// "The last closed block of the current session" (REQ-CLI-002). Which session that
	// is comes from the environment the daemon injects into every managed pane
	// (Tech Design §5.2b). Outside a managed pane there is no current session, and the
	// daemon's reserved id `last` then means the last block of the whole history, which
	// is the answer a user typing this in a plain terminal expects.
	sessionID := *session
	if sessionID == "" {
		sessionID = os.Getenv("UMBRAL_SESSION_ID")
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	params := map[string]any{"block_id": "last", "include": "none"}
	if sessionID != "" {
		params["session_id"] = sessionID
	}

	var result block
	if err := c.Call(callCtx, "block.get", params, &result); err != nil {
		if client.DomainCode(err) == "NOT_FOUND" {
			stderr.println("umb: no closed block yet. Shell integration records one " +
				"per command; check `umb status` if you expected some.")
			return exitFailure
		}
		return callFailed(stderr, "", err)
	}

	if f.asJSON {
		return printJSON(stdout, stderr, result)
	}

	exit := "—"
	if result.ExitCode != nil {
		exit = fmt.Sprintf("%d", *result.ExitCode)
	}
	dur := "—"
	if result.DurationMS != nil {
		dur = (time.Duration(*result.DurationMS) * time.Millisecond).String()
	}
	// The command and cwd come from the PTY stream, which any program's output can forge, and
	// go to the user's own terminal: escaped, so nothing in them acts there (T-HRD-38).
	stdout.printf("%s\nexit %s in %s · %s · %s\n",
		printable(result.Command), exit, dur, printable(result.State), printable(result.CWD))
	return exitOK
}

// printJSON writes one object per line, so `umb ... --json` composes with jq and with a
// shell loop without a pretty-printer in between.
func printJSON(stdout, stderr *printer, v any) int {
	// Encoded into memory first, then written through the printer, so that a failed
	// write is reported by the same path as every other one. Encoding straight into the
	// stream would put the write error in the encoder's return value instead, and
	// `finish` would never see it.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		stderr.printf("umb: encode the JSON output: %v\n", err)
		return exitFailure
	}
	stdout.print(buf.String())
	return exitOK
}

// printer wraps an output stream and remembers the first write that failed.
//
// A CLI that ignores write errors reports success after `umb block last --json > /full/disk`,
// and the script reading that exit code then believes it has the block. Checking every
// Fprintf at its call site would bury the logic, so the failure is recorded here and each
// command asks once, at the end, through err().
type printer struct {
	w        io.Writer
	writeErr error
}

func newPrinter(w io.Writer) *printer { return &printer{w: w} }

func (p *printer) printf(format string, args ...any) {
	if p.writeErr != nil {
		return
	}
	_, p.writeErr = fmt.Fprintf(p.w, format, args...)
}

func (p *printer) println(args ...any) {
	if p.writeErr != nil {
		return
	}
	_, p.writeErr = fmt.Fprintln(p.w, args...)
}

func (p *printer) print(s string) {
	if p.writeErr != nil {
		return
	}
	_, p.writeErr = io.WriteString(p.w, s)
}

// err reports the first failed write, unless it was a closed pipe. `umb status | head -1`
// closes the pipe on purpose and is not a failure the user wants an exit code for.
func (p *printer) err() error {
	if p.writeErr == nil || isClosedPipe(p.writeErr) {
		return nil
	}
	return p.writeErr
}

// finish turns a command's outcome into its exit code, failing a nominally successful
// command whose output never reached the disk.
func finish(code int, out *printer, stderr io.Writer) int {
	if code != exitOK {
		return code
	}
	if err := out.err(); err != nil {
		_, _ = fmt.Fprintf(stderr, "umb: write the output: %v\n", err)
		return exitFailure
	}
	return exitOK
}

// buildVersion reports the linker-stamped version, falling back to the VCS revision the
// toolchain embeds when the binary was built with a plain `go build`.
func buildVersion() string {
	if version != "0.0.0-dev" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && s.Value != "" {
			return version + "+" + s.Value[:min(len(s.Value), 12)]
		}
	}
	return version
}
