package sshtunnel

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/remote/domain"
)

// TestAnAcceptedSocketPathReachesSshAsIs_REQ_RMT_001 asks the installed OpenSSH client what it
// makes of the forward: `ssh -G` resolves its options without connecting. Every remote socket
// path the endpoint check accepts must come out exactly as the remote side printed it. OpenSSH
// expands `%` tokens and `${VAR}` there, and the result is sent to the remote sshd as the path to
// open, so a hostile remote daemon printing `/tmp/${OPENAI_API_KEY}` would read the local
// daemon's environment (L12 of the 2026-11-30 audit, T-HRD-35).
func TestAnAcceptedSocketPathReachesSshAsIs_REQ_RMT_001(t *testing.T) {
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		t.Skipf("no ssh client: %v", err)
	}
	// `-G` is OpenSSH's, from 6.8; another client, or an older one, cannot answer.
	if out, err := exec.CommandContext(t.Context(), ssh, "-G", "-F", os.DevNull, "example.invalid").Output(); err != nil ||
		!strings.Contains(string(out), "hostname ") {
		t.Skipf("this ssh cannot print its resolved options with -G: %v", err)
	}
	const local = "/tmp/umbral-test-local.sock"
	candidates := []string{
		"/run/user/1000/umbral/umbral.sock",
		"/tmp/umbral-1000/umbral.sock",
		"/home/me/~x/#a/@b/umbral.sock",
		"/tmp/${UMBRAL_TEST_CANARY}/umbral.sock",
		"/tmp/$UMBRAL_TEST_CANARY/umbral.sock",
		"/tmp/%u/%d/umbral.sock",
		"/tmp/%%/umbral.sock",
		`/tmp/a\b/umbral.sock`,
	}
	accepted := 0
	for _, remote := range candidates {
		if domain.ValidateEndpoint(domain.Endpoint{Socket: remote, Token: "t"}) != nil {
			continue
		}
		accepted++
		args := append([]string{"-G", "-F", os.DevNull}, ForwardArgs(domain.Target{Host: "example.invalid"}, local, remote)...)
		cmd := exec.CommandContext(t.Context(), ssh, args...)
		cmd.Env = append(os.Environ(), "UMBRAL_TEST_CANARY=leaked")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("ssh -G for %q: %v", remote, err)
		}
		want := "localforward " + local + " " + remote
		found := false
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "localforward ") {
				found = true
				if line != want {
					t.Errorf("ssh resolved the forward of %q as %q, want %q", remote, line, want)
				}
			}
		}
		if !found {
			t.Errorf("ssh -G printed no localforward for %q", remote)
		}
	}
	if accepted == 0 {
		t.Fatal("the endpoint check accepted no ordinary path")
	}
}
