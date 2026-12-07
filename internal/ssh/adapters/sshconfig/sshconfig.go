// Package sshconfig discovers SSH host aliases read-only from ~/.ssh/config (REQ-RMT-004).
package sshconfig

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/kevinburke/ssh_config"

	"github.com/ecrespo/umbral/internal/ssh/domain"
	"github.com/ecrespo/umbral/internal/ssh/ports"
)

// Discoverer parses an OpenSSH client configuration file in read-only mode.
type Discoverer struct {
	Path string
}

var _ ports.ConfigDiscoverer = (*Discoverer)(nil)

// Default returns a Discoverer pointing at the user's ~/.ssh/config.
func Default() *Discoverer {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return &Discoverer{}
	}
	return &Discoverer{Path: filepath.Join(home, ".ssh", "config")}
}

// Discover reads the configured SSH config file and returns valid concrete host entries.
// Wildcard patterns (*, ?, !) and invalid entries are skipped without error, and a missing
// file returns an empty slice.
func (d *Discoverer) Discover() ([]domain.Host, error) {
	if d == nil || strings.TrimSpace(d.Path) == "" {
		return nil, nil
	}
	f, err := os.Open(d.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()

	cfg, err := ssh_config.Decode(f)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	var out []domain.Host
	for _, host := range cfg.Hosts {
		for _, pat := range host.Patterns {
			alias := strings.TrimSpace(pat.String())
			if alias == "" || strings.ContainsAny(alias, "*?!") {
				continue
			}
			normName := strings.ToLower(alias)
			if seen[normName] {
				continue
			}
			hostname, _ := cfg.Get(alias, "HostName")
			hostname = strings.TrimSpace(hostname)
			if hostname == "" {
				hostname = alias
			}
			port := 22
			if ps, _ := cfg.Get(alias, "Port"); strings.TrimSpace(ps) != "" {
				if p, convErr := strconv.Atoi(strings.TrimSpace(ps)); convErr == nil && p >= 1 && p <= 65535 {
					port = p
				}
			}
			user, _ := cfg.Get(alias, "User")
			identity, _ := cfg.Get(alias, "IdentityFile")
			validated, err := domain.ValidateAdd(domain.AddParams{
				Name:         normName,
				Hostname:     hostname,
				Port:         port,
				Username:     strings.TrimSpace(user),
				IdentityFile: strings.TrimSpace(identity),
				Mode:         domain.ModeDirect,
			})
			if err != nil {
				continue
			}
			seen[validated.Name] = true
			out = append(out, domain.Host{
				Name:         validated.Name,
				Hostname:     validated.Hostname,
				Port:         validated.Port,
				Username:     validated.Username,
				IdentityFile: validated.IdentityFile,
				Mode:         validated.Mode,
				Source:       domain.SourceSSHConfig,
				State:        domain.StateUnknown,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
