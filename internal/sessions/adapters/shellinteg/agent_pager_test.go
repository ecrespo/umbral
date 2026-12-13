package shellinteg

import (
	"strings"
	"testing"

	"github.com/ecrespo/umbral/shell"
)

// TestShellScriptsDisablePagersInAgentSessions_REQ_AGT_001 ensures that zsh, bash, and fish
// bootstrap scripts re-export non-interactive pager variables after sourcing the user's rc file
// whenever UMBRAL_AGENT_SESSION is set.
func TestShellScriptsDisablePagersInAgentSessions_REQ_AGT_001(t *testing.T) {
	t.Parallel()

	for _, script := range []string{"zsh/.zshrc", "bash/umbral.bash", "fish/umbral.fish"} {
		raw, err := shell.FS.ReadFile(script)
		if err != nil {
			t.Fatalf("read %s: %v", script, err)
		}
		text := string(raw)
		if !strings.Contains(text, "UMBRAL_AGENT_SESSION") || !strings.Contains(text, "GIT_PAGER") || !strings.Contains(text, "PAGER") {
			t.Errorf("shell script %s must disable pagers when UMBRAL_AGENT_SESSION is set", script)
		}
	}
}
