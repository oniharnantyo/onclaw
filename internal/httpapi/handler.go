// Package httpapi serves the public chunked file-transfer routes
// (add-remote-file-transfer design D1, spec remote-file-transfer): upload
// init, ordered chunk PUTs, commit, and abort under /v1/files/uploads, plus
// jailed downloads by capability key, workspace path, generated artifact,
// and knowledge id — the machine display proxy (add-machine-sandbox
// task 3.1, design D3): GET /v1/machines/<agentID>/display/websockify,
// the authenticated WebSocket relay to a machine's raw RFB display
// upstream, with every other path under /v1/machines/ on the fixed 404 —
// and the takeover stream lane (add-remote-takeover-viewer tasks 2.1/2.2,
// design D3): GET /v1/takeover/<sessionID>/stream, the authenticated
// WebSocket relay of one takeover session's frames and input, with every
// other path under /v1/takeover/ on the fixed 404.
// The server entrypoint mounts the handler behind BearerGate ahead of the
// reverse-proxy catch-all — authentication happens by construction at the
// mount, never inside this package. The commit funnels through the same
// service methods the binding path uses (design D2), the lane caps reserve
// at init and reject at the earliest violating chunk (design D3), live
// sequences and their reserved bytes are bounded per host with fixed
// refusals (design D6), and a retention janitor discards uncommitted
// partials — never committed files (design D3). Every refusal is a fixed
// body that never carries a filesystem or machine detail. Desktop builds
// mount nothing: they have no public server.
package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// routePrefix is the mount point the server entrypoint registers this
// handler under (add-remote-file-transfer task 1.1). Every route in this
// package lives beneath it.
const routePrefix = "/v1/files/"

// uploadIDShape matches exactly the upload ids this package mints: 128 bits
// of random hex — the same convention as the attachment store's capability
// keys. Anything else is refused before any filesystem call, so an id can
// never smuggle a path.
var uploadIDShape = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Handler serves the /v1/files/* routes, the machine display proxy (mounted
// at /v1/machines/; display.go), and the takeover stream lane (mounted at
// /v1/takeover/; takeover.go). It implements http.Handler; the server
// entrypoint wraps it in BearerGate — the same gate wrapper covers all
// three prefixes — and mounts it ahead of the reverse-proxy catch-all
// (server_host.go, design D1).
type Handler struct {
	chat      ChatBackend
	knowledge KnowledgeBackend
	now       func() time.Time

	// display is the machine-display resolver seam (add-machine-sandbox
	// design D3); nil keeps the /v1/machines/ routes on the fixed 404.
	// takeover is the takeover-stream backend seam (add-remote-takeover-viewer
	// design D3); nil keeps the /v1/takeover/ route on the fixed 404.
	// slots holds each agent's single interactive display slot; the relay
	// context covers every live WS relay and takeover lane and cancels on
	// Stop.
	display   DisplayBackend
	takeover  TakeoverStreamBackend
	slots     *interactiveSlots
	relayCtx  context.Context
	relayStop context.CancelFunc

	// root is the partials root: one id-named file per live upload
	// sequence, appended in order. It never sits inside the attachments
	// directory; Stop removes it.
	root string

	// mu guards every sequence's state, the map, and the reserved total.
	// Request bodies are read OUTSIDE the lock (network-bound); only the
	// map checks and the small disk appends run inside. The host bound is
	// four concurrent sequences (design D6), so global serialization of
	// those appends is well within budget and keeps ordered-chunk
	// enforcement trivially correct.
	mu       sync.Mutex
	seqs     map[string]*sequence
	reserved int64

	stopOnce    sync.Once
	stop        chan struct{}
	janitorDone chan struct{}
}

// New returns the handler for the public file routes and the machine
// display proxy (the Deps' Display seam wires the machine sandbox): it
// creates the partials root and starts the retention janitor. Call Stop
// when the server shuts down.
func New(deps Deps) *Handler {
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	root, err := os.MkdirTemp("", "buddies-files-")
	if err != nil {
		// The partials root is a temp directory; a host that cannot create
		// one cannot serve uploads at all. Fail loudly at the mount rather
		// than 500-ing every upload later.
		panic(fmt.Sprintf("httpapi: create partials root: %v", err))
	}
	relayCtx, relayStop := context.WithCancel(context.Background())
	h := &Handler{
		chat:        deps.Chat,
		knowledge:   deps.Knowledge,
		display:     deps.Display,
		takeover:    deps.Takeover,
		now:         now,
		root:        root,
		seqs:        make(map[string]*sequence),
		slots:       newInteractiveSlots(),
		relayCtx:    relayCtx,
		relayStop:   relayStop,
		stop:        make(chan struct{}),
		janitorDone: make(chan struct{}),
	}
	go h.janitor()
	return h
}

// Stop stops the retention janitor, cancels every live display relay and
// takeover stream lane, and removes the partials root. Idempotent.
func (h *Handler) Stop() {
	h.stopOnce.Do(func() {
		close(h.stop)
		h.relayStop()
		<-h.janitorDone
		if err := os.RemoveAll(h.root); err != nil {
			slog.Warn("httpapi: remove partials root", "error", err)
		}
	})
}

// ServeHTTP dispatches one request across the handler's three mounted
// subtrees: /v1/files/ (the file routes), /v1/machines/ (the machine display
// proxy), and /v1/takeover/ (the takeover stream lane). The mount's
// ServeMux only routes these here; every branch below re-checks the shape of
// its own path segments so no malformed id, key, or name ever reaches a
// backend or the filesystem.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Lazy retention sweep on every route touch (design D3): an idle server
	// with a quiet janitor still cleans up on the next interaction.
	h.sweep(h.now())

	switch {
	case strings.HasPrefix(r.URL.Path, routePrefix):
		h.serveFiles(w, r)
	case strings.HasPrefix(r.URL.Path, machinesPrefix):
		h.serveMachines(w, r)
	case strings.HasPrefix(r.URL.Path, takeoverPrefix):
		h.serveTakeover(w, r)
	default:
		notFound(w)
	}
}

// serveFiles dispatches one /v1/files/ request.
func (h *Handler) serveFiles(w http.ResponseWriter, r *http.Request) {
	seg := strings.Split(strings.TrimPrefix(r.URL.Path, routePrefix), "/")

	switch {
	case seg[0] == "uploads" && len(seg) == 1:
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		h.handleUploadInit(w, r)

	case seg[0] == "uploads" && len(seg) == 2:
		if !uploadIDShape.MatchString(seg[1]) {
			notFound(w)
			return
		}
		if r.Method != http.MethodDelete {
			methodNotAllowed(w, http.MethodDelete)
			return
		}
		h.handleUploadAbort(w, r, seg[1])

	case seg[0] == "uploads" && len(seg) == 3 && seg[2] == "commit":
		if !uploadIDShape.MatchString(seg[1]) {
			notFound(w)
			return
		}
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		h.handleUploadCommit(w, r, seg[1])

	case seg[0] == "uploads" && len(seg) == 4 && seg[2] == "chunks":
		index, err := strconv.ParseInt(seg[3], 10, 64)
		if err != nil || index < 0 {
			badRequest(w, "invalid chunk index")
			return
		}
		if !uploadIDShape.MatchString(seg[1]) {
			notFound(w)
			return
		}
		if r.Method != http.MethodPut {
			methodNotAllowed(w, http.MethodPut)
			return
		}
		h.handleUploadChunk(w, r, seg[1], index)

	case seg[0] == "attachments" && len(seg) == 2:
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		h.handleAttachment(w, r, seg[1])

	case seg[0] == "workspace" && len(seg) == 1:
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		h.handleWorkspace(w, r)

	case seg[0] == "artifact" && len(seg) == 1:
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		h.handleArtifact(w, r)

	case seg[0] == "knowledge" && len(seg) == 2:
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		h.handleKnowledge(w, r, seg[1])

	default:
		notFound(w)
	}
}

// janitor runs the retention sweep on a ticker at a quarter of the retention
// window (design D3): an abandoned sequence lives at most a retention period
// past its last activity even with no further requests to sweep lazily.
func (h *Handler) janitor() {
	defer close(h.janitorDone)
	ticker := time.NewTicker(uploadRetention / 4)
	defer ticker.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-ticker.C:
			h.sweep(h.now())
		}
	}
}

// The fixed error bodies (design D6): every refusal carries the same text —
// never a path, an id shape, or any filesystem detail.
const (
	errNotFound    = "not found"
	errOverLimit   = "file exceeds the size limit for its type"
	errChunkTooBig = "chunk too large"
	errOutOfOrder  = "chunks must arrive in order"
	errTooManySeqs = "too many concurrent uploads"
	errTooManyByte = "too many in-flight bytes"
	errRejected    = "upload rejected"
	errIncomplete  = "upload incomplete"
	errUploadFail  = "upload failed"
)

func notFound(w http.ResponseWriter) {
	http.Error(w, errNotFound, http.StatusNotFound)
}

func badRequest(w http.ResponseWriter, msg string) {
	http.Error(w, msg, http.StatusBadRequest)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

// writeJSON renders one success payload.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("httpapi: write response", "error", err)
	}
}
