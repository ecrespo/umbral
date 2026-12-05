package main

import (
	"sync/atomic"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/waits"
)

// liveGauges are the metrics read from modules built after the telemetry: the wait engine
// and the socket. Until each exists its gauge reads zero.
type liveGauges struct {
	waits  atomic.Pointer[waits.Service]
	server atomic.Pointer[api.Server]
}

func (g *liveGauges) waitsActive() int64 {
	if w := g.waits.Load(); w != nil {
		return w.Active()
	}
	return 0
}

func (g *liveGauges) framesRefused() (in, out uint64) {
	if s := g.server.Load(); s != nil {
		f := s.Frames()
		return uint64(max(f.RefusedIn, 0)), uint64(max(f.RefusedOut, 0))
	}
	return 0, 0
}
