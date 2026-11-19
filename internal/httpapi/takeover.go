package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// The takeover stream lane (add-remote-takeover-viewer task 2.1/2.2, design
// D3): GET /v1/takeover/<sessionID>/stream upgrades to WebSocket and relays
// one takeover session's stream in both directions — backend-encoded binary
// frames out, client JSON input in — against the TakeoverStreamBackend the
// server entrypoint wires. The lane is a dumb pipe: it parses NOTHING
// beyond framing sanity. Frames pass through byte-identical (the backend
// already caps fps and drops stale frames, so the lane needs no rate or
// latest-frame guard); input passes through byte-identical (the backend
// validates the session binding and maps the coordinates; design D3 "input
// frames carry the session binding"; spec "Wrong-session input refused" is
// enforced where the session lives). Screencast delivery stays outside the
// per-tab operation queue by construction: the frames channel is the
// backend's own pump, so the lane can never delay an agent tool call
// (spec "Watching never delays tool calls").
//
// Like the display proxy, this file runs already authenticated: the gate
// wraps the handler wholesale at the mount and covers every WS upgrade
// (display_gate_test.go pins the parity; the takeover gate coverage joins
// it in takeover_gate_test.go). Everything under /v1/takeover/ other than
// the stream route is the files routes' fixed 404 — session existence and
// state are unprobeable through wrong paths (design D3).
//
// Close semantics (task 2.2): the backend owns teardown — it CLOSES the
// frames channel on resolve, protection hold, or backend-side error — and
// the lane answers it with a 1000 normal-closure close frame. A lane-side
// error while the backend is still live (a frame write failing on a live
// lane) closes with 1011. Either direction ending cancels the lane context,
// which is what tells the backend the client is gone (cancellation also
// kills the underlying connection, so the close frame goes out first — see
// relayTakeover); the handler's Stop cancels every lane through the same
// relay context the display relays use.

// takeoverPrefix is the mount point for the takeover stream route. The
// server entrypoint registers the handler under this prefix wrapped in the
// same BearerGate as /v1/files/ and /v1/machines/ (design D3); ServeHTTP
// dispatches on it.
const takeoverPrefix = "/v1/takeover/"

// maxTakeoverInput bounds one client input message. Input is a tiny pointer
// or key JSON event; anything larger can never be a legitimate input, so it
// is dropped (not relayed) and the lane stays up — the size guard is
// framing sanity, the only parsing the lane does (design D3).
const maxTakeoverInput = 64 << 10

// serveTakeover dispatches the /v1/takeover/ subtree. The stream route is
// the ONLY path here: everything else is the same fixed 404 the files routes
// answer, so session existence and state never leak through wrong paths
// (design D3).
func (h *Handler) serveTakeover(w http.ResponseWriter, r *http.Request) {
	seg := strings.Split(strings.TrimPrefix(r.URL.Path, takeoverPrefix), "/")
	switch {
	case len(seg) == 2 && seg[1] == "stream":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		h.handleTakeoverStream(w, r, seg[0])
	default:
		notFound(w)
	}
}

// handleTakeoverStream binds one lane and upgrades it to WebSocket. The
// backend binds BEFORE the upgrade: an unknown or ended session answers the
// fixed 404 as a plain HTTP error instead of a WS connection that dies
// mid-handshake (the display resolver's dial-before-upgrade posture), and no
// lane state leaks either way. Every caller reaching here is already
// authenticated — the gate wraps the whole handler at the mount.
func (h *Handler) handleTakeoverStream(w http.ResponseWriter, r *http.Request, sessionID string) {
	if h.takeover == nil {
		notFound(w)
		return
	}

	// The lane context derives from the handler's relay context — never the
	// request's, which the server cancels once the hijacked handler returns
	// (the display relay's discipline). It is what the backend watches for
	// lane death, so cancellation must flow: Stop tears live lanes down, and
	// the relay cancels it when either pump ends.
	laneCtx, cancel := context.WithCancel(h.relayCtx)
	frames, input, ok, err := h.takeover.Stream(laneCtx, sessionID)
	if err != nil {
		cancel()
		slog.Debug("httpapi: bind takeover stream", "error", err)
		notFound(w)
		return
	}
	if !ok {
		cancel()
		notFound(w)
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// No subprotocol: the frames and input are the pinned lane contract,
		// not a client-negotiated dialect (the display route's `binary`
		// subprotocol is a noVNC websockify artifact this lane does not need).
		// Origin is not a credential here, same as the display route: the
		// gate already authenticated this connection by bearer token.
		OriginPatterns: []string{"*"},
	})
	if err != nil {
		// Accept wrote the error response itself; nothing relayed and the
		// freshly bound lane must not linger.
		cancel()
		return
	}
	conn.SetReadLimit(maxWSMessage)

	go h.relayTakeover(conn, laneCtx, cancel, frames, input)
}

// relayTakeover pumps both directions until either side drops: backend
// frames channel → binary WS messages (byte-identical pass-through), WS
// text messages → the backend's input sink (byte-identical, within the size
// guard). Either pump's exit cancels the lane context, which unblocks the
// other pump's ctx-aware WS ops and tells the backend the lane is dead —
// deterministic teardown in both directions, including a sink send parked
// on an undrained backend when the client vanishes mid-dispatch.
//
// The close code (task 2.2): the backend closes frames on every teardown
// (resolve, protection, error) and that is the lane answering 1000 normal
// closure; a frame write failing while the lane context is still live is a
// lane error and answers 1011. Client disconnects and handler Stop end the
// lane at 1000 (the display relay's default closure). The close handshake
// is the frame pump's job, run BEFORE any lane cancellation: the library
// kills the underlying connection the moment a ctx-aware op's context
// cancels, and a close frame can then never go out. Only the frame pump
// writes closeStatus (it reads it in the same goroutine).
func (h *Handler) relayTakeover(conn *websocket.Conn, ctx context.Context, cancel context.CancelFunc, frames <-chan []byte, input chan<- []byte) {
	defer cancel()

	closeStatus := websocket.StatusNormalClosure

	var pumps sync.WaitGroup
	pumps.Add(2)

	// backend frames → viewer: each frame is one binary WS message,
	// untouched. The backend caps fps and drops stale frames, so no lane-side
	// rate guard; a slow viewer just backpressures into the backend's
	// latest-frame buffer (design D3).
	go func() {
		defer pumps.Done()
		defer cancel()
		for frame := range frames {
			if err := conn.Write(ctx, websocket.MessageBinary, frame); err != nil {
				if ctx.Err() == nil {
					// The write failed on a live lane, not through lane
					// cancellation: a lane error, not a backend teardown.
					closeStatus = websocket.StatusInternalError
				}
				break
			}
		}
		// The lane ends with the close handshake while the connection may
		// still be alive — backend teardown (frames closed: resolve,
		// protection, error) answers 1000, a live-lane write failure 1011.
		// The peer's close frame also unblocks the read pump's parked Read.
		// Best effort: on an already-dead connection it just fails.
		conn.Close(closeStatus, "")
	}()

	// viewer → backend: text JSON input events in, untouched bytes out.
	// Binary messages and oversize texts are dropped, never relayed (the
	// lane's only framing sanity, design D3).
	go func() {
		defer pumps.Done()
		defer cancel()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue // input is text JSON per the wire contract; drop the rest
			}
			if len(data) > maxTakeoverInput {
				slog.Debug("httpapi: takeover input message exceeds the framing bound", "bytes", len(data))
				continue
			}
			select {
			case input <- data:
			case <-ctx.Done():
				return
			}
		}
	}()

	pumps.Wait()
}
