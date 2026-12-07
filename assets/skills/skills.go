// Package skills embeds Umbral's first-party curated base Agent Skills (DD-030,
// REQ-SKL-008..010). Like `shell/shell.go`, it is a leaf package containing only
// static Markdown bundles and their `go:embed` directive so both `umbrald` and
// `umb skill export-builtins` share one tamper-proof compile-time source.
package skills

import "embed"

// FS holds every built-in Umbral skill directory (`<name>/SKILL.md` plus optional
// `references/` files).
//
//go:embed umbral-core-guide umbral-multiroot-workflows umbral-safety-sandbox-worktrees umbral-platform-extensibility umbral-remote-ssh-and-recording
var FS embed.FS

// Names lists the embedded first-party Umbral base skills in deterministic order.
var Names = []string{
	"umbral-core-guide",
	"umbral-multiroot-workflows",
	"umbral-platform-extensibility",
	"umbral-remote-ssh-and-recording",
	"umbral-safety-sandbox-worktrees",
}
