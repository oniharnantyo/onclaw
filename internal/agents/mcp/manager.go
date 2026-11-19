package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/mark3labs/mcp-go/mcp"
)

// Defaults for the manager's behavior knobs (design D7): connections idle
// out after ten minutes of disuse (stdio children and HTTP conns alike), a
// connect attempt is bounded at ten seconds (matching the probe bound), and a
// cached failed connection is retried after thirty seconds so a transient
// blip does not silence a server for a full idle TTL.
const (
	DefaultIdleTTL        = 10 * time.Minute
	DefaultConnectTimeout = 10 * time.Second
	DefaultErrorRetry     = 30 * time.Second
)

// Ref identifies one MCP server to connect to.
type Ref struct {
	ServerID string
	// Name is the server's display name (the naming pass's <server> segment).
	Name string
	// Conn is the server's dial settings; carried per call so cached entries
	// are validated against the current definition via Invalidate-on-write.
	Conn Connection
}

// key addresses one cached connection: the server id, plus the agent scope
// for per-agent entries (add-sandbox-seam task 3.1: the display-sandbox
// agents' per-agent adapter children — one entry per (server, agent); the
// empty agent addresses the process-wide shared entries exactly as before).
type key struct {
	serverID string
	agent    string
}

// ToolSource is the runner-facing seam of the connection cache: it yields the
// eino tools of one server, connecting on first use. *MCPManager implements
// it; runner tests inject fakes.
type ToolSource interface {
	// Tools returns the server's tool surface. A failed connection returns an
	// error; the caller decides how to degrade (design D7: skip and mark).
	Tools(ctx context.Context, ref Ref) ([]tool.BaseTool, error)
}

// cacheEntry is one cached connection: ready client + tools on success, or
// the failure for errored entries (negative cache with a short retry backoff).
type cacheEntry struct {
	conn      *connection // nil on error entries
	err       error       // set on error entries
	status    string      // StatusConnected / StatusError
	statusErr string      // failure message for errored entries
	toolCount int
	lastUsed  time.Time
	// ref is the definition the entry was connected with — the drift check
	// behind the per-agent cache (ToolsForAgent): a stored entry whose
	// connection no longer matches the current ref (the agent re-resolved to
	// a sandbox instance on another socket) is dropped and reconnected, so a
	// stale child never serves a moved socket. Shared entries carry it too
	// but never re-validate (config writes invalidate them explicitly).
	ref *Ref
}

// connectCall is the per-key singleflight record: concurrent first Gets for
// the same server share one connection attempt.
type connectCall struct {
	ready chan struct{}
	entry *cacheEntry
}

// MCPManager caches MCP connections per server, connecting lazily on first
// use and reaping idle entries on a TTL janitor. Every entry's Close reaps
// stdio child processes and tears down HTTP connections alike. Mutating
// config writes invalidate the cached entry via Invalidate; Close tears
// everything down at shutdown.
type MCPManager struct {
	idleTTL        time.Duration
	connectTimeout time.Duration
	errorRetry     time.Duration

	mu       sync.Mutex
	entries  map[key]*cacheEntry
	inflight map[key]*connectCall
	stop     chan struct{} // closed by Close to stop the janitor
	stopped  sync.WaitGroup

	// systems are the supervised system servers (design D6/D7;
	// add-computer-use design D2 generalizes the single field to a registry):
	// one supervisor per registered spec, in registration order, each keyed
	// by its spec's ID in the shared connection cache. Empty unless a
	// WithSystemServer* option configured one. The supervisors share this
	// manager's mutex and stop channel.
	systems []*systemSupervisor
	// manualSupervision keeps the supervisors' loop goroutines from starting,
	// so tests drive ticks by hand. In-package test seam only.
	manualSupervision bool

	// connector dials ref's connection; production wires the mcp-go factory
	// (connect). A seam so unit tests can stub the transport layer.
	connector func(ctx context.Context, ref Ref) (*connection, error)
}

// ManagerOption configures an MCPManager.
type ManagerOption func(*MCPManager)

// WithIdleTTL overrides the idle-reaper TTL. Zero or negative selects the
// default.
func WithIdleTTL(d time.Duration) ManagerOption {
	return func(m *MCPManager) {
		if d > 0 {
			m.idleTTL = d
		}
	}
}

// WithConnectTimeout overrides the bounded connect window (dial, handshake,
// and tool listing).
func WithConnectTimeout(d time.Duration) ManagerOption {
	return func(m *MCPManager) {
		if d > 0 {
			m.connectTimeout = d
		}
	}
}

// WithErrorRetry overrides how long a cached failed connection is reused
// before the next Get attempts a reconnect.
func WithErrorRetry(d time.Duration) ManagerOption {
	return func(m *MCPManager) {
		if d > 0 {
			m.errorRetry = d
		}
	}
}

// withConnector swaps the dialing function (in-package test seam only).
func withConnector(fn func(ctx context.Context, ref Ref) (*connection, error)) ManagerOption {
	return func(m *MCPManager) {
		if fn != nil {
			m.connector = fn
		}
	}
}

// withManualSupervision keeps the system supervisor's loop goroutine from
// starting so tests drive ticks by hand (in-package test seam only).
func withManualSupervision() ManagerOption {
	return func(m *MCPManager) {
		m.manualSupervision = true
	}
}

// NewMCPManager builds the manager and starts its idle janitor. With the
// WithSystemServer* options it also starts each registered system server's
// supervisor, which spawns the child at init (add-computer-use design D2:
// one supervisor per registered spec).
func NewMCPManager(opts ...ManagerOption) *MCPManager {
	m := &MCPManager{
		idleTTL:        DefaultIdleTTL,
		connectTimeout: DefaultConnectTimeout,
		errorRetry:     DefaultErrorRetry,
		entries:        make(map[key]*cacheEntry),
		inflight:       make(map[key]*connectCall),
		stop:           make(chan struct{}),
	}
	m.connector = func(ctx context.Context, ref Ref) (*connection, error) {
		return connect(ctx, ref.Conn)
	}
	for _, opt := range opts {
		opt(m)
	}
	m.stopped.Add(1)
	go m.janitor()
	if !m.manualSupervision {
		for _, s := range m.systems {
			s.start()
		}
	}
	return m
}

// janitor sweeps idle entries on a ticker pinned to half the idle TTL
// (clamped so tests with tiny TTLs sweep promptly and production never
// ticks faster than twice a minute for no benefit).
func (m *MCPManager) janitor() {
	defer m.stopped.Done()
	interval := m.idleTTL / 2
	if interval > 30*time.Second {
		interval = 30 * time.Second
	}
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			m.sweepIdle()
		}
	}
}

// sweepIdle closes and drops entries whose last access exceeds the idle TTL.
// A supervised system server's entry is exempt: its supervisor keeps that
// child warm by design (spawned at init so the first action pays no spawn
// cost), and reaping it would kill the child just to have the supervisor
// respawn it.
func (m *MCPManager) sweepIdle() {
	m.mu.Lock()
	if m.idleTTL <= 0 {
		m.mu.Unlock()
		return
	}
	now := time.Now()
	var expired []key
	for k, e := range m.entries {
		// The supervised exemption is the shared entry's alone: a per-agent
		// entry (add-sandbox-seam) is an unsupervised connection whatever its
		// server id, so its idle child reaps like any other.
		if k.agent == "" && m.supervised(k.serverID) {
			continue
		}
		if now.Sub(e.lastUsed) > m.idleTTL {
			expired = append(expired, k)
		}
	}
	closing := make(map[key]*cacheEntry, len(expired))
	for _, k := range expired {
		closing[k] = m.entries[k]
		delete(m.entries, k)
	}
	m.mu.Unlock()

	for k, e := range closing {
		closeClient(k, e)
	}
}

// Tools implements ToolSource: cache hit returns the cached tools and touches
// the entry's idle clock; miss connects (bounded by the connect timeout),
// handshakes, and lists tools once per key — concurrent first Gets share one
// attempt through the per-key singleflight record. A supervised system
// server is the exception: its entry is owned by its supervisor (spawned at
// init, respawned with backoff), so a miss or a stale error returns the
// supervisor's state instead of dialing — a spawn attempt outside the
// supervisor's backoff bookkeeping would bypass its crash-loop cap.
func (m *MCPManager) Tools(ctx context.Context, ref Ref) ([]tool.BaseTool, error) {
	k := key{serverID: ref.ServerID}

	if m.supervised(ref.ServerID) {
		m.mu.Lock()
		e, ok := m.entries[k]
		m.mu.Unlock()
		if !ok || e.err != nil {
			if ok && e.err != nil {
				return nil, e.err
			}
			return nil, fmt.Errorf("%s system server is starting", ref.ServerID)
		}
		return e.conn.tools, nil
	}

	return m.cachedTools(ctx, ref, k, false)
}

// ToolsForAgent returns one agent's per-agent tool surface for the given
// definition (add-sandbox-seam task 3.1): the display-sandbox agents' adapter
// children, one cached connection per (server, agent), connected lazily and
// reaped by the same idle TTL as any unsupervised entry — a spawned-at-
// registration child is part of the sandbox's lazy posture, not a warm
// singleton. A stored entry whose connection no longer matches ref (the
// agent re-resolved to a sandbox instance on another socket) is dropped and
// reconnected, so a stale child never serves a moved socket. The caller
// passes a per-agent ref: a ref whose ServerID names a supervised system
// server is dialed per agent anyway — the agent scope keys the entry.
func (m *MCPManager) ToolsForAgent(ctx context.Context, ref Ref, agentID string) ([]tool.BaseTool, error) {
	return m.cachedTools(ctx, ref, key{serverID: ref.ServerID, agent: agentID}, true)
}

// cachedTools is the unsupervised connection flow shared by the per-server
// and per-agent caches: cached hit (re-validated against the ref when
// revalidate says so), negative-cache window on errored entries, and a
// per-key singleflight connect on miss. A dropped stale entry's client
// closes under the usual watchdog before the fresh dial.
func (m *MCPManager) cachedTools(ctx context.Context, ref Ref, k key, revalidate bool) ([]tool.BaseTool, error) {
	m.mu.Lock()
	if e, ok := m.entries[k]; ok {
		// Errored entries are negatively cached for errorRetry only: a
		// transient failure must not silence the server for a full idle TTL.
		if e.err == nil && (!revalidate || sameDial(e.ref, ref)) {
			e.lastUsed = time.Now()
			m.mu.Unlock()
			return e.conn.tools, nil
		}
		if e.err != nil && time.Since(e.lastUsed) < m.errorRetry {
			m.mu.Unlock()
			return nil, e.err
		}
		delete(m.entries, k)
		if e.err == nil {
			// Stale but healthy: retire it outside the lock before the fresh
			// dial (the entry's child still runs until the close lands).
			go closeClient(k, e)
		}
	}
	if call, ok := m.inflight[k]; ok {
		m.mu.Unlock()
		<-call.ready
		if call.entry.err != nil {
			return nil, call.entry.err
		}
		return call.entry.conn.tools, nil
	}
	call := &connectCall{ready: make(chan struct{})}
	m.inflight[k] = call
	m.mu.Unlock()

	entry := m.connect(ctx, ref)

	m.mu.Lock()
	delete(m.inflight, k)
	m.entries[k] = entry
	m.mu.Unlock()
	call.entry = entry
	close(call.ready)

	if entry.err != nil {
		return nil, entry.err
	}
	return entry.conn.tools, nil
}

// sameDial reports whether the stored entry's definition still dials the same
// child: transport, command, and argv decide the spawn (the per-agent
// adapter's coordination-contract argv); env, headers, and OAuth state are
// dial-time details a drifted entry re-resolves anyway on reconnect.
func sameDial(stored *Ref, ref Ref) bool {
	if stored == nil {
		return false
	}
	s, r := stored.Conn, ref.Conn
	if s.Transport != r.Transport || s.Command != r.Command ||
		len(s.Args) != len(r.Args) || s.URL != r.URL {
		return false
	}
	for i := range s.Args {
		if s.Args[i] != r.Args[i] {
			return false
		}
	}
	return true
}

// Invoke calls one tool on a supervised system server directly, carrying the
// given metadata as the call's _meta — the per-call channel the parent
// stamps the calling session's workspace screenshots directory through
// (internal/browseruse.MetaScreenshotDir), so the child writes captures
// inside the model's workspace jail. argsJSON passes through verbatim, and
// the result is the same unwrapped payload text the listed eino tools'
// InvokableRun returns (mcp-result-unwrapping), so callers parse both
// identically. System refs only: third-party servers have no meta contract.
// The call counts toward the owning supervisor's in-flight gauge like every
// listed tool's invocation.
func (m *MCPManager) Invoke(ctx context.Context, ref Ref, name, argsJSON string, meta map[string]any) (string, error) {
	sup, ok := m.systemSupervisor(ref.ServerID)
	if !ok {
		return "", fmt.Errorf("mcp invoke: %s does not carry the system server's meta contract", ref.Name)
	}
	m.mu.Lock()
	e, ok := m.entries[key{serverID: ref.ServerID}]
	m.mu.Unlock()
	if !ok || e.err != nil || e.conn == nil {
		return "", fmt.Errorf("mcp invoke: %s system server is not ready", ref.ServerID)
	}
	return sup.invokeWithMeta(ctx, e.conn, name, argsJSON, meta)
}

// InvokeForAgent is the per-agent mirror of [MCPManager.Invoke]
// (add-sandbox-seam task 3.1): one direct tool call on the agent's cached
// per-agent connection, carrying the given metadata as the call's _meta —
// the same per-call channel the parent stamps the session's screenshots
// directory through. The semantics mirror the supervisor's meta-carrying
// invoke exactly (empty arguments become an empty object, the unwrapped
// payload text is the result, a transport failure or server-side error
// result is an error). No supervisor owns these entries — there is no
// in-flight gauge or idle-boundary restart to defer against; a drifted or
// reaped entry answers not-ready and the next ToolsForAgent reconnects.
func (m *MCPManager) InvokeForAgent(ctx context.Context, ref Ref, agentID, name, argsJSON string, meta map[string]any) (string, error) {
	m.mu.Lock()
	e, ok := m.entries[key{serverID: ref.ServerID, agent: agentID}]
	m.mu.Unlock()
	if !ok || e.err != nil || e.conn == nil {
		return "", fmt.Errorf("mcp invoke: %s agent %s connection is not ready", ref.ServerID, agentID)
	}
	if argsJSON == "" {
		argsJSON = "{}"
	}
	var mcpMeta *mcp.Meta
	if meta != nil {
		mcpMeta = mcp.NewMetaFromMap(meta)
	}
	result, err := e.conn.client.CallTool(ctx, mcp.CallToolRequest{
		Request: mcp.Request{
			Method: "tools/call",
		},
		Params: mcp.CallToolParams{
			Name:      name,
			Arguments: json.RawMessage(argsJSON),
			Meta:      mcpMeta,
		},
	})
	if err != nil {
		return "", fmt.Errorf("failed to call mcp tool: %w", err)
	}
	marshaled, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("failed to marshal mcp tool result: %w", err)
	}
	if result.IsError {
		return "", fmt.Errorf("failed to call mcp tool, mcp server return error: %s", marshaled)
	}
	return unwrapResultEnvelope(string(marshaled)), nil
}

// connect dials ref within the connect timeout and returns the entry to
// cache — success or failure alike (design D7: the failure is cached as an
// errored entry, never propagated as a run failure). The definition rides
// the entry so the per-agent drift check (ToolsForAgent) can compare it.
func (m *MCPManager) connect(ctx context.Context, ref Ref) *cacheEntry {
	cctx, cancel := context.WithTimeout(ctx, m.connectTimeout)
	defer cancel()
	conn, err := m.connector(cctx, ref)
	if err != nil {
		return &cacheEntry{
			err:       err,
			status:    StatusError,
			statusErr: err.Error(),
			lastUsed:  time.Now(),
			ref:       &ref,
		}
	}
	return &cacheEntry{
		conn:      conn,
		status:    StatusConnected,
		toolCount: len(conn.tools),
		lastUsed:  time.Now(),
		ref:       &ref,
	}
}

// Status reports the outcome of the entry's most recent connection attempt:
// status (StatusConnected/Error), the failure message, and the tool count.
// Dropped (invalidated or reaped) entries return ok=false. Reads never
// disturb the entry's idle clock.
func (m *MCPManager) Status(serverID string) (status, statusErr string, toolCount int, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[key{serverID: serverID}]
	if !ok {
		return "", "", 0, false
	}
	return e.status, e.statusErr, e.toolCount, true
}

// Invalidate drops the cached entry for serverID and closes its connection,
// reaping any stdio child. Called on every mutating config write (update,
// delete, disable) so config changes take effect immediately (design D7).
// The supervised system server's key is a no-op: it has no store row, no
// mutating write can address it (the settings service rejects the id), and
// its lifecycle belongs to the supervisor — config changes reach it through
// the supervisor's idle-boundary restart instead. Unknown keys are no-ops.
func (m *MCPManager) Invalidate(serverID string) {
	if m.supervised(serverID) {
		slog.Debug("invalidate ignored for the supervised system server", "server_id", serverID)
		return
	}
	k := key{serverID: serverID}
	m.mu.Lock()
	e, ok := m.entries[k]
	if ok {
		delete(m.entries, k)
	}
	m.mu.Unlock()
	if ok {
		closeClient(k, e)
	}
}

// Close stops the janitor, stops every system server's supervisor, closes
// every cached connection in parallel, and empties the cache. Used by the
// composition root's shutdown path.
func (m *MCPManager) Close() {
	m.mu.Lock()
	select {
	case <-m.stop:
		// Already closed.
	default:
		close(m.stop)
	}
	for _, s := range m.systems {
		s.markStopped()
	}
	entries := m.entries
	m.entries = make(map[key]*cacheEntry)
	m.inflight = make(map[key]*connectCall)
	m.mu.Unlock()

	var wg sync.WaitGroup
	for k, e := range entries {
		wg.Add(1)
		go func(k key, e *cacheEntry) {
			defer wg.Done()
			closeClient(k, e)
		}(k, e)
	}
	wg.Wait()
	m.stopped.Wait()
}

// closeClient tears down one entry's client. mcp-go's stdio Close closes
// stdin and waits for the child to exit, so a wedged server could block
// forever; the close runs under a watchdog that logs and moves on — the
// orphan dies with its own idle timer (design D7 risk note).
func closeClient(k key, e *cacheEntry) {
	if e == nil || e.conn == nil || e.conn.client == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		if err := e.conn.client.Close(); err != nil {
			slog.Debug("mcp client close failed", "server_id", k.serverID, "error", err)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		slog.Warn("mcp client close timed out; abandoning", "server_id", k.serverID)
	}
}

// String renders a key for logs.
func (k key) String() string {
	return k.serverID
}
