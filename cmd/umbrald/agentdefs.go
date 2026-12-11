package main

import (
	"path/filepath"

	"github.com/ecrespo/umbral/internal/agentdefs"
	"github.com/ecrespo/umbral/internal/agentdefs/adapters/filestore"
	"github.com/ecrespo/umbral/internal/agentdefs/adapters/sqlstore"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/store"
)

// newAgentDefs builds the declarative multi-agent profile registry (DD-038, REQ-AGP-001..005).
func newAgentDefs(db *store.Store, eventBus *bus.Bus) (*agentdefs.Service, error) {
	var cfgDir string
	if sp, spErr := config.SettingsPath(); spErr == nil {
		cfgDir = filepath.Dir(sp)
	}
	return agentdefs.NewService(agentdefs.Config{
		Store:     sqlstore.New(db.DB()),
		Files:     filestore.New(),
		Bus:       eventBus,
		ConfigDir: cfgDir,
		NewID:     store.NewID,
	})
}
