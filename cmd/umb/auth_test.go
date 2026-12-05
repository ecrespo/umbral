package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/api"
)

func TestUmbAuthSetKeyReadsStdinAndNeverEchoes_REQ_CLI_010(t *testing.T) {
	seen := make(chan map[string]any, 4)
	socket := serveFakeDaemonWithParams(t, map[string]any{
		"auth.set_key": map[string]any{},
	}, seen)

	const secret = "sk-ant-never-echo-999999999"
	var stdout, stderr bytes.Buffer

	// Passing secret as a second positional argument must be refused.
	code := runIO([]string{"auth", "set-key", "anthropic", secret, "--socket", socket, "--no-autostart"},
		strings.NewReader(""), &stdout, &stderr)
	if code != exitFailure {
		t.Fatalf("positional secret exit = %d, want %d", code, exitFailure)
	}
	if strings.Contains(stdout.String()+stderr.String(), secret) {
		t.Fatal("error output echoed the secret")
	}

	// Passing via --stdin succeeds and never echoes the secret.
	stdout.Reset()
	stderr.Reset()
	code = runIO([]string{"auth", "set-key", "anthropic", "--stdin", "--socket", socket, "--no-autostart"},
		strings.NewReader(secret+"\n"), &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("set-key --stdin exit = %d, stderr=%s", code, stderr.String())
	}
	params := <-seen
	if params["provider_id"] != "anthropic" || params["secret"] != secret {
		t.Fatalf("daemon received %+v", params)
	}
	if strings.Contains(stdout.String()+stderr.String(), secret) {
		t.Fatal("stdout/stderr echoed the secret")
	}
}

func TestUmbAuthLoginPollsAndPrintsStatus_REQ_CLI_010(t *testing.T) {
	prev := oauthPollInterval
	oauthPollInterval = 10 * time.Millisecond
	t.Cleanup(func() { oauthPollInterval = prev })

	dir := socketDir(t)
	socket := filepath.Join(dir, "umbral.sock")
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("deadbeef"), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := listenFake(socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		polls := 0
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				rd := bufio.NewReader(conn)
				enc := json.NewEncoder(conn)
				for {
					line, err := rd.ReadBytes('\n')
					if err != nil {
						return
					}
					var req struct {
						ID     any    `json:"id"`
						Method string `json:"method"`
					}
					_ = json.Unmarshal(line, &req)
					var res any
					switch req.Method {
					case "system.hello":
						res = map[string]any{"daemon_version": "0.0.0-fake", "protocol_version": 1, "capabilities": []string{"auth"}}
					case "auth.oauth.start":
						res = map[string]any{
							"flow_id":          "oaf_1",
							"provider_id":      "gemini",
							"flow":             "device",
							"state":            "pending",
							"user_code":        "ABCD-5678",
							"verification_uri": "https://accounts.example/device",
						}
					case "auth.oauth.status":
						polls++
						state := "pending"
						if polls >= 2 {
							state = "completed"
						}
						res = map[string]any{
							"flow_id":     "oaf_1",
							"provider_id": "gemini",
							"flow":        "device",
							"state":       state,
						}
					}
					_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
				}
			}()
		}
	}()

	var stdout, stderr bytes.Buffer
	code := run([]string{"auth", "login", "gemini", "--no-browser", "--socket", socket, "--no-autostart"}, &stdout, &stderr)
	if code != exitOK {
		t.Fatalf("auth login exit = %d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "ABCD-5678") {
		t.Fatalf("stderr did not show device code: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "authenticated gemini via OAuth") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestUmbProviderModelAndConfigReload_REQ_CLI_010(t *testing.T) {
	socket := serveFakeDaemon(t, map[string]any{
		"auth.status": map[string]any{
			"providers": []map[string]any{
				{"provider_id": "grok", "type": "xai", "kind": "keyring", "authenticated": true},
			},
		},
		"provider.test": map[string]any{"provider_id": "grok", "ok": true, "models_count": 2, "latency_ms": 15},
		"model.list": map[string]any{
			"items": []map[string]any{
				{"id": "grok/grok-3", "provider": "grok", "local": false, "health": "ok", "caps": map[string]any{"context_window": 131072}},
			},
		},
		"model.route": map[string]any{
			"class":  "code",
			"policy": "local-first",
			"candidates": []map[string]any{
				{"model_id": "grok/grok-3", "rank": 1, "kept": true, "reason": "eligible"},
				{"model_id": "ollama/tiny", "rank": nil, "kept": false, "reason": "missing_tools"},
			},
		},
		"config.reload": map[string]any{
			"providers": []map[string]any{{"id": "grok", "type": "xai", "health": "ok"}},
		},
	})

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"provider", "list", "--socket", socket, "--no-autostart"}, "grok"},
		{[]string{"provider", "test", "grok", "--socket", socket, "--no-autostart"}, "2 models"},
		{[]string{"model", "list", "--socket", socket, "--no-autostart"}, "grok/grok-3"},
		{[]string{"model", "route", "code", "--socket", socket, "--no-autostart"}, "grok/grok-3"},
		{[]string{"model", "route", "code", "--socket", socket, "--no-autostart"}, "skipped: ollama/tiny (missing_tools)"},
		{[]string{"config", "reload", "--socket", socket, "--no-autostart"}, "1 providers"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(tc.args, &stdout, &stderr); code != exitOK {
			t.Fatalf("%v exit=%d stderr=%s", tc.args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), tc.want) {
			t.Errorf("%v stdout=%q, want substring %q", tc.args, stdout.String(), tc.want)
		}
	}
}

type stubAPIModels struct {
	items []api.Model
	route api.ModelRoute
}

func (s *stubAPIModels) List(_ context.Context, _ bool) ([]api.Model, error) { return s.items, nil }
func (s *stubAPIModels) Route(_ context.Context, _ api.ModelRouteParams) (api.ModelRoute, error) {
	return s.route, nil
}

// TestUmbModelListAndRouteAgainstRealAPIServer_REQ_CLI_010 exercises `umb model list` and
// `umb model route` against the real `internal/api` server so wire-field drift (e.g. `items`
// vs `models`, structured `RouteCandidate` objects) can never hide behind a fake daemon.
func TestUmbModelListAndRouteAgainstRealAPIServer_REQ_CLI_010(t *testing.T) {
	ctx := t.Context()
	rank1 := 1
	stub := &stubAPIModels{
		items: []api.Model{{
			ID:       "ollama/gpt-oss:20b",
			Provider: "ollama",
			Local:    true,
			Health:   "ok",
			Caps:     api.ModelCaps{Tools: true, ContextWindow: 131072},
		}},
		route: api.ModelRoute{
			Class:  "code",
			Policy: "local-first",
			Candidates: []api.RouteCandidate{
				{ModelID: "ollama/gpt-oss:20b", Rank: &rank1, Kept: true, Reason: "eligible", Provider: "ollama", Local: true, Health: "ok"},
				{ModelID: "openai/gpt-4o", Kept: false, Reason: "provider_down", Provider: "openai", Health: "down"},
			},
		},
	}

	dir := socketDir(t)
	sock := filepath.Join(dir, "umbral.sock")
	srv, err := api.Listen(ctx, api.Config{
		SocketPath:    sock,
		TokenPath:     filepath.Join(dir, "token"),
		DaemonVersion: "0.1.0-test",
		Models:        stub,
		ModelRoutes:   stub,
	})
	if err != nil {
		t.Fatal(err)
	}
	serveCtx, cancelServe := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(serveCtx)
	}()
	defer func() {
		cancelServe()
		<-done
	}()

	var stdout, stderr bytes.Buffer
	if code := run([]string{"model", "list", "--socket", sock, "--no-autostart"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("umb model list exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "ollama/gpt-oss:20b") || !strings.Contains(stdout.String(), "ctx=131072") {
		t.Fatalf("unexpected model list output: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"model", "route", "code", "--socket", sock, "--no-autostart"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("umb model route exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "candidates: ollama/gpt-oss:20b") ||
		!strings.Contains(stdout.String(), "skipped: openai/gpt-4o (provider_down)") {
		t.Fatalf("unexpected model route output: %q", stdout.String())
	}
}
