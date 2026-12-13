package domain

import (
	"path/filepath"
	"strings"
	"unicode"
)

func wordSet(words string) map[string]bool {
	m := make(map[string]bool)
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// deleteBinaries are binaries whose primary purpose is deleting files or directories.
var deleteBinaries = wordSet("rm unlink rmdir shred wipefs srm trash trash-put del erase remove-item")

// nonPrefixableBinaries are command binaries that MUST NEVER be widened into a `<binary> *`
// thread-scoped auto-approval prefix: deletion binaries, shells, wrappers, privilege escalation,
// destructive system tools, and `umb` itself.
var nonPrefixableBinaries = wordSet(
	"rm unlink rmdir shred wipefs srm trash trash-put gio del erase remove-item " +
		"sh bash zsh dash ash fish ksh csh tcsh pwsh powershell cmd " +
		"sudo su doas pkexec env exec eval xargs parallel ssh dd mkfs chmod chown " +
		"kill pkill killall shutdown reboot halt poweroff umb",
)

// inlineDeleteTokens are case-insensitive substrings inside scripted one-liners (`python3 -c`,
// `node -e`, `perl -e`, `ruby -e`) that delete files or directories from disk.
var inlineDeleteTokens = []string{
	"os.remove(",
	"os.unlink(",
	"os.rmdir(",
	"os.removedirs(",
	"shutil.rmtree(",
	".unlink(",
	".rm(",
	".rmsync(",
	".unlinksync(",
	".rmdir(",
	".rmdirsync(",
	"fileutils.rm",
	"file.delete(",
	"os.removeall(",
}

// ContainsDeleteOperation reports whether a shell command line deletes files or directories —
// either directly via a deletion binary (`rm`, `unlink`, `rmdir`, `shred`, `trash`, `find -delete`,
// `git rm`, `git clean`, `gio trash`) or via an inline scripting call (`os.remove`, `shutil.rmtree`,
// `Path.unlink`, `fs.rmSync`, etc.). Wildcard thread-scoped allow rules never auto-approve these
// commands so deletion always requires explicit user approval.
func ContainsDeleteOperation(cmd string) bool {
	if strings.TrimSpace(cmd) == "" {
		return false
	}
	lowerFull := strings.ToLower(cmd)
	for _, tok := range inlineDeleteTokens {
		if strings.Contains(lowerFull, tok) {
			return true
		}
	}
	for _, part := range commandParts(cmd) {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		bin := strings.ToLower(filepath.Base(fields[0]))
		if deleteBinaries[bin] {
			return true
		}
		switch bin {
		case "find":
			for _, f := range fields[1:] {
				if f == "-delete" {
					return true
				}
			}
		case "git":
			if len(fields) >= 2 && (fields[1] == "rm" || fields[1] == "clean") {
				return true
			}
		case "gio":
			if len(fields) >= 2 && (fields[1] == "trash" || fields[1] == "remove") {
				return true
			}
		}
	}
	return false
}

// SafeExecApprovalPrefix derives a safe `<binary> *` thread-scoped approval prefix for a single
// non-delete, non-shell command line (e.g., `python3 -c "..."` -> `python3 *`, `mv a b` -> `mv *`).
// Returns "" when the command is compound, contains a delete operation, uses a delete/shell/wrapper
// binary, or has an invalid binary name.
func SafeExecApprovalPrefix(cmd string) string {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" || ContainsDeleteOperation(trimmed) {
		return ""
	}
	parts := commandParts(trimmed)
	if len(parts) != 1 {
		return ""
	}
	fields := strings.Fields(parts[0])
	if len(fields) == 0 {
		return ""
	}
	rawBin := fields[0]
	if strings.ContainsAny(rawBin, "*?[](){};|&<>`$'\"\\") {
		return ""
	}
	base := filepath.Base(rawBin)
	if !isSafeBinaryToken(base) {
		return ""
	}
	if nonPrefixableBinaries[strings.ToLower(base)] {
		return ""
	}
	if rawBin != base {
		return ""
	}
	return base + " *"
}

// ValidateExecApprovalPrefix checks that a client-supplied thread-scoped approval pattern
// exactly matches the safe `<binary> *` prefix derived from summary.
func ValidateExecApprovalPrefix(pattern, summary string) bool {
	want := SafeExecApprovalPrefix(summary)
	return want != "" && strings.TrimSpace(pattern) == want
}

func isSafeBinaryToken(s string) bool {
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
