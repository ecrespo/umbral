package desktop

import (
	"path/filepath"
	"strings"
	"unicode"
)

func execWordSet(words string) map[string]bool {
	m := make(map[string]bool)
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

var deleteExecBins = execWordSet("rm unlink rmdir shred wipefs srm trash trash-put del erase remove-item")

var nonPrefixableExecBins = execWordSet(
	"rm unlink rmdir shred wipefs srm trash trash-put gio del erase remove-item " +
		"sh bash zsh dash ash fish ksh csh tcsh pwsh powershell cmd " +
		"sudo su doas pkexec env exec eval xargs parallel ssh dd mkfs chmod chown " +
		"kill pkill killall shutdown reboot halt poweroff umb",
)

var deleteSubstrings = []string{
	"os.remove(", "os.unlink(", "os.rmdir(", "os.removedirs(", "shutil.rmtree(",
	".unlink(", ".rm(", ".rmsync(", ".unlinksync(", ".rmdir(", ".rmdirsync(",
	"fileutils.rm", "file.delete(", "os.removeall(", " -delete",
}

// IsDeleteExecCommand reports whether cmd is a file/directory deletion shell command so the UI
// can avoid offering thread-scoped auto-approval buttons on delete operations.
func IsDeleteExecCommand(cmd string) bool {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, tok := range deleteSubstrings {
		if strings.Contains(lower, tok) {
			return true
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return false
	}
	base := strings.ToLower(filepath.Base(fields[0]))
	if deleteExecBins[base] {
		return true
	}
	switch base {
	case "git":
		return len(fields) >= 2 && (fields[1] == "rm" || fields[1] == "clean")
	case "gio":
		return len(fields) >= 2 && (fields[1] == "trash" || fields[1] == "remove")
	}
	return false
}

// SafeExecApprovalPrefix returns a safe `<binary> *` thread-scoped approval prefix hint for the
// desktop UI (the daemon authoritatively enforces the same rules in internal/security/domain).
// Returns "" for delete commands, shells/wrappers, compound shell lines, or invalid binaries.
func SafeExecApprovalPrefix(cmd string) string {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || hasUnquotedSeparator(trimmed) {
		return ""
	}
	lower := strings.ToLower(trimmed)
	for _, tok := range deleteSubstrings {
		if strings.Contains(lower, tok) {
			return ""
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	rawBin := fields[0]
	if strings.ContainsAny(rawBin, "*?[](){};|&<>`$'\"\\") {
		return ""
	}
	base := filepath.Base(rawBin)
	if rawBin != base || !isSafeExecBinToken(base) || nonPrefixableExecBins[strings.ToLower(base)] {
		return ""
	}
	if strings.EqualFold(base, "git") && len(fields) >= 2 && (fields[1] == "rm" || fields[1] == "clean") {
		return ""
	}
	return base + " *"
}

func hasUnquotedSeparator(s string) bool {
	inSingle, inDouble, escaped := false, false, false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if inDouble {
			if ch == '"' {
				inDouble = false
			} else if ch == '`' || (ch == '$' && i+1 < len(s) && s[i+1] == '(') {
				return true
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case ';', '|', '&', '\n', '`', '(', ')', '{', '}':
			return true
		}
	}
	return inSingle || inDouble || escaped
}

func isSafeExecBinToken(s string) bool {
	if s == "" || len(s) > 64 || strings.HasPrefix(s, ".") || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' && r != '.' && r != '+' {
			return false
		}
	}
	return true
}
