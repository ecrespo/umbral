package domain

import (
	"testing"
)

// TestSessionAndPluginEnvCWDRejectInjectionVars_REQ_SEC_032 verifies that ValidateEnvAndCWD
// rejects NUL bytes in cwd/env, malformed env keys, and dangerous loader/shell-injection
// environment variables while allowing ordinary user environment variables and clean paths.
func TestSessionAndPluginEnvCWDRejectInjectionVars_REQ_SEC_032(t *testing.T) {
	t.Parallel()

	dangerous := []string{
		"LD_PRELOAD",
		"LD_LIBRARY_PATH",
		"LD_AUDIT",
		"DYLD_INSERT_LIBRARIES",
		"DYLD_LIBRARY_PATH",
		"DYLD_FRAMEWORK_PATH",
		"BASH_ENV",
		"ENV",
		"ZDOTDIR",
		"NODE_OPTIONS",
		"PYTHONPATH",
		"IFS",
		"ld_preload",
		"dyld_insert_libraries",
	}
	for _, key := range dangerous {
		if err := ValidateEnvAndCWD(map[string]string{key: "/tmp/evil"}, "/tmp"); err == nil {
			t.Errorf("ValidateEnvAndCWD accepted dangerous var %q, want error", key)
		}
	}

	malformed := []map[string]string{
		{"": "val"},
		{"BAD=KEY": "val"},
		{"BAD KEY": "val"},
		{"1LEADING": "val"},
		{"KEY\x00NUL": "val"},
		{"OK_KEY": "val\x00nul"},
	}
	for _, env := range malformed {
		if err := ValidateEnvAndCWD(env, "/tmp"); err == nil {
			t.Errorf("ValidateEnvAndCWD accepted malformed env %v, want error", env)
		}
	}

	if err := ValidateEnvAndCWD(nil, "/tmp/bad\x00dir"); err == nil {
		t.Error("ValidateEnvAndCWD accepted cwd with NUL byte, want error")
	}

	// Ordinary user env vars and clean cwd are accepted.
	safe := map[string]string{
		"FOO":        "bar",
		"EDITOR":     "nvim",
		"GO_ENV":     "development",
		"MY_APP_123": "hello world",
	}
	if err := ValidateEnvAndCWD(safe, "/home/user/project"); err != nil {
		t.Errorf("ValidateEnvAndCWD rejected safe env/cwd: %v", err)
	}
	if err := ValidateEnvAndCWD(nil, ""); err != nil {
		t.Errorf("ValidateEnvAndCWD rejected empty env/cwd: %v", err)
	}
}
