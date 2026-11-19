//go:build server

package cli

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/services"
)

// The gateway-side client routes (add-client-takeover tasks 4.1/2.2): the
// connected shell's presence heartbeat and its harvested-cookie-jar delivery,
// both INSIDE the bearer gate — the device-session credential IS the client
// identity (add-device-pairing), so the routes carry no check of their own.
// The wire contract is pinned by the shell side (internal/clientbridge):
// POST /v1/client/announce beats every 60s against the 90s presence window,
// POST /v1/client/takeover/{interruptID}/jar delivers one browser-level jar
// addressed by the takeover card's interrupt id.

// maxAnnounceBodyBytes bounds the heartbeat body: a capability list.
const maxAnnounceBodyBytes = 8 << 10

// maxJarBodyBytes bounds the delivered jar: a full browser-level export stays
// far under it, and the cap keeps a hostile body from pinning memory.
const maxJarBodyBytes = 5 << 20

// The routes' fixed failure bodies: one per status, never request material
// echoed back (add-client-takeover log discipline — no cookie values, no
// name→value pairs, no tokens, no bodies).
const (
	clientBridgeBadRequest  = `{"error":"bad request"}`
	clientBridgeNotFound    = `{"error":"not found"}`
	clientBridgeUnavailable = `{"error":"delivery unavailable"}`
)

// clientJarDeliverer is the attention runtime's delivery seam the jar route
// drives (add-client-takeover): a structural interface — the assembled
// agents manager satisfies it without adding the delivery to the Manager
// interface or any binding.
type clientJarDeliverer interface {
	DeliverClientTakeoverJar(ctx context.Context, interruptID string, jar browseruse.CookieJarFile) error
}

// clientBridgeHandlers serves the two client routes. deliver is the delivery
// entry resolved at assembly (the attention manager the chat service drives);
// it is never nil — a runtime without the seam resolves to the fixed failure.
type clientBridgeHandlers struct {
	presence *services.ClientBridgeService
	deliver  func(ctx context.Context, interruptID string, jar browseruse.CookieJarFile) error
}

// newClientBridgeHandler composes the gated public branch: the two
// /v1/client routes inside the credential gate, everything else falling
// through to the Wails proxy — the gate stays the single middleware in front
// of the Wails handler (add-device-pairing's composition, one wrapper deep).
func newClientBridgeHandler(presence *services.ClientBridgeService, deliver func(context.Context, string, browseruse.CookieJarFile) error, fallback http.Handler) http.Handler {
	h := &clientBridgeHandlers{presence: presence, deliver: deliver}
	bridge := http.NewServeMux()
	bridge.HandleFunc("POST /v1/client/announce", h.handleAnnounce)
	bridge.HandleFunc("POST /v1/client/takeover/{interruptID}/jar", h.handleJar)
	bridge.Handle("/", fallback)
	return bridge
}

// clientAnnounceRequest is the POST /v1/client/announce body (the shell
// side's announceBody).
type clientAnnounceRequest struct {
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities"`
}

// handleAnnounce records one presence heartbeat: 204 on every well-formed
// body — a repeated identical beat is a valid keepalive, and the transition
// decision is the presence service's, not the route's.
func (h *clientBridgeHandlers) handleAnnounce(w http.ResponseWriter, r *http.Request) {
	var req clientAnnounceRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAnnounceBodyBytes)).Decode(&req); err != nil {
		writeClientBridgeError(w, http.StatusBadRequest, clientBridgeBadRequest)
		return
	}
	h.presence.Announce(r.Context(), req.Available, req.Capabilities)
	w.WriteHeader(http.StatusNoContent)
}

// handleJar delivers one harvested cookie jar to the parked takeover:
// the path's interrupt id is the takeover card's interruptID — the only
// request identity the card's event carries. Format-unknown and unknown
// interrupt ids answer the same fixed 404 (the response leaks nothing about
// which check failed), a malformed or oversized body answers 400, and a
// delivery the runtime refused answers 503. Exactly one log line per attempt
// carries the interrupt id, the cookie count, and the status — never a cookie
// value, a name→value pair, or the body.
func (h *clientBridgeHandlers) handleJar(w http.ResponseWriter, r *http.Request) {
	interruptID := r.PathValue("interruptID")
	if !validClientInterruptID(interruptID) {
		writeClientBridgeError(w, http.StatusNotFound, clientBridgeNotFound)
		return
	}
	var jar browseruse.CookieJarFile
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJarBodyBytes)).Decode(&jar); err != nil {
		log.Printf("client bridge: jar delivery interrupt=%s status=400", interruptID)
		writeClientBridgeError(w, http.StatusBadRequest, clientBridgeBadRequest)
		return
	}
	if err := browseruse.ValidateDeliveredJar(jar); err != nil {
		log.Printf("client bridge: jar delivery interrupt=%s cookies=%d status=400", interruptID, len(jar.Cookies))
		writeClientBridgeError(w, http.StatusBadRequest, clientBridgeBadRequest)
		return
	}
	err := h.deliver(r.Context(), interruptID, jar)
	if err == nil {
		log.Printf("client bridge: jar delivery interrupt=%s cookies=%d status=204", interruptID, len(jar.Cookies))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if errors.Is(err, agents.ErrInputNotPending) {
		log.Printf("client bridge: jar delivery interrupt=%s cookies=%d status=404", interruptID, len(jar.Cookies))
		writeClientBridgeError(w, http.StatusNotFound, clientBridgeNotFound)
		return
	}
	log.Printf("client bridge: jar delivery interrupt=%s cookies=%d status=503", interruptID, len(jar.Cookies))
	writeClientBridgeError(w, http.StatusServiceUnavailable, clientBridgeUnavailable)
}

// validClientInterruptID reports whether id has the attention registry's
// shape: 32 hex characters — a 128-bit id, the same mint the child's
// newRequestID and the card's newAttentionID share. Everything else — empty,
// wrong length, non-hex — answers the same 404 as an unknown id.
func validClientInterruptID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

// writeClientBridgeError answers a fixed body at a fixed status.
func writeClientBridgeError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}
