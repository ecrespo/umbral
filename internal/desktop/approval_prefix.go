package desktop

import (
	"path/filepath"
	"strings"
	"unicode"
)

var nonPrefixableExecBins = map[string]bool{
	"rm": true, "unlink": true, "rmdir": true, "shred": true, "wipefs": true,
	"srm": true, "trash": true, "trash-put": true, "gio": true, "del": true,
	"erase": true, "remove-item": true,
	"sh": true, "bash": true, "zsh": true, "dash": true, "ash": true,
	"fish": true, "ksh": true, "csh": true, "tcsh": true, "pwsh": true,
	"powershell": true, "cmd": true, "sudo": true, "su": true, "doas": true,
	"pkexec": true, "env": true, "exec": true, "eval": true, "xargs": true,
	"parallel": true, "ssh": true, "dd": true, "mkfs": true, "chmod": true,
	"chown": true, "kill": true, "pkill": true, "killall": true,
	"shutdown": true, "reboot": true, "halt": true, "poweroff": true, "umb": true,
}

var deleteSubstrings = []string{
	"os.remove(", "os.unlink(", "os.rmdir(", "os.removedirs(", "shutil.rmtree(",
	".unlink(", ".rm(", ".rmsync(", ".unlinksync(", ".rmdir(", ".rmdirsync(",
	"fileutils.rm", "file.delete(", "os.removeall(", " -delete",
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
