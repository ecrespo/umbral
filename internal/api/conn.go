package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ecrespo/umbral/internal/config"
)

// method is one dispatchable JSON-RPC method.
type method struct {
	// handle runs the method. It returns a domain error; the wire code is api's job.
	handle func(ctx context.Context, c *conn, params json.RawMessage) (any, error)
	// kinds restricts the method to certain client kinds (API Spec §2). Empty means
	// every kind may call it.
	kinds []ClientKind
	// beforeHello marks the handshake itself, the only method reachable unauthenticated.
	beforeHello bool
	// available reports whether the module behind this method is wired into this build.
	// A nil value means the method is always served.
	//
	// It is what separates REQ-API-003's two cases. The name stays in the table either
	// way, so an unserved method answers NOT_IMPLEMENTED and METHOD_NOT_FOUND keeps its
	// one meaning: this daemon has never heard of the name. A client can then tell a
	// daemon too old to know a method from one built without the module behind it, which
	// is the distinction API Spec §9 draws and the reason both codes exist.
	available func(Config) bool
	// params and result are zero values of this method's request and response types,
	// which `api.schema` reflects into the protocol document (REQ-API-004).
	//
	// They live in the table rather than in a map beside it because a second table is a
	// second thing to forget: a method registered without its shapes would publish
	// `params: {}` and the schema would be quietly wrong. Both are required — a method
	// that genuinely takes or returns nothing declares `emptyResult{}` — and
	// TestEveryMethodDeclaresItsShapes_REQ_API_004 fails the build when one is missing.
	params any
	result any
	// capability overrides the namespace the method is advertised under, for a method
	// whose prefix names another one: thread.wait and block.wait_output are `waits`.
	capability string
	// userOnly marks a method an agent may not call on its own work: it lands, drops or
	// approves what a turn did, changes what decides for it, or starts a process outside the
	// agent's terminal, where its command, shell or environment would run unchecked. A client running inside an
	// agent's terminal is refused it with PERMISSION_DENIED (delta `2026-10-full-auto`).
	userOnly bool
}

// deferred is an answer that comes later. A handler returns one when it has done, in
// order with the requests around it, everything that must happen before the next request
// is read — validating, subscribing, pinning, sending — and what is left is a wait. The
// connection keeps serving while it runs: the approval.respond that unblocks a wait may
// arrive on the same connection. The wait gets a context that ends with the connection,
// and its answer is written whenever it comes; JSON-RPC matches it by its id.
type deferred func(ctx context.Context) (any, error)

// served reports whether this build can actually run the method.
func (m method) served(cfg Config) bool {
	return m.available == nil || m.available(cfg)
}

// resultObserver is notified of each method's declared and actual result type. It is nil in
// a running daemon and installed by this package's test helpers.
//
// It exists because nothing else connects a method's declared `result` to the value its
// handler returns. `api.schema` publishes the declaration, so a declaration naming the wrong
// type publishes a response shape the daemon never sends — and no test could see it: the
// wire tests assert on JSON, the schema tests assert the declaration is not nil, and the
// specification comparison does not read results at all. `block.search` declared `blockPage`
// and returned `searchPage` for exactly that reason.
//
// Hooking the dispatcher rather than writing a test per method is what makes it thorough:
// every wire test in the package becomes a check on the declaration it happens to exercise,
// and the cost in the daemon is one nil comparison per call.
type resultObserver func(method string, declared, actual any)

// allows reports whether a client of this kind may call the method. A method the caller
// is not allowed to use answers METHOD_NOT_FOUND rather than PERMISSION_DENIED, as the
// spec's error table says: the CLI has no business learning that session.create exists.
func (m method) allows(kind ClientKind) bool {
	if len(m.kinds) == 0 {
		return true
	}
	for _, k := range m.kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// conn is one client connection and its handshake state.
type conn struct {
	server  *Server
	netConn net.Conn
	reader  *bufio.Scanner
	logger  *slog.Logger

	// writeMu serialises writes: replies come from the read loop, notifications from the
	// connection's own writers (the outbox, each subscription, `notification.posted`).
	writeMu sync.Mutex
	// out queues the control notifications broadcast to every client, for writeOutbox;
	// overflowOnce closes the connection the first time it overflows (REQ-API-006).
	out          *outbox
	overflowOnce sync.Once
	// notifiable is set once the handshake has succeeded and writeOutbox runs: from then on
	// broadcasts reach this connection. It is atomic because the dispatcher reads it.
	notifiable atomic.Bool

	// limit is this connection's frame limit in both directions (API Spec §1): the fixed
	// MaxMessageBytes until `system.hello` succeeds, then the daemon's configured limit as it
	// stood at that moment, for the rest of the connection. It is atomic because every
	// writer goroutine reads it; only the read goroutine stores it.
	limit atomic.Int64

	// authenticated and clientKind are written by system.hello and read afterwards.
	// Both stay on the read goroutine, so they need no lock.
	authenticated bool
	clientKind    ClientKind
	connectionID  string
	// graphics says the client's hello listed `graphics`: its output and snapshots carry a
	// pane's Kitty graphics escapes. Without it they are filtered (REQ-PLG-003). Written by
	// system.hello before any subscription exists, and read by them.
	graphics bool
	// peerPID is the pid of the process that connected, as the kernel reports it; 0 when it
	// cannot be read. It is read once, on accept.
	peerPID int
	// agentAtAccept is AgentPeer's verdict on the peer as its connection started: a process
	// that connects from an agent's terminal and hands the socket to a child it leaves behind
	// stays an agent's connection. Written before the read loop starts.
	agentAtAccept bool
	// peerPane is the owning pane ID bound to this connection at accept (REQ-SEC-030).
	peerPane string
	// interactive and lastRequest choose the foreground client of `notification.show`
	// (API Spec §5.35): an interactive connection's latest request takes a number from
	// Server.activity. Both are atomic because the notify module reads them from whichever
	// goroutine asked for the notification.
	interactive atomic.Bool
	lastRequest atomic.Uint64
	// posted queues `notification.posted` for this connection's own writer, so a client
	// that stops reading holds up neither the sink nor the source that asked.
	posted chan postedNotification
	// viewing says this connection called thread.focus, so its view is forgotten when it
	// closes (REQ-AGT-016). It stays on the read goroutine.
	viewing bool
	// holdsTerminal says this connection took a thread's terminal over, so whatever it still
	// holds is handed back when it closes (REQ-FTU-002).
	holdsTerminal atomic.Bool

	// subsMu guards subs, which the read goroutine writes and the dispatch goroutine
	// reads on every output chunk.
	subsMu sync.Mutex
	subs   map[string]*subscription

	// afterReply holds what the current handler scheduled for after `reply` returns — which
	// has written the response, or nothing for a JSON-RPC notification. Hooks are dropped
	// if the connection closes instead. It belongs to the read goroutine, which is the only
	// one that dispatches and replies.
	afterReply []func()

	// relays are this connection's links to remote hosts' daemons, opened on first use
	// (REQ-RMT-001); relayMu guards the map, which the read goroutine and close touch.
	relayMu sync.Mutex
	relays  map[string]*relayLink

	closed    chan struct{}
	closeOnce sync.Once
	// pending counts the deferred answers still running; serve waits for them once the
	// connection is closed, so none outlives it.
	pending sync.WaitGroup
}

// closedCh is closed when the connection goes away, which is how each subscription's
// writer learns to stop.
func (c *conn) closedCh() <-chan struct{} { return c.closed }

// subscribe registers a subscription to a session, replacing any existing one to the same
// session. It starts held: nothing is written until `releaseSubscription`, which the
// subscribe handler schedules for after its response (API Spec §5.11).
func (c *conn) subscribe(sessionID string, startSeq uint64) {
	c.subsMu.Lock()
	defer c.subsMu.Unlock()

	if existing, ok := c.subs[sessionID]; ok {
		existing.close()
	}
	c.subs[sessionID] = newSubscription(c, sessionID, startSeq)
}

// unsubscribe stops streaming a session. It reports whether there was one.
func (c *conn) unsubscribe(sessionID string) bool {
	c.subsMu.Lock()
	defer c.subsMu.Unlock()

	sub, ok := c.subs[sessionID]
	if !ok {
		return false
	}
	sub.close()
	delete(c.subs, sessionID)
	return true
}

// rebaseSubscription raises the floor of an existing subscription to the seq a snapshot is
// current as of, without replacing it. Replacing it would discard everything queued while
// the snapshot was being taken, which is exactly what subscribing first is meant to keep.
func (c *conn) rebaseSubscription(sessionID string, startSeq uint64) {
	c.subsMu.Lock()
	sub := c.subs[sessionID]
	c.subsMu.Unlock()

	if sub != nil {
		sub.rebase(startSeq)
	}
}

// releaseSubscription lets a held subscription start writing.
func (c *conn) releaseSubscription(sessionID string) {
	c.subsMu.Lock()
	sub := c.subs[sessionID]
	c.subsMu.Unlock()

	if sub != nil {
		sub.release()
	}
}

// deliver hands one chunk to this connection's subscription, if it has one.
//
// Two sequence numbers travel together here and they are not interchangeable: `seq` is the
// session's own, which the client uses to place bytes on a screen (§5.11), and `envelope` is
// the daemon-run counter §6 puts on every notification. A batch coalesces several chunks, so
// the notification it eventually emits carries the numbers of the last chunk it contains.
func (c *conn) deliver(sessionID string, seq, envelope uint64, data []byte) {
	c.subsMu.Lock()
	sub := c.subs[sessionID]
	c.subsMu.Unlock()

	if sub != nil {
		sub.enqueue(seq, envelope, data)
	}
}

// closeSubscriptions stops every stream this connection holds.
func (c *conn) closeSubscriptions() {
	c.subsMu.Lock()
	subs := c.subs
	c.subs = make(map[string]*subscription)
	c.subsMu.Unlock()

	for _, sub := range subs {
		sub.close()
	}
}

func (s *Server) newConn(netConn net.Conn) *conn {
	c := &conn{
		server:  s,
		subs:    make(map[string]*subscription),
		closed:  make(chan struct{}),
		posted:  make(chan postedNotification, postedQueue),
		out:     newOutbox(),
		netConn: netConn,
		logger:  s.cfg.Logger,
		peerPID: peerPID(netConn),
	}
	c.limit.Store(MaxMessageBytes)

	// NDJSON under the connection's own limit (API Spec §1). The scanner's buffer may grow
	// to the 64 MiB ceiling, but splitLine refuses a line past the limit in force, so before
	// the handshake it never grows past 4 MiB: the configured limit is not the peer's to
	// claim until it has authenticated.
	scanner := bufio.NewScanner(netConn)
	scanner.Buffer(make([]byte, 0, 64<<10), config.MaxMaxMessageBytes+1)
	scanner.Split(c.splitLine)
	c.reader = scanner
	return c
}

// splitLine is bufio.ScanLines held to the connection's frame limit, which counts the `\n`.
// A line past it is bufio.ErrTooLong, the error the scanner itself gives past its buffer,
// so the read loop has one refusal path however the line came to be too long.
func (c *conn) splitLine(data []byte, atEOF bool) (int, []byte, error) {
	limit := int(c.limit.Load())
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		if i+1 > limit {
			return 0, nil, bufio.ErrTooLong
		}
		return i + 1, bytes.TrimSuffix(data[:i], []byte("\r")), nil
	}
	if len(data) >= limit {
		return 0, nil, bufio.ErrTooLong
	}
	if atEOF && len(data) > 0 {
		return len(data), bytes.TrimSuffix(data, []byte("\r")), nil
	}
	return 0, nil, nil
}

// serve reads NDJSON messages until the peer disconnects or the daemon shuts down.
func (c *conn) serve(ctx context.Context) {
	if check := c.server.cfg.AgentPeer; check != nil && c.peerPID > 0 {
		c.agentAtAccept = check(c.peerPID)
	}
	if resolvePane := c.server.cfg.AgentPeerPane; resolvePane != nil && c.peerPID > 0 {
		c.peerPane = resolvePane(c.peerPID)
	}
	// Registered first so it runs last, after every handler has returned: a take-over still
	// in flight is released too.
	defer func() {
		if c.holdsTerminal.Load() && c.server.cfg.Terminals != nil {
			c.server.cfg.Terminals.Release(context.WithoutCancel(ctx), c.connectionID)
		}
	}()
	defer c.pending.Wait()
	defer func() { _ = c.close() }()
	defer func() {
		if c.viewing && c.server.cfg.Threads != nil {
			c.server.cfg.Threads.Unfocus(c.connectionID)
		}
	}()

	// REQ-SEC-017: the handshake has a deadline from accept. It is a read deadline on the
	// socket rather than a timer beside the loop because the loop is where the handshake
	// state lives: a timer would race a hello arriving at the same instant, and a read
	// deadline cannot. It is absolute, so blank lines, a partial line or anything else the
	// peer sends in the meantime does not move it. `handleHello` clears it on success.
	if err := c.netConn.SetReadDeadline(time.Now().Add(c.server.cfg.handshakeTimeout)); err != nil {
		c.logger.Debug("set the handshake deadline", slog.Any("error", err))
		return
	}

	for c.reader.Scan() {
		if ctx.Err() != nil {
			return
		}
		line := c.reader.Bytes()
		raise(&c.server.frames.largestIn, int64(len(line))+1)
		if len(line) == 0 {
			continue
		}
		if closeConn := c.handleLine(ctx, line); closeConn {
			return
		}
	}

	if err := c.reader.Err(); err != nil && !errors.Is(err, net.ErrClosed) {
		if !c.authenticated && isDeadline(err) {
			c.writeError(nil, fmt.Errorf("%w: system.hello was not completed within %v",
				ErrUnauthorized, c.server.cfg.handshakeTimeout))
			return
		}
		if errors.Is(err, bufio.ErrTooLong) {
			// No method: the line was never parsed, so its id and method are unknown. The
			// size is a lower bound for the same reason — reading stopped at the limit.
			c.server.frames.refusedIn.Add(1)
			c.logger.Warn("an incoming frame was over the limit; closing the connection",
				slog.Int64("size_bytes_at_least", c.limit.Load()+1),
				slog.Int64("limit_bytes", c.limit.Load()),
				slog.Bool("authenticated", c.authenticated))
			// The peer is out of contract; tell it why before hanging up, which the lost
			// framing forces: the rest of the line is still arriving, and reading on would
			// parse its tail as a message (API Spec §1). The id was never read, so it is
			// null. Before the handshake the answer is UNAUTHORIZED, as for anything else
			// that is not a valid system.hello (§2 step 3, REQ-SEC-003).
			if !c.authenticated {
				c.writeError(nil, fmt.Errorf("%w: the first call must be system.hello", ErrUnauthorized))
				return
			}
			c.writeError(nil, ValidationError(
				fmt.Sprintf("message exceeds the %d byte limit", c.limit.Load())))
			return
		}
		c.logger.Debug("connection read ended", slog.Any("error", err))
	}
}

// handleLine processes one message and reports whether the connection must be closed.
func (c *conn) handleLine(ctx context.Context, line []byte) (closeConn bool) {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		if !c.authenticated {
			return c.refuseBeforeHello(nullID)
		}
		c.writeRaw(response{
			JSONRPC: jsonrpcVersion,
			ID:      nullID,
			Error: &wireError{
				Code:    codeParseError,
				Message: "invalid JSON",
				Data:    &errorData{DomainCode: "PARSE_ERROR"},
			},
		})
		return false
	}

	if req.JSONRPC != jsonrpcVersion || req.Method == "" {
		if !c.authenticated {
			return c.refuseBeforeHello(invalidRequestID(req.ID))
		}
		c.writeRaw(response{
			JSONRPC: jsonrpcVersion,
			ID:      invalidRequestID(req.ID),
			Error: &wireError{
				Code:    codeInvalidRequest,
				Message: "not a valid JSON-RPC 2.0 request",
				Data:    &errorData{DomainCode: "INVALID_REQUEST"},
			},
		})
		return false
	}

	// REQ-SEC-018: a system.hello must be answerable, so one without an id, or with a null
	// one, is refused at any point in the connection and before any token is compared — no
	// path may let a peer probe tokens, nor authenticate a connection that learned nothing
	// about the daemon (API Spec §2 step 5).
	if req.Method == methodHello && !req.hasID() {
		return c.refuse(fmt.Errorf("%w: system.hello must carry a non-null id", ErrUnauthorized))
	}

	m, known := c.server.methods[req.Method]

	// API Spec §2 step 3: anything before a successful system.hello is UNAUTHORIZED and
	// the connection is closed. That check comes before "does this method exist", so an
	// unauthenticated peer cannot probe the method table.
	//
	// A notification is answered too, which is API Spec §1's one deviation from JSON-RPC
	// 2.0 §4.1 (REQ-SEC-018): the rule against answering a notification assumes a session
	// the peer is entitled to, and this reply is the connection-level refusal, not the
	// answer to a call.
	if !c.authenticated && (!known || !m.beforeHello) {
		return c.refuseBeforeHello(invalidRequestID(req.ID))
	}
	// Every request an interactive client sends after its handshake makes it the foreground
	// client of `notification.show`, whether or not the method exists (API Spec §5.35).
	if c.authenticated && c.interactive.Load() {
		c.lastRequest.Store(c.server.activity.Add(1))
	}
	if !known || (c.authenticated && !m.allows(c.clientKind)) {
		c.reply(req, nil, fmt.Errorf("%w: %s", ErrMethodNotFound, req.Method))
		return false
	}

	// An agent's terminal may not land, drop or approve its own work, whatever client kind it
	// claims (REQ-ORC-004). Before NOT_IMPLEMENTED: the refusal is about the caller.
	if m.userOnly && c.fromAgent() {
		c.reply(req, nil, fmt.Errorf("%w: %s may not be called from inside an agent's terminal", ErrPermissionDenied, req.Method))
		return false
	}

	// A request for a remote host's state goes to that host's daemon (REQ-RMT-003), after the
	// checks above and before NOT_IMPLEMENTED: what this build serves is not what the host does.
	if c.server.cfg.Remotes != nil && !noRelay(req.Method) {
		host, params, routed, err := routeParams(req.Params, c.server.cfg.Remotes.Known)
		if err != nil {
			c.reply(req, nil, err)
			return false
		}
		if routed {
			c.relay(ctx, req, host, params)
			return false
		}
	}

	// A name this build knows but cannot serve. REQ-API-003 keeps the connection and every
	// other capability usable, so this is an ordinary error reply and not a close: the
	// client drops that one action and carries on.
	if !m.served(c.server.cfg) {
		c.reply(req, nil, fmt.Errorf(
			"%w: %s is not served by this build", ErrNotImplemented, req.Method))
		return false
	}

	result, err := m.handle(ctx, c, req.Params)
	if c.interactive.Load() && req.Method == "system.hello" {
		c.lastRequest.Store(c.server.activity.Add(1))
	}
	if later, ok := result.(deferred); ok && err == nil {
		// A deferred handler schedules nothing for after its reply: the reply comes later.
		c.afterReply = nil
		c.answerLater(ctx, req, m, later)
		return false
	}
	if err == nil && c.server.observeResult != nil {
		c.server.observeResult(req.Method, m.result, result)
	}
	// A failed handshake closes the connection, same rule as calling too early.
	if err != nil && errors.Is(err, ErrUnauthorized) {
		c.reply(req, nil, err)
		return true
	}
	c.reply(req, result, err)
	hooks := c.afterReply
	c.afterReply = nil
	for _, hook := range hooks {
		hook()
	}
	return false
}

// answerLater runs a deferred answer beside the read loop and writes it when it comes. A
// connection that closes first ends the wait and leaves nothing to write.
func (c *conn) answerLater(ctx context.Context, req request, m method, later deferred) {
	ctx, cancel := context.WithCancel(ctx)
	if req.isNotification() {
		// Nobody can be answered: end the wait at once, releasing what it holds. A
		// thread.send sent this way has still sent its message.
		cancel()
		_, _ = later(ctx)
		return
	}
	c.pending.Add(1)
	go func() {
		defer c.pending.Done()
		defer cancel()
		go func() {
			select {
			case <-c.closed:
				cancel()
			case <-ctx.Done():
			}
		}()
		result, err := later(ctx)
		// A wait cut short by the connection closing or the daemon stopping has nobody
		// left to answer, and its context error is no fault to report (API §1).
		if ctx.Err() != nil {
			return
		}
		if err == nil && c.server.observeResult != nil {
			c.server.observeResult(req.Method, m.result, result)
		}
		c.reply(req, result, err)
	}()
}

// refuseBeforeHello answers a line that is not a valid request, on a connection that has
// not completed the handshake. API Spec §2 step 3 makes anything but a valid system.hello
// UNAUTHORIZED and closes the connection, and step 5 admits no protocol error in its place:
// a parse error that left the connection open would let an unauthenticated peer keep trying
// on the same connection (REQ-SEC-003).
func (c *conn) refuseBeforeHello(id json.RawMessage) (closeConn bool) {
	c.writeError(id, fmt.Errorf("%w: the first call must be system.hello", ErrUnauthorized))
	return true
}

// refuse answers UNAUTHORIZED with a null id and asks for the connection to be closed.
func (c *conn) refuse(err error) (closeConn bool) {
	c.writeError(nullID, err)
	return true
}

// reply writes a response unless the request was a notification.
func (c *conn) reply(req request, result any, err error) {
	if req.isNotification() {
		if err != nil {
			c.logger.Debug("notification failed", slog.String("method", req.Method), slog.Any("error", err))
		}
		return
	}
	if err != nil {
		c.writeError(req.ID, err)
		return
	}
	c.writeRaw(response{JSONRPC: jsonrpcVersion, ID: req.ID, Result: result, method: req.Method})
}

// nullID is the literal JSON null. JSON-RPC 2.0 §5 requires an explicit null id when the
// request's id could not be determined, which `omitempty` would otherwise drop.
var nullID = json.RawMessage("null")

func (c *conn) writeError(id json.RawMessage, err error) {
	// Until OTel tracing lands in T-F1-18 the daemon has no trace id, so the connection
	// id stands in: it correlates a client's error to the rest of that connection's log
	// lines. Before the handshake there is nothing to correlate to, and inventing an id
	// per error would correlate to nothing at all, so the field stays empty.
	wire := toWire(err, c.connectionID)
	if wire.Code == codeInternalError {
		c.logger.Error("internal error",
			slog.String("connection_id", c.connectionID), slog.Any("error", err))
	}
	if len(id) == 0 {
		id = nullID
	}
	c.writeRaw(response{JSONRPC: jsonrpcVersion, ID: id, Error: wire})
}

// writeRaw serialises one message onto the socket, held to the frame limit (see frame).
func (c *conn) writeRaw(msg any) {
	line, err := c.frame(msg)
	if err != nil {
		c.logger.Error("encode an outgoing message", slog.Any("error", err))
		return
	}
	c.writeLine(line)
}

// writeLine writes one framed line, whole, between any other writer's lines.
func (c *conn) writeLine(line []byte) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if _, err := c.netConn.Write(line); err != nil {
		c.logger.Debug("write failed", slog.Any("error", err))
	}
}

// notify sends a daemon-to-client notification (API Spec §6).
func (c *conn) notify(method string, params any, seq uint64) {
	c.writeRaw(notification{
		JSONRPC: jsonrpcVersion, Method: method, Seq: seq, Params: params,
	})
}

func (c *conn) close() error {
	var err error
	c.closeOnce.Do(func() {
		close(c.closed)
		c.closeSubscriptions()
		// The socket first: a writer stuck on a client that stopped reading returns, and the
		// links that end next write nothing (REQ-API-006).
		err = c.netConn.Close()
		c.closeRelays()
	})
	return err
}

// tokenMatches compares in constant time. A byte-by-byte comparison on a local socket is
// a timing oracle an unprivileged process on the same machine can actually exploit.
func tokenMatches(want, got string) bool {
	return subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// invalidRequestID keeps the client's id when it sent one and answers with an explicit
// null when it did not (JSON-RPC 2.0 §5).
func invalidRequestID(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return nullID
	}
	return id
}

// fromAgent reports whether the connection's process runs inside an agent's terminal. A peer
// whose pid could not be read is taken for one: the methods it is refused are the user's.
func (c *conn) fromAgent() bool {
	check := c.server.cfg.AgentPeer
	if check == nil {
		return false
	}
	return c.agentAtAccept || c.peerPID <= 0 || check(c.peerPID)
}

// allowAgentPane enforces REQ-SEC-030: an agent-terminal peer may only address its own
// owning pane on state/metadata/explain RPCs.
func (c *conn) allowAgentPane(paneID string) error {
	if !c.fromAgent() {
		return nil
	}
	if c.peerPane == "" || paneID != c.peerPane {
		return fmt.Errorf("%w: an agent terminal may only address its own pane", ErrPermissionDenied)
	}
	return nil
}

// allowAgentNotification enforces REQ-SEC-030: an agent-terminal peer may only emit
// notifications scoped to its own owning pane.
func (c *conn) allowAgentNotification(source string) error {
	if !c.fromAgent() {
		return nil
	}
	if c.peerPane == "" || !sourceScopedToPane(source, c.peerPane) {
		return fmt.Errorf("%w: an agent terminal may only emit notifications scoped to its own pane", ErrPermissionDenied)
	}
	return nil
}

// isDeadline is a read stopped by its deadline: os.ErrDeadlineExceeded on a socket, a timeout of
// go-winio's own on a Windows pipe.
func isDeadline(err error) bool {
	var ne net.Error
	return errors.Is(err, os.ErrDeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

// clientCapabilities are the client's own capabilities as its hello gave them, as far as the
// daemon reads them: what the relay asks a host's daemon for in the client's name, so a host
// filters its panes' graphics for exactly the clients this daemon would (REQ-PLG-003).
func (c *conn) clientCapabilities() []string {
	if c.graphics {
		return []string{capabilityGraphics}
	}
	return nil
}
