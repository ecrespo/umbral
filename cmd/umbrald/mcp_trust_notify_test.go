package main

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/bus"
	mcpports "github.com/ecrespo/umbral/internal/mcp/ports"
	"github.com/ecrespo/umbral/internal/notify"
)

// TestAHeldMcpServerAlertsTheUser_REQ_SEC_006: a server whose tools are held — untrusted, or
// trusted with tools that changed since — reaches the user as a notification under
// `umbral:mcp` that names the server and says how to trust it (T-HRD-31).
func TestAHeldMcpServerAlertsTheUser_REQ_SEC_006(t *testing.T) {
	t.Parallel()
	sink, err := notify.New(notify.Config{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	client := &capturedNotices{}
	sink.SetDeliverer(client)
	events := bus.New()
	t.Cleanup(events.Close)
	sub := events.Subscribe(mcpports.KindTrustRequired)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		notifyMcpTrust(ctx, sub, sink, slog.New(slog.NewTextHandler(io.Discard, nil)))
		close(done)
	}()
	events.Publish(mcpports.TrustRequired{Name: "gitlab", Tools: 3})
	events.Publish(mcpports.TrustRequired{Name: "jira", Tools: 1, Changed: true})

	deadline := time.Now().Add(5 * time.Second)
	for {
		client.mu.Lock()
		n := len(client.seen)
		client.mu.Unlock()
		if n >= 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.seen) != 2 {
		t.Fatalf("notifications: %+v", client.seen)
	}
	first, second := client.seen[0], client.seen[1]
	if first.Source != "umbral:mcp" || !strings.Contains(first.Body, "gitlab") || !strings.Contains(first.Body, "umb mcp trust gitlab") {
		t.Errorf("an untrusted server's notification: %+v", first)
	}
	if second.Source != "umbral:mcp" || !strings.Contains(second.Body, "jira") || !strings.Contains(second.Body, "changed") {
		t.Errorf("a changed server's notification: %+v", second)
	}
}
