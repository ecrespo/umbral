// Package recordings implements synchronized terminal (asciicast v2) and agent
// session recording with sliding-window secret redaction and open-format exports
// (DD-031, REQ-REC-001..005).
package recordings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	agentports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/recordings/domain"
	"github.com/ecrespo/umbral/internal/recordings/ports"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
)

// Config configures a recordings Service.
type Config struct {
	Store    ports.Store
	Bus      *bus.Bus
	Dir      string
	Redact   domain.RedactFunc
	MaxBytes int64
	NewID    func() string
	Now      func() time.Time
	Logger   *slog.Logger
}

type liveRecording struct {
	rec       domain.Recording
	castFile  *os.File
	agentFile *os.File
	redactor  *domain.StreamRedactor
	pausedAt  int64
	pausedMS  int64
}

// Service implements ports.Service and captures live bus events into 0600 files.
type Service struct {
	cfg Config

	mu     sync.Mutex
	active map[string]*liveRecording

	sub  *bus.Subscription
	done chan struct{}
}

var _ ports.Service = (*Service)(nil)

// New creates a recordings Service and ensures its storage directory exists with mode 0700.
func New(cfg Config) (*Service, error) {
	switch {
	case cfg.Store == nil:
		return nil, errors.New("recordings: store is required")
	case cfg.Dir == "":
		return nil, errors.New("recordings: directory is required")
	case cfg.NewID == nil:
		return nil, errors.New("recordings: id generator is required")
	}
	if cfg.Redact == nil {
		cfg.Redact = domain.DefaultRedactFunc
	}
	if cfg.MaxBytes <= 0 {
		cfg.MaxBytes = domain.DefaultMaxBytes
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if err := os.MkdirAll(cfg.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("recordings: create %s: %w", cfg.Dir, err)
	}
	if err := os.Chmod(cfg.Dir, 0o700); err != nil { // #nosec G302 -- owner-only recordings directory
		return nil, fmt.Errorf("recordings: chmod %s: %w", cfg.Dir, err)
	}
	return &Service{
		cfg:    cfg,
		active: make(map[string]*liveRecording),
	}, nil
}

// Recover finalizes any recordings left active/paused by a previous daemon crash (REQ-REC-005).
func (s *Service) Recover(ctx context.Context) error {
	n, err := s.cfg.Store.FinalizeOrphans(ctx, s.cfg.Now().UnixMilli())
	if err != nil {
		return err
	}
	if n > 0 {
		s.cfg.Logger.InfoContext(ctx, "finalized orphaned recordings after daemon restart", slog.Int("count", n))
	}
	return nil
}

// StartLoop subscribes to the event bus and captures events asynchronously without blocking PTY I/O.
func (s *Service) StartLoop(ctx context.Context) {
	if s.cfg.Bus == nil {
		return
	}
	sub := s.cfg.Bus.SubscribeBuffered(1024,
		sessports.KindSessionOutput,
		sessports.KindSessionResized,
		sessports.KindSessionExited,
		sessports.KindBlockStarted,
		sessports.KindBlockClosed,
		agentports.KindThreadDelta,
		agentports.KindThreadToolCall,
		agentports.KindApprovalRequested,
		agentports.KindThreadTurnFinished,
		agentports.KindThreadPlanUpdated,
		agentports.KindContextCompacted,
	)
	done := make(chan struct{})
	s.mu.Lock()
	s.sub = sub
	s.done = done
	s.mu.Unlock()

	go func() {
		defer close(done)
		defer sub.Close()
		shutdownCtx := context.WithoutCancel(ctx)
		for {
			select {
			case <-ctx.Done():
				s.stopAll(shutdownCtx)
				return
			case ev, ok := <-sub.C():
				if !ok {
					s.stopAll(shutdownCtx)
					return
				}
				s.handleEvent(ctx, ev)
			}
		}
	}()
}

// Close stops all active recordings and waits for the background bus consumer to exit.
func (s *Service) Close(ctx context.Context) {
	s.mu.Lock()
	sub := s.sub
	done := s.done
	s.mu.Unlock()
	if sub != nil {
		sub.Close()
	}
	if done != nil {
		<-done
	} else {
		s.stopAll(context.WithoutCancel(ctx))
	}
}

// Start creates and activates a new session recording (REQ-REC-001).
func (s *Service) Start(ctx context.Context, params domain.StartParams) (domain.Recording, error) {
	p, err := params.Normalize()
	if err != nil {
		return domain.Recording{}, err
	}
	now := s.cfg.Now().UnixMilli()
	id := s.cfg.NewID()
	rec := domain.Recording{
		ID:           id,
		Kind:         p.Kind,
		SessionID:    p.SessionID,
		ThreadID:     p.ThreadID,
		WorkspaceID:  p.WorkspaceID,
		Title:        p.Title,
		State:        domain.StateRecording,
		Cols:         p.Cols,
		Rows:         p.Rows,
		CaptureInput: p.CaptureInput,
		StartedAt:    now,
	}

	live := &liveRecording{
		rec:      rec,
		redactor: domain.NewStreamRedactor(s.cfg.Redact, domain.DefaultOverlapBytes),
	}

	cleanupFiles := func() {
		if live.castFile != nil {
			_ = live.castFile.Close()
			_ = os.Remove(rec.CastPath)
		}
		if live.agentFile != nil {
			_ = live.agentFile.Close()
			_ = os.Remove(rec.AgentPath)
		}
	}

	if p.Kind == domain.KindTerminal || p.Kind == domain.KindCombined {
		castPath := filepath.Join(s.cfg.Dir, id+".cast")
		f, openErr := os.OpenFile(castPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- daemon-generated ULID under 0700 dir
		if openErr != nil {
			return domain.Recording{}, fmt.Errorf("recordings: open cast file: %w", openErr)
		}
		hdr, encErr := domain.EncodeCastHeader(p.Cols, p.Rows, now, p.Title)
		if encErr != nil {
			_ = f.Close()
			_ = os.Remove(castPath)
			return domain.Recording{}, encErr
		}
		if _, werr := f.Write(hdr); werr != nil {
			_ = f.Close()
			_ = os.Remove(castPath)
			return domain.Recording{}, fmt.Errorf("recordings: write cast header: %w", werr)
		}
		rec.CastPath = castPath
		rec.BytesWritten += int64(len(hdr))
		live.castFile = f
	}
	if p.Kind == domain.KindAgent || p.Kind == domain.KindCombined {
		agentPath := filepath.Join(s.cfg.Dir, id+".agent.jsonl")
		f, openErr := os.OpenFile(agentPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- daemon-generated ULID under 0700 dir
		if openErr != nil {
			cleanupFiles()
			return domain.Recording{}, fmt.Errorf("recordings: open agent file: %w", openErr)
		}
		rec.AgentPath = agentPath
		live.agentFile = f
	}
	live.rec = rec

	if err := s.cfg.Store.Insert(ctx, rec); err != nil {
		cleanupFiles()
		return domain.Recording{}, err
	}

	s.mu.Lock()
	s.active[id] = live
	s.mu.Unlock()

	s.publish(rec, false)
	return rec, nil
}

// Pause suspends event capture for an active recording.
func (s *Service) Pause(ctx context.Context, id string) (domain.Recording, error) {
	s.mu.Lock()
	live, ok := s.active[id]
	if !ok {
		s.mu.Unlock()
		rec, err := s.cfg.Store.Get(ctx, id)
		if err != nil {
			return domain.Recording{}, err
		}
		return domain.Recording{}, fmt.Errorf("%w: recording %s is %s", domain.ErrConflict, id, rec.State)
	}
	if live.rec.State == domain.StatePaused {
		rec := live.rec
		s.mu.Unlock()
		return rec, nil
	}
	now := s.cfg.Now().UnixMilli()
	s.flushTerminalLocked(live, now)
	live.rec.State = domain.StatePaused
	live.pausedAt = now
	live.rec.DurationMS = s.elapsedMSLocked(live, now)
	rec := live.rec
	s.mu.Unlock()

	if err := s.cfg.Store.Update(ctx, rec); err != nil {
		return domain.Recording{}, err
	}
	s.publish(rec, false)
	return rec, nil
}

// Resume restarts event capture for a paused recording.
func (s *Service) Resume(ctx context.Context, id string) (domain.Recording, error) {
	s.mu.Lock()
	live, ok := s.active[id]
	if !ok {
		s.mu.Unlock()
		rec, err := s.cfg.Store.Get(ctx, id)
		if err != nil {
			return domain.Recording{}, err
		}
		return domain.Recording{}, fmt.Errorf("%w: recording %s is %s", domain.ErrConflict, id, rec.State)
	}
	if live.rec.State == domain.StateRecording {
		rec := live.rec
		s.mu.Unlock()
		return rec, nil
	}
	now := s.cfg.Now().UnixMilli()
	if live.pausedAt > 0 && now > live.pausedAt {
		live.pausedMS += now - live.pausedAt
	}
	live.pausedAt = 0
	live.rec.State = domain.StateRecording
	rec := live.rec
	s.mu.Unlock()

	if err := s.cfg.Store.Update(ctx, rec); err != nil {
		return domain.Recording{}, err
	}
	s.publish(rec, false)
	return rec, nil
}

// Stop flushes buffered output, closes files, and persists final recording metadata.
func (s *Service) Stop(ctx context.Context, id string) (domain.Recording, error) {
	s.mu.Lock()
	live, ok := s.active[id]
	if !ok {
		s.mu.Unlock()
		rec, err := s.cfg.Store.Get(ctx, id)
		if err != nil {
			return domain.Recording{}, err
		}
		return rec, nil
	}
	delete(s.active, id)
	rec := s.finalizeLiveLocked(live, s.cfg.Now().UnixMilli())
	s.mu.Unlock()

	if err := s.cfg.Store.Update(ctx, rec); err != nil {
		return domain.Recording{}, err
	}
	s.publish(rec, false)
	return rec, nil
}

// List returns recordings matching filter f.
func (s *Service) List(ctx context.Context, f domain.ListFilter) ([]domain.Recording, error) {
	items, err := s.cfg.Store.List(ctx, f)
	if err != nil {
		return nil, err
	}
	now := s.cfg.Now().UnixMilli()
	s.mu.Lock()
	for i := range items {
		if live, ok := s.active[items[i].ID]; ok {
			cp := live.rec
			cp.DurationMS = s.elapsedMSLocked(live, now)
			items[i] = cp
		}
	}
	s.mu.Unlock()
	return items, nil
}

// Get returns one recording by ID with live counters when active.
func (s *Service) Get(ctx context.Context, id string) (domain.Recording, error) {
	s.mu.Lock()
	if live, ok := s.active[id]; ok {
		cp := live.rec
		cp.DurationMS = s.elapsedMSLocked(live, s.cfg.Now().UnixMilli())
		s.mu.Unlock()
		return cp, nil
	}
	s.mu.Unlock()
	return s.cfg.Store.Get(ctx, id)
}

// Delete stops an active recording (if running), deletes its SQLite row, and removes its files.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	if live, ok := s.active[id]; ok {
		delete(s.active, id)
		_ = s.finalizeLiveLocked(live, s.cfg.Now().UnixMilli())
	}
	s.mu.Unlock()

	rec, err := s.cfg.Store.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.cfg.Store.Delete(ctx, id); err != nil {
		return err
	}
	if rec.CastPath != "" {
		_ = os.Remove(rec.CastPath)
	}
	if rec.AgentPath != "" {
		_ = os.Remove(rec.AgentPath)
	}
	s.publish(rec, true)
	return nil
}

// Export builds a redacted open-format export (`cast`, `markdown`, `jsonl`, or `.tar.gz` `bundle`)
// and optionally writes it atomically to output_path (REQ-REC-003).
func (s *Service) Export(ctx context.Context, p domain.ExportParams) (domain.ExportResult, error) {
	if err := p.Validate(); err != nil {
		return domain.ExportResult{}, err
	}
	// Flush active buffers before reading so exports of active recordings stay coherent.
	s.mu.Lock()
	if live, ok := s.active[p.RecordingID]; ok {
		now := s.cfg.Now().UnixMilli()
		s.flushTerminalLocked(live, now)
		if live.castFile != nil {
			_ = live.castFile.Sync()
		}
		if live.agentFile != nil {
			_ = live.agentFile.Sync()
		}
	}
	s.mu.Unlock()

	rec, err := s.Get(ctx, p.RecordingID)
	if err != nil {
		return domain.ExportResult{}, err
	}

	var castBytes, agentBytes []byte
	if rec.CastPath != "" {
		raw, readErr := os.ReadFile(rec.CastPath) // #nosec G304 -- daemon-managed recording file
		if readErr == nil {
			scrubbed, _ := s.cfg.Redact(string(raw))
			castBytes = []byte(scrubbed)
		}
	}
	if rec.AgentPath != "" {
		raw, readErr := os.ReadFile(rec.AgentPath) // #nosec G304 -- daemon-managed recording file
		if readErr == nil {
			scrubbed, _ := s.cfg.Redact(string(raw))
			agentBytes = []byte(scrubbed)
		}
	}

	var payload []byte
	var isBinary bool
	switch p.Format {
	case domain.FormatCast:
		if len(castBytes) == 0 {
			return domain.ExportResult{}, fmt.Errorf("%w: recording %s has no terminal stream", domain.ErrValidation, rec.ID)
		}
		payload = castBytes
	case domain.FormatJSONL:
		if len(agentBytes) == 0 {
			return domain.ExportResult{}, fmt.Errorf("%w: recording %s has no agent stream", domain.ErrValidation, rec.ID)
		}
		payload = agentBytes
	case domain.FormatMarkdown:
		events := domain.ParseAgentEvents(agentBytes)
		md := domain.RenderMarkdown(rec, events, castBytes)
		scrubbed, _ := s.cfg.Redact(md)
		payload = []byte(scrubbed)
	case domain.FormatBundle:
		events := domain.ParseAgentEvents(agentBytes)
		md := domain.RenderMarkdown(rec, events, castBytes)
		scrubbedMD, _ := s.cfg.Redact(md)
		bundleBytes, _, bErr := domain.BuildBundleTarGz(rec, castBytes, agentBytes, []byte(scrubbedMD))
		if bErr != nil {
			return domain.ExportResult{}, bErr
		}
		payload = bundleBytes
		isBinary = true
	}

	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	res := domain.ExportResult{
		RecordingID: rec.ID,
		Format:      p.Format,
		Bytes:       int64(len(payload)),
		SHA256:      digest,
	}
	if outPath := strings.TrimSpace(p.OutputPath); outPath != "" {
		absOut, absErr := filepath.Abs(outPath)
		if absErr != nil {
			return domain.ExportResult{}, fmt.Errorf("%w: invalid output_path: %w", domain.ErrValidation, absErr)
		}
		if mkErr := os.MkdirAll(filepath.Dir(absOut), 0o750); mkErr != nil { // #nosec G301 G703 -- user-selected export directory
			return domain.ExportResult{}, fmt.Errorf("recordings: create export dir: %w", mkErr)
		}
		if wErr := os.WriteFile(absOut, payload, 0o600); wErr != nil { // #nosec G306 G703 -- user-selected export path, mode 0600
			return domain.ExportResult{}, fmt.Errorf("recordings: write export %s: %w", absOut, wErr)
		}
		res.OutputPath = absOut
		return res, nil
	}
	if isBinary {
		return domain.ExportResult{}, fmt.Errorf("%w: output_path is required for binary bundle export", domain.ErrValidation)
	}
	res.Content = string(payload)
	return res, nil
}

func (s *Service) handleEvent(ctx context.Context, ev bus.Event) {
	now := s.cfg.Now().UnixMilli()
	var autoStopped []domain.Recording

	s.mu.Lock()
	for id, live := range s.active {
		if live.rec.State != domain.StateRecording {
			continue
		}
		var shouldAutoStop bool
		switch e := ev.(type) {
		case sessports.SessionOutput:
			if live.castFile != nil && live.rec.SessionID == e.SessionID && len(e.Data) > 0 {
				s.writeTerminalChunkLocked(live, now, string(e.Data))
			}
		case sessports.SessionResized:
			if live.castFile != nil && live.rec.SessionID == e.SessionID {
				live.rec.Cols = int(e.Size.Cols)
				live.rec.Rows = int(e.Size.Rows)
				s.writeCastEventLocked(live, now, "r", fmt.Sprintf("%dx%d", e.Size.Cols, e.Size.Rows))
			}
		case sessports.SessionExited:
			if live.rec.SessionID == e.SessionID && live.rec.SessionID != "" {
				s.writeCastMarkerLocked(live, now, "session exited")
				if live.agentFile != nil {
					s.writeAgentEventLocked(live, now, domain.AgentEvent{
						Type:      "session.exited",
						SessionID: e.SessionID,
						Summary:   "terminal session exited",
					})
				}
				if live.rec.Kind == domain.KindTerminal {
					shouldAutoStop = true
				}
			}
		case sessports.BlockStarted:
			if live.rec.SessionID != "" && e.Block.SessionID == live.rec.SessionID {
				cmd, cnt := s.cfg.Redact(e.Block.Command)
				live.rec.RedactionCount += int64(cnt)
				s.writeCastMarkerLocked(live, now, "cmd: "+cmd)
				if live.agentFile != nil {
					s.writeAgentEventLocked(live, now, domain.AgentEvent{
						Type:      "block.started",
						SessionID: e.Block.SessionID,
						ThreadID:  e.Block.ThreadID,
						Summary:   cmd,
					})
				}
			}
		case sessports.BlockClosed:
			if live.rec.SessionID != "" && e.Block.SessionID == live.rec.SessionID {
				cmd, cnt := s.cfg.Redact(e.Block.Command)
				live.rec.RedactionCount += int64(cnt)
				if live.agentFile != nil {
					attrs := map[string]any{"block_id": e.Block.ID, "state": string(e.Block.State)}
					if e.Block.ExitCode != nil {
						attrs["exit_code"] = *e.Block.ExitCode
					}
					s.writeAgentEventLocked(live, now, domain.AgentEvent{
						Type:       "block.closed",
						SessionID:  e.Block.SessionID,
						ThreadID:   e.Block.ThreadID,
						Summary:    cmd,
						Attributes: attrs,
					})
				}
			}
		case agentports.ThreadDelta:
			if live.agentFile != nil && live.rec.ThreadID == e.ThreadID && e.Text != "" {
				txt, cnt := s.cfg.Redact(e.Text)
				live.rec.RedactionCount += int64(cnt)
				s.writeAgentEventLocked(live, now, domain.AgentEvent{
					Type:     "thread.delta." + e.Kind,
					ThreadID: e.ThreadID,
					TurnID:   e.TurnID,
					Text:     txt,
				})
			}
		case agentports.ThreadToolCall:
			if live.rec.ThreadID == e.Call.ThreadID && live.rec.ThreadID != "" {
				sum, c1 := s.cfg.Redact(e.Call.ResultSummary)
				args, c2 := s.cfg.Redact(string(e.Call.Args))
				live.rec.RedactionCount += int64(c1 + c2)
				s.writeCastMarkerLocked(live, now, fmt.Sprintf("tool:%s (%s)", e.Call.Tool, e.Call.Status))
				if live.agentFile != nil {
					s.writeAgentEventLocked(live, now, domain.AgentEvent{
						Type:     "thread.tool_call",
						ThreadID: e.Call.ThreadID,
						Summary:  fmt.Sprintf("%s [%s] %s", e.Call.Tool, e.Call.Status, sum),
						Text:     args,
						Attributes: map[string]any{
							"tool":   e.Call.Tool,
							"status": string(e.Call.Status),
							"risk":   e.Call.Risk,
						},
					})
				}
			}
		case agentports.ApprovalRequested:
			if live.rec.ThreadID == e.Approval.ThreadID && live.rec.ThreadID != "" {
				sum, cnt := s.cfg.Redact(e.Approval.Summary)
				live.rec.RedactionCount += int64(cnt)
				s.writeCastMarkerLocked(live, now, "approval: "+sum)
				if live.agentFile != nil {
					s.writeAgentEventLocked(live, now, domain.AgentEvent{
						Type:     "approval.requested",
						ThreadID: e.Approval.ThreadID,
						Summary:  sum,
						Attributes: map[string]any{
							"approval_id": e.Approval.ID,
							"reason":      e.Approval.Reason,
						},
					})
				}
			}
		case agentports.TurnFinished:
			if live.rec.ThreadID == e.ThreadID && live.rec.ThreadID != "" {
				s.writeCastMarkerLocked(live, now, "turn finished: "+string(e.StopReason))
				if live.agentFile != nil {
					s.writeAgentEventLocked(live, now, domain.AgentEvent{
						Type:     "thread.turn_finished",
						ThreadID: e.ThreadID,
						TurnID:   e.TurnID,
						Summary:  string(e.StopReason),
						Attributes: map[string]any{
							"in_tokens":      e.Usage.InTokens,
							"out_tokens":     e.Usage.OutTokens,
							"cost_micro_usd": e.Usage.CostMicroUSD,
						},
					})
				}
			}
		case agentports.ThreadPlanUpdated:
			if live.agentFile != nil && live.rec.ThreadID == e.ThreadID {
				s.writeAgentEventLocked(live, now, domain.AgentEvent{
					Type:     "thread.plan_updated",
					ThreadID: e.ThreadID,
					Summary:  fmt.Sprintf("%d plan steps", len(e.Steps)),
				})
			}
		case agentports.ContextCompacted:
			if live.agentFile != nil && live.rec.ThreadID == e.ThreadID {
				s.writeAgentEventLocked(live, now, domain.AgentEvent{
					Type:     "context.compacted",
					ThreadID: e.ThreadID,
					Summary:  fmt.Sprintf("%d -> %d tokens", e.BeforeTokens, e.AfterTokens),
				})
			}
		}
		if live.rec.BytesWritten >= s.cfg.MaxBytes {
			shouldAutoStop = true
		}
		if shouldAutoStop {
			delete(s.active, id)
			autoStopped = append(autoStopped, s.finalizeLiveLocked(live, now))
		}
	}
	s.mu.Unlock()

	for _, rec := range autoStopped {
		if err := s.cfg.Store.Update(ctx, rec); err != nil {
			s.cfg.Logger.WarnContext(ctx, "failed to persist auto-stopped recording", slog.String("id", rec.ID), slog.Any("error", err))
		}
		s.publish(rec, false)
	}
}

func (s *Service) writeTerminalChunkLocked(live *liveRecording, nowMs int64, chunk string) {
	safe, cnt := live.redactor.Push(chunk)
	live.rec.RedactionCount += int64(cnt)
	if safe != "" {
		s.writeCastEventLocked(live, nowMs, "o", safe)
	}
}

func (s *Service) flushTerminalLocked(live *liveRecording, nowMs int64) {
	if live.castFile == nil {
		return
	}
	safe, cnt := live.redactor.Flush()
	live.rec.RedactionCount += int64(cnt)
	if safe != "" {
		s.writeCastEventLocked(live, nowMs, "o", safe)
	}
}

func (s *Service) writeCastMarkerLocked(live *liveRecording, nowMs int64, label string) {
	if live.castFile == nil {
		return
	}
	s.writeCastEventLocked(live, nowMs, "m", label)
}

func (s *Service) writeCastEventLocked(live *liveRecording, nowMs int64, code, data string) {
	if live.castFile == nil {
		return
	}
	delta := float64(s.elapsedMSLocked(live, nowMs)) / 1000.0
	line, err := domain.EncodeCastEvent(delta, code, data)
	if err != nil {
		return
	}
	n, err := live.castFile.Write(line)
	if err == nil {
		live.rec.BytesWritten += int64(n)
		live.rec.EventCount++
	}
}

func (s *Service) writeAgentEventLocked(live *liveRecording, nowMs int64, ev domain.AgentEvent) {
	if live.agentFile == nil {
		return
	}
	ev.Timestamp = nowMs
	ev.T = float64(s.elapsedMSLocked(live, nowMs)) / 1000.0
	line, err := domain.EncodeAgentEvent(ev)
	if err != nil {
		return
	}
	n, err := live.agentFile.Write(line)
	if err == nil {
		live.rec.BytesWritten += int64(n)
		live.rec.EventCount++
	}
}

func (s *Service) elapsedMSLocked(live *liveRecording, nowMs int64) int64 {
	ref := nowMs
	if live.rec.State == domain.StatePaused && live.pausedAt > 0 {
		ref = live.pausedAt
	}
	elapsed := ref - live.rec.StartedAt - live.pausedMS
	if elapsed < 0 {
		return 0
	}
	return elapsed
}

func (s *Service) finalizeLiveLocked(live *liveRecording, nowMs int64) domain.Recording {
	s.flushTerminalLocked(live, nowMs)
	if live.castFile != nil {
		_ = live.castFile.Sync()
		_ = live.castFile.Close()
		live.castFile = nil
	}
	if live.agentFile != nil {
		_ = live.agentFile.Sync()
		_ = live.agentFile.Close()
		live.agentFile = nil
	}
	ended := nowMs
	live.rec.State = domain.StateStopped
	live.rec.EndedAt = &ended
	live.rec.DurationMS = s.elapsedMSLocked(live, nowMs)
	return live.rec
}

func (s *Service) stopAll(ctx context.Context) {
	now := s.cfg.Now().UnixMilli()
	s.mu.Lock()
	stopped := make([]domain.Recording, 0, len(s.active))
	for id, live := range s.active {
		delete(s.active, id)
		stopped = append(stopped, s.finalizeLiveLocked(live, now))
	}
	s.mu.Unlock()
	for _, rec := range stopped {
		_ = s.cfg.Store.Update(ctx, rec)
	}
}

func (s *Service) publish(rec domain.Recording, deleted bool) {
	if s.cfg.Bus == nil {
		return
	}
	s.cfg.Bus.Publish(ports.StateChanged{
		RecordingID:  rec.ID,
		State:        rec.State,
		Kind:         rec.Kind,
		SessionID:    rec.SessionID,
		ThreadID:     rec.ThreadID,
		DurationMS:   rec.DurationMS,
		BytesWritten: rec.BytesWritten,
		Deleted:      deleted,
	})
}
