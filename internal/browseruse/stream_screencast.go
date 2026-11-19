package browseruse

import (
	"context"
	"errors"
	"iter"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// This file is the streamed takeover's screencast pump (add-remote-takeover-
// viewer task 1.2, design D2): one goroutine drains the page's
// Page.screencastFrame events, acknowledges each frame (the browser holds
// further frames back until the ack — default maxFramesInFlight), encodes the
// wire frame with its device dimensions, and installs it in the latest-frame
// slot. A second goroutine delivers the newest slot contents to the lane's
// frames channel. Splitting encode from deliver is the stale-frame drop: a
// slow lane backs up nothing — the slot keeps only the newest frame, because
// a viewer wants the newest frame, not a queue of old ones (design D3).
//
// Damage-driven by protocol: the browser produces a screencast frame only on
// page change, so a parked login page costs nothing. everyNthFrame caps the
// rate on busy pages: the frame counter runs on Chromium's compositor (60 Hz
// on the standard display), so every 3rd frame yields at most ~20 fps — the
// ceiling design D2 pins for takeover streams, since login and captcha flows
// have a generous latency budget and smoothness is not the goal.

// callSessionCDP issues one CDP command on the held session's page target —
// the same executor the engine uses (design D1: one connection, no second
// debugger attach). A nil target is the hermetic-test-double shape, where
// every CDP touchpoint is a seam; the defaults must never reach it.
func callSessionCDP[P, R any](ctx context.Context, tgt *chromedp.Target, cmd cdp.Command[P, R], params P) (R, error) {
	if tgt == nil {
		var zero R
		return zero, errors.New("browser: stream CDP command without a target")
	}
	return cdp.Call(ctx, tgt, cmd, params)
}

// streamEveryNthFrame caps the screencast at D2's 10-20 fps ceiling: 60 Hz
// compositor / 3 = ~20 fps on busy pages, while damage-driven delivery keeps
// static pages free.
const streamEveryNthFrame = 3

// streamMaxFramesInFlight pins the browser's unacked-frame budget explicitly:
// the pump acknowledges every frame it sees, so the budget only matters on a
// wedged lane, where it throttles the browser instead of buffering frames.
const streamMaxFramesInFlight = 3

// screencastSource subscribes to the streamed session's screencast frames:
// chromedp.Events on the page context — the same target the engine uses (no
// second debugger attach, design D1). The subscription starts when the
// iterator is created and ends when ctx is cancelled or the iteration breaks,
// so a suspend or teardown leaves no residual event subscription.
func screencastSource(ctx context.Context) iter.Seq2[page.EventScreencastFrame, error] {
	return chromedp.Events(ctx, page.ScreencastFrame)
}

// streamSession's source seam dispatch: the test-seam override, else the
// default chromedp subscription.
func (st *streamSession) frameSource(ctx context.Context) iter.Seq2[page.EventScreencastFrame, error] {
	if st.sourceFn != nil {
		return st.sourceFn(ctx)
	}
	return screencastSource(ctx)
}

// startScreencast issues Page.startScreencast on the held session's target:
// JPEG format (design D2), the frame-rate ceiling, and the explicit
// in-flight budget.
func (st *streamSession) startScreencast(ctx context.Context) error {
	if st.startFn != nil {
		return st.startFn(ctx)
	}
	_, err := callSessionCDP(ctx, st.tgt, page.StartScreencast, page.StartScreencastParams{
		Format:            page.StartScreencastFormatJpeg,
		EveryNthFrame:     streamEveryNthFrame,
		MaxFramesInFlight: streamMaxFramesInFlight,
	})
	return err
}

// stopScreencast issues Page.stopScreencast: the teardown's no-residual-
// debugger-state guarantee (task 1.1). Best-effort — a browser that died
// underneath the stream has no screencast left to stop.
func (st *streamSession) stopScreencast() {
	ctx, cancel := context.WithTimeout(st.baseCtx, streamCmdTimeout)
	defer cancel()
	if st.stopFn != nil {
		_ = st.stopFn(ctx)
		return
	}
	_, _ = callSessionCDP(ctx, st.tgt, page.StopScreencast, cdp.Empty{})
}

// ackFrame acknowledges one screencast frame so the browser keeps producing.
func (st *streamSession) ackFrame(ctx context.Context, frameID int64) error {
	if st.ackFn != nil {
		return st.ackFn(ctx, frameID)
	}
	_, err := callSessionCDP(ctx, st.tgt, page.ScreencastFrameAck, page.ScreencastFrameAckParams{SessionID: frameID})
	return err
}

// pumpLoop drains the frame source until it ends (cancel, browser exit, or
// source error) and then reports the exit, which decides between the expected
// suspend/teardown ends and the browser-exit teardown.
func (st *streamSession) pumpLoop(pumpCtx context.Context, src iter.Seq2[page.EventScreencastFrame, error]) {
	for ev, err := range src {
		if err != nil {
			break
		}
		st.handleFrame(pumpCtx, ev)
	}
	st.pumpExited()
}

// handleFrame encodes one screencast frame into the latest-frame slot. Frames
// arriving after a suspend are skipped (the cast is stopping; their ack is
// skipped with them — harmless, the browser's budget only throttles a cast
// that is about to be re-issued). Frames without usable metadata are dropped:
// unmappable frames must not reach the card.
func (st *streamSession) handleFrame(ctx context.Context, ev page.EventScreencastFrame) {
	st.mu.Lock()
	live := !st.suspended && !st.ended
	st.mu.Unlock()
	if !live {
		return
	}
	w, h, ok := streamFrameDims(ev.Metadata)
	if !ok || len(ev.Data) == 0 {
		return
	}
	// Ack before delivering: the browser holds further frames until the ack
	// arrives, so the ack pace — not the lane's pace — drives production, and
	// the pump never queues.
	_ = st.ackFrame(ctx, ev.SessionID) // best-effort: a failed ack throttles a dying cast
	st.storeLatest(streamFrameMessage(w, h, ev.Data), w, h)
}

// senderLoop delivers the newest frame to its generation's frames channel.
// It exits — closing the channel exactly once — when the generation is
// cancelled (suspend: the lane's protected-state signal) or the stream is
// torn down (the lane's teardown signal). A blocked send races neither: the
// select watches both cancellation signals, so a lane that stops reading
// never wedges the stream.
func (st *streamSession) senderLoop(gen *streamGen) {
	defer st.closeGenFrames(gen)
	for {
		select {
		case <-st.done:
			return
		case <-gen.ctx.Done():
			return
		case <-st.notify:
			msg := st.takeLatest()
			if msg == nil {
				continue
			}
			select {
			case gen.frames <- msg:
			case <-st.done:
				return
			case <-gen.ctx.Done():
				return
			}
		}
	}
}

// closeGenFrames closes a generation's frames channel exactly once — the
// lane's visible signal that this generation ended (protected state or
// teardown; the lane re-calls Stream to learn which).
func (st *streamSession) closeGenFrames(gen *streamGen) {
	gen.closeOnce.Do(func() {
		close(gen.frames)
	})
}
