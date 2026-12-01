package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/ecrespo/umbral/internal/bus"
	intports "github.com/ecrespo/umbral/internal/integrations/ports"
	mcpports "github.com/ecrespo/umbral/internal/mcp/ports"
	ntfdomain "github.com/ecrespo/umbral/internal/notify/domain"
	ntfports "github.com/ecrespo/umbral/internal/notify/ports"
	secports "github.com/ecrespo/umbral/internal/security/ports"
)

// blockedNotifier turns an external `blocked` into a user notification (delta
// `2026-10-integration-surface`, decision 15). It is the composition root's adapter between
// two modules that may not import each other: integrations names what happened, notify
// normalizes and rate-limits it under the reporter's own source (REQ-NTF-002).
type blockedNotifier struct {
	sink   ntfports.Notifier
	logger *slog.Logger
}

func (b blockedNotifier) NotifyBlocked(ctx context.Context, n intports.BlockedNotice) {
	who := n.Agent
	if who == "" {
		who = n.Source
	}
	body := n.Message
	if body == "" {
		body = "pane " + n.PaneID + " is waiting for you"
	}
	res, err := b.sink.Show(ctx, ntfdomain.Request{
		Title: who + " needs you", Body: body, Source: n.Source, Sound: ntfdomain.SoundRequest,
	})
	if err != nil {
		b.logger.WarnContext(ctx, "a blocked pane could not be notified", slog.Any("error", err))
		return
	}
	b.logger.DebugContext(ctx, "blocked pane notified",
		slog.String("pane_id", n.PaneID), slog.String("reason", string(res.Reason)))
}

// ownNotifier is the sink as the daemon's own components reach it.
type ownNotifier interface {
	ShowOwn(ctx context.Context, req ntfdomain.Request) (ntfdomain.Result, error)
}

// notifyRuleRejections turns each `rules.update_rejected` into a user notification under the
// daemon's `umbral:rules` source (REQ-SEC-013's "notify the user"; delta
// `2026-10-signed-rule-bundles`). The subscription is taken before the rule manager starts, so
// a rejection at the first check is not lost while the sink is being built.
func notifyRuleRejections(ctx context.Context, sub *bus.Subscription, sink ownNotifier, logger *slog.Logger) {
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-sub.C():
			e, ok := ev.(secports.RuleUpdateRejected)
			if !ok {
				continue
			}
			res, err := sink.ShowOwn(ctx, ntfdomain.Request{
				Title:  "Rule update rejected",
				Body:   fmt.Sprintf("A signed rule bundle was discarded (%s); the rules in force stay. See umb rules status.", e.Reason),
				Source: "umbral:rules", Sound: ntfdomain.SoundRequest,
			})
			if err != nil {
				logger.WarnContext(ctx, "a rule rejection could not be notified", slog.Any("error", err))
				continue
			}
			logger.DebugContext(ctx, "rule rejection notified", slog.String("reason", string(res.Reason)))
		}
	}
}

// notifyMcpTrust turns each `mcp.trust_required` into a user notification under `umbral:mcp`:
// a connected server's tools are held until the user has seen them and trusted it (T-HRD-31,
// REQ-SEC-006). The server's name is checked by mcp.server.add, a-z and 0-9 only.
func notifyMcpTrust(ctx context.Context, sub *bus.Subscription, sink ownNotifier, logger *slog.Logger) {
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-sub.C():
			e, ok := ev.(mcpports.TrustRequired)
			if !ok {
				continue
			}
			title, body := "MCP server not trusted",
				fmt.Sprintf("%s offers %d tools, held until you look at them and trust it: umb mcp trust %s", e.Name, e.Tools, e.Name)
			if e.Changed {
				title, body = "MCP server tools changed",
					fmt.Sprintf("The tools of %s changed since you trusted it; it is untrusted again and its %d tools are held: umb mcp trust %s", e.Name, e.Tools, e.Name)
			}
			res, err := sink.ShowOwn(ctx, ntfdomain.Request{Title: title, Body: body, Source: "umbral:mcp", Sound: ntfdomain.SoundRequest})
			if err != nil {
				logger.WarnContext(ctx, "a held MCP server could not be notified", slog.Any("error", err))
				continue
			}
			logger.DebugContext(ctx, "held MCP server notified", slog.String("server", e.Name), slog.String("reason", string(res.Reason)))
		}
	}
}
