package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	acpdomain "github.com/ecrespo/umbral/internal/acp/domain"
	acpports "github.com/ecrespo/umbral/internal/acp/ports"
	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/sandbox/adapters/landlock"
	"github.com/ecrespo/umbral/internal/sandbox/adapters/qemu"
	"github.com/ecrespo/umbral/internal/sandbox/adapters/seatbelt"
	"github.com/ecrespo/umbral/internal/sandbox/adapters/winjob"
	sandboxdomain "github.com/ecrespo/umbral/internal/sandbox/domain"
	sandboxports "github.com/ecrespo/umbral/internal/sandbox/ports"
)

// exitSandbox is the helper's exit when it could not confine itself: nothing of the command
// it was given has run.
const exitSandbox = 126

// sandboxHelper is `umbrald --sandbox-exec <profile> -- <command> [args]`: the daemon's own
// binary confining itself and becoming the command (delta `2026-11-sandbox-linux`, decision
// 2). It reports whether args were the helper's, and then never returns on success.
func sandboxHelper(args []string, stderr io.Writer) (code int, isHelper bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case landlock.HelperFlag:
		if len(args) < 4 || args[2] != "--" {
			_, _ = fmt.Fprintln(stderr, "umbrald: usage: umbrald "+landlock.HelperFlag+" PROFILE -- COMMAND [ARG...]")
			return exitUsage, true
		}
		err := landlock.Exec(args[1], args[3:])
		_, _ = fmt.Fprintln(stderr, "umbrald:", err)
		return exitSandbox, true
	case winjob.HelperFlag:
		if len(args) < 4 || args[2] != "--" {
			_, _ = fmt.Fprintln(stderr, "umbrald: usage: umbrald "+winjob.HelperFlag+" PROFILE -- COMMAND [ARG...]")
			return exitUsage, true
		}
		err := winjob.Exec(args[1], args[3:])
		_, _ = fmt.Fprintln(stderr, "umbrald:", err)
		return exitSandbox, true
	default:
		return 0, false
	}
}

// platformSandbox is this system's adapter of the sandbox port: `sandbox-exec` on macOS
// (T-HRD-16), Windows Job Object confinement on Windows (T-SBX-02), and Landlock on Linux
// (T-HRD-15).
func platformSandbox(helper string) sandboxports.Sandbox {
	switch runtime.GOOS {
	case "darwin":
		return seatbelt.New()
	case "windows":
		return winjob.New(helper)
	default:
		return landlock.New(helper)
	}
}

// newQEMUSandbox builds the optional cross-OS QEMU MicroVM runner from `[sandbox.qemu]`
// (REQ-SBX-013, DD-027). When guest images or QEMU are not configured, Available() is false
// and `sandbox_run` with `isolation="vm"` fails closed.
func newQEMUSandbox(cfg config.SandboxQEMU, protected []string) *qemu.Runner {
	return qemu.New(qemu.Config{
		Binary:    cfg.Binary,
		Kernel:    cfg.Kernel,
		Initrd:    cfg.Initrd,
		Accel:     cfg.Accel,
		MemoryMB:  cfg.MemoryMB,
		CPUs:      cfg.CPUs,
		Protected: protected,
	})
}

// offSandbox is `[sandbox] mode = "off"`: nothing is confined, and the status says the user
// chose it (REQ-SBX-003).
type offSandbox struct{}

func (offSandbox) Status() sandboxdomain.Status {
	return sandboxdomain.Status{State: sandboxdomain.StateOff, Reason: sandboxdomain.ReasonConfig}
}

func (offSandbox) Command(_ sandboxdomain.Profile, argv []string) ([]string, error) { return argv, nil }

// codeCacheDir is where the libffi binding caches the library the daemon loads on macOS and
// Windows (T-HRD-18). No confined process may write it on any system: what lands there runs
// inside umbrald at its next start.
func codeCacheDir() string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cache, "github.com", "jupiterrider", "ffi")
}

// resolved follows the symbolic links of a path that exists and cleans one that does not, so
// every path in a profile is the one the kernel will see.
func resolved(path string) string {
	if path == "" {
		return ""
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}

// gitDirs are the `.git` entries found walking up from each of dirs to the root (T-HRD-30):
// a directory, a file naming one — a submodule's checkout, a separate git directory, which an
// agent could point at a git directory of its own whose configuration names a command — or a
// link, each named where it is and never followed or read. No git runs either: dirs are the
// agent's, and a git run there runs what its configuration names (T-HRD-28). own is the
// daemon's worktree's `.git`, left out while it is a plain file: no git of the daemon's
// believes it (Tech §5.3); made a directory or a link, it counts.
func gitDirs(own string, dirs ...string) []string {
	var found []string
	seen := map[string]bool{}
	for _, dir := range dirs {
		for d := dir; d != ""; {
			dotgit := filepath.Join(d, ".git")
			info, err := os.Lstat(dotgit)
			if err == nil && (dotgit != own || !info.Mode().IsRegular()) && !seen[dotgit] {
				seen[dotgit] = true
				found = append(found, dotgit)
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	return found
}

// repoScanLimit is how many entries the scan for repositories below the write entries reads
// at one launch before it refuses: a tree that large is not checked, so it is not confined.
const repoScanLimit = 100_000

// reposBelow is the first repository found below dirs, each read down without following a
// link (T-HRD-30): a `.git` of any kind, or a bare repository, which a rule on dirs would let
// the agent plant hooks or configuration in. A tree past limit entries or one that cannot be
// read is an error: what was not checked is not confined.
func reposBelow(dirs []string, limit int) (string, error) {
	if limit <= 0 {
		limit = repoScanLimit
	}
	read := 0
	for _, dir := range dirs {
		found := ""
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			switch {
			case errors.Is(err, fs.ErrNotExist):
				return nil // gone while read: nothing to write there
			case err != nil:
				return err
			}
			if read++; read > limit {
				return fmt.Errorf("more than %d entries under %s to check for a repository", limit, dir)
			}
			// EqualFold: a case-insensitive filesystem reads `.GIT` as `.git`, and matching more
			// only refuses more.
			if (path != dir && strings.EqualFold(d.Name(), ".git")) || (d.IsDir() && gitDir(path)) {
				found = path
				return filepath.SkipAll
			}
			return nil
		})
		if err != nil {
			return "", fmt.Errorf("cannot check %s for a repository: %w", dir, err)
		}
		if found != "" {
			return found, nil
		}
	}
	return "", nil
}

// gitDir says dir is laid out as a git directory as git reads one: a HEAD — a file, or a link
// as git's legacy symbolic HEAD is — with objects and refs, each a directory or a link to one
// as a shared object store is, or with a commondir naming the rest, as a linked worktree's
// record does. Nothing is followed; matching more only refuses more.
func gitDir(dir string) bool {
	present := func(name string) bool {
		_, err := os.Lstat(filepath.Join(dir, name))
		return err == nil
	}
	if !present("HEAD") {
		return false
	}
	return present("commondir") || (present("objects") && present("refs"))
}

// withGit fills a.Git (T-HRD-30): the `.git` entries above each write entry, and the first
// repository below one. The daemon's own worktree is not read down — git checks out no `.git`,
// so what one there holds the agent made, which a git of the daemon's does not believe — nor
// is the isolation root, which the daemon makes.
func (c acpConfiner) withGit(a sandboxdomain.Agent) (sandboxdomain.Agent, error) {
	own := ""
	scan := append([]string(nil), a.Extra...)
	if a.OwnWorktree {
		own = filepath.Join(a.WorkDir, ".git")
	} else {
		scan = append(scan, a.WorkDir)
	}
	a.Git = gitDirs(own, append([]string{a.WorkDir}, a.Extra...)...)
	below, err := reposBelow(scan, c.scanLimit)
	if err != nil {
		return a, fmt.Errorf("%w: %w", sandboxdomain.ErrProfile, err)
	}
	if below != "" {
		a.Git = append(a.Git, below)
	}
	return a, nil
}

// newSandbox builds the sandbox of this system and the confiner of hosted agents, and checks
// `[sandbox] write` against the directories the daemon protects: its data and runtime
// directories, and the code cache. An entry that reaches one — itself or through a symbolic
// link — stops the daemon, like any other setting it cannot honour (REQ-SBX-004).
func newSandbox(settings config.Sandbox, dataDir, runtimeDir string, logger *slog.Logger) (sandboxports.Sandbox, acpConfiner, error) {
	protected := []string{resolved(dataDir), resolved(runtimeDir)}
	extra := make([]string, 0, len(settings.Write))
	for _, w := range settings.Write {
		extra = append(extra, resolved(w))
	}
	guarded := append([]string{resolved(codeCacheDir())}, protected...)
	if err := sandboxdomain.ValidateWrite(settings.Write, guarded); err != nil {
		return nil, acpConfiner{}, err
	}
	if err := sandboxdomain.ValidateWrite(extra, guarded); err != nil {
		return nil, acpConfiner{}, fmt.Errorf("%w (through a symbolic link)", err)
	}
	var sb sandboxports.Sandbox = offSandbox{}
	helper := ""
	if !settings.Off {
		exe, err := os.Executable()
		if err != nil {
			return nil, acpConfiner{}, fmt.Errorf("sandbox: find the daemon's own executable: %w", err)
		}
		helper = resolved(exe)
		sb = platformSandbox(helper)
	}
	st := sb.Status()
	if st.Enforcing() {
		logger.Info("sandbox ready", slog.String("mechanism", st.Mechanism))
	} else {
		// Degraded, and said (Art. 5, REQ-SBX-003): hosted agents run unconfined.
		logger.Warn("hosted agents run unconfined", slog.String("state", string(st.State)), slog.String("reason", st.Reason))
	}
	return sb, acpConfiner{
		sandbox: sb, protected: protected, extra: extra, helper: helper,
		worktrees: filepath.Join(protected[0], "worktrees"), homes: filepath.Join(protected[1], "acp"),
	}, nil
}

// sandboxStatus is the sandbox's state as system.status reports it.
func sandboxStatus(sb sandboxports.Sandbox) api.SandboxStatus {
	st := sb.Status()
	return api.SandboxStatus{State: string(st.State), Mechanism: st.Mechanism, Reason: st.Reason}
}

// acpConfiner makes each hosted agent's profile and asks the sandbox for the command that
// runs it confined (REQ-SBX-001, REQ-SBX-002). Every path it holds is resolved.
type acpConfiner struct {
	sandbox   sandboxports.Sandbox
	protected []string
	extra     []string
	// helper is the daemon's executable, which no confined agent may be able to replace.
	helper string
	// worktrees and homes are where the daemon makes a thread's worktree, under
	// `<repository>/<thread>`, and an agent's isolation root, under `<thread>`.
	worktrees, homes string
	// scanLimit is how many entries the scan for repositories below a write entry reads
	// before it refuses; zero is repoScanLimit.
	scanLimit int
}

var _ acpports.Confiner = acpConfiner{}

// ConfinesNetwork reports whether a network profile would be enforced (REQ-SBX-008): the
// sandbox enforces, and its kernel has the rules for a network.
func (c acpConfiner) ConfinesNetwork() bool {
	st := c.sandbox.Status()
	return st.Enforcing() && st.Network
}

func (c acpConfiner) Confine(req acpdomain.Confinement, argv []string) ([]string, error) {
	if !c.sandbox.Status().Enforcing() {
		return argv, nil
	}
	dir, root := resolved(req.Dir), resolved(req.Root)
	if root != filepath.Join(c.homes, req.ThreadID) {
		return nil, fmt.Errorf("%w: its isolation root %s is not the one the daemon makes", sandboxdomain.ErrProfile, root)
	}
	agent := sandboxdomain.Agent{
		WorkDir: dir, Root: root, Extra: c.extra, Protected: c.protected,
		// The one directory inside Umbral's data a thread may work in: the worktree the
		// daemon made for it, `<worktrees>/<repository>/<thread>`.
		OwnWorktree: filepath.Dir(filepath.Dir(dir)) == c.worktrees && filepath.Base(dir) == req.ThreadID,
	}
	agent, err := c.withGit(agent)
	if err != nil {
		return nil, err
	}
	profile, err := sandboxdomain.AgentProfile(agent)
	if err != nil {
		return nil, err
	}
	if req.Net != nil {
		// Behind its relay: the relay's port and its own, nothing else (REQ-SBX-008). The
		// sandbox refuses a network it cannot enforce, and the agent is then not launched.
		profile.Net = &sandboxdomain.Net{Connect: req.Net.Connect, Bind: req.Net.Bind}
	}
	for _, w := range profile.Write {
		if sandboxdomain.Within(c.helper, w) {
			// A dev build inside the thread's directory: the agent could replace the binary
			// the next launch runs before it is confined.
			return nil, fmt.Errorf("%w: the daemon's executable %s is inside %s, which the agent may write", sandboxdomain.ErrProfile, c.helper, w)
		}
	}
	return c.sandbox.Command(profile, argv)
}
