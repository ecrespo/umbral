package main

import (
	"context"
	"flag"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/acpserver"
	acpdomain "github.com/ecrespo/umbral/internal/acpserver/domain"
	acpports "github.com/ecrespo/umbral/internal/acpserver/ports"
	"github.com/ecrespo/umbral/internal/client"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

type daemonACPBackend struct {
	c *client.Client
}

type acpCreateThreadReq struct {
	CWD      string `json:"cwd"`
	Mode     string `json:"mode"`
	Title    string `json:"title,omitempty"`
	Worktree bool   `json:"worktree,omitempty"`
}

type acpSendWaitReq struct {
	Until     []string `json:"until"`
	TimeoutMs int64    `json:"timeout_ms"`
}

type acpSendThreadReq struct {
	ThreadID string         `json:"thread_id"`
	Text     string         `json:"text"`
	Wait     acpSendWaitReq `json:"wait"`
}

type acpGetThreadReq struct {
	ThreadID        string `json:"thread_id"`
	IncludeMessages bool   `json:"include_messages"`
	Limit           int    `json:"limit"`
}

type acpCancelThreadReq struct {
	ThreadID string `json:"thread_id"`
}

func (b daemonACPBackend) NewSession(ctx context.Context, p acpports.NewSessionParams) (acpdomain.SessionInfo, error) {
	req := acpCreateThreadReq{
		CWD:      p.CWD,
		Mode:     p.Mode,
		Title:    p.Title,
		Worktree: p.Worktree,
	}
	var out struct {
		ID         string  `json:"id"`
		Mode       string  `json:"mode"`
		WorktreeID *string `json:"worktree_id"`
	}
	if err := b.c.Call(ctx, "thread.create", req, &out); err != nil {
		return acpdomain.SessionInfo{}, err
	}
	wt := ""
	if out.WorktreeID != nil {
		wt = *out.WorktreeID
	}
	return acpdomain.SessionInfo{
		SessionID:  out.ID,
		ThreadID:   out.ID,
		Mode:       out.Mode,
		WorktreeID: wt,
	}, nil
}

func (b daemonACPBackend) Prompt(ctx context.Context, sessionID, text string, onUpdate func(acpdomain.PromptUpdate)) (acpdomain.PromptResult, error) {
	var sent struct {
		TurnID     string `json:"turn_id"`
		FinalState string `json:"final_state"`
	}
	const (
		stateBlocked = "blocked"
		stateStopped = "stopped"
	)
	err := b.c.Call(ctx, "thread.send", acpSendThreadReq{
		ThreadID: sessionID,
		Text:     text,
		Wait: acpSendWaitReq{
			Until:     []string{"idle", "done", stateBlocked, stateStopped},
			TimeoutMs: (10 * time.Minute).Milliseconds(),
		},
	}, &sent)
	if err != nil {
		return acpdomain.PromptResult{}, err
	}

	var th struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
		Plan []struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"plan"`
	}
	_ = b.c.Call(ctx, "thread.get", acpGetThreadReq{
		ThreadID:        sessionID,
		IncludeMessages: true,
		Limit:           100,
	}, &th)

	var answer string
	for i := len(th.Messages) - 1; i >= 0; i-- {
		if th.Messages[i].Role == "assistant" {
			answer = th.Messages[i].Content
			break
		}
	}
	plan := make([]acpdomain.PlanItem, 0, len(th.Plan))
	for _, s := range th.Plan {
		plan = append(plan, acpdomain.PlanItem{ID: s.ID, Title: s.Title, Status: s.Status})
	}
	if onUpdate != nil {
		if len(plan) > 0 {
			onUpdate(acpdomain.PromptUpdate{SessionID: sessionID, Kind: "plan", Plan: plan})
		}
		if answer != "" {
			onUpdate(acpdomain.PromptUpdate{SessionID: sessionID, Kind: "agent_message_chunk", Text: answer})
		}
	}
	stop := "end_turn"
	switch sent.FinalState {
	case stateStopped:
		stop = "cancelled"
	case stateBlocked:
		stop = "awaiting_approval"
	}
	return acpdomain.PromptResult{
		StopReason: stop,
		Output:     answer,
		Plan:       plan,
	}, nil
}

func (b daemonACPBackend) Cancel(ctx context.Context, sessionID string) error {
	return b.c.Call(ctx, "thread.cancel", acpCancelThreadReq{ThreadID: sessionID}, nil)
}

const acpUsage = "umb acp: serve [--http 127.0.0.1:PORT] [--token-env VAR]"

func cmdACP(ctx context.Context, args []string, stdin io.Reader, stdout, stderr *printer) int {
	if len(args) == 0 || args[0] != "serve" {
		stderr.println(acpUsage)
		return exitFailure
	}
	fs := flag.NewFlagSet("umb acp serve", flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	httpAddr := fs.String("http", "", "opt-in Streamable HTTP loopback bind address (e.g. 127.0.0.1:7342); default is stdio")
	tokenEnv := fs.String("token-env", "", "optional environment variable holding the HTTP Bearer token (generated randomly if omitted)")
	if _, _, err := parseInterleaved(fs, args[1:]); err != nil {
		return exitFailure
	}

	addr := strings.TrimSpace(*httpAddr)
	if addr != "" {
		if err := acpdomain.ValidateLoopbackAddr(addr); err != nil {
			stderr.printf("umb acp serve: %v\n", err)
			return exitFailure
		}
	}

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	srv, err := acpserver.NewServer(acpserver.Config{
		Backend:      daemonACPBackend{c: c},
		Redact:       func(s string) string { return secdomain.Redact(s).Text },
		AgentVersion: buildVersion(),
	})
	if err != nil {
		stderr.printf("umb acp serve: %v\n", err)
		return exitFailure
	}

	if addr != "" {
		tok := ""
		if envName := strings.TrimSpace(*tokenEnv); envName != "" {
			tok = strings.TrimSpace(os.Getenv(envName))
		}
		if tok == "" {
			var genErr error
			tok, genErr = acpdomain.GenerateBearerToken()
			if genErr != nil {
				stderr.printf("umb acp serve: %v\n", genErr)
				return exitFailure
			}
		}
		err := srv.ServeHTTP(ctx, addr, tok, func(bound string) {
			stderr.printf("umbral acp server listening on http://%s/acp (Authorization: Bearer %s)\n", bound, tok)
		})
		if err != nil {
			stderr.printf("umb acp serve: %v\n", err)
			return exitFailure
		}
		return exitOK
	}

	if err := srv.ServeStdio(ctx, stdin, stdout.w); err != nil {
		stderr.printf("umb acp serve: %v\n", err)
		return exitFailure
	}
	return exitOK
}
