package browseruse

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The takeover-stream relay (add-remote-takeover-viewer): the bridge between
// the browser-mcp CHILD process — where every stream session lives (the begin
// + screencast + input dispatch all run here, against the manager that holds
// the browser dir's ownership lock) — and the HOST process, whose public WS
// lane (internal/httpapi) must reach those sessions. The host's own manager
// is empty, so a lane binding cannot resolve in-process; instead the child
// serves a private relay socket and the host adapter dials it per session
// (the computeruse driver bridge precedent, internal/sandbox/machine_bridge.go;
// design D3's one-lane dumb-pipe rule survives intact: the relay adds no
// parsing, it only ferries bytes).
//
// Lifecycle: the listener binds at <BrowserDir>/takeover-stream.sock when the
// first stream session is created (the streamed begin path) and stays bound
// for the child's process lifetime once started — simpler than tracking the
// last session, and harmless: with no sessions, every attach answers
// unknown-session. The fixed path is safe because the child owns the browser
// dir's single-writer lock (AcquireBrowserLock), so exactly one child can ever
// hold the path; a stale socket from a crashed previous child is removed
// before the bind. CloseStreamRelay closes the listener, drops every attached
// connection, and removes the socket file — the child's graceful-shutdown
// call (runBrowserMCP) makes it the last writer of the path.
//
// Per-connection protocol (the PINNED contract the host adapter speaks):
//
//	Handshake — the client sends one line `ATTACH <sessionID>\n`; the server
//	answers `OK\n` and starts streaming, or `ERR <reason>\n` (bad-request,
//	unknown-session, already-attached — a second concurrent attach of the
//	same session) and closes.
//
//	Frames (server→client): each frame is one transport message
//	`[uint32 length big-endian][payload]`. The payload is the PINNED lane
//	frame format byte-identical — `[0x01][uint32 deviceWidth BE][uint32
//	deviceHeight BE][JPEG]`, exactly the bytes the stream pump produces
//	(stream.go). The length prefix is pure transport framing, the unix
//	stream's analogue of the WS lane's binary-message boundary; the adapter
//	strips it and hands the payload to the lane untouched.
//
//	Input (client→server): newline-delimited JSON, one lane TEXT input
//	message per line, bytes untouched. The relay feeds each line into the
//	session's input channel, so every message passes the SAME input gates as
//	the in-process lane (parse, session binding, protection refusal, fraction
//	mapping — stream_input.go).
//
// Suspension/teardown mapping (design D4's W1 resume semantics): the relay
// pumps the frames channel captured at attach — one generation per
// connection. When that generation ends (protection suspend or stream
// teardown) the channel closes and the relay closes the connection; the
// adapter mirrors the close onto its frames channel, which is the lane's
// protected/teardown signal. The lane re-binds (a fresh dial), and an ATTACH
// during a protection hold answers OK against the pending generation's
// still-empty frames channel — frames pending until the release resumes the
// stream on the same session id. Input keeps flowing (and being refused by
// the protection gate) regardless; the session's input channel is stable
// across generations. A session teardown also closes its attached
// connection directly (teardownLocked), so the lane learns the end promptly
// even mid-frame.

// TakeoverStreamSocketName is the relay socket's file name under the browser
// dir. Both sides of the bridge import the path from this package — the
// constant lives in exactly one place.
const TakeoverStreamSocketName = "takeover-stream.sock"

// TakeoverStreamSocketPath returns the relay socket path for a browser dir.
func TakeoverStreamSocketPath(browserDir string) string {
	return filepath.Join(browserDir, TakeoverStreamSocketName)
}

// relayHandshakeTimeout bounds the ATTACH handshake: a client that connects
// but never completes it holds only its own connection, not the session.
const relayHandshakeTimeout = 5 * time.Second

// relayMaxLine bounds one relay line (the ATTACH command and each input
// message). Input messages are tiny pointer/key JSON events; the lane's own
// maxTakeoverInput bounds them upstream, so anything over the line bound here
// is dropped rather than relayed.
const relayMaxLine = 64 << 10

// relayMaxFrame bounds one relayed frame's length. Pump-produced frames are
// JPEG screencast captures of a viewport — orders of magnitude smaller; a
// larger declared length is a corrupt or hostile peer and ends the
// connection instead of allocating for it.
const relayMaxFrame = 32 << 20

// The fixed handshake vocabulary (never page state, never free-form text —
// the package's fixed-reason-code rule).
const (
	relayReasonUnknownSession  = "unknown-session"
	relayReasonAlreadyAttached = "already-attached"
	relayReasonBadRequest      = "bad-request"
)

// streamRelay is the child's takeover relay: one unix listener over the
// browser dir, the per-session attach registry, and the goroutine
// bookkeeping to stop cleanly. Built by ensureStreamRelay on the first
// streamed begin; kept for the child's process lifetime.
type streamRelay struct {
	m    *manager
	path string
	ln   net.Listener

	mu        sync.Mutex
	attached  map[string]net.Conn // session id → its single attached connection
	wg        sync.WaitGroup
	closeOnce sync.Once
}

// ensureStreamRelay starts the manager's relay listener (once per manager):
// the streamed begin path calls it before creating the first stream session,
// so a session that exists is always reachable through the socket. The
// listener stays bound for the process lifetime once started (see the file
// comment); repeat calls are no-ops.
func (m *manager) ensureStreamRelay(browserDir string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.relay != nil {
		return nil
	}
	r, err := startStreamRelay(m, TakeoverStreamSocketPath(browserDir))
	if err != nil {
		return err
	}
	m.relay = r
	return nil
}

// startStreamRelay binds the relay socket and starts its accept loop. A stale
// socket file from a crashed previous child is removed first (the listener
// would otherwise refuse the bind) — the machine bridge's removeStaleSocket
// rule, safe here because the browser dir lock makes this child the only
// legitimate binder of the path.
func startStreamRelay(m *manager, path string) (*streamRelay, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("browser: remove stale takeover stream socket: %w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("browser: listen takeover stream socket: %w", err)
	}
	r := &streamRelay{
		m:        m,
		path:     path,
		ln:       ln,
		attached: map[string]net.Conn{},
	}
	r.wg.Add(1)
	go r.serve()
	return r, nil
}

// serve accepts relay connections until Close. Each connection runs its
// handshake and then its own pump pair.
func (r *streamRelay) serve() {
	defer r.wg.Done()
	for {
		conn, err := r.ln.Accept()
		if err != nil {
			return
		}
		r.wg.Add(1)
		go r.handle(conn)
	}
}

// Close stops the listener, closes every attached connection, waits for the
// handlers to drain, and removes the socket file. Safe to repeat.
func (r *streamRelay) Close() {
	r.closeOnce.Do(func() {
		_ = r.ln.Close()
		r.mu.Lock()
		for _, c := range r.attached {
			_ = c.Close()
		}
		r.attached = map[string]net.Conn{}
		r.mu.Unlock()
		_ = os.Remove(r.path)
		r.wg.Wait()
	})
}

// CloseStreamRelay closes the process manager's takeover relay (the browser-
// mcp child's graceful-shutdown path): the listener stops, attached
// connections drop, and the socket file is removed — the last writer of the
// path before process exit. A no-op when the relay never started.
func CloseStreamRelay() {
	managerInstance().closeStreamRelay()
}

func (m *manager) closeStreamRelay() {
	m.mu.Lock()
	r := m.relay
	m.relay = nil
	m.mu.Unlock()
	if r != nil {
		r.Close()
	}
}

// handle runs one relay connection: handshake, attach bookkeeping, then the
// pump pair. The frames pump is the writer goroutine (relay → client); the
// input reader runs in this goroutine (client → relay).
func (r *streamRelay) handle(conn net.Conn) {
	defer r.wg.Done()
	defer conn.Close()

	sid, ok := r.readAttach(conn)
	if !ok {
		return // the failure line was already written; nothing else to do
	}
	st := r.lookup(sid)
	if st == nil {
		r.reject(conn, relayReasonUnknownSession)
		return
	}
	if !r.claim(sid, conn) {
		r.reject(conn, relayReasonAlreadyAttached)
		return
	}

	// One generation per connection: the frames channel captured here is the
	// same snapshot an in-process lane's Stream hands out (the current
	// generation's channel — during a protection hold, the pending one).
	st.mu.Lock()
	frames := st.frames
	st.mu.Unlock()

	if _, err := io.WriteString(conn, "OK\n"); err != nil {
		r.release(sid, conn)
		return
	}

	// dead signals the connection's end in both directions: the pump closes
	// it when the generation ends, the input reader closes it when the client
	// drops. The claim releases BEFORE the conn close, so the client observes
	// EOF only after the session is re-attachable — the suspend→reattach
	// handoff has no ERR race.
	dead := make(chan struct{})
	var deadOnce sync.Once
	markDead := func() {
		deadOnce.Do(func() {
			r.release(sid, conn)
			close(dead)
			_ = conn.Close()
		})
	}

	// The frames pump: relay each generation frame as one length-prefixed
	// transport message. Generation end (suspend or teardown — the channel
	// closes) and stream teardown (st.done) both end the connection; a client
	// that stops reading only backpressures its own connection, never the
	// stream (the latest-frame slot keeps dropping upstream).
	go func() {
		defer markDead()
		for {
			select {
			case msg, ok := <-frames:
				if !ok {
					return
				}
				if err := writeRelayFrame(conn, msg); err != nil {
					return
				}
			case <-st.done:
				return
			case <-dead:
				return
			}
		}
	}()

	// The input reader: newline-delimited JSON in, the session's input
	// channel out — byte-identical into the SAME gates every in-process lane
	// message passes (stream_input.go). Backpressure into the client when the
	// dispatch loop wedges: the lane's input queue semantics, unchanged.
	_ = conn.SetReadDeadline(time.Time{})
	for {
		line, err := readRelayLine(conn)
		if err != nil {
			return
		}
		if len(line) > relayMaxLine || len(line) == 0 {
			continue
		}
		select {
		case st.input <- line:
		case <-dead:
			return
		}
	}
}

// readAttach reads and parses the handshake line. On any failure it writes
// the ERR line and answers ok=false.
func (r *streamRelay) readAttach(conn net.Conn) (string, bool) {
	_ = conn.SetReadDeadline(time.Now().Add(relayHandshakeTimeout))
	line, err := readRelayLine(conn)
	if err != nil {
		_ = conn.Close()
		return "", false
	}
	sid, ok := strings.CutPrefix(string(line), "ATTACH ")
	if !ok || strings.TrimSpace(sid) == "" || sid != strings.TrimSpace(sid) {
		r.reject(conn, relayReasonBadRequest)
		return "", false
	}
	return sid, true
}

// reject writes the fixed ERR line and closes.
func (r *streamRelay) reject(conn net.Conn, reason string) {
	_, _ = fmt.Fprintf(conn, "ERR %s\n", reason)
	_ = conn.Close()
}

// lookup resolves a stream session through the manager's registry (the same
// resolution an in-process lane's Stream performs).
func (r *streamRelay) lookup(sid string) *streamSession {
	r.m.mu.Lock()
	st := r.m.streams[sid]
	r.m.mu.Unlock()
	return st
}

// claim registers the connection as the session's single attached relay
// conn. A second concurrent attach of the same session is refused.
func (r *streamRelay) claim(sid string, conn net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, busy := r.attached[sid]; busy {
		return false
	}
	r.attached[sid] = conn
	return true
}

// release drops the attach claim (only if it is still this connection's).
func (r *streamRelay) release(sid string, conn net.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.attached[sid] == conn {
		delete(r.attached, sid)
	}
}

// closeSessionConns is the stream teardown's hook (teardownLocked, via the
// session's relay back-pointer): an ended session's attached connection
// closes so the lane learns the end promptly, even mid-frame write.
func (r *streamRelay) closeSessionConns(sid string) {
	r.mu.Lock()
	c, ok := r.attached[sid]
	r.mu.Unlock()
	if ok {
		_ = c.Close()
	}
}

// readRelayLine reads one newline-terminated line byte-by-byte — no read
// ahead, so a handshake read can never swallow frame bytes that follow, and
// an input read never slurps past its line into the peer's next write. A
// line that outgrows the bound is truncated at the bound (the oversized
// input is dropped by the caller's length check).
func readRelayLine(conn net.Conn) ([]byte, error) {
	var line []byte
	var one [1]byte
	for {
		if len(line) > relayMaxLine {
			return line, nil
		}
		n, err := conn.Read(one[:])
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		if one[0] == '\n' {
			return line, nil
		}
		line = append(line, one[0])
	}
}

// writeRelayFrame writes one length-prefixed transport frame: [uint32 BE
// length][the pinned lane frame bytes, untouched].
func writeRelayFrame(conn net.Conn, frame []byte) error {
	if len(frame) > relayMaxFrame {
		return fmt.Errorf("browser: relay frame of %d bytes exceeds the %d bound", len(frame), relayMaxFrame)
	}
	buf := make([]byte, 4+len(frame))
	binary.BigEndian.PutUint32(buf, uint32(len(frame)))
	copy(buf[4:], frame)
	_, err := conn.Write(buf)
	return err
}
