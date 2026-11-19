package browseruse

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"log"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

// The streamed-takeover fixtures (add-remote-takeover-viewer task 1.5) follow
// the package's established seams: every CDP touchpoint of the stream session
// is a seam override and the screencast event source is a test-fed channel, so
// no test here ever starts a real browser. The loopback browser fixtures live
// in engine_test.go.

// streamHarness is the hermetic stream fixture: a manager with a live stub
// session, a frame feed standing in for the browser's screencast events, and
// counters for every CDP command the stream issues.
type streamHarness struct {
	m *manager
	s *profileSession

	feed     chan page.EventScreencastFrame
	feedDone chan struct{} // closed: the frame source ends (a browser exit stand-in)

	starts atomic.Int32
	stops  atomic.Int32
	acks   atomic.Int32
	// failStart makes the next startScreencast fail (a wedged or dead
	// browser stand-in for the resume-failure path).
	failStart atomic.Bool

	mu   sync.Mutex
	mice []input.DispatchMouseEventParams
	keys []input.DispatchKeyEventParams
}

// newStreamHarness builds the fixture. cancelable makes the session's page
// context cancellable, standing in for the browser process exiting.
func newStreamHarness(t *testing.T, cancelable bool) (*streamHarness, context.CancelFunc) {
	t.Helper()
	// The stream debug-logs dropped input; keep the test output clean.
	orig := log.Default().Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(orig) })

	h := &streamHarness{
		feed:     make(chan page.EventScreencastFrame, 32),
		feedDone: make(chan struct{}),
	}
	baseCtx := context.Background()
	var cancel context.CancelFunc
	if cancelable {
		baseCtx, cancel = context.WithCancel(baseCtx)
	}
	m := newManager()
	s := &profileSession{dir: "work", pageCtx: baseCtx}
	m.sessions["work"] = s
	m.streamTargetFn = func(*profileSession) (*chromedp.Target, bool) { return new(chromedp.Target), true }
	m.streamSeamsFn = func(st *streamSession) {
		st.sourceFn = func(ctx context.Context) iter.Seq2[page.EventScreencastFrame, error] {
			return func(yield func(page.EventScreencastFrame, error) bool) {
				for {
					select {
					case <-ctx.Done():
						return
					case <-h.feedDone:
						return
					case ev := <-h.feed:
						if !yield(ev, nil) {
							return
						}
					}
				}
			}
		}
		st.startFn = func(context.Context) error {
			if h.failStart.Load() {
				return context.Canceled
			}
			h.starts.Add(1)
			return nil
		}
		st.stopFn = func(context.Context) error { h.stops.Add(1); return nil }
		st.ackFn = func(context.Context, int64) error { h.acks.Add(1); return nil }
		st.mouseFn = func(_ context.Context, p input.DispatchMouseEventParams) error {
			h.mu.Lock()
			h.mice = append(h.mice, p)
			h.mu.Unlock()
			return nil
		}
		st.keyFn = func(_ context.Context, p input.DispatchKeyEventParams) error {
			h.mu.Lock()
			h.keys = append(h.keys, p)
			h.mu.Unlock()
			return nil
		}
	}
	h.m, h.s = m, s
	return h, cancel
}

// startStream runs the begin-time streamed takeover over the fixture's
// session and answers its live stream session.
func (h *streamHarness) startStream(t *testing.T, requestID string) *streamSession {
	t.Helper()
	st, err := h.m.streamForTakeover("work", requestID, "")
	require.NoError(t, err)
	require.True(t, h.s.held, "the streamed begin holds the session")
	require.Equal(t, requestID, h.s.heldRequestID)
	require.NotNil(t, h.s.stream, "the stream is published on the session for the protection hooks")
	return st
}

// feedFrame pushes one screencast frame into the source feed. The JPEG
// payload encodes the dimensions so a delivered frame is identifiable.
func (h *streamHarness) feedFrame(w, hgt float64, sessionID int64) {
	h.feed <- page.EventScreencastFrame{
		Data: []byte(fmt.Sprintf("jpeg-%vx%v", w, hgt)),
		Metadata: &page.ScreencastFrameMetadata{
			DeviceWidth:  w,
			DeviceHeight: hgt,
		},
		SessionID: sessionID,
	}
}

// mouseCount / keyCount report how many events dispatched.
func (h *streamHarness) mouseCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.mice)
}

func (h *streamHarness) keyCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.keys)
}

// lastMouse returns the most recent dispatched pointer event.
func (h *streamHarness) lastMouse(t *testing.T) input.DispatchMouseEventParams {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	require.NotEmpty(t, h.mice)
	return h.mice[len(h.mice)-1]
}

// pointerJSON / keyJSON build the pinned client input wire shapes.
func pointerJSON(sid, action string, xf, yf float64, buttons int) []byte {
	b, err := json.Marshal(map[string]any{
		"sid": sid, "type": "pointer", "action": action,
		"xf": xf, "yf": yf, "buttons": buttons,
	})
	if err != nil {
		panic(err)
	}
	return b
}

func keyJSON(sid, action, key, text string, modifiers int) []byte {
	b, err := json.Marshal(map[string]any{
		"sid": sid, "type": "key", "action": action,
		"key": key, "text": text, "modifiers": modifiers,
	})
	if err != nil {
		panic(err)
	}
	return b
}

// readFrame receives one wire frame with a bounded wait.
func readFrame(t *testing.T, frames <-chan []byte) []byte {
	t.Helper()
	select {
	case msg, ok := <-frames:
		require.True(t, ok, "the frames channel closed before a frame arrived")
		return msg
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for a frame")
		return nil
	}
}

// waitFramesClosed asserts the frames channel closes within the wait budget —
// the lane's teardown/protected-state signal.
func waitFramesClosed(t *testing.T, frames <-chan []byte) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-frames:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("the frames channel never closed")
		}
	}
}

// waitGoroutinesSettled waits until the goroutine count returns to baseline —
// the package's leak assertion (no goleak dependency; every stream goroutine
// exits at teardown, so the count must come back). A failure dumps the live
// stacks, naming the leak.
func waitGoroutinesSettled(t *testing.T, baseline int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	t.Fatalf("stream goroutines must all exit at teardown; still running:\n%s", buf[:n])
}

// decodeWireFrame parses the pinned binary frame message.
func decodeWireFrame(t *testing.T, msg []byte) (w, h uint32, payload []byte) {
	t.Helper()
	require.Greater(t, len(msg), 9, "a wire frame carries the tag, both dimensions, and the JPEG")
	require.Equal(t, streamFrameTag, msg[0], "the frame tag pins the framing")
	w = binary.BigEndian.Uint32(msg[1:5])
	h = binary.BigEndian.Uint32(msg[5:9])
	return w, h, msg[9:]
}

func TestStreamFrameMessageEncoding(t *testing.T) {
	// The pinned bytes: [0x01][1280 BE][720 BE][JPEG] — 1280 = 0x0500,
	// 720 = 0x02D0. The WS lane and the card map coordinates against exactly
	// this shape.
	msg := streamFrameMessage(1280, 720, []byte{0xAA, 0xBB})
	require.Equal(t, []byte{
		0x01,
		0x00, 0x00, 0x05, 0x00,
		0x00, 0x00, 0x02, 0xD0,
		0xAA, 0xBB,
	}, msg)

	empty := streamFrameMessage(1, 1, nil)
	require.Len(t, empty, 9, "a frame with no payload still carries its header")
}

func TestStreamFrameDims(t *testing.T) {
	for _, tc := range []struct {
		name string
		md   *page.ScreencastFrameMetadata
		w, h uint32
		ok   bool
	}{
		{"nil metadata is unmappable", nil, 0, 0, false},
		{"zero width is unmappable", &page.ScreencastFrameMetadata{DeviceWidth: 0, DeviceHeight: 720}, 0, 0, false},
		{"negative height is unmappable", &page.ScreencastFrameMetadata{DeviceWidth: 1280, DeviceHeight: -1}, 0, 0, false},
		{"integral dimensions pass through", &page.ScreencastFrameMetadata{DeviceWidth: 1280, DeviceHeight: 720}, 1280, 720, true},
		{"fractional DIP rounds to the nearest device pixel", &page.ScreencastFrameMetadata{DeviceWidth: 1279.6, DeviceHeight: 719.4}, 1280, 719, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h, ok := streamFrameDims(tc.md)
			require.Equal(t, tc.ok, ok)
			require.Equal(t, tc.w, w)
			require.Equal(t, tc.h, h)
		})
	}
}

// TestStreamFractionMapping pins the OpenBot mapping rule (task 1.3): the
// card's frame fractions multiply out to the current frame's device
// dimensions, and out-of-domain fractions are refused, not clamped.
func TestStreamFractionMapping(t *testing.T) {
	for _, tc := range []struct {
		f    float64
		dim  uint32
		want float64
	}{
		{0, 1280, 0},
		{0.5, 1280, 640},
		{1, 720, 720},
		{0.25, 640, 160},
		{0.75, 800, 600},
	} {
		require.InDelta(t, tc.want, streamScaleFraction(tc.f, tc.dim), 1e-9, "fraction %v of %v", tc.f, tc.dim)
	}
	require.True(t, streamValidFraction(0))
	require.True(t, streamValidFraction(1))
	require.True(t, streamValidFraction(0.375))
	require.False(t, streamValidFraction(-0.01), "negative fractions are malformed")
	require.False(t, streamValidFraction(1.01), "over-1 fractions are malformed")
}

func TestStreamMouseButtonMapping(t *testing.T) {
	for _, tc := range []struct {
		buttons int
		want    input.MouseButton
	}{
		{0, input.MouseButtonNone},
		{1, input.MouseButtonLeft},
		{2, input.MouseButtonRight},
		{4, input.MouseButtonMiddle},
		{3, input.MouseButtonLeft}, // the primary bit wins
		{6, input.MouseButtonRight},
	} {
		require.Equal(t, tc.want, streamMouseButtonFor(tc.buttons), "buttons %v", tc.buttons)
	}
	require.Equal(t, int64(1), streamClickCount(input.DispatchMouseEventTypeMousePressed))
	require.Equal(t, int64(1), streamClickCount(input.DispatchMouseEventTypeMouseReleased))
	require.Equal(t, int64(0), streamClickCount(input.DispatchMouseEventTypeMouseMoved))
}

// TestStreamLifecycle_ResolveTeardown pins the deterministic resolution
// teardown (task 1.1): the frames channel closes, the registry forgets the
// session, the screencast stops, the hold releases, and every stream
// goroutine exits.
func TestStreamLifecycle_ResolveTeardown(t *testing.T) {
	baseline := runtime.NumGoroutine()
	h, _ := newStreamHarness(t, false)
	st := h.startStream(t, "req-1")

	ctx := context.Background()
	frames, input, ok, err := h.m.Stream(ctx, st.id)
	require.True(t, ok)
	require.NoError(t, err)
	require.NotNil(t, frames)
	require.NotNil(t, input)

	// The stream is live: frames flow and get acknowledged.
	h.feedFrame(1280, 720, 1)
	w, hgt, payload := decodeWireFrame(t, readFrame(t, frames))
	require.Equal(t, uint32(1280), w)
	require.Equal(t, uint32(720), hgt)
	require.Equal(t, "jpeg-1280x720", string(payload))
	require.Eventually(t, func() bool { return h.acks.Load() == 1 }, time.Second, 5*time.Millisecond,
		"every delivered frame is acknowledged")

	// The resolution ends the stream deterministically.
	h.m.parkAttention(&attentionRequest{ID: "req-1", Kind: attentionTakeover, Profile: "work"})
	require.True(t, h.m.resolveAttention("req-1"))
	waitFramesClosed(t, frames)

	frames2, input2, ok2, err2 := h.m.Stream(ctx, st.id)
	require.False(t, ok2, "an ended session answers ok=false")
	require.Nil(t, frames2)
	require.Nil(t, input2)
	require.NoError(t, err2)
	require.Equal(t, int32(1), h.stops.Load(), "teardown stops the screencast — no residual debugger state")
	require.False(t, h.s.held, "the resolution released the hold")
	require.Nil(t, h.s.stream, "the session forgot the stream")
	require.Eventually(t, func() bool {
		h.m.mu.Lock()
		defer h.m.mu.Unlock()
		return len(h.m.streams) == 0
	}, 2*time.Second, 5*time.Millisecond, "the registry entry is gone")
	waitGoroutinesSettled(t, baseline)
}

// TestStreamLifecycle_DisconnectTeardown pins the disconnect teardown: the
// lane's ctx cancellation ends the stream.
func TestStreamLifecycle_DisconnectTeardown(t *testing.T) {
	baseline := runtime.NumGoroutine()
	h, _ := newStreamHarness(t, false)
	st := h.startStream(t, "req-1")

	ctx, cancel := context.WithCancel(context.Background())
	frames, _, ok, err := h.m.Stream(ctx, st.id)
	require.True(t, ok)
	require.NoError(t, err)

	cancel() // the lane disconnected
	waitFramesClosed(t, frames)

	_, _, ok2, _ := h.m.Stream(context.Background(), st.id)
	require.False(t, ok2)
	// Teardown's screencast stop races the sender's frames close (the lane's
	// signal); both are part of the same teardown.
	require.Eventually(t, func() bool { return h.stops.Load() == 1 }, time.Second, 5*time.Millisecond)
	waitGoroutinesSettled(t, baseline)
}

// TestStreamLifecycle_BrowserExitTeardown pins the browser-exit teardown: the
// base context dying with the session's page context ends the frame source,
// and the pump's exit tears the whole stream down.
func TestStreamLifecycle_BrowserExitTeardown(t *testing.T) {
	baseline := runtime.NumGoroutine()
	h, cancelBase := newStreamHarness(t, true)
	st := h.startStream(t, "req-1")

	frames, _, ok, err := h.m.Stream(context.Background(), st.id)
	require.True(t, ok)
	require.NoError(t, err)

	h.feedFrame(640, 480, 1)
	_, _, payload := decodeWireFrame(t, readFrame(t, frames))
	require.Equal(t, "jpeg-640x480", string(payload))

	cancelBase() // the browser exited; the page context died with it
	waitFramesClosed(t, frames)

	// The pump's exit drives the teardown; the ended flag lands a beat after
	// the frames close (the sender's cancel signal), so probe until it does.
	require.Eventually(t, func() bool {
		_, _, ok2, _ := h.m.Stream(context.Background(), st.id)
		return !ok2
	}, 2*time.Second, 5*time.Millisecond, "the exit teardown ends the session")
	require.Eventually(t, func() bool { return h.stops.Load() == 1 }, time.Second, 5*time.Millisecond,
		"the exit teardown stops the screencast")
	waitGoroutinesSettled(t, baseline)
}

// TestStreamStaleFrameDrop pins the latest-frame buffer (task 1.2, design
// D3): a slow consumer receives the in-flight frame and then the newest one —
// the frames produced in between are dropped, never queued.
func TestStreamStaleFrameDrop(t *testing.T) {
	h, _ := newStreamHarness(t, false)
	st := h.startStream(t, "req-1")

	frames, _, ok, err := h.m.Stream(context.Background(), st.id)
	require.True(t, ok)
	require.NoError(t, err)

	// Feed five frames while nobody reads: A fills the channel buffer, the
	// sender holds the next frame in its hand, and C-E overwrite the
	// latest-frame slot.
	for i, dims := range []float64{100, 200, 300, 400, 500} {
		h.feedFrame(dims, dims/2, int64(i+1))
	}
	// Settled: the pump processed everything (acked each) and the first frame
	// sits in the channel buffer.
	require.Eventually(t, func() bool { return h.acks.Load() == 5 }, 2*time.Second, 5*time.Millisecond)
	require.Eventually(t, func() bool { return len(frames) == 1 }, 2*time.Second, 5*time.Millisecond,
		"the first frame is buffered while the consumer sleeps")

	// Now the slow consumer catches up and drains until the sender idles.
	var received [][]byte
	deadline := time.After(3 * time.Second)
drain:
	for {
		select {
		case msg, ok := <-frames:
			if !ok {
				break drain
			}
			received = append(received, msg)
		case <-time.After(300 * time.Millisecond):
			break drain // the sender is idle: everything deliverable is delivered
		case <-deadline:
			t.Fatal("timed out draining frames")
		}
	}

	require.Less(t, len(received), 5, "stale frames were dropped, not queued")
	require.NotEmpty(t, received)
	_, _, payload := decodeWireFrame(t, received[len(received)-1])
	require.Equal(t, "jpeg-500x250", string(payload), "the consumer ends on the newest frame")
}

// TestStreamQueueIndependence pins design D3's rule (task 1.5): the stream's
// pump and input dispatch never join the per-tab operation queue — frames
// deliver and input dispatches while the session mutex is held by a slow
// operation, and the blocked sender never delays that operation.
func TestStreamQueueIndependence(t *testing.T) {
	h, _ := newStreamHarness(t, false)
	st := h.startStream(t, "req-1")

	frames, inputCh, ok, err := h.m.Stream(context.Background(), st.id)
	require.True(t, ok)
	require.NoError(t, err)

	// A slow agent operation holds the session mutex (the per-tab queue).
	h.s.mu.Lock()
	done := make(chan struct{})
	go func() {
		time.Sleep(500 * time.Millisecond)
		h.s.mu.Unlock()
		close(done)
	}()

	// Frames deliver while the queue is held: watching never waits for it.
	h.feedFrame(1280, 720, 1)
	select {
	case msg := <-frames:
		_, _, payload := decodeWireFrame(t, msg)
		require.Equal(t, "jpeg-1280x720", string(payload))
	case <-time.After(150 * time.Millisecond):
		t.Fatal("a frame waited on the per-tab operation queue")
	}

	// Input dispatches while the queue is held: interacting never waits for
	// it. The mapping basis is set by the frame that just delivered.
	select {
	case inputCh <- pointerJSON(st.id, "down", 0.5, 0.5, 1):
	case <-time.After(time.Second):
		t.Fatal("the input feed refused a message")
	}
	require.Eventually(t, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.mice) == 1
	}, time.Second, 5*time.Millisecond, "input dispatched while the queue was held")

	// The queued operation proceeds on its own schedule — untouched.
	select {
	case <-done:
		t.Fatal("the stream delayed the queued operation")
	case <-time.After(200 * time.Millisecond):
	}
	<-done
}

// TestStreamInputGates walks the input gates (task 1.3): parse, protection
// state, and mapping refusals all drop without dispatching; valid messages
// dispatch with the pinned mapping math. The session-binding gate (a
// mismatched sid is a protocol violation that tears the stream down) is
// pinned in TestStreamWrongSessionInputTearsDown.
func TestStreamInputGates(t *testing.T) {
	h, _ := newStreamHarness(t, false)
	st := h.startStream(t, "req-1")

	_, inputCh, ok, err := h.m.Stream(context.Background(), st.id)
	require.True(t, ok)
	require.NoError(t, err)

	// No frame yet: input has no viewport to map against.
	inputCh <- pointerJSON(st.id, "down", 0.5, 0.5, 1)
	time.Sleep(100 * time.Millisecond)
	require.Zero(t, h.mouseCount(), "pointer input before the first frame is dropped")

	h.feedFrame(1280, 720, 1)
	w, _, payload := decodeWireFrame(t, readFrame(t, framesOf(t, h, st)))
	require.Equal(t, uint32(1280), w)
	require.Equal(t, "jpeg-1280x720", string(payload))

	t.Run("malformed json is dropped", func(t *testing.T) {
		inputCh <- []byte("{not json")
		inputCh <- pointerJSON(st.id, "down", 0.25, 0.25, 1)
		require.Eventually(t, func() bool { return h.mouseCount() == 1 }, time.Second, 5*time.Millisecond)
		require.InDelta(t, 320.0, h.lastMouse(t).X, 1e-9)
	})

	t.Run("unknown type is dropped", func(t *testing.T) {
		inputCh <- []byte(`{"sid":"` + st.id + `","type":"scroll","action":"down"}`)
		inputCh <- pointerJSON(st.id, "down", 0.5, 0.25, 1)
		require.Eventually(t, func() bool { return h.mouseCount() == 2 }, time.Second, 5*time.Millisecond)
		require.InDelta(t, 640.0, h.lastMouse(t).X, 1e-9)
	})

	t.Run("out-of-range fractions are dropped", func(t *testing.T) {
		inputCh <- pointerJSON(st.id, "down", 1.5, 0.5, 1)
		inputCh <- pointerJSON(st.id, "down", 0.5, -0.1, 1)
		inputCh <- pointerJSON(st.id, "down", 0.125, 0.125, 1)
		require.Eventually(t, func() bool { return h.mouseCount() == 3 }, time.Second, 5*time.Millisecond)
		require.InDelta(t, 160.0, h.lastMouse(t).X, 1e-9)
		require.InDelta(t, 90.0, h.lastMouse(t).Y, 1e-9)
	})

	t.Run("pointer actions map to CDP events", func(t *testing.T) {
		inputCh <- pointerJSON(st.id, "move", 0.5, 0.5, 0)
		inputCh <- pointerJSON(st.id, "up", 0.5, 0.5, 1)
		require.Eventually(t, func() bool { return h.mouseCount() == 5 }, time.Second, 5*time.Millisecond)
		require.Equal(t, input.DispatchMouseEventTypeMouseReleased, h.lastMouse(t).Type)
		require.Equal(t, input.MouseButtonLeft, h.lastMouse(t).Button)
		require.Equal(t, int64(1), h.lastMouse(t).ClickCount)
	})

	t.Run("key events map to CDP key events", func(t *testing.T) {
		inputCh <- keyJSON(st.id, "down", "Enter", "\r", 2)
		inputCh <- keyJSON(st.id, "up", "Enter", "ignored-on-up", 2)
		require.Eventually(t, func() bool { return h.keyCount() == 2 }, time.Second, 5*time.Millisecond)
		h.mu.Lock()
		down, up := h.keys[0], h.keys[1]
		h.mu.Unlock()
		require.Equal(t, input.DispatchKeyEventTypeKeyDown, down.Type)
		require.Equal(t, "Enter", down.Key)
		require.Equal(t, "\r", down.Text)
		require.Equal(t, int64(2), down.Modifiers)
		require.Equal(t, input.DispatchKeyEventTypeKeyUp, up.Type)
		require.Equal(t, "", up.Text, "keyUp carries no text")
	})

	t.Run("malformed key messages are dropped", func(t *testing.T) {
		inputCh <- keyJSON(st.id, "down", "", "", 0)          // no key
		inputCh <- keyJSON(st.id, "sideways", "Enter", "", 0) // bad action
		inputCh <- keyJSON(st.id, "down", "Tab", "", 0)
		require.Eventually(t, func() bool { return h.keyCount() == 3 }, time.Second, 5*time.Millisecond)
	})
}

// TestStreamWrongSessionInputTearsDown pins the spec's wrong-session rule
// (add-remote-takeover-viewer, "Wrong-session input refused"): input bound to
// another stream session is a protocol violation — the input is dropped AND
// the stream session tears down, closing the frames channel (the lane's end
// signal) and ending the lane. Malformed-but-not-mismatched input stays
// drop-only: the stream keeps flowing.
func TestStreamWrongSessionInputTearsDown(t *testing.T) {
	h, _ := newStreamHarness(t, false)
	st := h.startStream(t, "req-1")

	frames, inputCh, ok, err := h.m.Stream(context.Background(), st.id)
	require.True(t, ok)
	require.NoError(t, err)

	h.feedFrame(1280, 720, 1)
	readFrame(t, frames) // frames flow; the mapping basis is set

	// Malformed JSON (no sid mismatch): drop-only — the stream keeps
	// flowing and bound input still dispatches.
	inputCh <- []byte("{not json")
	inputCh <- pointerJSON(st.id, "down", 0.25, 0.25, 1)
	require.Eventually(t, func() bool { return h.mouseCount() == 1 }, time.Second, 5*time.Millisecond)
	select {
	case <-frames:
		t.Fatal("malformed input must not tear the stream down")
	default:
	}

	// Wrong-session input: dropped AND the stream session tears down.
	inputCh <- pointerJSON("other-session", "down", 0.9, 0.9, 1)
	waitFramesClosed(t, frames)
	require.Equal(t, 1, h.mouseCount(), "the wrong-session pointer never dispatched")
	require.Eventually(t, func() bool {
		_, _, ok, _ := h.m.Stream(context.Background(), st.id)
		return !ok
	}, 2*time.Second, 5*time.Millisecond, "the torn-down session answers ok=false — the lane is over")
}

// framesOf returns the live frames channel of a started stream session
// (the same pair Stream would hand out).
func framesOf(t *testing.T, h *streamHarness, st *streamSession) <-chan []byte {
	t.Helper()
	frames, _, ok, err := h.m.Stream(context.Background(), st.id)
	require.True(t, ok)
	require.NoError(t, err)
	return frames
}

// TestStreamProtectionHoldResume pins design D4 (task 1.4): the strong
// protection hold suspends the stream — screencast stops, the frames channel
// closes (the card's protected state), input is refused — and the release
// resumes on the same session id with a fresh frames channel.
func TestStreamProtectionHoldResume(t *testing.T) {
	h, _ := newStreamHarness(t, false)
	st := h.startStream(t, "req-1")

	ctx := context.Background()
	frames, inputCh, ok, err := h.m.Stream(ctx, st.id)
	require.True(t, ok)
	require.NoError(t, err)

	h.feedFrame(1280, 720, 1)
	_, _, payload := decodeWireFrame(t, readFrame(t, frames))
	require.Equal(t, "jpeg-1280x720", string(payload))

	// The protection hold engages (the __request_secret ready path): the
	// stream suspends. Hooks run under the session mutex, as in production.
	h.s.mu.Lock()
	h.s.beginProtection("secret-req")
	h.s.mu.Unlock()

	waitFramesClosed(t, frames) // the protected-state signal
	require.Equal(t, int32(1), h.stops.Load(), "the hold stops the screencast")

	// Input is refused while protected, even with a correct binding.
	st.frameMu.Lock()
	st.latestW, st.latestH = 1280, 720
	st.frameMu.Unlock()
	inputCh <- pointerJSON(st.id, "down", 0.5, 0.5, 1)
	time.Sleep(100 * time.Millisecond)
	require.Zero(t, h.mouseCount(), "protected input is refused")

	// A lane reconnects during the hold: ok=true, a fresh pending frames
	// channel (open, empty until the resume), the same input channel.
	frames2, inputCh2, ok2, err2 := h.m.Stream(ctx, st.id)
	require.True(t, ok2, "a suspended stream is not an ended stream")
	require.NoError(t, err2)
	require.NotNil(t, frames2)

	h.s.mu.Lock()
	h.s.weakenProtection()
	h.s.mu.Unlock()
	require.Eventually(t, func() bool { return h.starts.Load() == 2 }, 2*time.Second, 5*time.Millisecond,
		"the resume re-issues Page.startScreencast")

	h.feedFrame(800, 600, 2)
	w, hgt, payload2 := decodeWireFrame(t, readFrame(t, frames2))
	require.Equal(t, uint32(800), w)
	require.Equal(t, uint32(600), hgt)
	require.Equal(t, "jpeg-800x600", string(payload2))

	// The resumed stream dispatches input through the reconnected pair: the
	// resumed frame's dimensions are the mapping basis now.
	inputCh2 <- pointerJSON(st.id, "down", 0.5, 0.5, 1)
	require.Eventually(t, func() bool { return h.mouseCount() == 1 }, time.Second, 5*time.Millisecond)
	require.InDelta(t, 400.0, h.lastMouse(t).X, 1e-9, "0.5 of the resumed 800px frame maps to 400px")
	require.InDelta(t, 300.0, h.lastMouse(t).Y, 1e-9)

	// The stream id never changed: the same id still resolves.
	_, _, ok3, _ := h.m.Stream(ctx, st.id)
	require.True(t, ok3)

	// Full release after the weak state is a no-op resume (already live).
	h.s.mu.Lock()
	h.s.releaseProtection()
	h.s.mu.Unlock()
	require.Equal(t, int32(2), h.starts.Load(), "an already-live stream does not restart")
	h.feedFrame(640, 480, 3)
	_, _, payload3 := decodeWireFrame(t, readFrame(t, frames2))
	require.Equal(t, "jpeg-640x480", string(payload3))
}

// TestStreamResumeFailureTeardown pins the resume-failure path (task 1.4):
// when protection releases but the browser is gone, the resume fails and the
// stream tears down — the pending frames channel closes and Stream answers
// ok=false, with no deadlock between the resume and the teardown.
func TestStreamResumeFailureTeardown(t *testing.T) {
	baseline := runtime.NumGoroutine()
	h, cancelBase := newStreamHarness(t, true)
	st := h.startStream(t, "req-1")

	// Lane connects to the live stream.
	frames, _, ok, err := h.m.Stream(context.Background(), st.id)
	require.True(t, ok)
	require.NoError(t, err)

	// The hold suspends the stream (a pending generation installed): the
	// live generation's frames channel closes.
	h.s.mu.Lock()
	h.s.beginProtection("secret-req")
	h.s.mu.Unlock()
	waitFramesClosed(t, frames)

	// The browser exits during the hold.
	cancelBase()

	// The release attempts the resume; the failed screencast start tears the
	// stream down instead of wedging.
	h.failStart.Store(true)
	h.s.mu.Lock()
	h.s.weakenProtection()
	h.s.mu.Unlock()

	require.Eventually(t, func() bool {
		_, _, ok, _ := h.m.Stream(context.Background(), st.id)
		return !ok
	}, 2*time.Second, 5*time.Millisecond, "the failed resume tears the stream down")
	waitGoroutinesSettled(t, baseline)
}

// TestStreamInputRefusedByState checks the dispatch gates against the
// suspended/ended mirror flags directly.
func TestStreamInputRefusedByState(t *testing.T) {
	var mice atomic.Int32
	var gotX atomic.Value // float64
	st := &streamSession{
		id:      "sid-1",
		baseCtx: context.Background(),
		notify:  make(chan struct{}, 1),
		done:    make(chan struct{}),
	}
	st.mouseFn = func(_ context.Context, p input.DispatchMouseEventParams) error {
		gotX.Store(p.X)
		mice.Add(1)
		return nil
	}
	st.frameMu.Lock()
	st.latestW, st.latestH = 1000, 500
	st.frameMu.Unlock()

	raw := pointerJSON("sid-1", "down", 0.5, 0.5, 1)
	st.suspended = true
	st.dispatchInput(raw)
	require.Equal(t, int32(0), mice.Load(), "suspended streams refuse input")

	st.suspended = false
	st.ended = true
	st.dispatchInput(raw)
	require.Equal(t, int32(0), mice.Load(), "ended streams refuse input")

	st.ended = false
	st.dispatchInput(raw)
	require.Equal(t, int32(1), mice.Load())
	require.InDelta(t, 500.0, gotX.Load().(float64), 1e-9, "0.5 of a 1000px frame maps to 500px")
}

// TestHandleBeginTakeover_Streamed walks the begin-handler branch (task 1.1):
// the seam selects streamed, the result carries the stream session id, and
// the failure shapes are the fixed receipts.
func TestHandleBeginTakeover_Streamed(t *testing.T) {
	t.Run("nothing to stream ends the request", func(t *testing.T) {
		m := newManager()
		b := &browserTools{cfg: DefaultConfig(), mgr: m}
		b.cfg.BrowserDir = shortBrowserDir(t)
		b.streamSelected = func() bool { return true }
		t.Cleanup(m.closeStreamRelay)
		m.parkAttention(&attentionRequest{ID: "tk-s1", Kind: attentionTakeover, Profile: "work"})

		res := callHandler(t, b.handleBeginTakeover, map[string]any{"requestID": "tk-s1"})
		require.False(t, res.IsError)
		var got channelFailedResult
		require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &got))
		require.Equal(t, "failed", got.Status)
		require.Equal(t, reasonStreamUnavailable, got.ReasonCode)
		_, parked := m.findAttention("tk-s1")
		require.False(t, parked, "the failed streamed begin cannot be begun again")
	})

	t.Run("a protected session refuses to stream", func(t *testing.T) {
		m := newManager()
		s := &profileSession{dir: "work", pageCtx: context.Background()}
		armedProtection(s, "secret-req", "canary")
		m.sessions["work"] = s
		b := &browserTools{cfg: DefaultConfig(), mgr: m}
		b.cfg.BrowserDir = shortBrowserDir(t)
		b.streamSelected = func() bool { return true }
		t.Cleanup(m.closeStreamRelay)
		m.parkAttention(&attentionRequest{ID: "tk-s2", Kind: attentionTakeover, Profile: "work"})

		res := callHandler(t, b.handleBeginTakeover, map[string]any{"requestID": "tk-s2"})
		var got channelFailedResult
		require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &got))
		require.Equal(t, reasonStreamUnavailable, got.ReasonCode)
		require.False(t, s.held, "the refused begin holds nothing")
	})

	t.Run("a live session streams, holds, and resolves", func(t *testing.T) {
		baseline := runtime.NumGoroutine()
		h, _ := newStreamHarness(t, false)
		m := h.m
		b := &browserTools{cfg: DefaultConfig(), mgr: m}
		b.cfg.BrowserDir = shortBrowserDir(t)
		b.streamSelected = func() bool { return true }
		m.parkAttention(&attentionRequest{ID: "tk-s3", Kind: attentionTakeover, Profile: "work"})

		res := callHandler(t, b.handleBeginTakeover, map[string]any{"requestID": "tk-s3"})
		require.False(t, res.IsError)
		var active takeoverActiveResult
		require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &active))
		require.Equal(t, "active", active.Status)
		require.Equal(t, takeoverModeStream, active.Resolution)
		require.NotEmpty(t, active.StreamSessionID, "the begin result carries the stream session id")

		// The lane resolves the id and receives the live stream.
		frames, input, ok, err := m.Stream(context.Background(), active.StreamSessionID)
		require.True(t, ok)
		require.NoError(t, err)
		require.NotNil(t, frames)
		require.NotNil(t, input)

		h.feedFrame(1280, 720, 1)
		w, hgt, payload := decodeWireFrame(t, readFrame(t, frames))
		require.Equal(t, uint32(1280), w)
		require.Equal(t, uint32(720), hgt)
		require.Equal(t, "jpeg-1280x720", string(payload))

		// Resolving the takeover ends the stream (design D6).
		require.True(t, m.resolveAttention("tk-s3"))
		waitFramesClosed(t, frames)
		_, _, ok2, _ := m.Stream(context.Background(), active.StreamSessionID)
		require.False(t, ok2)
		// The begin bound the harness manager's relay (process lifetime once
		// started): release it so the leak assertion sees the accept loop exit.
		m.closeStreamRelay()
		waitGoroutinesSettled(t, baseline)
	})

	t.Run("nil seam keeps the headed result byte-identical", func(t *testing.T) {
		m := newManager()
		var launches atomic.Int32
		m.launch = func(context.Context, string, Config) (*profileSession, error) {
			launches.Add(1)
			return &profileSession{dir: "work", closeFn: func() error { return nil }}, nil
		}
		b := &browserTools{cfg: DefaultConfig(), mgr: m}
		b.cfg.BrowserDir = t.TempDir()
		// streamSelected is deliberately nil (the default).
		m.parkAttention(&attentionRequest{ID: "tk-s4", Kind: attentionTakeover, Profile: "work"})

		res := callHandler(t, b.handleBeginTakeover, map[string]any{"requestID": "tk-s4"})
		require.False(t, res.IsError)
		require.Equal(t, int32(1), launches.Load(), "the headed relaunch ran")
		var body map[string]any
		require.NoError(t, json.Unmarshal([]byte(resultText(t, res)), &body))
		require.Equal(t, "active", body["status"])
		require.NotContains(t, body, "streamSessionID", "the headed result carries no stream field")
		require.NotContains(t, body, "resolution", "the headed result carries no resolution field")
	})
}

// TestStreamUnknownID pins the registry contract: unknown and ended ids
// answer ok=false with no error — the lane treats them the same.
func TestStreamUnknownID(t *testing.T) {
	h, _ := newStreamHarness(t, false)
	frames, input, ok, err := h.m.Stream(context.Background(), "no-such-id")
	require.False(t, ok)
	require.NoError(t, err)
	require.Nil(t, frames)
	require.Nil(t, input)
}
