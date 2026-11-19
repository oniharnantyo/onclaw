//go:build server

package cli

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/httpapi"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// The public front's route table (add-remote-takeover-viewer task 2.1,
// design D3): the takeover stream lane mounts under /v1/takeover/ behind the
// SAME BearerGate wrap as /v1/files/ and /v1/machines/ — uncredentialed
// requests are rejected at the gate, credentialed ones dispatch into the
// httpapi handler with the takeover backend wired, and the backend receives
// the parsed stream session id. The lane's own wire contract and the gate's
// credential matrix are pinned by the httpapi suite (takeover_test.go,
// takeover_gate_test.go) and server_gate_test.go; here the mount and the
// Deps wiring.

// recordingTakeoverBackend is the lane's backend stand-in: it records the
// session ids it was asked to bind and answers ok=false (the fixed-404
// shape the real backend gives unknown and ended ids).
type recordingTakeoverBackend struct {
	mu    sync.Mutex
	calls []string
}

func (b *recordingTakeoverBackend) Stream(_ context.Context, sessionID string) (<-chan []byte, chan<- []byte, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls = append(b.calls, sessionID)
	return nil, nil, false, nil
}

func (b *recordingTakeoverBackend) bound() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.calls...)
}

// newPublicMuxUnderTest builds the production route table over a fake device
// store, the files handler with the recording takeover backend, and a
// teapot proxy stand-in; files.Stop runs on test cleanup (the retention
// janitor and its partials root).
func newPublicMuxUnderTest(t *testing.T, token string) (http.Handler, *recordingTakeoverBackend) {
	t.Helper()
	backend := &recordingTakeoverBackend{}
	files := httpapi.New(httpapi.Deps{Takeover: backend})
	t.Cleanup(files.Stop)
	mux := newPublicMux(BearerGate(token, newFakeSessions()), fake.New().Devices(), files,
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTeapot) // the proxy stand-in's unmistakable answer
		}))
	return mux, backend
}

// serveMuxRequest drives one request through the mux.
func serveMuxRequest(t *testing.T, h http.Handler, method, target, authHeader string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// TestNewPublicMux_TakeoverLaneBehindTheGate pins the takeover mount shape:
// the lane rides the same BearerGate as its sibling native routes, the gate
// covers it before any dispatch (a rejected request never reaches the
// backend), a credentialed stream lookup carries the parsed session id into
// the wired backend, and the route answers the fixed shapes — 404 for an
// unknown session, 405 for a wrong method on the stream path, 404 for every
// other path under the prefix (session existence never leaks through wrong
// paths; design D3).
func TestNewPublicMux_TakeoverLaneBehindTheGate(t *testing.T) {
	const token = "s3cret"
	// A well-formed stream session id — the 128-bit hex mint the child's
	// begin result carries, which is what the route keys on.
	const streamSession = "0123456789abcdef0123456789abcdef"

	// Each subtest builds its own route table and recording backend so the
	// call records never bleed across cases.
	t.Run("uncredentialed stream request is rejected at the gate", func(t *testing.T) {
		h, backend := newPublicMuxUnderTest(t, token)
		rec := serveMuxRequest(t, h, http.MethodGet, "/v1/takeover/"+streamSession+"/stream", "")
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.Empty(t, backend.bound(), "a rejected request must not reach the backend")
	})

	t.Run("wrong credential is rejected at the gate", func(t *testing.T) {
		h, backend := newPublicMuxUnderTest(t, token)
		rec := serveMuxRequest(t, h, http.MethodGet, "/v1/takeover/"+streamSession+"/stream", "Bearer wrong")
		require.Equal(t, http.StatusUnauthorized, rec.Code)
		require.Empty(t, backend.bound())
	})

	t.Run("credentialed stream lookup binds through the wired backend", func(t *testing.T) {
		h, backend := newPublicMuxUnderTest(t, token)
		rec := serveMuxRequest(t, h, http.MethodGet, "/v1/takeover/"+streamSession+"/stream", "Bearer "+token)
		require.Equal(t, http.StatusNotFound, rec.Code,
			"the unknown session answers the fixed 404, not the proxy branch")
		require.Equal(t, []string{streamSession}, backend.bound(),
			"the backend received the parsed stream session id")
	})

	t.Run("wrong method on the stream path answers 405 before the backend", func(t *testing.T) {
		h, backend := newPublicMuxUnderTest(t, token)
		rec := serveMuxRequest(t, h, http.MethodPost, "/v1/takeover/"+streamSession+"/stream", "Bearer "+token)
		require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
		require.Empty(t, backend.bound())
	})

	t.Run("every other path under the prefix is the fixed 404", func(t *testing.T) {
		h, backend := newPublicMuxUnderTest(t, token)
		rec := serveMuxRequest(t, h, http.MethodGet, "/v1/takeover/"+streamSession, "Bearer "+token)
		require.Equal(t, http.StatusNotFound, rec.Code)
		require.Empty(t, backend.bound())
	})

	t.Run("the sibling native routes ride the same gate shape", func(t *testing.T) {
		h, _ := newPublicMuxUnderTest(t, token)
		rec := serveMuxRequest(t, h, http.MethodPost, "/v1/files/uploads", "")
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "files mount gated")
		rec = serveMuxRequest(t, h, http.MethodGet, "/v1/machines/agent/display/websockify", "")
		assert.Equal(t, http.StatusUnauthorized, rec.Code, "machines mount gated")
	})

	t.Run("the gated fallback still answers other paths", func(t *testing.T) {
		h, _ := newPublicMuxUnderTest(t, token)
		rec := serveMuxRequest(t, h, http.MethodGet, "/some/proxied/path", "Bearer "+token)
		assert.Equal(t, http.StatusTeapot, rec.Code, "the proxy stand-in answered through the gate")
	})
}

// TestTakeoverStreamBackend_MissingSocket pins the idle-host shape: with no
// relay socket at the browser dir (nothing ever streamed, or the child is
// down), the dialing backend answers ok=false with no error — exactly the
// shape the lane's fixed 404 keys on. The live-session path is pinned by the
// browseruse relay suite (relay_test.go) against the real child-side relay.
func TestTakeoverStreamBackend_MissingSocket(t *testing.T) {
	backend := takeoverStreamBackend{browserDir: t.TempDir()}
	frames, input, ok, err := backend.Stream(context.Background(), "0123456789abcdef0123456789abcdef")
	require.NoError(t, err)
	require.False(t, ok, "a missing relay socket answers ok=false — the lane's fixed 404")
	require.Nil(t, frames)
	require.Nil(t, input)
}

// fakeRelayServer is the child relay's protocol stand-in for the adapter
// tests: it serves the pinned handshake and framing on a temp unix socket
// without any browseruse machinery. Every accepted connection is handled in
// its own goroutine.
type fakeRelayServer struct {
	sockPath string
	ln       net.Listener

	mu         sync.Mutex
	attachCmds []string
	conns      []net.Conn
	inputLines chan string
	frame      []byte // the payload to push after OK (empty: push nothing)
	reply      string // the handshake reply override (empty: "OK")
}

func newFakeRelayServer(t *testing.T) *fakeRelayServer {
	t.Helper()
	// macOS caps unix socket paths at 104 bytes; t.TempDir's tree-shaped
	// names overflow the bound, so a flat short temp name hosts the socket.
	dir, err := os.MkdirTemp("", "buddies-tk-")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, browseruse.TakeoverStreamSocketName)
	ln, err := net.Listen("unix", sock)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	s := &fakeRelayServer{
		sockPath:   sock,
		ln:         ln,
		inputLines: make(chan string, 16),
	}
	go s.serve()
	return s
}

func (s *fakeRelayServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeRelayServer) handle(conn net.Conn) {
	defer conn.Close()
	s.mu.Lock()
	s.conns = append(s.conns, conn)
	s.mu.Unlock()

	s.mu.Lock()
	reply := s.reply
	frame := s.frame
	s.mu.Unlock()

	line, err := s.readLineE(conn)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.attachCmds = append(s.attachCmds, line)
	s.mu.Unlock()

	if reply == "" {
		reply = "OK\n"
	}
	if _, err := conn.Write([]byte(reply)); err != nil {
		return
	}
	if reply != "OK\n" {
		return // the pinned protocol: ERR and close
	}
	if len(frame) > 0 {
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], uint32(len(frame)))
		if _, err := conn.Write(hdr[:]); err != nil {
			return
		}
		if _, err := conn.Write(frame); err != nil {
			return
		}
	}
	// Drain input lines until the peer drops.
	for {
		line, err := s.readLineE(conn)
		if err != nil {
			return
		}
		select {
		case s.inputLines <- line:
		default:
		}
	}
}

func (s *fakeRelayServer) readLineE(conn net.Conn) (string, error) {
	var line []byte
	var one [1]byte
	for {
		n, err := conn.Read(one[:])
		if err != nil {
			return "", err
		}
		if one[0] == '\n' {
			return string(line), nil
		}
		if n > 0 {
			line = append(line, one[0])
		}
		if len(line) > 4096 {
			return "", errors.New("line too long")
		}
	}
}

func (s *fakeRelayServer) attachCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.attachCmds)
}

// dropConns closes every connection the fake accepted — the child-relay
// conn-close the adapter's frames-channel close must mirror. Closing the
// listener alone never touches already-accepted connections.
func (s *fakeRelayServer) dropConns() {
	s.mu.Lock()
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

// TestTakeoverStreamBackend_RelayHandshakeAndBridge walks the adapter's
// happy path against the protocol stand-in: dial, ATTACH handshake, a
// byte-identical frame payload relayed onto the frames channel, an input
// channel message landing on the connection as one newline-delimited JSON
// line, and the child closing the connection propagating onto the frames
// channel close (the lane's teardown signal).
func TestTakeoverStreamBackend_RelayHandshakeAndBridge(t *testing.T) {
	s := newFakeRelayServer(t)
	s.mu.Lock()
	s.frame = []byte{0x01, 0x00, 0x00, 0x05, 0x00, 0x00, 0x00, 0x02, 0xD0, 0xAA, 0xBB}
	s.mu.Unlock()

	backend := takeoverStreamBackend{browserDir: filepath.Dir(s.sockPath)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames, input, ok, err := backend.Stream(ctx, "0123456789abcdef0123456789abcdef")
	require.NoError(t, err)
	require.True(t, ok)
	require.NotNil(t, frames)
	require.NotNil(t, input)

	require.Equal(t, []string{"ATTACH 0123456789abcdef0123456789abcdef"}, s.attachCmds,
		"the handshake carries the pinned command and the parsed session id")

	// The frame payload arrives byte-identical: the length-prefix transport
	// framing is stripped at the adapter, the pinned lane format rides whole.
	select {
	case got := <-frames:
		require.Equal(t, s.frame, got, "the payload must relay byte-identical")
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the relayed frame")
	}

	// Input flows out as one newline-delimited JSON line.
	msg := []byte(`{"sid":"0123456789abcdef0123456789abcdef","type":"pointer"}`)
	input <- msg
	select {
	case got := <-s.inputLines:
		require.Equal(t, string(msg), got, "input relays byte-identical, one line per message")
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the relayed input line")
	}

	// The child closing the connection (generation end, teardown, death)
	// propagates onto the frames channel close — the lane's teardown signal.
	s.dropConns()
	select {
	case _, open := <-frames:
		require.False(t, open, "the frames channel must close when the relay conn closes")
	case <-time.After(3 * time.Second):
		t.Fatal("the frames channel never closed after the relay conn died")
	}
}

// TestTakeoverStreamBackend_RefusedHandshake pins the ERR mapping: a refused
// attach (unknown session, second concurrent attach) answers ok=false with
// no error — the lane's fixed 404, with no half-open lane state.
func TestTakeoverStreamBackend_RefusedHandshake(t *testing.T) {
	s := newFakeRelayServer(t)
	s.mu.Lock()
	s.reply = "ERR unknown-session\n"
	s.mu.Unlock()

	backend := takeoverStreamBackend{browserDir: filepath.Dir(s.sockPath)}
	frames, input, ok, err := backend.Stream(context.Background(), "no-such-id")
	require.NoError(t, err)
	require.False(t, ok, "an ERR reply answers ok=false — the lane's fixed 404")
	require.Nil(t, frames)
	require.Nil(t, input)
}
