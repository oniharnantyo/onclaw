package httpapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

// The takeover stream lane tests (add-remote-takeover-viewer tasks 2.2/2.3):
// the authenticated WS relay against a fake TakeoverStreamBackend — pinned
// wire-format frames passing through byte-identical, input JSON relaying
// byte-identical, the lane's only framing sanity (binary and oversize
// messages drop), the close semantics (backend teardown closes at 1000,
// disconnect during dispatch cleans up without leaking the backend's sink,
// Stop tears live lanes down), the fixed 404s for everything else under
// /v1/takeover/, and no goroutine left behind. The gate itself is mounted
// by the server entrypoint; takeover_gate_test.go pins that mount contract
// with the real gate. Everything here is hermetic: the fake backend is
// channel plumbing, never a browser session.

// fakeTakeoverSession is one live fake stream session — the backend side of
// the lane contract (TakeoverStreamBackend.Stream's returns, plus the
// teardown discipline the contract pins: the backend watches the lane
// context for lane death and CLOSES the frames channel on teardown).
type fakeTakeoverSession struct {
	frames chan []byte // the backend's frame source — closed on teardown
	input  chan []byte // the backend's input sink — the lane sends into it

	closeFrames sync.Once
	gated       bool          // record exactly one input, then stall until release
	release     chan struct{} // unblocks the gated drain (the dispatch-stall test)

	mu        sync.Mutex
	ctx       context.Context // the lane context the backend watches
	bound     bool
	dead      bool // the lane context canceled — lane death observed
	gotInput  [][]byte
	drainDone chan struct{} // closed when the sink drain goroutine exits
}

func newFakeTakeoverSession(gated bool) *fakeTakeoverSession {
	return &fakeTakeoverSession{
		frames:  make(chan []byte),
		input:   make(chan []byte),
		release: make(chan struct{}),
		gated:   gated,
	}
}

// bind wires one Stream call: the teardown watcher (lane death closes
// frames, per the contract) and the sink drain (the dispatch side in the
// real backend, task 1.3).
func (s *fakeTakeoverSession) bind(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bound {
		return
	}
	s.bound = true
	s.ctx = ctx
	s.drainDone = make(chan struct{})

	go func() {
		<-ctx.Done()
		s.mu.Lock()
		s.dead = true
		s.mu.Unlock()
		s.closeFrames.Do(func() { close(s.frames) })
	}()

	go func() {
		defer close(s.drainDone)
		for {
			select {
			case msg := <-s.input:
				s.record(msg)
				if s.gated {
					// The sink stalls: the drain stops receiving, so the
					// lane's next dispatch parks against it.
					select {
					case <-s.release:
						s.gated = false
					case <-ctx.Done():
						return
					}
				}
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (s *fakeTakeoverSession) record(msg []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gotInput = append(s.gotInput, append([]byte(nil), msg...))
}

// inputs returns the sink's received messages, byte-identical as delivered.
func (s *fakeTakeoverSession) inputs() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([][]byte, len(s.gotInput))
	copy(out, s.gotInput)
	return out
}

// tornDown reports lane death: the lane context canceled.
func (s *fakeTakeoverSession) tornDown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dead
}

// push sends one frame from the backend side.
func (s *fakeTakeoverSession) push(frame []byte) {
	s.frames <- frame
}

// resolve is the backend-initiated teardown (task 1.1's resolve path): the
// frames channel closes, the lane answers 1000, and the lane's cancellation
// then reaches the watcher.
func (s *fakeTakeoverSession) resolve() {
	s.closeFrames.Do(func() { close(s.frames) })
}

// autoFrames streams one frame per tick from the backend side until lane
// death — the screencast pump in miniature.
func (s *fakeTakeoverSession) autoFrames(interval time.Duration, frame []byte) {
	ctx := s.boundCtx()
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				select {
				case s.frames <- frame:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
}

func (s *fakeTakeoverSession) boundCtx() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ctx
}

// fakeTakeoverBackend implements TakeoverStreamBackend over a static
// session table with a configurable Stream error.
type fakeTakeoverBackend struct {
	mu       sync.Mutex
	sessions map[string]*fakeTakeoverSession
	err      error
}

func newFakeTakeoverBackend(sessions map[string]*fakeTakeoverSession) *fakeTakeoverBackend {
	return &fakeTakeoverBackend{sessions: sessions}
}

func (f *fakeTakeoverBackend) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeTakeoverBackend) Stream(ctx context.Context, sessionID string) (<-chan []byte, chan<- []byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, nil, false, f.err
	}
	sess, ok := f.sessions[sessionID]
	if !ok {
		return nil, nil, false, nil
	}
	sess.bind(ctx)
	return sess.frames, sess.input, true, nil
}

// newTestTakeoverHandler mounts a handler with the takeover backend over
// fresh file-route fakes; Stop tears everything down with the test. A nil
// backend leaves the Deps field unset (an unwired interface, not a typed
// nil): the route stays inert on the fixed 404.
func newTestTakeoverHandler(t *testing.T, backend *fakeTakeoverBackend) *Handler {
	t.Helper()
	deps := Deps{
		Chat:      newFakeChat(),
		Knowledge: newFakeKnowledge(),
		Now:       newFakeClock().Now,
	}
	if backend != nil {
		deps.Takeover = backend
	}
	h := New(deps)
	t.Cleanup(h.Stop)
	return h
}

// dialTakeover opens one lane connection to the stream route.
func dialTakeover(t *testing.T, srv *httptest.Server, sessionID string) *websocket.Conn {
	t.Helper()
	conn, resp, err := tryDialTakeover(srv, sessionID)
	require.NoError(t, err, "the lane dial must upgrade (status %d)", statusOf(resp))
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// tryDialTakeover dials without asserting, for the refusal-path tests.
func tryDialTakeover(srv *httptest.Server, sessionID string) (*websocket.Conn, *http.Response, error) {
	target := "ws" + strings.TrimPrefix(srv.URL, "http") + takeoverPrefix + sessionID + "/stream"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, target, nil)
	if err != nil && conn != nil {
		conn.CloseNow()
	}
	return conn, resp, err
}

// wsWriteText writes text messages (the lane's input direction).
func wsWriteText(t *testing.T, c *websocket.Conn, msgs ...[]byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, m := range msgs {
		require.NoError(t, c.Write(ctx, websocket.MessageText, m))
	}
}

// wsCloseCode reads until the connection closes and returns the close code
// the peer answered with.
func wsCloseCode(t *testing.T, c *websocket.Conn) websocket.StatusCode {
	t.Helper()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _, err := c.Read(ctx)
		cancel()
		if err != nil {
			code := websocket.CloseStatus(err)
			require.NotEqual(t, websocket.StatusCode(-1), code, "expected a WebSocket close, got %v", err)
			return code
		}
	}
}

// takeoverFrame builds one pinned wire frame: [0x01][uint32 deviceWidth BE]
// [uint32 deviceHeight BE][JPEG bytes] — the format the lane relays
// untouched.
func takeoverFrame(width, height uint32, jpeg []byte) []byte {
	b := make([]byte, 9+len(jpeg))
	b[0] = 0x01
	binary.BigEndian.PutUint32(b[1:5], width)
	binary.BigEndian.PutUint32(b[5:9], height)
	copy(b[9:], jpeg)
	return b
}

// The input JSON builders — the wire contract's pointer and key events,
// marshaled once client-side so the relay assertions compare the exact
// bytes the lane received (the lane parses nothing).
func pointerInputJSON(t *testing.T, sid, action string, xf, yf float64, buttons int) []byte {
	t.Helper()
	b, err := json.Marshal(struct {
		Sid     string  `json:"sid"`
		Type    string  `json:"type"`
		Action  string  `json:"action"`
		Xf      float64 `json:"xf"`
		Yf      float64 `json:"yf"`
		Buttons int     `json:"buttons"`
	}{Sid: sid, Type: "pointer", Action: action, Xf: xf, Yf: yf, Buttons: buttons})
	require.NoError(t, err)
	return b
}

func keyInputJSON(t *testing.T, sid, action, key, text string, modifiers int) []byte {
	t.Helper()
	b, err := json.Marshal(struct {
		Sid       string `json:"sid"`
		Type      string `json:"type"`
		Action    string `json:"action"`
		Key       string `json:"key"`
		Text      string `json:"text,omitempty"`
		Modifiers int    `json:"modifiers"`
	}{Sid: sid, Type: "key", Action: action, Key: key, Text: text, Modifiers: modifiers})
	require.NoError(t, err)
	return b
}

// TestTakeoverStream_RelayFramesAndInput is the lane's happy path: pinned
// wire-format frames arrive byte-identical, input JSON arrives at the
// backend's sink byte-identical and in order, no subprotocol is negotiated,
// and the lane's only framing sanity holds — binary messages and oversize
// texts drop without disturbing the relay (the marker after them still
// lands). The client then drops and the backend observes lane death.
func TestTakeoverStream_RelayFramesAndInput(t *testing.T) {
	sess := newFakeTakeoverSession(false)
	backend := newFakeTakeoverBackend(map[string]*fakeTakeoverSession{"sess-1": sess})
	h := newTestTakeoverHandler(t, backend)
	srv := httptest.NewServer(h)
	defer srv.Close()

	conn := dialTakeover(t, srv, "sess-1")
	require.Empty(t, conn.Subprotocol(), "the lane negotiates no subprotocol")

	// Frames pass through byte-identical, in order.
	f1 := takeoverFrame(1280, 800, []byte{0xFF, 0xD8, 0xFF, 0xD9})
	f2 := takeoverFrame(640, 480, []byte{0x01, 0x02, 0x03})
	sess.push(f1)
	sess.push(f2)
	require.Equal(t, f1, wsRead(t, conn), "frame 1 relays byte-identical")
	require.Equal(t, f2, wsRead(t, conn), "frame 2 relays byte-identical")

	// Input relays byte-identical, in order — the lane parses nothing.
	in1 := pointerInputJSON(t, "sess-1", "move", 0.25, 0.5, 1)
	in2 := keyInputJSON(t, "sess-1", "down", "Enter", "", 0)
	wsWriteText(t, conn, in1, in2)
	eventually(t, func() bool {
		got := sess.inputs()
		return len(got) == 2 && equalBytes(got[0], in1) && equalBytes(got[1], in2)
	}, "the sink must receive exactly the two input messages, byte-identical, in order")

	// Framing sanity: a binary message and an oversize text drop, never
	// relayed; the marker input after them proves the lane still flows.
	wsWrite(t, conn, []byte{0x01, 0x02})
	wsWriteText(t, conn, make([]byte, maxTakeoverInput+1))
	marker := pointerInputJSON(t, "sess-1", "up", 0, 0, 0)
	wsWriteText(t, conn, marker)
	eventually(t, func() bool {
		got := sess.inputs()
		return len(got) == 3 && equalBytes(got[2], marker)
	}, "binary and oversize messages drop; the marker still relays")

	// The client drops: the lane tears down, the backend sees lane death.
	conn.CloseNow()
	eventually(t, sess.tornDown, "client disconnect must cancel the lane context")
}

// TestTakeoverStream_BackendTeardownClosesAt1000 is resolve during an
// active stream (task 2.3): the backend closes the frames channel, the
// client observes the lane close promptly at 1000 normal closure, the lane
// context cancels so the backend tears down, and no goroutine is left
// behind.
func TestTakeoverStream_BackendTeardownClosesAt1000(t *testing.T) {
	sess := newFakeTakeoverSession(false)
	backend := newFakeTakeoverBackend(map[string]*fakeTakeoverSession{"sess-1": sess})
	h := newTestTakeoverHandler(t, backend)

	base := runtime.NumGoroutine()
	srv := httptest.NewServer(h)

	conn := dialTakeover(t, srv, "sess-1")
	frame := takeoverFrame(800, 600, []byte{0xAA})
	sess.push(frame)
	require.Equal(t, frame, wsRead(t, conn), "the stream is live")

	// Resolve during the active stream: the backend closes frames — the
	// lane answers 1000 normal closure promptly.
	sess.resolve()
	require.Equal(t, websocket.StatusNormalClosure, wsCloseCode(t, conn), "backend teardown closes at 1000")
	eventually(t, sess.tornDown, "the lane must cancel the backend context after teardown")

	srv.Close()
	eventually(t, func() bool { return runtime.NumGoroutine() <= base+2 },
		"the lane must leave no goroutines behind")
}

// TestTakeoverStream_DisconnectDuringDispatch is disconnect mid-dispatch
// (task 2.3): the backend's sink stalls after one input, the lane's next
// dispatch parks against it, the client drops, and the frame pump's failure
// cancels the lane — unblocking the parked dispatch and ending the sink
// drain with exactly the inputs that were dispatched, nothing half-sent.
func TestTakeoverStream_DisconnectDuringDispatch(t *testing.T) {
	sess := newFakeTakeoverSession(true) // the sink records one input, then stalls
	backend := newFakeTakeoverBackend(map[string]*fakeTakeoverSession{"sess-1": sess})
	h := newTestTakeoverHandler(t, backend)

	base := runtime.NumGoroutine()
	srv := httptest.NewServer(h)

	conn := dialTakeover(t, srv, "sess-1")
	frame := takeoverFrame(1024, 768, []byte{0xBB, 0xCC})
	sess.autoFrames(5*time.Millisecond, frame)

	// Input #1 drains; the sink then stalls, parking the next dispatch.
	in1 := pointerInputJSON(t, "sess-1", "down", 0.5, 0.5, 1)
	in2 := keyInputJSON(t, "sess-1", "down", "a", "", 0)
	wsWriteText(t, conn, in1)
	eventually(t, func() bool { return len(sess.inputs()) == 1 }, "input #1 drains, the sink stalls")

	// The client drops mid-dispatch: input #2 lands in TCP while the lane is
	// parked on the stalled sink.
	wsWriteText(t, conn, in2)
	conn.CloseNow()

	// The frame pump notices the dead connection on its next frame and
	// cancels the lane — the parked dispatch unblocks, the sink drain ends.
	eventually(t, sess.tornDown, "the lane must cancel the backend context")
	eventually(t, func() bool {
		select {
		case <-sess.drainDone:
			return true
		default:
			return false
		}
	}, "the backend sink drain must exit, not leak")
	srv.Close()
	eventually(t, func() bool { return runtime.NumGoroutine() <= base+2 },
		"the lane must leave no goroutines behind")

	// Exactly input #1 was dispatched — the parked input #2 never reached
	// the sink.
	got := sess.inputs()
	require.Len(t, got, 1, "the parked input must not reach the sink")
	require.Equal(t, in1, got[0], "dispatched input is byte-identical")
}

// TestTakeoverStream_Fixed404s pins the route's refusal surface: unknown
// sessions (ok false), Stream errors, and nil backends answer the fixed 404
// as plain HTTP before any upgrade — session existence never leaks — every
// other path under /v1/takeover/ is the same fixed 404, and the stream
// route is GET-only with Allow: GET.
func TestTakeoverStream_Fixed404s(t *testing.T) {
	backend := newFakeTakeoverBackend(map[string]*fakeTakeoverSession{"sess-1": newFakeTakeoverSession(false)})
	h := newTestTakeoverHandler(t, backend)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Unknown session (ok false) → the bare fixed 404, pre-upgrade.
	_, resp, err := tryDialTakeover(srv, "unknown")
	require.Error(t, err)
	require.Equal(t, http.StatusNotFound, statusOf(resp))
	require.Equal(t, fixedNotFoundBody, readBody(resp))

	// A Stream error → the bare fixed 404 too.
	backend.setErr(errFakeNotFound)
	_, resp, err = tryDialTakeover(srv, "sess-1")
	require.Error(t, err)
	require.Equal(t, http.StatusNotFound, statusOf(resp))
	require.Equal(t, fixedNotFoundBody, readBody(resp))

	// Nil backend → the route stays inert.
	nilh := newTestTakeoverHandler(t, nil)
	nsrv := httptest.NewServer(nilh)
	defer nsrv.Close()
	_, resp, err = tryDialTakeover(nsrv, "sess-1")
	require.Error(t, err)
	require.Equal(t, http.StatusNotFound, statusOf(resp))
	require.Equal(t, fixedNotFoundBody, readBody(resp))

	// Every other path under /v1/takeover/ is the fixed 404 — no listing, no
	// path probing.
	for _, target := range []string{
		takeoverPrefix,
		takeoverPrefix + "sess-1",
		takeoverPrefix + "sess-1/",
		takeoverPrefix + "sess-1/streams",
		takeoverPrefix + "sess-1/stream/extra",
		takeoverPrefix + "//stream",
		takeoverPrefix + "sess-1/stream?x=1",
	} {
		status, body := do(t, nsrv, http.MethodGet, target, nil)
		require.Equal(t, http.StatusNotFound, status, "%q must be a fixed 404", target)
		require.Equal(t, fixedNotFoundBody, body, "%q must carry the fixed body", target)
	}

	// The stream path is GET-only, with the Allow header pointing at GET.
	req, err := http.NewRequest(http.MethodPost, nsrv.URL+takeoverPrefix+"sess-1/stream", nil)
	require.NoError(t, err)
	respPost, err := nsrv.Client().Do(req)
	require.NoError(t, err)
	defer respPost.Body.Close()
	require.Equal(t, http.StatusMethodNotAllowed, respPost.StatusCode)
	require.Equal(t, "GET", respPost.Header.Get("Allow"))
	require.Equal(t, "method not allowed\n", readBody(respPost))
}

// TestTakeoverStream_StopTerminatesLane: Stop cancels the live lane — the
// viewer's connection dies, the backend context cancels, and Stop returns
// without wedging.
func TestTakeoverStream_StopTerminatesLane(t *testing.T) {
	sess := newFakeTakeoverSession(false)
	backend := newFakeTakeoverBackend(map[string]*fakeTakeoverSession{"sess-1": sess})
	h := newTestTakeoverHandler(t, backend)
	srv := httptest.NewServer(h)
	defer srv.Close()

	conn := dialTakeover(t, srv, "sess-1")
	frame := takeoverFrame(800, 600, []byte{0xDD})
	sess.push(frame)
	require.Equal(t, frame, wsRead(t, conn), "the stream is live")

	done := make(chan struct{})
	go func() {
		h.Stop()
		close(done)
	}()
	eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _, err := conn.Read(ctx)
		return err != nil
	}, "Stop must tear down live takeover lanes")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop must not wedge on a live lane")
	}
	eventually(t, sess.tornDown, "Stop must cancel the backend context")
}
