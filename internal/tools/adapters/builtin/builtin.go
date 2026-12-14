// Package builtin holds the tools Umbral offers the model without an MCP server
// (REQ-AGT-002): run_command, terminal_interact, read_file, write_file, edit_file, grep, glob, list_dir,
// fetch_url and skill_load.
package builtin

import (
	"encoding/json"
	"fmt"
	stdpath "path"
	"path/filepath"
	"strings"

	sessionsports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

// Config tunes the built-ins. The daemon sets the terminal and fetch_url's egress log and
// redaction rules; a tool missing what it needs refuses to run.
type Config struct {
	Fetch FetchConfig
	// Terminal runs run_command in a thread's PTY; without it run_command refuses to run.
	Terminal sessionsports.AgentTerminal
	// Keys drives the same PTY for terminal_interact; without it terminal_interact refuses to
	// run.
	Keys sessionsports.AgentKeys
	// Skills reads the installed skills for skill_load; without it skill_load refuses to run.
	Skills ports.SkillReader
	// Plans persists a thread's structured checklist for plan_update (REQ-HRN-006).
	Plans ports.PlanUpdater
	// Subagents executes scoped child threads for delegate_subagent (REQ-HRN-007).
	Subagents ports.SubagentRunner
	// ConfigVer lets the agent inspect local config history/diffs and propose validated
	// user-approved config changes with before/after local snapshots (REQ-CFG-003).
	ConfigVer ports.ConfigManager
	// Sandbox executes on-demand sandboxed commands (`run_command` sandbox="on", tainted
	// escalation, and `sandbox_run`; REQ-SBX-010, REQ-SBX-011, REQ-SBX-013).
	Sandbox ports.SandboxRunner
	// TargetExec routes file, search, and shell tools when env.IsRemote() targets an
	// ssh_direct host (DD-032, REQ-RMT-006). Nil refuses remote calls.
	TargetExec ports.TargetExecutor
	// SemanticIndex queries Umbral's local hybrid semantic code index (`semantic_search`, REQ-IDX-004).
	SemanticIndex ports.SemanticSearcher
	// Panes reads live screen text and recent blocks of user terminal panes explicitly bound
	// to the thread (`read_pane`, DD-042, REQ-AGT-019).
	Panes ports.PaneReader
	// Artifacts publishes downloadable deliverables from workspace files into thread_artifacts
	// (`publish_artifact`, DD-043, REQ-AGT-020).
	Artifacts ports.ArtifactPublisher
}

// All returns every built-in tool.
func All(cfg Config) []ports.Tool {
	tools := []ports.Tool{
		runCommand{term: cfg.Terminal, sandbox: cfg.Sandbox, remote: cfg.TargetExec},
		terminalInteract{keys: cfg.Keys},
		readFile{remote: cfg.TargetExec},
		writeFile{remote: cfg.TargetExec},
		editFile{remote: cfg.TargetExec},
		grepTool{remote: cfg.TargetExec},
		globTool{remote: cfg.TargetExec},
		listDir{remote: cfg.TargetExec},
		newFetchURL(cfg.Fetch),
		skillLoad{skills: cfg.Skills},
	}
	if cfg.Plans != nil {
		tools = append(tools, planUpdate{plans: cfg.Plans})
	}
	if cfg.Subagents != nil {
		tools = append(tools, delegateSubagent{runner: cfg.Subagents})
	}
	if cfg.ConfigVer != nil {
		tools = append(tools,
			configHistoryTool{mgr: cfg.ConfigVer},
			configDiffTool{mgr: cfg.ConfigVer},
			configProposeTool{mgr: cfg.ConfigVer},
		)
	}
	if cfg.Sandbox != nil {
		tools = append(tools, sandboxRun{runner: cfg.Sandbox})
	}
	if cfg.SemanticIndex != nil {
		tools = append(tools, semanticSearchTool{idx: cfg.SemanticIndex})
	}
	if cfg.Panes != nil {
		tools = append(tools, readPaneTool{panes: cfg.Panes, redact: cfg.Fetch.Redact})
	}
	if cfg.Artifacts != nil {
		tools = append(tools, publishArtifactTool{pub: cfg.Artifacts})
	}
	return tools
}

// resolve makes a path absolute against the call's working directory. Remote SSH targets use
// POSIX paths regardless of the local OS (DD-032).
func resolve(env domain.Env, p string) string {
	if env.IsRemote() {
		if p == "" {
			p = "."
		}
		if !strings.HasPrefix(p, "/") {
			p = stdpath.Join(env.Cwd, p)
		}
		return stdpath.Clean(p)
	}
	if p == "" {
		p = "."
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(env.Cwd, p)
	}
	return filepath.Clean(p)
}

// realPath is a path with every symlink resolved, which the policy's lexical write-root test
// needs (Tech §5.3): a link inside the root that points out of it must yield a target out of
// it. A path that does not exist yet resolves through its nearest existing ancestor, and an
// unresolvable one — a dangling link, a permission error — is returned as it was.
func realPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for dir := p; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// target is a call's path as the policy sees it: absolute and with its links resolved (for local
// paths) or POSIX-cleaned (for remote SSH targets).
func target(env domain.Env, p string) string {
	if env.IsRemote() {
		return resolve(env, p)
	}
	return realPath(resolve(env, p))
}

// PolicyPath is target for a directory rather than a call, so policy.explain hands the rules
// the path a turn would (delta `2026-10-policy-explain`).
func PolicyPath(cwd, p string) string { return target(domain.Env{Cwd: cwd}, p) }

// decode reads a tool's input into its struct. The registry has already checked it against
// the schema, so an error here is a bug, reported as invalid input all the same.
func decode(input json.RawMessage, into any) error {
	if err := json.Unmarshal(input, into); err != nil {
		return fmt.Errorf("%w: %w", domain.ErrInvalidInput, err)
	}
	return nil
}

// Schema keywords and the field names several tools share.
const (
	kType        = "type"
	kDescription = "description"
	kRequired    = "required"
	kProperties  = "properties"
	kEnum        = "enum"
	kMinimum     = "minimum"
	kMaximum     = "maximum"
	tObject      = "object"
	tString      = "string"
	tInteger     = "integer"
	tBoolean     = "boolean"
	fPath        = "path"
	fPattern     = "pattern"
	fTitle       = "title"
	fFile        = "file"
	fContent     = "content"
	fCommand     = "command"
)

// object builds an input schema: an object with these properties, these required, and no
// others.
func object(required []string, properties map[string]any) map[string]any {
	req := make([]any, len(required))
	for i, r := range required {
		req[i] = r
	}
	return map[string]any{
		kType: tObject, kProperties: properties, kRequired: req, "additionalProperties": false,
	}
}

func str(description string) map[string]any {
	return map[string]any{kType: tString, kDescription: description}
}

// nonEmpty is a string property that may not be empty.
func nonEmpty(description string) map[string]any {
	s := str(description)
	s["minLength"] = 1
	return s
}

func integer(description string, minimum int) map[string]any {
	return map[string]any{kType: tInteger, kMinimum: minimum, kDescription: description}
}
