// Command umbral-code (Umbral Code) is Umbral's interactive terminal and coding client: tabs,
// splits, agent panel, and a block list over the sessions `umbrald` owns (REQ-TUI-001, REQ-TUI-009).
//
// It is the composition root for the client, the way cmd/umbrald is for the daemon: the
// only place that picks a renderer and a transport. Art. 3 allows no other package to
// wire modules together.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/client"
	"github.com/ecrespo/umbral/internal/tui"
	daemonadapter "github.com/ecrespo/umbral/internal/tui/adapters/daemon"
	"github.com/ecrespo/umbral/internal/tui/adapters/ghosttyvt"
	tuiports "github.com/ecrespo/umbral/internal/tui/ports"
)

// version is stamped by the linker (`-X main.version=…`); the Taskfile passes it.
var version = "0.0.0-dev"

// Exit codes from sysexits.h, the same three `umb` uses so a script driving either gets
// one answer.
const (
	exitOK          = 0
	exitFailure     = 1
	exitUnavailable = 69
)

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

// report writes one line to stderr. A failed write here is genuinely nothing to act on:
// the process is already on its way out with a non-zero code, which is the part a script
// reads.
func report(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func run(args []string, stderr *os.File) int {
	fs := flag.NewFlagSet("umbral-code", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", "", "path to the daemon socket")
	daemonPath := fs.String("daemon-path", "", "path to the umbrald binary to autostart")
	noAutostart := fs.Bool("no-autostart", false, "do not start umbrald if it is not running")
	resume := fs.Bool("resume", false, "re-attach to live daemon shell sessions and restore the latest thread")
	sessionID := fs.String("session", "", "re-attach to a specific live daemon session id")
	noOnboarding := fs.Bool("no-onboarding", false, "suppress automatic first-run Onboarding Wizard")
	mode := fs.String("mode", "auto-edit", "initial permission mode for agent threads (ask, normal, auto-edit, or auto)")
	cwdFlag := fs.String("cwd", "", "initial working directory for shell sessions (defaults to current directory)")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return exitFailure
	}
	if *showVersion {
		report(stderr, "%s\n", buildVersion())
		return exitOK
	}
	if *mode != "" {
		if _, ok := tui.NormalizeThreadMode(*mode); !ok {
			report(stderr, "umbral-code: invalid -mode %q (expected ask, normal, auto-edit, or auto)\n", *mode)
			return exitFailure
		}
	}
	startCWD, err := resolveStartCWD(*cwdFlag, fs.Args())
	if err != nil {
		report(stderr, "umbral-code: %v\n", err)
		return exitFailure
	}

	client.Version = buildVersion()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	c, err := client.Connect(ctx, client.Options{
		SocketPath:  *socket,
		DaemonPath:  *daemonPath,
		NoAutostart: *noAutostart,
		// The session methods are outside the `cli` set of API Spec §2, so announcing
		// `cli` here would turn `session.create` into METHOD_NOT_FOUND.
		ClientKind: client.ClientKindTUI,
	})
	if err != nil {
		report(stderr, "umbral-code: %v\n", err)
		if errors.Is(err, client.ErrDaemonUnavailable) || errors.Is(err, client.ErrNoSocket) {
			return exitUnavailable
		}
		return exitFailure
	}

	stream := client.NewStream(c)
	// The daemon closes the stream when a newer one takes its sessions over (REQ-HND-001):
	// the TUI dials the same socket again, without starting a daemon of its own, and attaches
	// its panes to whichever daemon answers.
	redial := func(ctx context.Context) (*client.Stream, error) {
		c, err := client.Connect(ctx, client.Options{
			SocketPath: *socket, NoAutostart: true, ClientKind: client.ClientKindTUI,
		})
		if err != nil {
			return nil, err
		}
		return client.NewStream(c), nil
	}
	adapter := daemonadapter.NewReconnecting(stream, redial)
	defer func() { _ = adapter.Close() }()

	// Named as the port rather than as the adapter: what the model depends on is the
	// interface, and saying so here is what keeps the dependency pointing inwards.
	var d tuiports.Daemon = adapter
	var screens tuiports.ScreenFactory = ghosttyvt.New

	// ghosttyvt.New is the renderer; the model never names it. DD-001 puts a VT parser on
	// this side of the socket, and it is the daemon's own so the two cannot disagree
	// about what the byte stream means.
	model := tui.New(d, screens)
	if os.Getenv("NO_COLOR") == "" {
		model.SetRichChrome(true)
	}
	if *resume || *sessionID != "" {
		model.SetResume(*resume, *sessionID)
	} else {
		model.SetFreshSession(true)
	}
	if tui.ShouldSuppressOnboarding(*noOnboarding, os.Getenv) {
		model.SetNoOnboarding(true)
	}
	if *mode != "" {
		model.SetDefaultMode(*mode)
	}
	if startCWD != "" {
		model.SetStartCWD(startCWD)
	}
	if prefsPath := defaultRepoPrefsPath(); prefsPath != "" {
		model.SetRepoPrefsPath(prefsPath)
	}

	p := tea.NewProgram(model, tea.WithContext(ctx))
	if _, err := p.Run(); err != nil {
		report(stderr, "umbral-code: %v\n", err)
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

// resolveStartCWD picks the directory for the initial shell session: explicit -cwd,
// optional positional directory argument, or the caller's os.Getwd() (REQ-TUI-014).
func resolveStartCWD(flagCWD string, posArgs []string) (string, error) {
	if raw := strings.TrimSpace(flagCWD); raw != "" {
		abs, err := filepath.Abs(raw)
		if err != nil {
			return "", fmt.Errorf("invalid -cwd %q: %w", raw, err)
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("invalid -cwd %q: must be an existing directory", raw)
		}
		return abs, nil
	}
	if len(posArgs) > 0 {
		if raw := strings.TrimSpace(posArgs[0]); raw != "" {
			if abs, err := filepath.Abs(raw); err == nil {
				if info, err := os.Stat(abs); err == nil && info.IsDir() {
					return abs, nil
				}
			}
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", nil //nolint:nilerr // falling back to daemon default directory if getwd fails
	}
	return wd, nil
}

// defaultRepoPrefsPath returns $XDG_STATE_HOME/umbral/tui_repo_models.json (or OS state/config
// fallback) for persisting per-repository model preferences across umbral-code restarts.
func defaultRepoPrefsPath() string {
	if base := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); base != "" {
		return filepath.Join(base, "umbral", "tui_repo_models.json")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "state", "umbral", "tui_repo_models.json")
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return filepath.Join(cfg, "umbral", "tui_repo_models.json")
	}
	return ""
}
