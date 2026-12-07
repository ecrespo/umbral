package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestExecutionTargetValueObject_REQ_RMT_009(t *testing.T) {
	t.Parallel()

	local, err := ParseExecutionTarget("")
	if err != nil || !local.IsLocal() || local.String() != "local" || local.Badge() != "" {
		t.Fatalf("empty target: got (%+v, %v)", local, err)
	}
	local2, err := ParseExecutionTarget("local")
	if err != nil || !local2.IsLocal() || local2.Kind != TargetLocal {
		t.Fatalf("local target: got (%+v, %v)", local2, err)
	}

	sshTarget, err := ParseExecutionTarget("ssh:prod-api")
	if err != nil || !sshTarget.IsSSHDirect() || sshTarget.HostName != "prod-api" || sshTarget.String() != "ssh:prod-api" {
		t.Fatalf("ssh target: got (%+v, %v)", sshTarget, err)
	}
	if sshTarget.Badge() != "[SSH: prod-api]" {
		t.Fatalf("badge = %q, want [SSH: prod-api]", sshTarget.Badge())
	}

	rmtTarget, err := ParseExecutionTarget("remote:nas")
	if err != nil || rmtTarget.Kind != TargetRemoteDaemon || rmtTarget.Badge() != "[Remote: nas]" {
		t.Fatalf("remote target: got (%+v, %v)", rmtTarget, err)
	}

	for _, bad := range []string{"cloud:gcp", "ssh:", "ssh:-bad", "ssh:UPPER", "ssh:a/b"} {
		if _, err := ParseExecutionTarget(bad); !errors.Is(err, ErrValidation) {
			t.Errorf("ParseExecutionTarget(%q) = %v, want ErrValidation", bad, err)
		}
	}
}

func TestValidateAddRejectsPasswordsAndInjection_REQ_RMT_004(t *testing.T) {
	t.Parallel()

	valid, err := ValidateAdd(AddParams{
		Name:      "Prod-Web",
		Hostname:  "10.0.0.42",
		Username:  "deploy",
		RemoteCWD: "/srv/app",
	})
	if err != nil {
		t.Fatalf("ValidateAdd valid: %v", err)
	}
	if valid.Name != "prod-web" || valid.Port != 22 || valid.Mode != ModeDirect {
		t.Fatalf("normalized valid = %+v", valid)
	}

	cases := []AddParams{
		{Name: "", Hostname: "example.com"},
		{Name: "-flag", Hostname: "example.com"},
		{Name: "web", Hostname: "user:secret@example.com"},
		{Name: "web", Hostname: "ssh://example.com"},
		{Name: "web", Hostname: "-oProxyCommand=id"},
		{Name: "web", Hostname: "example.com", Username: "root:pass"},
		{Name: "web", Hostname: "example.com", Port: 70000},
		{Name: "web", Hostname: "example.com", RemoteCWD: "/tmp\nid"},
		{Name: "web", Hostname: "example.com", Mode: "telnet"},
	}
	for _, tc := range cases {
		if _, err := ValidateAdd(tc); !errors.Is(err, ErrValidation) {
			t.Errorf("ValidateAdd(%+v) = %v, want ErrValidation", tc, err)
		}
	}

	quoted := ShellQuote("/tmp/it's here")
	if !strings.HasPrefix(quoted, "'") || !strings.HasSuffix(quoted, "'") || !strings.Contains(quoted, `'\''`) {
		t.Fatalf("ShellQuote = %q", quoted)
	}
}
