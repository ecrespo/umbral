package domain

import (
	"fmt"
	"strings"
)

// blockedEnvExact lists environment variables that alter dynamic-linker loading, shell
// startup/splitting, or interpreter startup when injected into a spawned process (REQ-SEC-032).
var blockedEnvExact = map[string]struct{}{
	"LD_PRELOAD":      {},
	"LD_LIBRARY_PATH": {},
	"LD_AUDIT":        {},
	"BASH_ENV":        {},
	"ENV":             {},
	"ZDOTDIR":         {},
	"NODE_OPTIONS":    {},
	"PYTHONPATH":      {},
	"PYTHONSTARTUP":   {},
	"IFS":             {},
}

// ValidateEnvAndCWD validates caller-supplied environment variables and working directory
// across session, workspace, pane, and plugin RPCs (REQ-SEC-032).
func ValidateEnvAndCWD(env map[string]string, cwd string) error {
	if strings.ContainsRune(cwd, '\x00') {
		return fmt.Errorf("cwd must not contain a NUL byte")
	}
	for k, v := range env {
		if !validEnvKey(k) {
			return fmt.Errorf("env key %q is malformed", k)
		}
		if strings.ContainsRune(v, '\x00') {
			return fmt.Errorf("env %q value must not contain a NUL byte", k)
		}
		upper := strings.ToUpper(k)
		if strings.HasPrefix(upper, "DYLD_") {
			return fmt.Errorf("env %q is forbidden (dynamic-linker injection)", k)
		}
		if _, blocked := blockedEnvExact[upper]; blocked {
			return fmt.Errorf("env %q is forbidden (loader or shell injection)", k)
		}
	}
	return nil
}

// ValidateArgv checks that no argument in argv contains a NUL byte.
func ValidateArgv(argv []string) error {
	for i, a := range argv {
		if strings.ContainsRune(a, '\x00') {
			return fmt.Errorf("argv[%d] must not contain a NUL byte", i)
		}
	}
	return nil
}

func validEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		isLetter := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isLetter {
				return false
			}
		} else if !isLetter && !isDigit {
			return false
		}
	}
	return true
}
