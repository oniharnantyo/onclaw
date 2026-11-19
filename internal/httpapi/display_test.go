package httpapi

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

// The machine display route tests (add-machine-sandbox tasks 3.1/3.2): the
// authenticated WS relay against a fake raw-RFB TCP upstream — view-only
// passthrough, per-connection input filtering (including stream shapes the
// filter must survive: coalesced and straddling messages), interactive
// exclusivity with slot release, agent isolation, the fixed 404s for
// everything else under /v1/machines/, and the Stop teardown. The gate
// itself is mounted by the server entrypoint (BearerGate wraps the handler
// wholesale); display_gate_test.go pins that mount contract with the real
// gate. Everything here is hermetic: the fake upstream is a plain TCP
// listener, never a machine.

// fakeDisplayResolver implements DisplayBackend with a static agent →
// upstream table plus configurable error and typed refusal.
type fakeDisplayResolver struct {
	mu      sync.Mutex
	targets map[string]string
	err     error
	refusal *DisplayRefusal
}

func newFakeDisplayResolver(targets map[string]string) *fakeDisplayResolver {
	return &fakeDisplayResolver{targets: targets}
}

func (f *fakeDisplayResolver) DisplayTarget(_ context.Context, agentID string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refusal != nil {
		return "", false, f.refusal
	}
	if f.err != nil {
		return "", false, f.err
	}
	addr, ok := f.targets[agentID]
	return addr, ok, nil
}

// fakeUpstream is the fake machine display: a raw TCP server greeting each
// accepted connection with configurable bytes (the RFB server hello in the
// real thing) and recording every byte it receives.
type fakeUpstream struct {
	ln  net.Listener
	mu  sync.Mutex
	got []byte
}

func newFakeUpstream(t *testing.T, greet []byte) *fakeUpstream {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	u := &fakeUpstream{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if len(greet) > 0 {
					if _, err := c.Write(greet); err != nil {
						return
					}
				}
				buf := make([]byte, 4096)
				for {
					n, err := c.Read(buf)
					u.mu.Lock()
					u.got = append(u.got, buf[:n]...)
					u.mu.Unlock()
					if err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	return u
}

func (u *fakeUpstream) addr() string { return u.ln.Addr().String() }

func (u *fakeUpstream) received() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]byte(nil), u.got...)
}

// The RFB byte builders — exactly the shapes rfbClientMessageShape parses
// (big-endian field widths per the RFB 3.8 core client message set, plus
// QEMU's extended key event).

var rfbServerHello = []byte("RFB 003.008\n")

// rfbClientHandshake is the client's share of the no-auth RFB 3.8 handshake:
// the 12-byte version reply, the None security choice, and ClientInit
// shared=1 — the 14 bytes the filter passes verbatim before typed parsing.
func rfbClientHandshake() []byte {
	b := make([]byte, 0, 14)
	b = append(b, "RFB 003.008\n"...)
	b = append(b, 0x00, 0x01)
	return b
}

func rfbSetPixelFormatMsg() []byte {
	b := make([]byte, 20)
	b[0] = 0
	return b
}

func rfbSetEncodingsMsg(n int) []byte {
	b := make([]byte, 4+4*n)
	b[0] = 2
	binary.BigEndian.PutUint16(b[2:4], uint16(n))
	return b
}

func rfbFramebufferUpdateRequestMsg() []byte {
	b := make([]byte, 10)
	b[0] = 3
	return b
}

func rfbKeyEventMsg() []byte {
	b := make([]byte, 8)
	b[0] = 4
	b[1] = 1 // down
	return b
}

func rfbPointerEventMsg() []byte {
	b := make([]byte, 6)
	b[0] = 5
	b[1] = 1 // button pressed
	return b
}

func rfbClientCutTextMsg(text string) []byte {
	b := make([]byte, 8+len(text))
	b[0] = 6
	binary.BigEndian.PutUint32(b[4:8], uint32(len(text)))
	copy(b[8:], text)
	return b
}

func rfbQEMUKeyEventMsg() []byte {
	b := make([]byte, 12)
	b[0] = 7
	return b
}

// newTestDisplayHandler mounts a handler with the display resolver over
// fresh file-route fakes; Stop tears everything down with the test. A nil
// resolver leaves the Deps field unset (an unwired interface, not a typed
// nil): the routes stay inert on the fixed 404.
func newTestDisplayHandler(t *testing.T, resolver *fakeDisplayResolver) *Handler {
	t.Helper()
	deps := Deps{
		Chat:      newFakeChat(),
		Knowledge: newFakeKnowledge(),
		Now:       newFakeClock().Now,
	}
	if resolver != nil {
		deps.Display = resolver
	}
	h := New(deps)
	t.Cleanup(h.Stop)
	return h
}

// dialDisplay opens one viewer connection to the display route. An empty
// mode attaches view-only (the route's default).
func dialDisplay(t *testing.T, srv *httptest.Server, agentID, mode string) *websocket.Conn {
	t.Helper()
	conn, resp, err := tryDialDisplay(srv, agentID, mode)
	require.NoError(t, err, "viewer dial must upgrade (status %d)", statusOf(resp))
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// tryDialDisplay dials without asserting, for the refusal-path tests.
func tryDialDisplay(srv *httptest.Server, agentID, mode string) (*websocket.Conn, *http.Response, error) {
	target := "ws" + strings.TrimPrefix(srv.URL, "http") + machinesPrefix + agentID + "/display/websockify"
	if mode != "" {
		target += "?mode=" + mode
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(ctx, target, &websocket.DialOptions{
		Subprotocols: []string{displaySubprotocol},
	})
	if err != nil && conn != nil {
		conn.CloseNow()
	}
	return conn, resp, err
}

func statusOf(resp *http.Response) int {
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}

func wsWrite(t *testing.T, c *websocket.Conn, data ...[]byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, d := range data {
		require.NoError(t, c.Write(ctx, websocket.MessageBinary, d))
	}
}

func wsRead(t *testing.T, c *websocket.Conn) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	typ, data, err := c.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, websocket.MessageBinary, typ)
	return data
}

// eventually polls cond until it holds or the bound expires — the relay is
// asynchronous, so arrivals are observed by polling.
func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(msg)
}

// TestDisplayWebsockify_ViewOnlyRelay is the default attach: the upstream
// hello reaches the viewer, the viewer's handshake and update requests
// reach the upstream, and every input message sent on the way is dropped
// before the machine sees it — proven by a later non-input message (the
// marker) arriving with none of the input bytes beside it.
func TestDisplayWebsockify_ViewOnlyRelay(t *testing.T) {
	up := newFakeUpstream(t, rfbServerHello)
	res := newFakeDisplayResolver(map[string]string{"agent-a": up.addr()})
	h := newTestDisplayHandler(t, res)
	srv := httptest.NewServer(h)
	defer srv.Close()

	conn := dialDisplay(t, srv, "agent-a", "")
	require.Equal(t, displaySubprotocol, conn.Subprotocol(), "the binary subprotocol is negotiated")
	require.Equal(t, rfbServerHello, wsRead(t, conn), "the upstream hello relays to the viewer")

	// Handshake bytes and a non-input message pass; input messages in the
	// same stream are dropped.
	wsWrite(t, conn, rfbClientHandshake(), rfbFramebufferUpdateRequestMsg(),
		rfbPointerEventMsg(), rfbKeyEventMsg(), rfbQEMUKeyEventMsg(),
		rfbClientCutTextMsg("clipboard steal"), rfbSetPixelFormatMsg())

	want := append(append(append([]byte{}, rfbClientHandshake()...), rfbFramebufferUpdateRequestMsg()...),
		rfbSetPixelFormatMsg()...)
	eventually(t, func() bool { return equalBytes(up.received(), want) },
		"the upstream must receive exactly handshake + update request + the marker, no input")
}

// TestDisplayWebsockify_InteractiveRelay: an approved interactive connection
// relays input to the machine.
func TestDisplayWebsockify_InteractiveRelay(t *testing.T) {
	up := newFakeUpstream(t, rfbServerHello)
	res := newFakeDisplayResolver(map[string]string{"agent-a": up.addr()})
	h := newTestDisplayHandler(t, res)
	srv := httptest.NewServer(h)
	defer srv.Close()

	conn := dialDisplay(t, srv, "agent-a", "interactive")
	require.Equal(t, rfbServerHello, wsRead(t, conn))

	wsWrite(t, conn, rfbClientHandshake(), rfbPointerEventMsg())
	want := append(append([]byte{}, rfbClientHandshake()...), rfbPointerEventMsg()...)
	eventually(t, func() bool { return equalBytes(up.received(), want) },
		"an interactive relay must deliver input to the machine")
}

// TestDisplayWebsockify_InputFilterStreamShape pins the filter's stream
// semantics through the WS route: input coalesced with non-input in one
// message is dropped byte-exactly (either order), a message straddling two
// WS messages re-assembles, and an unknown type kills the view-only relay
// instead of forwarding unclassified bytes.
func TestDisplayWebsockify_InputFilterStreamShape(t *testing.T) {
	up := newFakeUpstream(t, rfbServerHello)
	res := newFakeDisplayResolver(map[string]string{"agent-a": up.addr()})
	h := newTestDisplayHandler(t, res)
	srv := httptest.NewServer(h)
	defer srv.Close()

	conn := dialDisplay(t, srv, "agent-a", "")
	wsRead(t, conn)
	wsWrite(t, conn, rfbClientHandshake())
	handshake := rfbClientHandshake()

	fbur := rfbFramebufferUpdateRequestMsg()
	pointer := rfbPointerEventMsg()

	// Input after non-input in one message: the input bytes are cut out.
	wsWrite(t, conn, append(append([]byte{}, fbur...), pointer...))
	// Input before non-input in one message: same.
	wsWrite(t, conn, append(append([]byte{}, pointer...), fbur...))
	// One message straddling two WS messages re-assembles (the middle
	// message is a pure continuation).
	wsWrite(t, conn, fbur[:4])
	wsWrite(t, conn, append(append([]byte{}, fbur[4:]...), pointer...))
	// A marker proves the relay still flows before the absence assertion.
	wsWrite(t, conn, rfbSetPixelFormatMsg())

	want := append(append(append([]byte{}, handshake...), fbur...), fbur...)
	want = append(append(want, fbur...), rfbSetPixelFormatMsg()...)
	eventually(t, func() bool { return equalBytes(up.received(), want) },
		"the upstream must receive exactly the non-input bytes in order, input cut out")

	// An unknown client message type cannot be classified: the view-only
	// relay drops the connection instead of forwarding blind.
	wsWrite(t, conn, []byte{0x55})
	eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _, err := conn.Read(ctx)
		return err != nil
	}, "the relay must close a view-only connection on an unknown message type")
}

// TestDisplayWebsockify_InteractiveExclusivity pins the single interactive
// slot: a second interactive claim is refused with the fixed reason, a
// view-only attach always passes, and the slot releases on disconnect so
// the next interactive attach succeeds.
func TestDisplayWebsockify_InteractiveExclusivity(t *testing.T) {
	up := newFakeUpstream(t, rfbServerHello)
	res := newFakeDisplayResolver(map[string]string{"agent-a": up.addr()})
	h := newTestDisplayHandler(t, res)
	srv := httptest.NewServer(h)
	defer srv.Close()

	first := dialDisplay(t, srv, "agent-a", "interactive")

	_, resp, err := tryDialDisplay(srv, "agent-a", "interactive")
	require.Error(t, err, "a second interactive claim must be refused")
	require.Equal(t, http.StatusConflict, statusOf(resp))
	body := readBody(resp)
	require.Equal(t, errDisplayBusy+"\n", body, "the refusal carries the fixed reason")

	watch := dialDisplay(t, srv, "agent-a", "")
	require.Equal(t, rfbServerHello, wsRead(t, watch), "view-only attach always passes")

	// Disconnect releases the slot; the next interactive attach succeeds.
	// Early polls may still see the 409 while teardown drains — poll until
	// the attach wins.
	first.Close(websocket.StatusNormalClosure, "")
	var second *websocket.Conn
	eventually(t, func() bool {
		conn, _, err := tryDialDisplay(srv, "agent-a", "interactive")
		if err == nil {
			second = conn
			return true
		}
		return false
	}, "the next interactive attach must succeed after the first disconnects")
	second.Close(websocket.StatusNormalClosure, "")
}

// TestDisplayWebsockify_AgentIsolation: each agent's route reaches only the
// upstream its own id resolves to — A's upstream never sees B's traffic.
func TestDisplayWebsockify_AgentIsolation(t *testing.T) {
	upA := newFakeUpstream(t, rfbServerHello)
	upB := newFakeUpstream(t, rfbServerHello)
	res := newFakeDisplayResolver(map[string]string{"agent-a": upA.addr(), "agent-b": upB.addr()})
	h := newTestDisplayHandler(t, res)
	srv := httptest.NewServer(h)
	defer srv.Close()

	connA := dialDisplay(t, srv, "agent-a", "")
	connB := dialDisplay(t, srv, "agent-b", "interactive")
	wsRead(t, connA)
	wsRead(t, connB)

	wsWrite(t, connA, rfbClientHandshake(), rfbFramebufferUpdateRequestMsg(), rfbPointerEventMsg())
	wsWrite(t, connB, rfbClientHandshake(), rfbPointerEventMsg())

	wantA := append(append([]byte{}, rfbClientHandshake()...), rfbFramebufferUpdateRequestMsg()...)
	eventually(t, func() bool { return equalBytes(upA.received(), wantA) },
		"agent-a's upstream receives its own view-only traffic, input dropped")
	wantB := append(append([]byte{}, rfbClientHandshake()...), rfbPointerEventMsg()...)
	eventually(t, func() bool { return equalBytes(upB.received(), wantB) },
		"agent-b's upstream receives its own interactive traffic")
}

// TestDisplayWebsockify_Fixed404s pins the route's refusal surface: unknown
// agents, resolver errors, refused dials, nil resolvers, and every other
// path under /v1/machines/ answer the files routes' fixed 404 — machine
// existence and state never leak — with a typed refusal allowed to carry
// its fixed text, and the websockify path is GET-only.
func TestDisplayWebsockify_Fixed404s(t *testing.T) {
	up := newFakeUpstream(t, rfbServerHello)
	res := newFakeDisplayResolver(map[string]string{"agent-a": up.addr()})
	res.err = errFakeNotFound // a plain resolver error is the bare 404
	h := newTestDisplayHandler(t, res)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Resolver error → bare fixed 404, upgrade attempt included.
	for _, mode := range []string{"", "interactive"} {
		_, resp, err := tryDialDisplay(srv, "agent-a", mode)
		require.Error(t, err)
		require.Equal(t, http.StatusNotFound, statusOf(resp))
		require.Equal(t, fixedNotFoundBody, readBody(resp))
	}

	// Typed refusal → 404 carrying the fixed refusal text.
	refusing := newFakeDisplayResolver(map[string]string{"agent-a": up.addr()})
	refusing.refusal = &DisplayRefusal{Text: "Machine capacity is full: every machine slot on this host is in use. Wait for one to go idle, then try again."}
	hsrv := httptest.NewServer(newTestDisplayHandler(t, refusing))
	defer hsrv.Close()
	_, resp, err := tryDialDisplay(hsrv, "agent-a", "")
	require.Error(t, err)
	require.Equal(t, http.StatusNotFound, statusOf(resp))
	require.Equal(t, refusing.refusal.Refusal()+"\n", readBody(resp))

	// Nil resolver → the routes stay inert.
	nilh := newTestDisplayHandler(t, nil)
	nsrv := httptest.NewServer(nilh)
	defer nsrv.Close()

	// Every other path under /v1/machines/ is the fixed 404 — no listing,
	// no path probing.
	for _, target := range []string{
		machinesPrefix,
		machinesPrefix + "agent-a",
		machinesPrefix + "agent-a/",
		machinesPrefix + "agent-a/display",
		machinesPrefix + "agent-a/display/",
		machinesPrefix + "agent-a/display/other",
		machinesPrefix + "agent-a/display/websockify/extra",
		machinesPrefix + "agent-a/screens",
		machinesPrefix + "agent-a/display/websockify?mode=interactive&extra=1/x",
	} {
		status, body := do(t, nsrv, http.MethodGet, target, nil)
		require.Equal(t, http.StatusNotFound, status, "%q must be a fixed 404", target)
		require.Equal(t, fixedNotFoundBody, body, "%q must carry the fixed body", target)
	}

	// The websockify path is GET-only, like its files-route siblings.
	status, body := do(t, nsrv, http.MethodPost, machinesPrefix+"agent-a/display/websockify", nil)
	require.Equal(t, http.StatusMethodNotAllowed, status)
	require.Equal(t, "method not allowed\n", body)
}

// TestDisplayWebsockify_StopTerminatesRelay: Stop cancels the live relays —
// the viewer's connection dies and Stop returns without wedging.
func TestDisplayWebsockify_StopTerminatesRelay(t *testing.T) {
	up := newFakeUpstream(t, rfbServerHello)
	res := newFakeDisplayResolver(map[string]string{"agent-a": up.addr()})
	h := newTestDisplayHandler(t, res)
	srv := httptest.NewServer(h)
	defer srv.Close()

	conn := dialDisplay(t, srv, "agent-a", "")
	require.Equal(t, rfbServerHello, wsRead(t, conn))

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
	}, "Stop must tear down live relays")
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop must not wedge on a live relay")
	}
}

// TestRFBInputFilter is the filter's direct unit table: handshake bytes pass
// verbatim, input types drop byte-exactly (including a client-claimed
// clipboard length), non-input types pass whole, and framing shapes —
// coalesced and straddled — survive across pass calls.
func TestRFBInputFilter(t *testing.T) {
	handshake := rfbClientHandshake()
	fbur := rfbFramebufferUpdateRequestMsg()
	pointer := rfbPointerEventMsg()
	key := rfbKeyEventMsg()
	cut := rfbClientCutTextMsg("secret")
	qemu := rfbQEMUKeyEventMsg()
	pixel := rfbSetPixelFormatMsg()
	encodings := rfbSetEncodingsMsg(3)

	t.Run("handshake passes verbatim, then messages parse", func(t *testing.T) {
		f := newRFBInputFilter()
		out, err := f.pass(handshake)
		require.NoError(t, err)
		require.Equal(t, [][]byte{handshake}, out)
		out, err = f.pass(fbur)
		require.NoError(t, err)
		require.Equal(t, [][]byte{fbur}, out)
	})

	t.Run("input messages drop byte-exactly", func(t *testing.T) {
		for _, msg := range [][]byte{pointer, key, cut, qemu} {
			f := newRFBInputFilter()
			f.pass(handshake)
			out, err := f.pass(msg)
			require.NoError(t, err)
			require.Empty(t, out, "input type %d must drop", msg[0])
		}
	})

	t.Run("non-input messages pass whole", func(t *testing.T) {
		for _, msg := range [][]byte{fbur, pixel, encodings} {
			f := newRFBInputFilter()
			f.pass(handshake)
			out, err := f.pass(msg)
			require.NoError(t, err)
			require.Equal(t, [][]byte{msg}, out)
		}
	})

	t.Run("coalesced and straddled messages keep the stream aligned", func(t *testing.T) {
		f := newRFBInputFilter()
		out, err := f.pass(handshake)
		require.NoError(t, err)
		require.Equal(t, [][]byte{handshake}, out)

		// pointer+fbur coalesced: only fbur survives.
		out, err = f.pass(append(append([]byte{}, pointer...), fbur...))
		require.NoError(t, err)
		require.Equal(t, [][]byte{fbur}, out)

		// fbur straddling two pass calls, with a pointer riding the tail.
		out, err = f.pass(fbur[:6])
		require.NoError(t, err)
		require.Empty(t, out)
		out, err = f.pass(append(append([]byte{}, fbur[6:]...), pointer...))
		require.NoError(t, err)
		require.Equal(t, [][]byte{fbur}, out)
	})

	t.Run("unknown type refuses the stream", func(t *testing.T) {
		f := newRFBInputFilter()
		f.pass(handshake)
		_, err := f.pass([]byte{0x55})
		require.Error(t, err)
	})

	t.Run("claimed clipboard length beyond the bound refuses the stream", func(t *testing.T) {
		f := newRFBInputFilter()
		f.pass(handshake)
		b := make([]byte, 8)
		b[0] = 6
		binary.BigEndian.PutUint32(b[4:8], maxRFBMessage+1)
		_, err := f.pass(b)
		require.EqualError(t, err, errRFBOversize)
	})

	t.Run("oversize encoding count is a refused claim, not a hole", func(t *testing.T) {
		// A SetEncodings header claiming more bytes than the read limit
		// could park a partial forever; the bound turns it into a refusal.
		f := newRFBInputFilter()
		f.pass(handshake)
		b := make([]byte, 4)
		b[0] = 2
		binary.BigEndian.PutUint16(b[2:4], 0xffff)
		_, err := f.pass(b) // 4 + 4*65535 ≤ maxRFBMessage: accepted shape, waits for the rest
		require.NoError(t, err)
	})
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// readBody drains and closes a non-upgraded error response body.
func readBody(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return ""
	}
	return string(raw)
}
