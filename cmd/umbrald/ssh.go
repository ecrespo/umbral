package main

import (
	"github.com/ecrespo/umbral/internal/bus"
	llmports "github.com/ecrespo/umbral/internal/llmgw/ports"
	secports "github.com/ecrespo/umbral/internal/security/ports"
	sshsvc "github.com/ecrespo/umbral/internal/ssh"
	"github.com/ecrespo/umbral/internal/ssh/adapters/sshclient"
	"github.com/ecrespo/umbral/internal/ssh/adapters/sshconfig"
	"github.com/ecrespo/umbral/internal/ssh/adapters/sshstore"
	"github.com/ecrespo/umbral/internal/store"
)

func newSSHService(
	db *store.Store,
	b *bus.Bus,
	kr secports.Keyring,
	egress llmports.EgressLog,
) (*sshsvc.Service, error) {
	return sshsvc.New(sshsvc.Config{
		Store:     sshstore.New(db),
		Discover:  sshconfig.Default(),
		Client:    sshclient.New(sshclient.Config{Keyring: kr}),
		Bus:       b,
		EgressLog: egress,
		NewID:     store.NewID,
	})
}
