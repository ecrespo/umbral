// Package desktop is the Wails client's core: what its window calls and what it is told,
// over the published protocol only (REQ-DSK-001, DD-001). It holds no state of its own beyond
// the screens it draws; the daemon owns everything else.
//
// The page calls Call for the protocol's methods, from a fixed list, and Attach, Input and
// Resize for terminals. It is told every notification as `daemon`, a terminal's screen as
// `frame` and the connection's end as `disconnected`. `cmd/umbral-desktop` binds this type
// to the page; nothing here knows Wails.
package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/client"
	"github.com/ecrespo/umbral/internal/desktop/ports"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
)

// The events the page is told. `reconnecting` and `reconnected` follow the daemon across a
// live handoff (REQ-HND-001): the bridge has attached its terminals again from fresh
// snapshots by the time the page is told `reconnected`, and the page reads its views again.
const (
	EventDaemon       = "daemon"
	EventFrame        = "frame"
	EventDisconnected = "disconnected"
	EventReconnecting = "reconnecting"
	EventReconnected  = "reconnected"
)

// Methods is what the page may call through Call: the methods its views of REQ-DSK-001 use —
// workspaces, tabs, panes, blocks, threads, approvals, worktrees and their files — and nothing else, so
// nothing that manages the daemon's configuration, keys or extensions, which stay with `umb`
// (delta `2026-10-desktop-client`, decision 2), except one step: the MCP servers are listed,
// and a held server's tools are read and trusted through McpTools and TrustMcp (delta
// `2026-12-mcp-trust-pin`, decision 7), never through Call. Terminals go through Attach,
// Input and Resize, and the threads view's list through Threads.
var Methods = []string{
	"system.status", "session.snapshot",
	"workspace.create", "workspace.focus",
	"tab.create", "tab.focus", "tab.close",
	"pane.split", "pane.focus", "pane.close",
	"block.list", "block.get", "block.search",
	"thread.create", "thread.send", "thread.cancel", "thread.get", "thread.focus",
	"approval.list", "approval.respond",
	"worktree.list", "worktree.diff", "worktree.merge", "worktree.discard",
	// The review of REQ-DSK-002 and the file tree of REQ-DSK-003 (delta `2026-10-hunks-file-tree`).
	"worktree.reject_hunks", "worktree.files", "worktree.read_file", "worktree.write_file",
	// The MCP view; adding and removing servers stays with `umb mcp`.
	"mcp.server.list",
}

// paramSessionID is the parameter every session method takes (API §5).
const paramSessionID = "session_id"

// termSize is a page's terminal size, refused when it is not one the daemon takes: between
// sessdomain.MinCols×MinRows and MaxCols×MaxRows (API §5.9). The first check only keeps the
// conversion from wrapping.
func termSize(cols, rows int) (sessdomain.Size, error) {
	if cols < 0 || rows < 0 || cols > math.MaxUint16 || rows > math.MaxUint16 {
		return sessdomain.Size{}, fmt.Errorf("desktop: %dx%d is not a terminal size", cols, rows)
	}
	size := sessdomain.Size{Cols: uint16(cols), Rows: uint16(rows)}
	return size, size.Validate()
}

// ErrNotAllowed is Call's error for a method outside Methods.
var ErrNotAllowed = errors.New("desktop: the window does not call this method")

// callTimeout bounds one call from the page; a daemon that stops answering must not hang a
// button forever.
const callTimeout = 30 * time.Second

// frameInterval is how often a terminal with new output is drawn: output arrives in batches
// every 4 ms (API §8), and drawing each one would spend the page's time on frames nobody sees.
const frameInterval = 16 * time.Millisecond

// Frame is the `frame` event: one terminal's screen.
type Frame struct {
	SessionID string      `json:"session_id"`
	Frame     ports.Frame `json:"frame"`
}

// Notification is the `daemon` event: a notification as the daemon sent it.
type Notification struct {
	Method string          `json:"method"`
	Seq    uint64          `json:"seq"`
	Params json.RawMessage `json:"params"`
}

// Bridge is one window's connection to the daemon.
type Bridge struct {
	streamMu sync.Mutex
	stream   *client.Stream
	// redial dials the daemon again when it closes the stream; nil makes the end final.
	redial func(context.Context) (*client.Stream, error)

	emit      ports.Emitter
	newScreen ports.ScreenFactory

	// trust is the digest of the tools last handed to the page per server (mcp.go).
	trust trustBook

	mu      sync.Mutex
	screens map[string]*terminal
	wake    chan struct{}
	done    chan struct{}
	once    sync.Once
}

// terminal is an attached session: its screen, the output seq it is current as of, and
// whether it has output not yet drawn.
type terminal struct {
	screen ports.Screen
	seq    uint64
	dirty  bool
	// cols and rows are its size, to attach it again at after a reconnection.
	cols, rows int
}

// New starts the bridge over a `desktop` connection. It owns the stream: Close ends it.
func New(stream *client.Stream, emit ports.Emitter, newScreen ports.ScreenFactory) *Bridge {
	return NewReconnecting(stream, nil, emit, newScreen)
}

// NewReconnecting is New for a window that follows its daemon across a handoff: when the
// daemon closes the stream, redial is called within client.RedialWindow and every attached
// terminal is attached again on the new connection.
func NewReconnecting(stream *client.Stream, redial func(context.Context) (*client.Stream, error),
	emit ports.Emitter, newScreen ports.ScreenFactory,
) *Bridge {
	b := &Bridge{
		stream: stream, redial: redial, emit: emit, newScreen: newScreen,
		screens: map[string]*terminal{}, wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
	go b.pump()
	go b.draw()
	return b
}

// Close ends the connection and releases every screen.
func (b *Bridge) Close() error {
	b.once.Do(func() { close(b.done) })
	err := b.current().Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, t := range b.screens {
		_ = t.screen.Close()
		delete(b.screens, id)
	}
	return err
}

// Call calls one of Methods with params, a JSON object or empty, and answers its result as
// the daemon sent it.
func (b *Bridge) Call(method string, params json.RawMessage) (json.RawMessage, error) {
	if !slices.Contains(Methods, method) {
		return nil, fmt.Errorf("%w: %s", ErrNotAllowed, method)
	}
	var p any = map[string]any{}
	if len(params) > 0 && string(params) != "null" {
		p = params
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out json.RawMessage
	if err := b.current().Call(ctx, method, p, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Attach subscribes to a session and draws it at cols×rows: the snapshot is replayed into an
// empty screen and output after its seq is applied as it arrives (API §5.11). Attaching again
// starts over from a fresh snapshot.
func (b *Bridge) Attach(sessionID string, cols, rows int) error {
	size, err := termSize(cols, rows)
	if err != nil {
		return err
	}
	screen, err := b.newScreen(size)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if err := b.current().Call(ctx, "session.resize", map[string]any{paramSessionID: sessionID, "cols": cols, "rows": rows}, nil); err != nil {
		_ = screen.Close()
		return err
	}
	var sub struct {
		Snapshot struct {
			Format string `json:"format"`
			Data   string `json:"data_b64"`
		} `json:"snapshot"`
		Seq uint64 `json:"seq"`
	}
	// The lock is held across the subscribe so output that arrives before the reply waits for
	// the screen it belongs to; the daemon holds that output until the reply is written.
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.current().Call(ctx, "session.subscribe", map[string]any{paramSessionID: sessionID}, &sub); err != nil {
		_ = screen.Close()
		return err
	}
	if sub.Snapshot.Format != "vt" {
		_ = screen.Close()
		return fmt.Errorf("desktop: the daemon sent a %q snapshot and this client replays vt", sub.Snapshot.Format)
	}
	data, err := base64.StdEncoding.DecodeString(sub.Snapshot.Data)
	if err != nil {
		_ = screen.Close()
		return fmt.Errorf("desktop: the snapshot: %w", err)
	}
	if _, err := screen.Write(data); err != nil {
		_ = screen.Close()
		return err
	}
	if old := b.screens[sessionID]; old != nil {
		_ = old.screen.Close()
	}
	b.screens[sessionID] = &terminal{screen: screen, seq: sub.Seq, dirty: true, cols: cols, rows: rows}
	b.kick()
	return nil
}

// Detach stops drawing a session and unsubscribes from it.
func (b *Bridge) Detach(sessionID string) error {
	b.mu.Lock()
	if t := b.screens[sessionID]; t != nil {
		_ = t.screen.Close()
		delete(b.screens, sessionID)
	}
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "session.unsubscribe", map[string]any{paramSessionID: sessionID}, nil)
}

// Input sends what the user typed to a session, snapping any scrolled-up viewport back to bottom.
func (b *Bridge) Input(sessionID, data string) error {
	b.mu.Lock()
	if t := b.screens[sessionID]; t != nil {
		if sc, ok := t.screen.(ports.ScrollableScreen); ok {
			sc.ScrollToBottom()
			t.dirty = true
			b.kick()
		}
	}
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "session.input", map[string]any{
		paramSessionID: sessionID, "data_b64": base64.StdEncoding.EncodeToString([]byte(data)),
	}, nil)
}

// Scroll moves a session's VT viewport through scrollback history (negative = up, positive = down)
// and triggers an immediate redraw (REQ-DSK-004).
func (b *Bridge) Scroll(sessionID string, delta int) error {
	if delta == 0 {
		return nil
	}
	b.mu.Lock()
	if t := b.screens[sessionID]; t != nil {
		if sc, ok := t.screen.(ports.ScrollableScreen); ok {
			sc.ScrollViewport(delta)
			t.dirty = true
			b.kick()
		}
	}
	b.mu.Unlock()
	return nil
}

// Resize resizes a session's screen and tells the daemon (REQ-TERM-007).
func (b *Bridge) Resize(sessionID string, cols, rows int) error {
	size, err := termSize(cols, rows)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if err := b.current().Call(ctx, "session.resize", map[string]any{paramSessionID: sessionID, "cols": cols, "rows": rows}, nil); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if t := b.screens[sessionID]; t != nil {
		if err := t.screen.Resize(size); err != nil {
			return err
		}
		t.dirty = true
		t.cols, t.rows = cols, rows
		b.kick()
	}
	return nil
}

// current is the stream calls go to: the latest connection's.
func (b *Bridge) current() *client.Stream {
	b.streamMu.Lock()
	defer b.streamMu.Unlock()
	return b.stream
}

// callDedicated runs a long-running RPC (such as `thread.compact` or `index.build`) over a
// short-lived dedicated daemon connection when redial is configured so it never holds the main
// interactive Stream's mutex and never blocks terminal input, resize, or UI clicks (REQ-DSK-004).
func (b *Bridge) callDedicated(ctx context.Context, method string, params, out any) error {
	if b.redial != nil {
		s, err := b.redial(ctx)
		if err == nil {
			defer func() { _ = s.Close() }()
			return s.Call(ctx, method, params, out)
		}
	}
	return b.current().Call(ctx, method, params, out)
}

// pump reads the stream: output goes into its screen, everything else to the page as it came.
// When the daemon closes it and the bridge can redial, it follows the daemon to its new
// connection (REQ-HND-001).
func (b *Bridge) pump() {
	for {
		stream := b.current()
		for n := range stream.Notifications() {
			if n.Method == "session.output" {
				b.output(n)
				continue
			}
			// A `session.unsubscribed` among them tells the page to attach again, which brings a
			// fresh snapshot (API §8).
			b.emit.Emit(EventDaemon, Notification{Method: n.Method, Seq: n.Seq, Params: n.Params})
		}
		err := stream.Err()
		if !b.reconnect(stream, err) {
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			b.emit.Emit(EventDisconnected, map[string]string{"error": msg})
			return
		}
	}
}

// reconnect dials the daemon again after it closed stream, and attaches every terminal on the
// new connection. It reports false when the end is final: no redial, the bridge closed, a
// stream that ended for a reason other than the daemon closing it, or no daemon answering.
func (b *Bridge) reconnect(stream *client.Stream, ended error) bool {
	if b.redial == nil || !errors.Is(ended, io.EOF) || b.closed() {
		return false
	}
	b.emit.Emit(EventReconnecting, map[string]string{"error": ended.Error()})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-b.done:
			cancel()
		case <-ctx.Done():
		}
	}()
	next, err := client.Redial(ctx, client.RedialWindow, b.redial)
	if err != nil {
		return false
	}
	b.streamMu.Lock()
	b.stream = next
	b.streamMu.Unlock()
	_ = stream.Close()
	if b.closed() {
		_ = next.Close()
		return false
	}
	b.mu.Lock()
	held := make(map[string]*terminal, len(b.screens))
	for id, t := range b.screens {
		held[id] = t
	}
	b.mu.Unlock()
	// Every subscription went with the old connection: each terminal starts over from a
	// fresh snapshot, which Attach replays into a new screen. A terminal the page detached
	// meanwhile is not attached again. One that cannot be — its session is gone, as after a
	// restart rather than a handoff — is dropped and named to the page.
	attached, lost := []string{}, []string{}
	for id, t := range held {
		b.mu.Lock()
		current := b.screens[id] == t
		b.mu.Unlock()
		if !current {
			continue
		}
		if err := b.Attach(id, t.cols, t.rows); err != nil {
			b.mu.Lock()
			if b.screens[id] == t {
				_ = t.screen.Close()
				delete(b.screens, id)
			}
			b.mu.Unlock()
			lost = append(lost, id)
			continue
		}
		attached = append(attached, id)
	}
	slices.Sort(attached)
	slices.Sort(lost)
	// The page attaches what it opened while the connection was down, whose Attach went to
	// the closed stream: every terminal it holds that is in neither list.
	b.emit.Emit(EventReconnected, map[string][]string{"attached": attached, "lost": lost})
	return true
}

func (b *Bridge) closed() bool {
	select {
	case <-b.done:
		return true
	default:
		return false
	}
}

// output applies one `session.output` to its screen, dropping what the snapshot already held.
func (b *Bridge) output(n client.Notification) {
	var out struct {
		SessionID string `json:"session_id"`
		Seq       uint64 `json:"seq"`
		Data      string `json:"data_b64"`
	}
	if n.Decode(&out) != nil {
		return
	}
	data, err := base64.StdEncoding.DecodeString(out.Data)
	if err != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	t := b.screens[out.SessionID]
	if t == nil || out.Seq <= t.seq {
		return
	}
	if _, err := t.screen.Write(data); err == nil {
		t.seq, t.dirty = out.Seq, true
		b.kick()
	}
}

func (b *Bridge) kick() {
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// draw renders the screens with new output at most once a frameInterval.
func (b *Bridge) draw() {
	for {
		select {
		case <-b.done:
			return
		case <-b.wake:
		}
		var frames []Frame
		b.mu.Lock()
		for id, t := range b.screens {
			if !t.dirty {
				continue
			}
			if f, err := t.screen.Frame(); err == nil {
				frames = append(frames, Frame{SessionID: id, Frame: f})
			}
			t.dirty = false
		}
		b.mu.Unlock()
		for _, f := range frames {
			b.emit.Emit(EventFrame, f)
		}
		select {
		case <-b.done:
			return
		case <-time.After(frameInterval):
		}
	}
}
