// Package agents embeds Umbral's first-party curated default agent and subagent profiles
// (DD-038, REQ-AGP-005). It is a leaf package containing only static Markdown+YAML files
// and their `go:embed` directive.
package agents

import "embed"

// FS holds every built-in Umbral agent profile (`<name>.md`).
//
//go:embed orchestrator.md coder.md explorer.md reviewer.md security-auditor.md web-qa.md
var FS embed.FS

// Names lists the embedded first-party Umbral agent profiles in deterministic order.
var Names = []string{
	"orchestrator",
	"coder",
	"explorer",
	"reviewer",
	"security-auditor",
	"web-qa",
}
