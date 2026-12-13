package sessions

import (
	"slices"
	"testing"

	"github.com/ecrespo/umbral/internal/sessions/domain"
)

// TestAgentSessionDisablesInteractivePagers_REQ_AGT_001 verifies that an agent-owned PTY
// receives non-interactive pager defaults (preventing `git branch`, `git log`, `gh`, etc. from
// hanging in `less`), while user-owned panes keep the user's normal pager configuration.
func TestAgentSessionDisablesInteractivePagers_REQ_AGT_001(t *testing.T) {
	t.Parallel()

	svc := &Service{}
	agentEnv := svc.umbralEnv("ses_agent", domain.PaneLocation{}, true)
	for _, want := range []string{
		"UMBRAL_AGENT_SESSION=1",
		"PAGER=cat",
		"GIT_PAGER=cat",
		"GH_PAGER=cat",
		"GH_PROMPT_DISABLED=1",
		"MANPAGER=cat",
		"SYSTEMD_PAGER=cat",
		"AWS_PAGER=",
		"GIT_TERMINAL_PROMPT=0",
		"PIP_NO_INPUT=1",
		"LESS=-FRX",
	} {
		if !slices.Contains(agentEnv, want) {
			t.Errorf("agent umbralEnv missing %q (got %v)", want, agentEnv)
		}
	}

	userEnv := svc.umbralEnv("ses_user", domain.PaneLocation{}, false)
	for _, forbidden := range []string{"UMBRAL_AGENT_SESSION=1", "PAGER=cat", "GIT_PAGER=cat"} {
		if slices.Contains(userEnv, forbidden) {
			t.Errorf("user umbralEnv must not force %q (got %v)", forbidden, userEnv)
		}
	}
}
