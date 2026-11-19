package browseruse

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/chromedp/cdproto/input"
)

// This file is the streamed takeover's input dispatch (add-remote-takeover-
// viewer task 1.3): the person's pointer and key events arrive on the lane's
// input channel as raw JSON (see stream.go for the pinned wire contract),
// get parsed, checked, and mapped, and are dispatched into the held session's
// page via the Input domain — through the same CDP executor as everything
// else (design D1).
//
// Every message passes four gates, in order:
//
//  1. parse — malformed JSON is dropped with a debug log;
//  2. session binding — the message's sid must name this stream session;
//     a mismatch is a protocol violation, not noise: the input is dropped
//     AND the stream session tears down (the frames channel closes — the
//     lane's end signal), so a client sending another session's binding
//     loses the lane;
//  3. protection — while strong protection holds (the mirrored flag the
//     attention hooks keep current), input is refused (design D4);
//  4. mapping — xf/yf fractions of the LAST frame's device dimensions
//     multiply out to viewport pixels; with no frame yet there is no viewport
//     to map against, and out-of-range fractions are malformed.
//
// Dispatch never takes the session mutex: input interacts with the page
// directly, exactly like the screencast frames never queue behind the
// per-tab operation queue (design D3).

// streamPointerInput is the lane's pointer message shape.
type streamPointerInput struct {
	SID     string  `json:"sid"`
	Type    string  `json:"type"` // "pointer"
	Action  string  `json:"action"`
	XF      float64 `json:"xf"`
	YF      float64 `json:"yf"`
	Buttons int     `json:"buttons"`
}

// streamKeyInput is the lane's key message shape.
type streamKeyInput struct {
	SID       string `json:"sid"`
	Type      string `json:"type"` // "key"
	Action    string `json:"action"`
	Key       string `json:"key"`
	Text      string `json:"text"`
	Modifiers int    `json:"modifiers"`
}

// streamInputLoop consumes the lane's raw input messages for one generation.
// The channel is the session's stable input channel; the loop exits when its
// generation is cancelled (suspend) or the stream ends, and the next
// generation's loop takes the channel back over.
func (st *streamSession) inputLoop(gen *streamGen) {
	for {
		select {
		case <-gen.ctx.Done():
			return
		case <-st.done:
			return
		case raw := <-st.input:
			st.dispatchInput(raw)
		}
	}
}

// dispatchInput runs one raw client message through the gates and dispatches
// it. Never blocks on the browser: a wedged or dying browser fails the
// bounded CDP call and the stream keeps consuming.
func (st *streamSession) dispatchInput(raw []byte) {
	var probe struct {
		SID    string `json:"sid"`
		Type   string `json:"type"`
		Action string `json:"action"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		streamDebugLogf(st.id, "malformed input dropped: %v", err)
		return
	}
	// Session binding on EVERY message (design D3): a lane bound to one
	// takeover session cannot drive another one, no matter what its client
	// sends. A mismatch is a protocol violation: the input is dropped and
	// the stream session tears down — the frames channel closes, the lane
	// sees the end, and the card falls back to its ended state. Malformed
	// (but not mismatched) input above stays drop-only.
	if probe.SID != st.id {
		streamDebugLog(st.id, "wrong-session input: dropped, tearing the stream down")
		st.teardown()
		return
	}
	st.mu.Lock()
	refused := st.protected || st.suspended || st.ended
	st.mu.Unlock()
	if refused {
		// Protection hold (design D4): the screencast is down and the person's
		// input must not reach the page. Silent refusal; the card learned the
		// state from the frames-channel close.
		return
	}
	switch probe.Type {
	case "pointer":
		st.dispatchPointer(probe.Action, raw)
	case "key":
		st.dispatchKey(probe.Action, raw)
	default:
		streamDebugLogf(st.id, "input of unknown type %q dropped", probe.Type)
	}
}

// dispatchPointer maps a pointer message's fractions onto the last frame's
// device dimensions and dispatches the mouse event. Caller: dispatchInput
// (gates 1-3 passed); the mapping gate lives here.
func (st *streamSession) dispatchPointer(action string, raw []byte) {
	var msg streamPointerInput
	if err := json.Unmarshal(raw, &msg); err != nil || !validStreamPointerAction(action) {
		streamDebugLog(st.id, "malformed pointer input dropped")
		return
	}
	if !streamValidFraction(msg.XF) || !streamValidFraction(msg.YF) {
		streamDebugLog(st.id, "out-of-range pointer fraction dropped")
		return
	}
	w, h, ok := st.lastFrameDims()
	if !ok {
		streamDebugLog(st.id, "pointer input before the first frame dropped")
		return
	}
	var evType input.DispatchMouseEventType
	switch action {
	case "down":
		evType = input.DispatchMouseEventTypeMousePressed
	case "up":
		evType = input.DispatchMouseEventTypeMouseReleased
	default:
		evType = input.DispatchMouseEventTypeMouseMoved
	}
	params := input.DispatchMouseEventParams{
		Type: evType,
		// The OpenBot mapping rule: fractions of the last frame multiply out
		// to the current frame's device dimensions (viewport CSS pixels).
		X:          streamScaleFraction(msg.XF, w),
		Y:          streamScaleFraction(msg.YF, h),
		Button:     streamMouseButtonFor(msg.Buttons),
		Buttons:    int64(msg.Buttons),
		ClickCount: streamClickCount(evType),
	}
	ctx, cancel := context.WithTimeout(st.baseCtx, streamCmdTimeout)
	defer cancel()
	if st.mouseFn != nil {
		if err := st.mouseFn(ctx, params); err != nil {
			streamDebugLogf(st.id, "pointer dispatch failed: %v", err)
		}
		return
	}
	if _, err := callSessionCDP(ctx, st.tgt, input.DispatchMouseEvent, params); err != nil {
		streamDebugLogf(st.id, "pointer dispatch failed: %v", err)
	}
}

// dispatchKey maps a key message onto a CDP key event. The key name rides the
// Key field (the DOM-defined meaning, e.g. "Enter", "a"); the optional text
// rides the down event only (CDP ignores it for keyUp).
func (st *streamSession) dispatchKey(action string, raw []byte) {
	var msg streamKeyInput
	if err := json.Unmarshal(raw, &msg); err != nil || !validStreamKeyAction(action) || msg.Key == "" {
		streamDebugLog(st.id, "malformed key input dropped")
		return
	}
	var evType input.DispatchKeyEventType
	var text string
	switch action {
	case "down":
		evType = input.DispatchKeyEventTypeKeyDown
		text = msg.Text
	default:
		evType = input.DispatchKeyEventTypeKeyUp
	}
	params := input.DispatchKeyEventParams{
		Type:      evType,
		Key:       msg.Key,
		Text:      text,
		Modifiers: int64(msg.Modifiers),
	}
	ctx, cancel := context.WithTimeout(st.baseCtx, streamCmdTimeout)
	defer cancel()
	if st.keyFn != nil {
		if err := st.keyFn(ctx, params); err != nil {
			streamDebugLogf(st.id, "key dispatch failed: %v", err)
		}
		return
	}
	if _, err := callSessionCDP(ctx, st.tgt, input.DispatchKeyEvent, params); err != nil {
		streamDebugLogf(st.id, "key dispatch failed: %v", err)
	}
}

// streamValidFraction pins the fraction domain: the OpenBot rule maps the
// card's canvas coordinates into [0,1] of the last frame; anything outside is
// a client bug, not something to clamp.
func streamValidFraction(f float64) bool {
	return f >= 0 && f <= 1
}

// streamScaleFraction maps one frame fraction onto one device dimension —
// the mapping math the tests pin (task 1.5).
func streamScaleFraction(f float64, dim uint32) float64 {
	return f * float64(dim)
}

// streamMouseButtonFor picks the CDP button from the lane's pressed-bitmask:
// the primary (left) bit wins, then right, then middle; no bit is the none
// button (plain moves).
func streamMouseButtonFor(buttons int) input.MouseButton {
	switch {
	case buttons&1 != 0:
		return input.MouseButtonLeft
	case buttons&2 != 0:
		return input.MouseButtonRight
	case buttons&4 != 0:
		return input.MouseButtonMiddle
	default:
		return input.MouseButtonNone
	}
}

// streamClickCount marks press/release as single clicks; moves carry none.
func streamClickCount(evType input.DispatchMouseEventType) int64 {
	if evType == input.DispatchMouseEventTypeMousePressed || evType == input.DispatchMouseEventTypeMouseReleased {
		return 1
	}
	return 0
}

// validStreamPointerAction / validStreamKeyAction pin the action enums.
func validStreamPointerAction(action string) bool {
	return action == "move" || action == "down" || action == "up"
}

func validStreamKeyAction(action string) bool {
	return action == "down" || action == "up"
}

// streamDebugLog / streamDebugLogf are the stream's debug lines: malformed
// and wrong-session messages are dropped silently in the product sense (no
// error to the lane) but never invisibly. The standard logger is the
// package's logging seam (the fill frame's quietLogs swaps it out, which also
// silences this).
func streamDebugLog(id, msg string) {
	log.Printf("browser: stream %s: %s", id, msg)
}

func streamDebugLogf(id, format string, args ...any) {
	streamDebugLog(id, fmt.Sprintf(format, args...))
}
