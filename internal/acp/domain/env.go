package domain

import (
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Isolation is the agent's own home and XDG directories under the daemon's runtime directory
// (REQ-ACP-009), so the user's global agent configuration is never read.
type Isolation struct {
	Root string
}

// Home is the agent's HOME.
func (i Isolation) Home() string { return filepath.Join(i.Root, "home") }

// Config is its XDG_CONFIG_HOME, where the generated configuration is written.
func (i Isolation) Config() string { return filepath.Join(i.Root, "config") }

// Data is its XDG_DATA_HOME.
func (i Isolation) Data() string { return filepath.Join(i.Root, "data") }

// Cache is its XDG_CACHE_HOME.
func (i Isolation) Cache() string { return filepath.Join(i.Root, "cache") }

// State is its XDG_STATE_HOME.
func (i Isolation) State() string { return filepath.Join(i.Root, "state") }

// Tmp is its TMPDIR: a temporary directory of its own, since a confined agent cannot write
// the system's (REQ-SBX-001).
func (i Isolation) Tmp() string { return filepath.Join(i.Root, "tmp") }

// Dirs are the directories to create, in order.
func (i Isolation) Dirs() []string {
	return []string{i.Root, i.Home(), i.Config(), i.Data(), i.Cache(), i.State(), i.Tmp()}
}

// Confinement is what the sandbox is told of an agent about to be launched: its thread, the
// directory it works in — the thread's worktree, or its directory without one — and its
// isolation root.
type Confinement struct {
	ThreadID string
	Dir      string
	Root     string
	// Net is the network the agent is left, nil for all of it: behind a relay, a connection
	// to the relay's port and its own, and a bind on its own (REQ-SBX-008).
	Net *Net
}

// Net is a network profile by loopback port (REQ-SBX-008).
type Net struct {
	Connect []uint16
	Bind    []uint16
}

// Inherited are the daemon's variables an agent gets: what finds its programs and its locale.
// Nothing else crosses — a provider key the env fallback put in the daemon's environment
// included — and the entry's env_refs are the only way to give the agent a credential.
var Inherited = []string{"PATH", "LANG"}

// Environment is the agent process's whole environment (REQ-ACP-009): Inherited from the
// daemon's, the isolation, the generated configuration's location, the resolved refs, and the
// manifest's fixed variables last, so no ref overrides one.
func Environment(daemon []string, iso Isolation, m Manifest, refs map[string]string) []string {
	return EnvironmentWithExtra(daemon, iso, m, refs, nil)
}

// EnvironmentWithExtra is Environment plus daemon-injected relay variables (REQ-ACP-010),
// applied after FixedEnv so relay routing takes precedence over any reserved prefix.
func EnvironmentWithExtra(daemon []string, iso Isolation, m Manifest, refs, extra map[string]string) []string {
	env := map[string]string{}
	for _, kv := range daemon {
		name, value, ok := strings.Cut(kv, "=")
		if ok && slices.Contains(Inherited, name) {
			env[name] = value
		}
	}
	for name, value := range refs {
		if !Reserved(name) && !m.ReservesEnv(name) {
			env[name] = value
		}
	}
	env["HOME"] = iso.Home()
	env["XDG_CONFIG_HOME"] = iso.Config()
	env["XDG_DATA_HOME"] = iso.Data()
	env["XDG_CACHE_HOME"] = iso.Cache()
	env["XDG_STATE_HOME"] = iso.State()
	env["TMPDIR"] = iso.Tmp()
	if m.ConfigEnv != "" {
		env[m.ConfigEnv] = filepath.Join(iso.Config(), m.ConfigPath)
	}
	for name, value := range m.FixedEnv {
		env[name] = value
	}
	for name, value := range extra {
		env[name] = value
	}
	// Never expose daemon IPC socket, auth token, or runtime directory environment variables
	// to confined agents (REQ-SEC-026 / T-HRD-43).
	for _, scrub := range []string{"XDG_RUNTIME_DIR", "UMBRAL_SOCKET", "UMBRAL_SOCKET_PATH", "UMBRAL_TOKEN", "UMBRAL_HANDOFF_SOCKET"} {
		delete(env, scrub)
	}
	out := make([]string, 0, len(env))
	for name, value := range env {
		out = append(out, name+"="+value)
	}
	sort.Strings(out)
	return out
}
