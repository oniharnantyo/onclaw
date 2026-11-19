package httpapi

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// The machine display proxy (add-machine-sandbox tasks 3.1, design D3/D4,
// spec "Machine display panel"): GET /v1/machines/<agentID>/display/websockify
// upgrades to WebSocket and relays the machine's raw RFB 3.8 display TCP
// upstream (Resolution.DisplayUpstream) in both directions as binary WS
// messages — a stream relay, no re-framing, exactly the arrangement the
// spike validated against smolvm's own websockify (spike.md §1.2). The
// display port itself has NO authentication (design D3, the hard rule): it
// never faces the network except through the BearerGate that wraps this
// handler wholesale at the mount — the same mount discipline as the file
// routes — so everything in this file runs already authenticated and the
// resolver alone decides what exists. Every other path under
// /v1/machines/ is the files routes' fixed 404: no listing, no path
// probing, no raw port exposure.
//
// Input exclusivity (spec "Machine display panel": input remains exclusive
// to the approved interactive session) is enforced server-side, in two
// layers. Up front, mode=interactive claims the agent's single interactive
// slot — a second interactive claim is refused with a fixed reason and
// view-only attaches never claim. Per message, view-only relays pass the
// client stream through rfbInputFilter, which drops input messages
// (KeyEvent, PointerEvent, ClientCutText, QEMU extended key event) before
// any byte reaches the machine — the frontend's approval flow gates who
// ASKS; this is what makes the answer structural.

// machinesPrefix is the mount point for the machine display routes. The
// server entrypoint registers this handler under BOTH prefixes wrapped in
// the same BearerGate as /v1/files/ (design D3); ServeHTTP dispatches on
// them.
const machinesPrefix = "/v1/machines/"

// displaySubprotocol is the subprotocol negotiated with noVNC — the
// websockify-standard `binary` (spike.md §1.2: the RFB handshake rides
// unframed inside binary WS messages).
const displaySubprotocol = "binary"

// The fixed display refusals (the files routes' D6 discipline: every
// refusal is fixed text, never a machine, upstream, or state detail).
const (
	// errDisplayBusy refuses a second interactive claim while one is held
	// (spec: input remains exclusive to the approved interactive session).
	errDisplayBusy = "another session controls this display's input"

	// errRFBOversize and errRFBUnknown refuse a view-only stream the filter
	// cannot classify: an unclaimed client message type (or a claimed
	// length beyond the bound) can never be re-aligned, so the connection
	// is dropped rather than forwarded blind. They never reach the wire.
	errRFBOversize = "rfb client message exceeds the length bound"
	errRFBUnknown  = "rfb: unknown client message type"
)

// maxWSMessage bounds one WS message read from a viewer. RFB client
// messages are tiny (the largest legitimate one is a clipboard text, which
// view-only drops anyway); the limit is an abuse bound, not a protocol
// requirement.
const maxWSMessage = 1 << 20

// maxRFBMessage bounds one RFB client message. SetEncodings and
// SetColourMapEntries size from their own headers and ClientCutText from a
// client-claimed u32 — all untrusted, all bounded here.
const maxRFBMessage = 1 << 20

// displayDialTimeout bounds the upstream dial. The resolver already resolved
// the address, so a slow connect means a stopped machine: refused promptly
// with the fixed 404, never a half-open viewer connection.
const displayDialTimeout = 5 * time.Second

// rfbHandshakeClientBytes is the length of the client's share of the RFB 3.8
// NO-AUTH handshake (design D3: the display has no authentication of its
// own, and the pinned image's server is exactly the spike's RFB 003.008
// None-security flow — spike.md §1.2): the 12-byte version reply, the 1-byte
// security choice (None), and the 1-byte ClientInit. Those bytes pass the
// filter verbatim; typed message parsing begins after them. A server that
// negotiated any other security flow would push extra client bytes into
// typed parsing — refused as unknown there, which is fail-closed for an
// unexpected auth flow.
const rfbHandshakeClientBytes = 14

// DisplayRefusal is the typed resolver error carrying a fixed user-facing
// reason (the sandbox package's fixed-refusal vocabulary): the route answers
// it with a 404 carrying the refusal text instead of the bare "not found" —
// an authenticated caller may learn a fixed reason, never a machine detail
// (design D3). errors.As resolves it through wrapped chains, so the server
// entrypoint's resolver can return it however its wiring wraps sandbox
// refusals.
type DisplayRefusal struct {
	Text string
}

func (e *DisplayRefusal) Error() string   { return e.Text }
func (e *DisplayRefusal) Refusal() string { return e.Text }

// serveMachines dispatches the /v1/machines/ subtree. The websockify route
// is the ONLY path here: everything else — listings, other display paths,
// other machine endpoints — is the same fixed 404 the files routes answer,
// so machine existence, state, and ports are all unprobeable through wrong
// paths (design D3).
func (h *Handler) serveMachines(w http.ResponseWriter, r *http.Request) {
	seg := strings.Split(strings.TrimPrefix(r.URL.Path, machinesPrefix), "/")
	switch {
	case len(seg) == 3 && seg[1] == "display" && seg[2] == "websockify":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		h.handleDisplayWebsockify(w, r, seg[0])
	default:
		notFound(w)
	}
}

// handleDisplayWebsockify upgrades one viewer to WebSocket and relays it to
// the agent's machine display upstream. Every caller reaching here is
// already authenticated — the gate wraps the whole handler at the mount —
// so the resolver alone decides what exists: ok false, a resolver error, a
// refused dial, and a nil resolver are all the fixed 404, with a typed
// refusal allowed to carry its fixed text (design D3: never leak machine
// existence or state details).
func (h *Handler) handleDisplayWebsockify(w http.ResponseWriter, r *http.Request, agentID string) {
	if h.display == nil {
		notFound(w)
		return
	}
	upstreamAddr, ok, err := h.display.DisplayTarget(r.Context(), agentID)
	if err != nil {
		var refusal *DisplayRefusal
		if errors.As(err, &refusal) {
			http.Error(w, refusal.Refusal(), http.StatusNotFound)
			return
		}
		notFound(w)
		return
	}
	if !ok || upstreamAddr == "" {
		notFound(w)
		return
	}

	// Input exclusivity, layer one (spec "Machine display panel"):
	// mode=interactive claims the agent's single interactive slot; a second
	// claim is refused with the fixed reason BEFORE the upgrade. Any other
	// mode — none, view, a typo — attaches view-only, the spec's default,
	// so a downgrade is the only silent interpretation.
	interactive := r.URL.Query().Get("mode") == "interactive"
	if interactive && !h.slots.claim(agentID) {
		http.Error(w, errDisplayBusy, http.StatusConflict)
		return
	}

	// The upstream dials BEFORE the upgrade: a stopped machine answers the
	// fixed 404 as a plain HTTP error instead of a WS connection that dies
	// mid-handshake, and no state leaks either way.
	upstream, err := net.DialTimeout("tcp", upstreamAddr, displayDialTimeout)
	if err != nil {
		if interactive {
			h.slots.release(agentID)
		}
		slog.Debug("httpapi: dial machine display upstream", "error", err)
		notFound(w)
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols: []string{displaySubprotocol},
		// Origin is not a credential here: the gate already authenticated
		// this connection by bearer token (the browser rides the ?token=
		// fallback noVNC needs — the same token story as every gated path),
		// and the panel's page host may differ from the gateway's public
		// host behind a rename.
		OriginPatterns: []string{"*"},
	})
	if err != nil {
		// Accept wrote the error response itself; nothing relayed and the
		// upstream must not linger.
		upstream.Close()
		if interactive {
			h.slots.release(agentID)
		}
		return
	}
	conn.SetReadLimit(maxWSMessage)

	// The relay outlives ServeHTTP (hijacked connection), so it runs on the
	// handler's relay context — never the request's, which the server
	// cancels once the hijacked handler returns.
	go h.relayDisplay(conn, upstream, interactive, func() {
		if interactive {
			h.slots.release(agentID)
		}
	})
}

// relayDisplay pumps both directions until either side drops: WS binary
// messages ↔ the raw RFB TCP stream, chunked as the sides deliver them —
// chunk boundaries carry no meaning (RFB is a stream and noVNC handles
// arbitrary WS message boundaries, spike.md §1.2). View-only connections
// pass the client stream through rfbInputFilter, dropping input before the
// machine ever sees it (input exclusivity, layer two); interactive
// connections relay everything. release runs once on exit — the interactive
// slot release — and every teardown runs whichever side ends the relay.
func (h *Handler) relayDisplay(conn *websocket.Conn, upstream net.Conn, interactive bool, release func()) {
	defer release()
	defer conn.Close(websocket.StatusNormalClosure, "")

	ctx, cancel := context.WithCancel(h.relayCtx)
	defer cancel()

	// Either pump's exit unblocks the other: cancel covers the ctx-aware WS
	// ops, upstream.Close covers the plain TCP ops. The watcher covers the
	// case where BOTH pumps are parked inside TCP ops — neither would call
	// cancel on its own.
	var pumps sync.WaitGroup
	pumps.Add(3) // both pumps plus the watcher
	go func() {
		defer pumps.Done()
		<-ctx.Done()
		upstream.Close()
	}()

	// upstream → viewer: each read chunk becomes one binary WS message.
	go func() {
		defer pumps.Done()
		defer upstream.Close()
		defer cancel()
		buf := make([]byte, 32*1024)
		for {
			n, err := upstream.Read(buf)
			if n > 0 {
				if werr := conn.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	// viewer → upstream: WS messages in, (filtered) bytes out.
	go func() {
		defer pumps.Done()
		defer upstream.Close()
		defer cancel()
		filter := newRFBInputFilter()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageBinary {
				continue // RFB clients speak binary; anything else is dropped
			}
			chunks := [][]byte{data}
			if !interactive {
				chunks, err = filter.pass(data)
				if err != nil {
					// The stream can no longer be classified, so the
					// view-only relay refuses the connection rather than
					// forwarding bytes it cannot vouch for.
					slog.Debug("httpapi: view-only display relay stopped on unclassifiable message", "error", err)
					return
				}
			}
			for _, chunk := range chunks {
				if _, err := upstream.Write(chunk); err != nil {
					return
				}
			}
		}
	}()

	pumps.Wait()
}

// interactiveSlots holds each agent's single interactive display slot (spec
// "Machine display panel": input remains exclusive to the approved
// interactive session). A claim is try-only: a second interactive claim
// while one is held is refused with the fixed reason, and view-only attaches
// never claim. The slot releases on disconnect. Isolation between agents is
// structural — each agent's route reaches only the upstream its own id
// resolves to, so one agent's slot can never affect another's.
type interactiveSlots struct {
	mu   sync.Mutex
	held map[string]struct{}
}

func newInteractiveSlots() *interactiveSlots {
	return &interactiveSlots{held: make(map[string]struct{})}
}

func (s *interactiveSlots) claim(agentID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.held[agentID]; busy {
		return false
	}
	s.held[agentID] = struct{}{}
	return true
}

func (s *interactiveSlots) release(agentID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.held, agentID)
}

// rfbInputFilter carries the stream-parsing state across WS messages for one
// view-only connection: RFB is a stream, so a client message may straddle
// two WS messages and several may share one. pass returns exactly the bytes
// of the non-input messages, so the machine never sees input from a
// view-only viewer regardless of how noVNC frames its writes.
type rfbInputFilter struct {
	// pending holds bytes of a message whose header has been seen but whose
	// full length has not arrived yet.
	pending []byte
	// handshake counts the remaining no-auth handshake bytes to pass
	// verbatim before typed parsing begins (rfbHandshakeClientBytes).
	handshake int
}

func newRFBInputFilter() rfbInputFilter {
	return rfbInputFilter{handshake: rfbHandshakeClientBytes}
}

// pass filters one WS message's bytes. An error means the stream can no
// longer be classified (an unknown client message type, or a claimed length
// beyond the bound); the caller must drop the connection rather than
// forward blind.
func (f *rfbInputFilter) pass(msg []byte) ([][]byte, error) {
	if len(f.pending) == 0 {
		f.pending = msg
	} else {
		f.pending = append(f.pending, msg...)
	}
	var out [][]byte
	for len(f.pending) > 0 {
		if f.handshake > 0 {
			n := min(f.handshake, len(f.pending))
			out = append(out, append([]byte(nil), f.pending[:n]...))
			f.pending = f.pending[n:]
			f.handshake -= n
			continue
		}
		need, drop, err := rfbClientMessageShape(f.pending)
		if err != nil {
			return nil, err
		}
		if len(f.pending) < need {
			break // the message straddles WS messages; wait for the rest
		}
		if !drop {
			out = append(out, append([]byte(nil), f.pending[:need]...))
		}
		f.pending = f.pending[need:]
	}
	return out, nil
}

// rfbClientMessageShape reports how many bytes the next RFB client→server
// message needs and whether it is input. The core RFB 3.8 client message
// set plus QEMU's extended key event (which noVNC sends alongside KeyEvent
// when the server advertises it): SetPixelFormat(0), SetColourMapEntries(1),
// SetEncodings(2), FramebufferUpdateRequest(3), KeyEvent(4), PointerEvent(5),
// ClientCutText(6), QEMU extended key event(7). Variable-length messages
// size from their own headers; a header claiming more than maxRFBMessage —
// and any type outside the set — is an error, since the stream can then
// never be re-aligned. Input types are exactly 4, 5, 6, 7 (spec "Machine
// display panel": view-only drops every input path).
func rfbClientMessageShape(b []byte) (need int, drop bool, err error) {
	switch b[0] {
	case 0: // SetPixelFormat
		return 20, false, nil
	case 1: // SetColourMapEntries: header + 6 bytes per colour
		if len(b) < 6 {
			return 6, false, nil
		}
		return 6 + 6*int(binary.BigEndian.Uint16(b[4:6])), false, nil
	case 2: // SetEncodings: header + 4 bytes per encoding
		if len(b) < 4 {
			return 4, false, nil
		}
		return 4 + 4*int(binary.BigEndian.Uint16(b[2:4])), false, nil
	case 3: // FramebufferUpdateRequest
		return 10, false, nil
	case 4: // KeyEvent
		return 8, true, nil
	case 5: // PointerEvent
		return 6, true, nil
	case 6: // ClientCutText: header + client-claimed text length
		if len(b) < 8 {
			return 8, true, nil
		}
		if n := binary.BigEndian.Uint32(b[4:8]); n > maxRFBMessage {
			return 0, false, errors.New(errRFBOversize)
		}
		return 8 + int(binary.BigEndian.Uint32(b[4:8])), true, nil
	case 7: // QEMU extended key event
		return 12, true, nil
	default:
		return 0, false, errors.New(errRFBUnknown)
	}
}
