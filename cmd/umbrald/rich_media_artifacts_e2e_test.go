package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents"
	"github.com/ecrespo/umbral/internal/agents/adapters/threadstore"
	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/client"
	"github.com/ecrespo/umbral/internal/context/adapters/local"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/obs"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
)

func TestRichMediaAndThreadArtifactsEndToEnd_REQ_AGT_020(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "work")
	outsideDir := filepath.Join(tmp, "outside")
	artBase := filepath.Join(tmp, "artifacts")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o700); err != nil {
		t.Fatal(err)
	}

	deckBytes := []byte("<!doctype html><html><body><h1>Product Launch Slides</h1></body></html>")
	deckPath := filepath.Join(workDir, "launch-slides.html")
	if err := os.WriteFile(deckPath, deckBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer func() { _ = db.Close() }()
	ts, err := threadstore.New(db)
	if err != nil {
		t.Fatalf("threadstore.New: %v", err)
	}

	eventBus := bus.New()
	metrics := obs.NewMetrics()
	telemetry, err := obs.NewTelemetry(ctx, obs.TelemetryConfig{Version: "test", Metrics: metrics})
	if err != nil {
		t.Fatalf("obs.NewTelemetry: %v", err)
	}
	defer func() { _ = telemetry.Shutdown(context.Background()) }()

	var rtRef atomic.Pointer[agents.Runtime]
	toolReg, err := registry.New(builtin.All(builtin.Config{
		Artifacts: runtimeArtifactPublisher{rt: &rtRef},
	})...)
	if err != nil {
		t.Fatalf("registry.New: %v", err)
	}

	models := &scriptedModelPort{
		scripts: [][]llmdomain.Event{
			// Step 1: attempt traversal escape (must fail), and publish valid presentation.
			{
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_bad", Name: "publish_artifact",
					Input: `{"path":"../outside/secret.txt","title":"Escape"}`,
				}},
				{Kind: llmdomain.EventToolCall, ToolCall: llmdomain.ToolCall{
					ID: "tc_good", Name: "publish_artifact",
					Input: `{"path":"launch-slides.html","title":"Product Launch Deck","kind":"presentation"}`,
				}},
				{Kind: llmdomain.EventDone, FinishReason: "tool_calls"},
			},
			// Step 2: conclude cleanly.
			{
				{Kind: llmdomain.EventTextDelta, Text: "Published your presentation deck."},
				{Kind: llmdomain.EventDone, FinishReason: "stop"},
			},
		},
	}

	rt, err := agents.New(ctx, agents.Config{
		Store:        ts,
		Models:       models,
		Tools:        toolReg,
		Bus:          eventBus,
		Context:      local.New(local.Config{}),
		NewID:        store.NewID,
		Metrics:      metrics,
		Tracer:       agentTracer{t: telemetry},
		IsRepo:       func(string) bool { return false },
		ArtifactsDir: artBase,
	})
	if err != nil {
		t.Fatalf("agents.New: %v", err)
	}
	rtRef.Store(rt)
	defer rt.Close()

	sockDir := filepath.Join(tmp, "run")
	if err := os.MkdirAll(sockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(sockDir, "umbral.sock")
	tokenPath := filepath.Join(sockDir, "token")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath: sockPath,
		TokenPath:  tokenPath,
		Bus:        eventBus,
		Threads:    rt,
	})
	if err != nil {
		t.Fatalf("api.Listen: %v", err)
	}
	go srv.Notify(ctx)
	go func() { _ = srv.Serve(ctx) }()
	defer func() { _ = srv.Close() }()

	c, err := client.Connect(ctx, client.Options{
		SocketPath:  sockPath,
		NoAutostart: true,
		ClientKind:  client.ClientKindDesktop,
	})
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	stream := client.NewUnboundedStream(c)
	defer func() { _ = stream.Close() }()

	// Listen for `thread.artifact_created` and `thread.turn_finished` notifications.
	artEvCh := make(chan json.RawMessage, 4)
	turnDoneCh := make(chan json.RawMessage, 4)
	go func() {
		for n := range stream.Notifications() {
			switch n.Method {
			case "thread.artifact_created":
				artEvCh <- n.Params
			case "thread.turn_finished":
				turnDoneCh <- n.Params
			}
		}
	}()

	wav := make([]byte, 44)
	copy(wav[0:4], "RIFF")
	copy(wav[8:12], "WAVE")
	copy(wav[12:16], "fmt ")

	mp4 := make([]byte, 24)
	mp4[3] = 20
	copy(mp4[4:8], "ftyp")
	copy(mp4[8:12], "isom")

	// 1. Unsupported model (anthropic) refuses audio attachment cleanly before calling model.
	var thAnthropic struct {
		ID string `json:"id"`
	}
	if err := stream.Call(ctx, "thread.create", map[string]any{"cwd": workDir, "model": "anthropic/claude-sonnet-4"}, &thAnthropic); err != nil {
		t.Fatalf("thread.create(anthropic): %v", err)
	}
	err = stream.Call(ctx, "thread.send", map[string]any{
		"thread_id": thAnthropic.ID,
		"text":      "Listen to this",
		"attachments": []map[string]any{
			{"kind": "audio", "ref": "voice.wav", "data_b64": base64.StdEncoding.EncodeToString(wav)},
		},
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "does not support audio") {
		t.Fatalf("expected unsupported audio error on anthropic, got %v", err)
	}

	// 2. Multimodal Gemini thread accepts audio + video, forwards MediaParts, publishes presentation artifact.
	var thGemini struct {
		ID string `json:"id"`
	}
	if err := stream.Call(ctx, "thread.create", map[string]any{"cwd": workDir, "model": "google/gemini-2.5-pro"}, &thGemini); err != nil {
		t.Fatalf("thread.create(gemini): %v", err)
	}
	var sendRes map[string]any
	if err := stream.Call(ctx, "thread.send", map[string]any{
		"thread_id": thGemini.ID,
		"text":      "Generate slides from this voice note and video",
		"attachments": []map[string]any{
			{"kind": "audio", "ref": "voice.wav", "data_b64": base64.StdEncoding.EncodeToString(wav)},
			{"kind": "video", "ref": "demo.mp4", "data_b64": base64.StdEncoding.EncodeToString(mp4)},
		},
	}, &sendRes); err != nil {
		t.Fatalf("thread.send(gemini): %v", err)
	}
	select {
	case <-turnDoneCh:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for thread.turn_finished")
	}

	// Verify model received both audio and video MediaParts.
	models.mu.Lock()
	if len(models.calls) < 1 {
		models.mu.Unlock()
		t.Fatal("expected at least 1 model call")
	}
	firstMsgs := models.calls[0].Request.Messages
	models.mu.Unlock()
	if len(firstMsgs) == 0 || len(firstMsgs[len(firstMsgs)-1].Media) != 2 {
		t.Fatalf("expected 2 MediaParts (audio+video) forwarded to model, got %+v", firstMsgs)
	}

	// Verify `thread.artifact_created` arrived over JSON-RPC.
	select {
	case rawEv := <-artEvCh:
		if !strings.Contains(string(rawEv), "Product Launch Deck") {
			t.Fatalf("unexpected thread.artifact_created payload: %s", string(rawEv))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for thread.artifact_created notification")
	}

	// Delete the original workspace file: immutable stored artifact copy must survive.
	if err := os.Remove(deckPath); err != nil {
		t.Fatal(err)
	}

	// 3. Both `thread.artifacts.list` and `thread.get` return ONLY the valid presentation (traversal rejected).
	var artList struct {
		Artifacts []struct {
			ID          string `json:"id"`
			Title       string `json:"title"`
			Kind        string `json:"kind"`
			StoragePath string `json:"storage_path"`
			Bytes       int64  `json:"bytes"`
		} `json:"artifacts"`
	}
	if err := stream.Call(ctx, "thread.artifacts.list", map[string]any{"thread_id": thGemini.ID}, &artList); err != nil {
		t.Fatalf("thread.artifacts.list: %v", err)
	}
	if len(artList.Artifacts) != 1 || artList.Artifacts[0].Title != "Product Launch Deck" || artList.Artifacts[0].Kind != "presentation" {
		t.Fatalf("thread.artifacts.list = %+v", artList.Artifacts)
	}
	storedPath := artList.Artifacts[0].StoragePath
	gotBytes, err := os.ReadFile(storedPath)
	if err != nil || !bytes.Equal(gotBytes, deckBytes) {
		t.Fatalf("stored artifact bytes mismatch: err=%v", err)
	}

	var thGet struct {
		Artifacts []map[string]any `json:"artifacts"`
	}
	if err := stream.Call(ctx, "thread.get", map[string]any{"thread_id": thGemini.ID}, &thGet); err != nil {
		t.Fatalf("thread.get: %v", err)
	}
	if len(thGet.Artifacts) != 1 {
		t.Fatalf("thread.get artifacts = %+v, want 1", thGet.Artifacts)
	}

	// 4. `thread.delete` cascades DB rows and deletes stored artifact file on disk.
	var delRes struct {
		Deleted bool `json:"deleted"`
	}
	if err := stream.Call(ctx, "thread.delete", map[string]any{"thread_id": thGemini.ID}, &delRes); err != nil || !delRes.Deleted {
		t.Fatalf("thread.delete = (%+v, %v)", delRes, err)
	}
	if _, err := os.Stat(storedPath); !os.IsNotExist(err) {
		t.Fatalf("expected stored artifact %q removed on thread.delete", storedPath)
	}
}
