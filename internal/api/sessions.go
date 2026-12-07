package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
)

// Session is the wire shape of a session (API Spec §4).
type Session struct {
	ID              string  `json:"id"`
	Shell           string  `json:"shell"`
	CWD             string  `json:"cwd"`
	Cols            uint16  `json:"cols"`
	Rows            uint16  `json:"rows"`
	State           string  `json:"state"`
	Integration     string  `json:"integration"`
	InputOwner      string  `json:"input_owner"`
	OwnerThreadID   *string `json:"owner_thread_id"`
	ExecutionTarget string  `json:"execution_target,omitempty"`
	ExitCode        *int    `json:"exit_code"`
	CreatedAt       int64   `json:"created_at"`
	ExitedAt        *int64  `json:"exited_at"`
}

// toWireSession converts a domain session. Times become UTC epoch milliseconds and the
// optional fields become explicit nulls, both per Art. 6 and API Spec §4.
func toWireSession(s sessdomain.Session) Session {
	out := Session{
		ID: s.ID, Shell: s.Shell, CWD: s.CWD,
		Cols: s.Size.Cols, Rows: s.Size.Rows,
		State: string(s.State), Integration: string(s.Integration),
		InputOwner:      string(s.InputOwner),
		ExecutionTarget: s.EffectiveExecutionTarget(),
		ExitCode:        s.ExitCode,
		CreatedAt:       s.CreatedAt.UTC().UnixMilli(),
	}
	if s.OwnerThreadID != "" {
		owner := s.OwnerThreadID
		out.OwnerThreadID = &owner
	}
	if s.ExitedAt != nil {
		exited := s.ExitedAt.UTC().UnixMilli()
		out.ExitedAt = &exited
	}
	return out
}

type createSessionParams struct {
	Shell            string            `json:"shell" api:"optional"`
	CWD              string            `json:"cwd" api:"optional"`
	Env              map[string]string `json:"env" api:"optional"`
	Cols             uint16            `json:"cols"`
	Rows             uint16            `json:"rows"`
	ShellIntegration *bool             `json:"shell_integration"`
	ExecutionTarget  string            `json:"execution_target" api:"optional"`
}

func handleSessionCreate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Sessions == nil {
		return nil, fmt.Errorf("%w: session.create", ErrNotImplemented)
	}

	var params createSessionParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, ValidationError("session.create parameters are not an object")
		}
	}
	if err := secdomain.ValidateEnvAndCWD(params.Env, params.CWD); err != nil {
		return nil, ValidationError(err.Error(), ErrorField{Field: "env", Issue: issueUnsafe})
	}

	// shell_integration defaults to true (API Spec §5.3), which a bare bool cannot express.
	integration := true
	if params.ShellIntegration != nil {
		integration = *params.ShellIntegration
	}

	session, err := c.server.cfg.Sessions.Create(ctx, sessdomain.CreateParams{
		Shell: params.Shell, CWD: params.CWD, Env: params.Env,
		Size:             sessdomain.Size{Cols: params.Cols, Rows: params.Rows},
		ShellIntegration: integration,
		ExecutionTarget:  params.ExecutionTarget,
	})
	if err != nil {
		return nil, err
	}
	return toWireSession(session), nil
}

func handleSessionList(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	if c.server.cfg.Sessions == nil {
		return nil, fmt.Errorf("%w: session.list", ErrNotImplemented)
	}

	sessions, err := c.server.cfg.Sessions.List(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]Session, 0, len(sessions))
	for _, s := range sessions {
		items = append(items, toWireSession(s))
	}
	return sessionListResult{Items: items}, nil
}

type sessionInputParams struct {
	SessionID string `json:"session_id"`
	DataB64   string `json:"data_b64"`
}

func handleSessionInput(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Sessions == nil {
		return nil, fmt.Errorf("%w: session.input", ErrNotImplemented)
	}

	var params sessionInputParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("session.input parameters are not an object")
	}
	data, err := base64.StdEncoding.DecodeString(params.DataB64)
	if err != nil {
		return nil, ValidationError("data_b64 is not valid base64",
			ErrorField{Field: fieldDataB64, Issue: err.Error()})
	}

	// A client always types as the human. The agent writes through the tools module, not
	// through this socket, which is what makes the lock meaningful (DD-003).
	if err := c.server.cfg.Sessions.Input(ctx, params.SessionID, data, sessdomain.InputOwnerHuman); err != nil {
		return nil, err
	}
	return emptyResult{}, nil
}

type sessionResizeParams struct {
	SessionID string `json:"session_id"`
	Cols      uint16 `json:"cols"`
	Rows      uint16 `json:"rows"`
}

func handleSessionResize(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Sessions == nil {
		return nil, fmt.Errorf("%w: session.resize", ErrNotImplemented)
	}

	var params sessionResizeParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("session.resize parameters are not an object")
	}
	if err := c.server.cfg.Sessions.Resize(ctx, params.SessionID,
		sessdomain.Size{Cols: params.Cols, Rows: params.Rows}); err != nil {
		return nil, err
	}
	return emptyResult{}, nil
}

type sessionIDParams struct {
	SessionID string `json:"session_id"`
}

func handleSessionClose(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Sessions == nil {
		return nil, fmt.Errorf("%w: session.close", ErrNotImplemented)
	}

	var params sessionIDParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("session.close parameters are not an object")
	}
	if err := c.server.cfg.Sessions.Close(ctx, params.SessionID); err != nil {
		return nil, err
	}
	return emptyResult{}, nil
}

type sessionSubscribeParams struct {
	SessionID       string `json:"session_id"`
	ScrollbackLines *int   `json:"scrollback_lines"`
}

// handleSessionSubscribe sends the screen before the first live chunk (REQ-TERM-004).
//
// The order is the requirement. The subscription is registered *before* the snapshot is
// taken, so a chunk arriving between the two is queued rather than lost; the snapshot's
// sequence number then tells the subscription to discard anything it already contains.
// Registering afterwards would open a window in which output vanishes, and a terminal that
// silently loses a line is worse than one that repeats it.
func handleSessionSubscribe(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Sessions == nil {
		return nil, fmt.Errorf("%w: session.subscribe", ErrNotImplemented)
	}

	var params sessionSubscribeParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("session.subscribe parameters are not an object")
	}
	if params.ScrollbackLines != nil {
		if *params.ScrollbackLines < 0 || *params.ScrollbackLines > sessdomain.MaxScrollbackLines {
			return nil, ValidationError("scrollback_lines is out of range",
				ErrorField{Field: "scrollback_lines", Issue: "must be between 0 and 10000"})
		}
	}

	// Confirm the session exists before registering anything, so a typo does not leave a
	// live subscription to nothing.
	if _, err := c.server.cfg.Sessions.Get(ctx, params.SessionID); err != nil {
		return nil, err
	}

	// Subscribe before taking the snapshot, so output produced while it is being built is
	// queued instead of lost, then raise the floor to what the snapshot already shows. The
	// second step rebases the subscription rather than creating a new one: a replacement
	// would drop that queue and reopen the gap (REQ-TERM-004).
	c.subscribe(params.SessionID, 0)

	snapshot, err := c.server.cfg.Sessions.Snapshot(ctx, params.SessionID)
	if err != nil {
		c.unsubscribe(params.SessionID)
		return nil, err
	}
	c.rebaseSubscription(params.SessionID, snapshot.Seq)
	// Streaming starts only once this response is on the wire: §5.11 promises the client
	// its snapshot before any output, and the chunks queued above are already waiting.
	c.afterReply = append(c.afterReply, func() { c.releaseSubscription(params.SessionID) })

	data := snapshot.Data
	if !c.graphics {
		var f sessdomain.GraphicsFilter
		data = f.Filter(nil, data)
	}
	return sessionSubscribeResult{
		Snapshot: screenSnapshot{
			Format:  "vt",
			DataB64: base64.StdEncoding.EncodeToString(data),
			Cursor:  cursorPosition{X: snapshot.CursorX, Y: snapshot.CursorY},
		},
		Seq: snapshot.Seq,
	}, nil
}

func handleSessionUnsubscribe(_ context.Context, c *conn, raw json.RawMessage) (any, error) {
	var params sessionIDParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, ValidationError("session.unsubscribe parameters are not an object")
	}
	c.unsubscribe(params.SessionID)
	// Unsubscribing from something you were not subscribed to is not an error: the client
	// wanted no subscription, and it has none.
	return emptyResult{}, nil
}

// sessionDomainError maps the sessions module's sentinels onto the protocol codes of API
// Spec §3. It lives here because api is the only package allowed to know the wire format
// (Tech Design §5.4), and the sessions module must not import it.
func sessionDomainError(err error) (int, string, bool) {
	switch {
	case errors.Is(err, sessdomain.ErrNotFound):
		return codeNotFound, domainNotFound, true
	case errors.Is(err, sessdomain.ErrInputLocked):
		return codeInputLocked, domainInputLocked, true
	case errors.Is(err, sessdomain.ErrExited):
		return codeConflict, domainConflict, true
	case errors.Is(err, sessdomain.ErrValidation):
		return codeValidationError, domainValidationError, true
	default:
		return 0, "", false
	}
}
