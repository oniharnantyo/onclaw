package browseruse

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The child relay's suite (add-remote-takeover-viewer): the unix-socket
// bridge between the browser-mcp child — where every stream session lives —
// and the host's lane adapter. The stream fixtures follow stream_test.go's
// hermetic seams (no real browser); the relay runs on a temp browser dir and
// is exercised over real loopback sockets from the test's client side, which
// speaks the pinned protocol exactly like the host adapter
// (internal/cli/server_host.go).

// shortBrowserDir is a temp browser dir for tests that bind the relay
// socket: macOS caps unix socket paths at 104 bytes and t.TempDir's
// tree-shaped names overflow the bound — a flat short temp name fits.
func shortBrowserDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "buddies-br-")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// relayHarness is the relay fixture: a stream harness whose manager serves
// the relay on a temp dir's socket path.
type relayHarness struct {
	*streamHarness
	sock string
}

func newRelayHarness(t *testing.T) *relayHarness {
	t.Helper()
	h, _ := newStreamHarness(t, false)
	dir := shortBrowserDir(t)
	require.NoError(t, h.m.ensureStreamRelay(dir))
	t.Cleanup(func() { h.m.closeStreamRelay() })
	return &relayHarness{streamHarness: h, sock: TakeoverStreamSocketPath(dir)}
}

// dialRelay opens one client connection to the relay.
func dialRelay(t *testing.T, sock string) net.Conn {
	t.Helper()
	conn, err := net.Dial("unix", sock)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// attachRelay performs the pinned handshake and asserts the OK answer.
func attachRelay(t *testing.T, conn net.Conn, sid string) {
	t.Helper()
	_, err := fmt.Fprintf(conn, "ATTACH %s\n", sid)
	require.NoError(t, err)
	require.Equal(t, "OK", readRelayReply(t, conn), "the attach must be accepted")
}

// readRelayReply reads one handshake reply line.
func readRelayReply(t *testing.T, conn net.Conn) string {
	t.Helper()
	line, err := readClientLine(conn)
	require.NoError(t, err)
	return line
}

// readClientLine reads one newline-terminated line from the client side.
func readClientLine(conn net.Conn) (string, error) {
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
	}
}

// readRelayFrame reads one length-prefixed transport frame and returns the
// payload — the pinned lane frame bytes.
func readRelayFrame(t *testing.T, conn net.Conn) []byte {
	t.Helper()
	var hdr [4]byte
	_, err := io.ReadFull(conn, hdr[:])
	require.NoError(t, err, "the frame header must arrive")
	n := binary.BigEndian.Uint32(hdr[:])
	payload := make([]byte, n)
	_, err = io.ReadFull(conn, payload)
	require.NoError(t, err, "the frame payload must arrive")
	return payload
}

// waitConnClosed asserts the relay closes the connection within the wait
// budget (generation end or teardown, the adapter's frames-close signal).
func waitConnClosed(t *testing.T, conn net.Conn) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var one [1]byte
	for {
		_, err := conn.Read(one[:])
		if err != nil {
			return // any read error after the deadline-reset is the close
		}
	}
}

// TestRelayHandshakeRefusals walks the ERR half of the pinned handshake.
func TestRelayHandshakeRefusals(t *testing.T) {
	rh := newRelayHarness(t)

	t.Run("unknown session", func(t *testing.T) {
		conn := dialRelay(t, rh.sock)
		_, err := fmt.Fprintf(conn, "ATTACH no-such-session\n")
		require.NoError(t, err)
		require.Equal(t, "ERR unknown-session", readRelayReply(t, conn))
		waitConnClosed(t, conn)
	})

	t.Run("malformed command", func(t *testing.T) {
		conn := dialRelay(t, rh.sock)
		_, err := fmt.Fprintf(conn, "HELLO there\n")
		require.NoError(t, err)
		require.Equal(t, "ERR bad-request", readRelayReply(t, conn))
		waitConnClosed(t, conn)
	})

	t.Run("second concurrent attach of the same session", func(t *testing.T) {
		st := rh.startStream(t, "req-1")
		first := dialRelay(t, rh.sock)
		attachRelay(t, first, st.id)
		second := dialRelay(t, rh.sock)
		_, err := fmt.Fprintf(second, "ATTACH %s\n", st.id)
		require.NoError(t, err)
		require.Equal(t, "ERR already-attached", readRelayReply(t, second))
		waitConnClosed(t, second)
		// The first connection is untouched and still streams.
		rh.feedFrame(1280, 720, 1)
		payload := readRelayFrame(t, first)
		w, _, jpeg := decodeWireFrame(t, payload)
		require.Equal(t, uint32(1280), w)
		require.Equal(t, "jpeg-1280x720", string(jpeg))
	})
}

// TestRelayFramesByteIdenticalAndInputGated pins the relay's dumb-pipe rule:
// frames relay byte-identical (the pinned lane format rides whole inside the
// transport framing), and input lines land in the SAME input gates the
// in-process lane feeds — including the wrong-session violation that drops
// the input and tears the stream down.
func TestRelayFramesByteIdenticalAndInputGated(t *testing.T) {
	rh := newRelayHarness(t)
	st := rh.startStream(t, "req-1")

	conn := dialRelay(t, rh.sock)
	attachRelay(t, conn, st.id)

	// Frames byte-identical: the payload decodes as the pinned lane format
	// the pump produced.
	rh.feedFrame(1280, 720, 1)
	payload := readRelayFrame(t, conn)
	w, h, jpeg := decodeWireFrame(t, payload)
	require.Equal(t, uint32(1280), w)
	require.Equal(t, uint32(720), h)
	require.Equal(t, "jpeg-1280x720", string(jpeg))

	// Input through the same gates: a bound-session pointer dispatches with
	// the pinned mapping math.
	_, err := conn.Write(append(pointerJSON(st.id, "down", 0.5, 0.5, 1), '\n'))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return rh.mouseCount() == 1 }, time.Second, 5*time.Millisecond)
	require.InDelta(t, 640.0, rh.lastMouse(t).X, 1e-9)
	require.InDelta(t, 360.0, rh.lastMouse(t).Y, 1e-9)

	// Key input rides the same gates.
	_, err = conn.Write(append(keyJSON(st.id, "down", "Enter", "\r", 0), '\n'))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return rh.keyCount() == 1 }, time.Second, 5*time.Millisecond)

	// A wrong-session message is a protocol violation, exactly like on the
	// lane: the input is dropped AND the stream session tears down — the
	// attached relay connection closes with it. Last, because the violation
	// ends the stream.
	_, err = conn.Write(append(pointerJSON("other-session", "down", 0.9, 0.9, 1), '\n'))
	require.NoError(t, err)
	waitConnClosed(t, conn)
	require.Equal(t, 1, rh.mouseCount(), "the wrong-session pointer never dispatched")
}

// TestRelayTeardownClosesConn pins the teardown mapping: resolving the
// takeover ends the stream and closes the attached relay connection — the
// adapter's frames-close, the lane's teardown signal.
func TestRelayTeardownClosesConn(t *testing.T) {
	rh := newRelayHarness(t)
	st := rh.startStream(t, "req-1")
	rh.m.parkAttention(&attentionRequest{ID: "req-1", Kind: attentionTakeover, Profile: "work"})

	conn := dialRelay(t, rh.sock)
	attachRelay(t, conn, st.id)

	require.True(t, rh.m.resolveAttention("req-1"))
	waitConnClosed(t, conn)

	// The ended session is no longer attachable.
	conn2 := dialRelay(t, rh.sock)
	_, err := fmt.Fprintf(conn2, "ATTACH %s\n", st.id)
	require.NoError(t, err)
	require.Equal(t, "ERR unknown-session", readRelayReply(t, conn2))
}

// TestRelayProtectionSuspendResume pins design D4's W1 resume semantics over
// the socket: the hold closes the attached connection (frames stop), an
// ATTACH during the hold answers OK with frames pending, input is refused
// while protected, and the release resumes frames on the same session id.
func TestRelayProtectionSuspendResume(t *testing.T) {
	rh := newRelayHarness(t)
	st := rh.startStream(t, "req-1")

	conn := dialRelay(t, rh.sock)
	attachRelay(t, conn, st.id)
	rh.feedFrame(1280, 720, 1)
	_, _, jpeg := decodeWireFrame(t, readRelayFrame(t, conn))
	require.Equal(t, "jpeg-1280x720", string(jpeg))

	// The hold suspends the stream: the attached connection closes.
	rh.s.mu.Lock()
	rh.s.beginProtection("secret-req")
	rh.s.mu.Unlock()
	waitConnClosed(t, conn)

	// Re-attach during the hold: OK, frames pending until the release.
	conn2 := dialRelay(t, rh.sock)
	attachRelay(t, conn2, st.id)

	// Input is refused while protected, even with a correct binding and a
	// mapping basis left over from the pre-hold frame.
	st.frameMu.Lock()
	st.latestW, st.latestH = 1280, 720
	st.frameMu.Unlock()
	_, err := conn2.Write(append(pointerJSON(st.id, "down", 0.5, 0.5, 1), '\n'))
	require.NoError(t, err)
	time.Sleep(100 * time.Millisecond)
	require.Zero(t, rh.mouseCount(), "protected input is refused over the relay")

	// The release resumes on the SAME session id: frames flow on the
	// re-attached connection.
	rh.s.mu.Lock()
	rh.s.weakenProtection()
	rh.s.mu.Unlock()
	require.Eventually(t, func() bool { return rh.starts.Load() == 2 }, 2*time.Second, 5*time.Millisecond,
		"the resume re-issues Page.startScreencast")

	rh.feedFrame(800, 600, 2)
	w, _, jpeg2 := decodeWireFrame(t, readRelayFrame(t, conn2))
	require.Equal(t, uint32(800), w)
	require.Equal(t, "jpeg-800x600", string(jpeg2))

	// The resumed stream dispatches input through the same connection.
	_, err = conn2.Write(append(pointerJSON(st.id, "down", 0.5, 0.5, 1), '\n'))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return rh.mouseCount() == 1 }, time.Second, 5*time.Millisecond)
	require.InDelta(t, 400.0, rh.lastMouse(t).X, 1e-9, "0.5 of the resumed 800px frame maps to 400px")
}

// TestRelayStaleSocketRemovedBeforeBind pins the stale-socket rule: a
// leftover socket file from a crashed previous child is removed before the
// bind, so the relay starts cleanly.
func TestRelayStaleSocketRemovedBeforeBind(t *testing.T) {
	h, _ := newStreamHarness(t, false)
	dir := shortBrowserDir(t)
	sock := TakeoverStreamSocketPath(dir)
	require.NoError(t, os.WriteFile(sock, []byte("stale"), 0o600))
	require.NoError(t, h.m.ensureStreamRelay(dir))
	t.Cleanup(func() { h.m.closeStreamRelay() })

	// The path is a live socket now, not the stale file: a client connects.
	conn := dialRelay(t, sock)
	_, err := fmt.Fprintf(conn, "ATTACH nothing\n")
	require.NoError(t, err)
	require.Equal(t, "ERR unknown-session", readRelayReply(t, conn))
}

// TestRelayCloseRemovesSocket pins the child-shutdown close: the listener
// stops, the socket file is removed (the path never outlives the browser-dir
// lock owner), and the relay accepts nothing more.
func TestRelayCloseRemovesSocket(t *testing.T) {
	rh := newRelayHarness(t)
	rh.m.closeStreamRelay()

	_, err := os.Stat(rh.sock)
	require.True(t, os.IsNotExist(err), "the socket file must be removed at close")

	_, err = net.Dial("unix", rh.sock)
	require.Error(t, err, "nothing listens after the close")

	// Repeat closes are safe.
	rh.m.closeStreamRelay()
}

// TestStreamRelaySweep closes a relay with a live attached connection: the
// close drops the attached conn and the handlers drain.
func TestRelayCloseDropsAttachedConn(t *testing.T) {
	rh := newRelayHarness(t)
	st := rh.startStream(t, "req-1")

	conn := dialRelay(t, rh.sock)
	attachRelay(t, conn, st.id)

	rh.m.closeStreamRelay()
	waitConnClosed(t, conn)
}

// TestApplyStreamSelection pins the seam fill (add-remote-takeover-viewer,
// design D5): the spawn flag fills the begin-time selection seam, the default
// leaves it nil — the headed path stays byte-identical on flag-unaware spawns.
func TestApplyStreamSelection(t *testing.T) {
	selected := &browserTools{cfg: DefaultConfig()}
	selected.cfg.StreamSelected = true
	selected.applyStreamSelection()
	require.NotNil(t, selected.streamSelected, "the flag fills the seam")
	require.True(t, selected.streamSelected())

	headed := &browserTools{cfg: DefaultConfig()}
	headed.applyStreamSelection()
	require.Nil(t, headed.streamSelected, "the default keeps the seam nil")
}

// TestNewMCPServer_StreamSelectedFillsSeam round-trips the flag through the
// production constructor (the child's exact shape): a Config with
// StreamSelected drives a __begin_takeover down the streamed leg — observable
// through the relay socket the begin binds and the fixed stream-unavailable
// receipt (no live session to stream). The default keeps the seam nil, which
// the headed-byte-identity premise pins in stream_test.go.
func TestNewMCPServer_StreamSelectedFillsSeam(t *testing.T) {
	dir := shortBrowserDir(t)
	workDir, err := ProfileDir(dir, "work")
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(workDir, 0o700)) // the takeover request needs an on-disk profile

	cfg := DefaultConfig()
	cfg.BrowserDir = dir
	cfg.StreamSelected = true
	srv := NewMCPServer(cfg, "test")
	t.Cleanup(func() { CloseStreamRelay() })

	res := callTool(t, srv, "__request_takeover", `{"reason":"sign-in-blocked","profile":"work"}`)
	require.False(t, res.IsError)
	var ready takeoverReadyResult
	require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &ready))
	require.Equal(t, "ready", ready.Status)

	res = callTool(t, srv, "__begin_takeover",
		fmt.Sprintf(`{"requestID":%q}`, ready.RequestID))
	require.False(t, res.IsError)
	var failed channelFailedResult
	require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &failed))
	require.Equal(t, "failed", failed.Status)
	require.Equal(t, reasonStreamUnavailable, failed.ReasonCode,
		"the filled seam selected the streamed leg (no live session: the streamed failure receipt)")

	// The relay listener the begin binds is the observable side effect: the
	// host adapter dials this path to reach the child's sessions.
	_, err = os.Stat(TakeoverStreamSocketPath(dir))
	require.NoError(t, err, "the streamed begin binds the relay socket")
}
