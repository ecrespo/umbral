package domain

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// ParseMarkdown parses a Markdown agent profile with YAML frontmatter (delimited by `---`).
// It supports canonical Umbral keys as well as Claude Code (`disallowedTools`, `permissionMode`,
// `maxTurns`, `mcpServers`), Gemini CLI, and OpenCode (`steps`, `maxSteps`) aliases for smooth
// read-only import (REQ-AGP-001). fallbackName is used when frontmatter omits `name`.
func ParseMarkdown(raw, fallbackName string) (Profile, []string, error) {
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return Profile{}, nil, fmt.Errorf("%w: agent profile must start with YAML frontmatter '---'", ErrValidation)
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---\n")
	endLen := 5
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - 4
			endLen = 4
		} else {
			return Profile{}, nil, fmt.Errorf("%w: unterminated YAML frontmatter", ErrValidation)
		}
	}
	fm := rest[:end]
	body := strings.TrimSpace(rest[end+endLen:])

	var p Profile
	p.SystemPrompt = body
	var warnings []string

	lines := strings.Split(fm, "\n")
	var currentListKey string
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Indented list item `- value`.
		if (strings.HasPrefix(rawLine, " ") || strings.HasPrefix(rawLine, "\t")) && strings.HasPrefix(trimmed, "- ") {
			val := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
			if currentListKey != "" && val != "" {
				appendListField(&p, currentListKey, val)
			}
			continue
		}
		// Skip nested map lines for unsupported foreign blocks (e.g. OpenCode permissions map) with a warning.
		if strings.HasPrefix(rawLine, " ") || strings.HasPrefix(rawLine, "\t") {
			continue
		}
		colon := strings.IndexByte(rawLine, ':')
		if colon <= 0 {
			continue
		}
		key := strings.TrimSpace(rawLine[:colon])
		val := strings.TrimSpace(rawLine[colon+1:])
		currentListKey = ""

		if val == "" {
			if isListKey(key) {
				currentListKey = normalizeListKey(key)
			} else if key == "permissions" || key == "hooks" {
				warnings = append(warnings, fmt.Sprintf("nested %q block in frontmatter was skipped during import; configure via Umbral hooks/permission_mode", key))
			}
			continue
		}

		if err := applyScalarOrInlineField(&p, key, val, &warnings); err != nil {
			return Profile{}, warnings, err
		}
	}

	if p.Name == "" && fallbackName != "" {
		base := strings.TrimSuffix(filepath.Base(fallbackName), filepath.Ext(fallbackName))
		p.Name = sanitizeSlug(base)
	}
	p.Normalize()
	if p.Description == "" {
		p.Description = "Imported agent profile " + p.Name
		warnings = append(warnings, "frontmatter omitted description; synthesized default description")
	}
	p.SHA256 = p.CanonicalSHA256()
	return p, warnings, nil
}

// RenderMarkdown formats a Profile as canonical Umbral Markdown + YAML frontmatter.
func RenderMarkdown(p Profile) string {
	p.Normalize()
	var b strings.Builder
	b.WriteString("---\n")
	writeYAMLString(&b, "name", p.Name)
	writeYAMLString(&b, "description", p.Description)
	writeYAMLString(&b, "mode", string(p.Mode))
	writeYAMLString(&b, "runtime", string(p.Runtime))
	if p.ACPAgent != "" {
		writeYAMLString(&b, "acp_agent", p.ACPAgent)
	}
	if p.Model != "" {
		writeYAMLString(&b, "model", p.Model)
	}
	if p.ModelClass != "" {
		writeYAMLString(&b, "model_class", p.ModelClass)
	}
	writeYAMLList(&b, keyFallbackModels, p.FallbackModels)
	if p.LocalOnly {
		b.WriteString("local_only: true\n")
	}
	if p.ReasoningEffort != "" {
		writeYAMLString(&b, "reasoning_effort", p.ReasoningEffort)
	}
	if p.PermissionMode != "" {
		writeYAMLString(&b, "permission_mode", p.PermissionMode)
	}
	writeYAMLString(&b, "isolation", string(p.Isolation))
	writeYAMLList(&b, keyTools, p.Tools)
	writeYAMLList(&b, keyDisallowedTools, p.DisallowedTools)
	writeYAMLList(&b, keySkills, p.Skills)
	writeYAMLList(&b, keyMCPServers, p.MCPServers)
	if p.MaxSteps > 0 {
		fmt.Fprintf(&b, "max_steps: %d\n", p.MaxSteps)
	}
	if p.BudgetTokens > 0 {
		fmt.Fprintf(&b, "budget_tokens: %d\n", p.BudgetTokens)
	}
	b.WriteString("---\n")
	if body := strings.TrimSpace(p.SystemPrompt); body != "" {
		b.WriteString(body)
		b.WriteByte('\n')
	}
	return b.String()
}

const (
	keyTools           = "tools"
	keyDisallowedTools = "disallowed_tools"
	keyFallbackModels  = "fallback_models"
	keySkills          = "skills"
	keyMCPServers      = "mcp_servers"
	permNormal         = "normal"
)

func isListKey(k string) bool {
	return normalizeListKey(k) != ""
}

func normalizeListKey(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case keyTools:
		return keyTools
	case keyDisallowedTools, "disallowedtools":
		return keyDisallowedTools
	case keyFallbackModels, "fallbackmodels":
		return keyFallbackModels
	case keySkills:
		return keySkills
	case keyMCPServers, "mcpservers":
		return keyMCPServers
	default:
		return ""
	}
}

func appendListField(p *Profile, key, val string) {
	switch key {
	case keyTools:
		p.Tools = append(p.Tools, normalizeToolAlias(val))
	case keyDisallowedTools:
		p.DisallowedTools = append(p.DisallowedTools, normalizeToolAlias(val))
	case keyFallbackModels:
		p.FallbackModels = append(p.FallbackModels, val)
	case keySkills:
		p.Skills = append(p.Skills, val)
	case keyMCPServers:
		p.MCPServers = append(p.MCPServers, val)
	}
}

func applyScalarOrInlineField(p *Profile, rawKey, rawVal string, warnings *[]string) error {
	key := strings.ToLower(strings.TrimSpace(rawKey))
	val := unquoteYAML(rawVal)

	if listKey := normalizeListKey(key); listKey != "" {
		for _, item := range parseInlineOrCSVList(rawVal) {
			appendListField(p, listKey, item)
		}
		return nil
	}

	switch key {
	case "name":
		p.Name = val
	case "description":
		p.Description = val
	case "mode":
		p.Mode = Mode(strings.ToLower(val))
	case "runtime":
		p.Runtime = RuntimeKind(strings.ToLower(val))
	case "acp_agent", "acpagent":
		p.ACPAgent = val
	case "model":
		if strings.EqualFold(val, "inherit") {
			p.Model = ""
		} else {
			p.Model = val
		}
	case "model_class", "modelclass":
		p.ModelClass = strings.ToLower(val)
	case "local_only", "localonly":
		b, err := strconv.ParseBool(strings.ToLower(val))
		if err != nil {
			return fmt.Errorf("%w: invalid boolean for %s: %q", ErrValidation, key, val)
		}
		p.LocalOnly = b
	case "reasoning_effort", "reasoningeffort":
		p.ReasoningEffort = strings.ToLower(val)
	case "permission_mode", "permissionmode":
		p.PermissionMode = mapPermissionAlias(val)
	case "isolation":
		p.Isolation = Isolation(strings.ToLower(val))
	case "max_steps", "maxsteps", "maxturns", "steps":
		n, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("%w: invalid integer for %s: %q", ErrValidation, key, val)
		}
		p.MaxSteps = n
	case "budget_tokens", "budgettokens":
		n, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return fmt.Errorf("%w: invalid integer for %s: %q", ErrValidation, key, val)
		}
		p.BudgetTokens = n
	default:
		*warnings = append(*warnings, fmt.Sprintf("ignored unsupported frontmatter key %q", rawKey))
	}
	return nil
}

// mapPermissionAlias translates Claude Code / OpenCode permission mode names into Umbral modes.
func mapPermissionAlias(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "plan", "read-only", "readonly", "ask":
		return "ask"
	case "default", permNormal:
		return permNormal
	case "acceptedits", "auto-edit", "autoedit":
		return "auto-edit"
	case "bypasspermissions", "full-auto", "fullauto":
		// Never silently elevate imported profiles to full-auto; map safely to normal.
		return permNormal
	default:
		return strings.ToLower(strings.TrimSpace(v))
	}
}

// normalizeToolAlias translates common Claude/Gemini/OpenCode tool names into Umbral built-ins.
func normalizeToolAlias(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "read", "read_file":
		return "read_file"
	case "write", "write_file":
		return "write_file"
	case "edit", "replace", "edit_file":
		return "edit_file"
	case "bash", "shell", "run_shell_command", "run_command":
		return "run_command"
	case "grep", "search":
		return "grep"
	case "glob":
		return "glob"
	case "ls", "list_dir":
		return "list_dir"
	case "task", "agent", "delegate_subagent":
		return "delegate_subagent"
	default:
		return strings.TrimSpace(t)
	}
}

func parseInlineOrCSVList(raw string) []string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if item := unquoteYAML(strings.TrimSpace(p)); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func unquoteYAML(v string) string {
	if len(v) >= 2 {
		switch {
		case v[0] == '"' && v[len(v)-1] == '"':
			return strings.ReplaceAll(strings.ReplaceAll(v[1:len(v)-1], `\"`, `"`), `\\`, `\`)
		case v[0] == '\'' && v[len(v)-1] == '\'':
			return strings.ReplaceAll(v[1:len(v)-1], "''", "'")
		}
	}
	return v
}

func writeYAMLString(b *strings.Builder, key, val string) {
	if strings.ContainsAny(val, ":#\"\n'[]{},&*!|>%@`") {
		escaped := strings.ReplaceAll(strings.ReplaceAll(val, `\`, `\\`), `"`, `\"`)
		fmt.Fprintf(b, "%s: \"%s\"\n", key, escaped)
		return
	}
	fmt.Fprintf(b, "%s: %s\n", key, val)
}

func writeYAMLList(b *strings.Builder, key string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "%s:\n", key)
	for _, it := range items {
		fmt.Fprintf(b, "  - %s\n", it)
	}
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case !prevDash && b.Len() > 0:
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
