package browseruse

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"iter"
	"math"
	"sync"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// This file is the streamed-takeover session (add-remote-takeover-viewer,
// design D1/D3): the held browser session's own CDP connection drives a
// screencast + input stream for the person's takeover card. No second
// browser, no second debugger attach — the stream runs on the same
// chromedp target the engine uses, on its own goroutines, so watching and
// interacting never join the per-tab operation queue (the session mutex
// that serializes tool actions; design D3's frames-outside-the-queue rule).
//
// The wire contract the WS lane (internal/httpapi) relays verbatim:
//
//   - Frame message (server→client, BINARY):
//     [0x01][uint32 deviceWidth big-endian][uint32 deviceHeight big-endian][JPEG bytes]
//     deviceWidth/Height come from the screencast frame's metadata
//     (Page.screencastFrame) and are the coordinate-mapping basis for input.
//   - Input message (client→server, TEXT JSON):
//     {"sid":"<sessionID>","type":"pointer","action":"move|down|up",
//      "xf":<0..1>,"yf":<0..1>,"buttons":<int bitmask>}
//     {"sid":"<sessionID>","type":"key","action":"down|up",
//      "key":"<CDP key name>","text":"<optional>","modifiers":<int bitmask>}
//     xf/yf are fractions of the LAST frame's deviceWidth/Height (OpenBot's
//     fraction rule); the backend multiplies by the current frame's device
//     dimensions before dispatch. Malformed messages are dropped silently
//     (debug-logged); a sid MISMATCH is a protocol violation — the input is
//     dropped and the stream session is torn down (the lane closes).
//
// Lifecycle (design D6): the __begin_takeover handler creates the stream when
// the resolution selects streamed, pins the session held, and returns the
// stream session id in the begin result's streamSessionID field. The stream
// ends deterministically at resolution (__resolve_attention), lane disconnect
// (the Stream ctx cancellation), or browser exit (the base context dying with
// the session's page context) — teardown stops the screencast, ends every
// stream goroutine, and closes the frames channel, which is the lane's
// teardown signal. Nothing detaches the session's debugger: the screencast
// rides the same CDP session.
//
// Protection interaction (design D4): while strong protection holds on the
// session, the stream suspends — screencast stops and the frames channel
// closes (the card's protected state); when protection releases the stream
// resumes on the SAME session id, re-issuing Page.startScreencast and
// installing a fresh frames channel. The lane reconnects by calling Stream
// again after every frames-channel close: ok=false means the session truly
// ended, ok=true means the stream continues (currently suspended during a
// protection hold, or live). The input channel is never closed by the backend
// and never changes across suspensions; the lane stops feeding it once the
// frames channel closes with ok=false.

// streamFrameTag is the binary frame message's leading tag byte, pinning the
// framing against accidental JSON or raw-JPEG writes.
const streamFrameTag byte = 0x01

// streamCmdTimeout bounds one stream CDP command (screencast start/stop): the
// commands are sub-millisecond on a live browser, and a wedged one must not
// stall a protection hook that runs under the session mutex for long.
const streamCmdTimeout = 2 * time.Second

// streamInputQueue bounds the lane's input feed: pointer moves arrive in
// bursts and the dispatch loop keeps up trivially; a full queue means the
// dispatch loop is wedged (a dying browser) and the lane should feel the
// backpressure rather than buffer unboundedly.
const streamInputQueue = 16

// errStreamSessionUnavailable is the fixed internal failure of a streamed
// begin with nothing to stream: no live session for the profile (the
// on-disk-only shape the client mode tolerates but a stream cannot), a dead
// browser, or a session already under protection (design D4: the screen must
// not stream while strong protection holds).
var errStreamSessionUnavailable = errors.New("browser: no live streamable session for the takeover")

// streamGen is one frames generation. A suspend (design D4) installs a fresh
// generation immediately — a new frames channel the lane picks up by
// re-calling Stream — and every resume replumbs the pipeline onto it. The
// input channel deliberately lives on the session, not the generation.
type streamGen struct {
	ctx    context.Context // cancelled at suspend, teardown, or browser exit
	cancel context.CancelFunc
	frames chan []byte
	// closeOnce guards the frames close: this generation's sender is the only
	// closer, and it exits through exactly one select branch.
	closeOnce sync.Once
}

// streamSession is one streamed takeover over one held profile session. Its
// goroutines (pump, sender, input) never take the session mutex — that is
// design D3's queue independence, made structural rather than promised.
type streamSession struct {
	// id is the stream session id the begin result carries and the lane opens
	// with. Random hex, the same generator as attention request ids.
	id string
	// requestID is the takeover attention request the stream belongs to: the
	// stream dies with the request's resolution.
	requestID string
	// profile is the sessions-map key of the streamed session.
	profile string
	// baseCtx is the streamed session's page context: browser exit cancels it,
	// which is the browser-exit teardown trigger (the pump's source iteration
	// ends and the session tears down).
	baseCtx context.Context
	// tgt is the held session's page target — the one cdp executor every
	// stream command and dispatch rides (design D1: same connection). Nil on
	// hermetic test doubles, where every CDP touchpoint is a seam.
	tgt *chromedp.Target

	// mu guards the state below. Held only for flag checks and channel
	// installation — never across a CDP call.
	mu         sync.Mutex
	ended      bool
	suspended  bool // strong protection holds (design D4)
	protected  bool // mirror of the strong-protection flag; read on the input path
	frames     chan []byte
	input      chan []byte
	genCtx     context.Context
	genCancel  context.CancelFunc
	pumpCancel context.CancelFunc // per pipeline run; nil when idle

	// opsMu serializes the suspend/resume/teardown/start bodies (each runs
	// CDP calls and must not interleave). Lock order: opsMu → mu, never the
	// reverse.
	opsMu sync.Mutex

	// frameMu guards the latest-frame slot (the stale-frame drop: a viewer
	// wants the newest frame, not a queue of old ones — design D3).
	frameMu sync.Mutex
	latest  []byte
	latestW uint32
	latestH uint32
	notify  chan struct{}

	// done closes at final teardown: every stream goroutine watches it.
	done chan struct{}
	// removeOnce makes the registry removal idempotent across the teardown
	// path and the pump-exit path.
	removeOnce sync.Once
	// mgr back-pointer for the registry.
	mgr *manager
	// relay back-pointer for the teardown hook (add-remote-takeover-viewer):
	// the child's relay listener closes this session's attached connection at
	// teardown. Nil when no relay was started (headless hermetic tests, the
	// headed path).
	relay *streamRelay

	// CDP seams (nil = the default CDP implementation), the same pattern as
	// the session's settle and handover seams: tests fake the browser without
	// a real Chromium.
	sourceFn func(ctx context.Context) iter.Seq2[page.EventScreencastFrame, error]
	startFn  func(ctx context.Context) error
	stopFn   func(ctx context.Context) error
	ackFn    func(ctx context.Context, frameID int64) error
	mouseFn  func(ctx context.Context, p input.DispatchMouseEventParams) error
	keyFn    func(ctx context.Context, p input.DispatchKeyEventParams) error
}

// streamFrameMessage encodes one wire frame: the tag byte, the frame's device
// dimensions (big-endian uint32), then the JPEG bytes. The dimensions are the
// input mapping's denominator basis.
func streamFrameMessage(w, h uint32, jpeg []byte) []byte {
	msg := make([]byte, 9+len(jpeg))
	msg[0] = streamFrameTag
	binary.BigEndian.PutUint32(msg[1:5], w)
	binary.BigEndian.PutUint32(msg[5:9], h)
	copy(msg[9:], jpeg)
	return msg
}

// streamFrameDims extracts the coordinate-mapping basis from a screencast
// frame's metadata: positive, rounded device dimensions. A frame without
// usable metadata is unmappable and gets dropped — dispatching against
// unknown dimensions would put the person's clicks somewhere else.
func streamFrameDims(md *page.ScreencastFrameMetadata) (uint32, uint32, bool) {
	if md == nil || md.DeviceWidth <= 0 || md.DeviceHeight <= 0 {
		return 0, 0, false
	}
	w := uint32(math.Round(md.DeviceWidth))
	h := uint32(math.Round(md.DeviceHeight))
	if w == 0 || h == 0 {
		return 0, 0, false
	}
	return w, h, true
}

// newStreamSession builds the stream over the held session's page target and
// registers it in the manager's stream registry. Caller: the manager. The
// pipeline does not start here — start does.
func (m *manager) newStreamSession(profile string, s *profileSession, requestID string) (*streamSession, error) {
	tgt, ok := m.streamTargetFn(s)
	if !ok {
		return nil, errStreamSessionUnavailable
	}
	st := &streamSession{
		id:        newRequestID(),
		requestID: requestID,
		profile:   profile,
		baseCtx:   s.pageCtx,
		tgt:       tgt,
		// input lives on the session: stable across suspensions, never closed
		// by the backend (see the wire contract in the file comment).
		input:  make(chan []byte, streamInputQueue),
		notify: make(chan struct{}, 1),
		done:   make(chan struct{}),
		mgr:    m,
	}
	if m.streamSeamsFn != nil {
		m.streamSeamsFn(st)
	}
	m.mu.Lock()
	st.relay = m.relay
	m.streams[st.id] = st
	m.mu.Unlock()
	return st, nil
}

// installGeneration replaces the frames generation and snapshots it for the
// goroutines that serve it. The fresh frames channel is pending: a lane that
// calls Stream during a protection hold gets an open, empty channel and
// blocks until the resume delivers — no reconnect spin.
func (st *streamSession) installGeneration() *streamGen {
	st.mu.Lock()
	defer st.mu.Unlock()
	genCtx, genCancel := context.WithCancel(st.baseCtx)
	st.genCtx, st.genCancel = genCtx, genCancel
	st.frames = make(chan []byte, 1)
	return &streamGen{ctx: genCtx, cancel: genCancel, frames: st.frames}
}

// start boots the stream's first generation: its sender and input goroutines,
// then the screencast pipeline (subscribe first, then start the cast, so the
// first produced frame cannot race the subscription).
func (st *streamSession) start() error {
	st.opsMu.Lock()
	defer st.opsMu.Unlock()

	gen := st.installGeneration()
	go st.senderLoop(gen)
	go st.inputLoop(gen)
	return st.startPipeline()
}

// startPipeline subscribes to the screencast frames on the current generation
// and starts the cast. Subscription first, start second: the browser only
// produces frames after startScreencast, and subscribing first makes the very
// first frame deliverable. Caller holds st.opsMu (start, resume).
func (st *streamSession) startPipeline() error {
	st.mu.Lock()
	if st.ended {
		st.mu.Unlock()
		return errStreamSessionUnavailable
	}
	genCtx := st.genCtx
	st.mu.Unlock()

	src := st.frameSource(genCtx)
	startCtx, cancel := context.WithTimeout(genCtx, streamCmdTimeout)
	err := st.startScreencast(startCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("browser: start takeover stream: %w", err)
	}
	pumpCtx, pumpCancel := context.WithCancel(genCtx)
	st.mu.Lock()
	st.pumpCancel = pumpCancel
	st.mu.Unlock()
	go st.pumpLoop(pumpCtx, src)
	return nil
}

// suspend stops the frames pipeline for a strong-protection hold (design D4):
// the screencast stops, the live generation is cancelled (its sender closes
// the frames channel — the lane's protected-state signal), and a fresh
// pending generation with its worker goroutines is installed for the resume.
// The input channel is untouched; dispatch refuses while the protected flag
// holds.
func (st *streamSession) suspend() {
	st.opsMu.Lock()
	defer st.opsMu.Unlock()

	st.mu.Lock()
	if st.ended {
		st.mu.Unlock()
		return
	}
	st.protected = true
	st.suspended = true
	cancel, pumpCancel := st.genCancel, st.pumpCancel
	st.pumpCancel = nil
	st.mu.Unlock()

	if pumpCancel != nil {
		pumpCancel() // the pump exits through pumpExited, which sees suspended
	}
	cancel()
	gen := st.installGeneration()
	go st.senderLoop(gen)
	go st.inputLoop(gen)
	st.stopScreencast() // best-effort: a dead browser fails fast, harmlessly
}

// resume re-issues the screencast after protection releases (design D4), on
// the SAME stream session id: the pending generation installed at suspend
// becomes live again, with a fresh frames channel the lane picks up by
// re-calling Stream.
func (st *streamSession) resume() {
	st.opsMu.Lock()
	defer st.opsMu.Unlock()

	st.mu.Lock()
	if st.ended || !st.suspended {
		st.mu.Unlock()
		return
	}
	st.protected = false
	st.suspended = false
	st.mu.Unlock()

	if err := st.startPipeline(); err != nil {
		// The browser is gone or wedged: restore the suspended state the
		// protection machinery believes in, then tear the stream down — the
		// lane's frames channel closes and Stream answers ok=false. The
		// locked teardown body: resume already holds opsMu.
		st.mu.Lock()
		st.protected = true
		st.suspended = true
		st.mu.Unlock()
		st.teardownLocked()
	}
}

// teardown ends the stream deterministically (resolution, disconnect, browser
// exit, or pipeline failure): the screencast stops, every goroutine exits, the
// current frames channel closes (the lane's teardown signal), and the
// registry entry is removed. Idempotent.
func (st *streamSession) teardown() {
	st.opsMu.Lock()
	defer st.opsMu.Unlock()
	st.teardownLocked()
}

// teardownLocked is the teardown body; the caller holds st.opsMu.
func (st *streamSession) teardownLocked() {
	st.mu.Lock()
	if st.ended {
		st.mu.Unlock()
		return
	}
	st.ended = true
	st.protected = false
	cancel, pumpCancel := st.genCancel, st.pumpCancel
	st.mu.Unlock()

	close(st.done) // the sender closes the current frames channel on exit
	if pumpCancel != nil {
		pumpCancel()
	}
	cancel()
	st.stopScreencast() // best-effort: no residual screencast on a live browser
	// The relay hook (add-remote-takeover-viewer): a torn-down session's
	// attached relay connection closes so the host lane learns the end
	// promptly. The relay's mutex is a leaf (never taken while another
	// package lock is held from inside it), so calling here — under opsMu and
	// possibly the session mutex — keeps the m.mu → s.mu lock order intact.
	if st.relay != nil {
		st.relay.closeSessionConns(st.id)
	}
	// The registry removal runs off-goroutine: teardown can fire under the
	// session mutex (the resolution path), and the manager mutex must never
	// be taken while s.mu is held (the package's lock order is m.mu → s.mu).
	go st.remove()
}

// pumpExited runs when the frame source iteration ends. Expected ends are the
// suspend's generation cancel (the session stays live, suspended) and the
// teardown's cancel. Anything else — the browser exited, the page closed, the
// debugger detached — tears the stream down: a stream without a source is
// over (deterministic browser-exit teardown).
func (st *streamSession) pumpExited() {
	st.mu.Lock()
	inert := st.suspended || st.ended
	st.mu.Unlock()
	if inert {
		return
	}
	st.teardown()
}

// connect returns the current frames/input pair for a lane, binding the lane's
// ctx: cancellation is a disconnect and tears the stream down (deterministic
// disconnect teardown). ok=false answers an ended session. The frames channel
// the lane receives closes on the next suspend/teardown; a pending (suspended)
// generation returns an open, empty channel.
func (st *streamSession) connect(ctx context.Context) (<-chan []byte, chan<- []byte, bool) {
	st.mu.Lock()
	if st.ended {
		st.mu.Unlock()
		return nil, nil, false
	}
	frames, input := st.frames, st.input
	st.mu.Unlock()
	if ctx != nil {
		go func() {
			select {
			case <-ctx.Done():
				st.teardown() // lane disconnect ends the stream
			case <-st.done:
			}
		}()
	}
	return frames, input, true
}

// remove drops the registry entry (once). It runs on its own goroutine when
// teardown fires under the session mutex — the manager mutex must never be
// taken while s.mu is held (the package's lock order is m.mu → s.mu).
func (st *streamSession) remove() {
	st.removeOnce.Do(func() {
		st.mgr.mu.Lock()
		delete(st.mgr.streams, st.id)
		st.mgr.mu.Unlock()
	})
}

// storeLatest installs the newest encoded frame in the latest-frame slot and
// nudges the sender. Whatever was there is dropped: the viewer wants the
// newest frame (design D3).
func (st *streamSession) storeLatest(msg []byte, w, h uint32) {
	st.frameMu.Lock()
	st.latest, st.latestW, st.latestH = msg, w, h
	st.frameMu.Unlock()
	select {
	case st.notify <- struct{}{}:
	default: // a notify is already pending; the sender takes the newest
	}
}

// takeLatest drains the latest-frame slot.
func (st *streamSession) takeLatest() []byte {
	st.frameMu.Lock()
	msg := st.latest
	st.latest = nil
	st.frameMu.Unlock()
	return msg
}

// lastFrameDims returns the current frame's device dimensions for the input
// mapping. ok=false before the first frame — with no frame there is no
// viewport to map against, and guessing would misplace input.
func (st *streamSession) lastFrameDims() (uint32, uint32, bool) {
	st.frameMu.Lock()
	defer st.frameMu.Unlock()
	if st.latestW == 0 || st.latestH == 0 {
		return 0, 0, false
	}
	return st.latestW, st.latestH, true
}

// Stream returns the takeover stream's live channels for the WS lane: frames
// yields encoded binary frame messages (see the file comment for the exact
// wire bytes) and CLOSES at every teardown (resolve, disconnect, protection
// suspend, browser exit, pipeline failure); input receives raw client JSON
// input messages and is never closed by the backend. ok=false answers unknown
// or ended sessions; err reports real failures (today: none — unknown ids are
// ok=false, not errors).
//
// Reconnect rule (design D4's protection resume): after a frames-channel
// close, the lane calls Stream again with the same session id. ok=false ends
// the lane; ok=true hands back the current generation's channels — during a
// protection hold that is an open, empty frames channel that begins flowing
// when the hold releases. The input channel is stable across suspensions.
func (m *manager) Stream(ctx context.Context, sessionID string) (<-chan []byte, chan<- []byte, bool, error) {
	m.mu.Lock()
	st := m.streams[sessionID]
	m.mu.Unlock()
	if st == nil {
		return nil, nil, false, nil
	}
	frames, input, ok := st.connect(ctx)
	if !ok {
		return nil, nil, false, nil
	}
	return frames, input, true, nil
}

// StreamTakeover is the package's exported stream entry, the shape the WS
// lane's Deps interface consumes (the manager is internal; exported wrappers
// over managerInstance follow the ShutdownBrowserProfile precedent). The
// pinned signature:
//
//	StreamTakeover(ctx, sessionID) (frames <-chan []byte, input chan<- []byte, ok bool, err error)
func StreamTakeover(ctx context.Context, sessionID string) (frames <-chan []byte, input chan<- []byte, ok bool, err error) {
	return managerInstance().Stream(ctx, sessionID)
}

// streamForTakeover is the begin-time streamed takeover: acquire the profile's
// live session, hold it for the person, land the takeover URL (the same
// carry-over semantics as the headed relaunch), and start the stream over the
// session's own CDP connection. A profile with no live session, a dead
// browser, or an armed protection answers errStreamSessionUnavailable — a
// stream has nothing to stream (design D1: the held session IS the stream
// surface), and design D4 forbids streaming a protected screen.
func (m *manager) streamForTakeover(name, requestID, landingURL string) (*streamSession, error) {
	s, release, err := m.sessionForProfile(name)
	if err != nil {
		return nil, err
	}
	if s == nil || !s.sessionAlive() || s.protection != nil {
		if release != nil {
			release()
		}
		return nil, errStreamSessionUnavailable
	}
	// The hold makes every public tool refuse while the person drives the
	// stream — the same freeze the headed relaunch arms.
	s.holdSession(requestID)
	release()

	if landingURL != "" {
		s.carryOver(landingURL) // best-effort: the person can navigate by hand
	}

	st, err := m.newStreamSession(name, s, requestID)
	if err != nil {
		m.releaseStreamHold(name)
		return nil, err
	}
	if err := st.start(); err != nil {
		st.teardown()
		m.releaseStreamHold(name)
		return nil, err
	}
	// Publish the stream on the session so the protection hooks reach it
	// (design D4). Under the session mutex, like every guarded field.
	s.mu.Lock()
	s.stream = st
	s.mu.Unlock()
	return st, nil
}

// releaseStreamHold undoes the begin-time hold when the stream could not
// start: the takeover failed, the parent gets the fixed failure receipt, and
// the session must not stay frozen for a stream that never existed.
func (m *manager) releaseStreamHold(name string) {
	m.mu.Lock()
	s := m.sessions[name]
	if s != nil {
		s.mu.Lock()
	}
	m.mu.Unlock()
	if s == nil {
		return
	}
	s.releaseSessionHold()
	s.mu.Unlock()
}

// sessionForProfile returns the profile's live session locked, or (nil, nil,
// nil) when none is tracked. Unlike acquire it never launches — a takeover
// streams the browser the agent was using or fails.
func (m *manager) sessionForProfile(name string) (*profileSession, func(), error) {
	m.mu.Lock()
	s := m.sessions[name]
	if s != nil {
		s.mu.Lock()
	}
	m.mu.Unlock()
	if s == nil {
		return nil, nil, nil
	}
	return s, s.mu.Unlock, nil
}
