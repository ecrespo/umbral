package sshconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/ssh/domain"
)

func TestSSHConfigDiscoverParsesConcreteHostsOnly_REQ_RMT_004(t *testing.T) {
	t.Parallel()
	cfgPath := filepath.Join(t.TempDir(), "config")
	raw := `
Host *
  ServerAliveInterval 60

Host prod-api
  HostName 10.20.30.40
  User deploy
  Port 2222
  IdentityFile ~/.ssh/id_ed25519

Host staging-*
  HostName 10.20.30.99

Host db-primary
  HostName db.internal.example
  User postgres
`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	d := &Discoverer{Path: cfgPath}
	hosts, err := d.Discover()
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(hosts) != 2 {
		t.Fatalf("discovered %d hosts (%+v), want 2", len(hosts), hosts)
	}
	if hosts[0].Name != "db-primary" || hosts[0].Port != 22 || hosts[0].Source != domain.SourceSSHConfig {
		t.Fatalf("hosts[0] = %+v", hosts[0])
	}
	if hosts[1].Name != "prod-api" || hosts[1].Hostname != "10.20.30.40" || hosts[1].Port != 2222 || hosts[1].Username != "deploy" {
		t.Fatalf("hosts[1] = %+v", hosts[1])
	}
}
