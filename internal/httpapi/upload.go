package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/oniharnantyo/buddies/internal/attachments"
	"github.com/oniharnantyo/buddies/internal/knowledge"
)

// The resource bounds (add-remote-file-transfer design D6 — small constants,
// not config; every refusal is a fixed body). The per-FILE lane caps come
// from the attachment store via LimitForMime; the per-message budget is a
// send-path concern and does not apply here.
const (
	// maxConcurrentUploads bounds the live upload sequences per host: init
	// beyond the bound is refused with 429 while every running sequence
	// continues unaffected (spec remote-file-transfer "Route resource
	// bounds").
	maxConcurrentUploads = 4
	// maxTotalInFlightBytes bounds the total reserved bytes across live
	// sequences. Chunks can never breach it: a sequence writes at most its
	// declared size (checked per chunk), and init keeps the reservations'
	// sum under the bound — so the bound is enforced once, at init.
	maxTotalInFlightBytes = 64 << 20
	// maxChunkBytes caps one chunk PUT's body.
	maxChunkBytes = 4 << 20
	// maxInitBodyBytes caps the init request's JSON body (names, mimes, and
	// descriptions are small text).
	maxInitBodyBytes = 64 << 10
	// uploadRetention is how long an uncommitted sequence survives its last
	// activity before the sweep discards it. Committed files are never
	// touched: a committed sequence left the map at commit, and the sweep
	// only ever removes live sequences' partial files under the handler's
	// own root.
	uploadRetention = 15 * time.Minute
)

// Upload targets (design D2): a sequence commits either as a chat attachment
// (the default) or as a knowledge document.
const (
	targetAttachment = "attachment"
	targetKnowledge  = "knowledge"
)

// sequence is one live chunked upload: its declared identity, its
// reservation, and its partial file. All mutation happens under the
// handler's mutex.
type sequence struct {
	name      string
	mime      string
	sessionID string
	target    string
	// knowledge-target metadata (design D2): scope/agentID/description ride
	// the init and dispatch to Knowledge.Upload at commit.
	scope       string
	agentID     string
	description string

	declared int64 // the reserved size; the lane cap was checked against it at init
	written  int64 // bytes appended so far
	next     int64 // the chunk index the sequence expects next (design D3: ordered chunks)

	path         string // the id-named partial file under the handler's root
	lastActivity time.Time
}

// uploadInit is the init request's JSON body: the file's identity and
// declared size, optionally the session the attachment belongs to and the
// target. Knowledge-targeted uploads carry their catalog metadata either in
// the knowledge object or flat alongside (both accepted; the object wins).
type uploadInit struct {
	Name      string `json:"name"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	SessionID string `json:"sessionID"`
	Target    string `json:"target"`

	Knowledge *knowledgeFields `json:"knowledge"`

	Scope       string `json:"scope"`
	AgentID     string `json:"agentID"`
	Description string `json:"description"`
}

type knowledgeFields struct {
	Scope       string `json:"scope"`
	AgentID     string `json:"agentID"`
	Description string `json:"description"`
}

// initReceipt names the minted sequence.
type initReceipt struct {
	UploadID string `json:"uploadId"`
}

// chunkReceipt reports the running byte count.
type chunkReceipt struct {
	Received int64 `json:"received"`
}

// abortReceipt confirms the discard.
type abortReceipt struct {
	Aborted bool `json:"aborted"`
}

// knowledgeCommitReceipt is the knowledge target's commit response: the
// route-owned shape the frontend contract reads — {id, name, mime} — never
// the service struct's tags (whose `filename` would leak). name and mime are
// the init-validated values the sequence recorded.
type knowledgeCommitReceipt struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mime string `json:"mime"`
}

// handleUploadInit validates the declaration, reserves its size against the
// lane cap and the host bounds, and mints the sequence id — before any
// filesystem work beyond the (empty) partial file's eventual creation
// (design D3).
func (h *Handler) handleUploadInit(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxInitBodyBytes))
	if err != nil {
		badRequest(w, "invalid init request")
		return
	}
	var init uploadInit
	if err := json.Unmarshal(body, &init); err != nil {
		badRequest(w, "invalid init request")
		return
	}
	// Identity validation BEFORE anything is stored (design D3): the name is
	// a plain basename — the generated-document discipline — and a carried
	// session id must be exactly the minted 32-hex shape, since it names a
	// folder under the attachments directory at commit.
	if refusePlainName(init.Name) {
		badRequest(w, "invalid file name")
		return
	}
	if init.Mime == "" {
		badRequest(w, "invalid mime")
		return
	}
	if init.Size < 0 {
		badRequest(w, "invalid size")
		return
	}
	if init.SessionID != "" && !uploadIDShape.MatchString(init.SessionID) {
		badRequest(w, "invalid session id")
		return
	}
	target := init.Target
	if target == "" {
		target = targetAttachment
	}
	if target != targetAttachment && target != targetKnowledge {
		badRequest(w, "invalid target")
		return
	}
	scope, agentID, description := init.Scope, init.AgentID, init.Description
	if init.Knowledge != nil {
		scope, agentID, description = init.Knowledge.Scope, init.Knowledge.AgentID, init.Knowledge.Description
	}
	if target == targetKnowledge {
		if scope != knowledge.ScopeGlobal && scope != knowledge.ScopeAgent {
			badRequest(w, "invalid knowledge scope")
			return
		}
		if scope == knowledge.ScopeAgent && agentID == "" {
			badRequest(w, "invalid knowledge agent")
			return
		}
	}

	// The lane reservation (design D3): a declared size over the mime's lane
	// cap is refused before any sequence exists — nothing is stored.
	limit := attachments.LimitForMime(init.Mime)
	if init.Size > limit {
		http.Error(w, errOverLimit, http.StatusRequestEntityTooLarge)
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.seqs) >= maxConcurrentUploads {
		http.Error(w, errTooManySeqs, http.StatusTooManyRequests)
		return
	}
	if h.reserved+init.Size > maxTotalInFlightBytes {
		http.Error(w, errTooManyByte, http.StatusTooManyRequests)
		return
	}
	id, err := newUploadID()
	if err != nil {
		http.Error(w, errUploadFail, http.StatusInternalServerError)
		return
	}
	h.seqs[id] = &sequence{
		name:         init.Name,
		mime:         init.Mime,
		sessionID:    init.SessionID,
		target:       target,
		scope:        scope,
		agentID:      agentID,
		description:  description,
		declared:     init.Size,
		path:         filepath.Join(h.root, id),
		lastActivity: h.now(),
	}
	h.reserved += init.Size
	writeJSON(w, http.StatusOK, initReceipt{UploadID: id})
}

// handleUploadChunk appends one ordered chunk (design D3): the index must
// equal the sequence's next expected index, and the write must not exceed
// the reservation — the earliest violating chunk discards the whole
// sequence. The body is read outside the handler lock (network-bound); the
// state checks and the append run inside it.
func (h *Handler) handleUploadChunk(w http.ResponseWriter, r *http.Request, id string, index int64) {
	chunk, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChunkBytes))
	if err != nil {
		// A single PUT over the chunk-body cap (design D6): the chunk is
		// refused, the sequence stays — the transport breach violates no
		// reservation, so a corrected retry continues. (The reservation
		// breach below is the case that discards.)
		http.Error(w, errChunkTooBig, http.StatusRequestEntityTooLarge)
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	seq, ok := h.seqs[id]
	if !ok {
		// Unknown or expired (the lazy sweep may have discarded it while the
		// body was in flight): the same fixed refusal either way.
		notFound(w)
		return
	}
	if index != seq.next {
		http.Error(w, errOutOfOrder, http.StatusConflict)
		return
	}
	if seq.written+int64(len(chunk)) > seq.declared {
		// The reservation is breached (design D3): discard the sequence —
		// the partial data never becomes a file.
		h.discard(id, seq)
		http.Error(w, errOverLimit, http.StatusRequestEntityTooLarge)
		return
	}
	f, err := os.OpenFile(seq.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.Write(chunk)
		_ = f.Close()
	}
	if err != nil {
		slog.WarnContext(r.Context(), "httpapi: append chunk", "error", err)
		http.Error(w, errUploadFail, http.StatusInternalServerError)
		return
	}
	seq.written += int64(len(chunk))
	seq.next++
	seq.lastActivity = h.now()
	writeJSON(w, http.StatusOK, chunkReceipt{Received: seq.written})
}

// handleUploadCommit assembles the partial and dispatches it through the
// SAME bound method the binding path calls (design D2): attachment targets
// go to Chat.SaveAttachment, knowledge targets to Knowledge.Upload — so the
// downstream state (capability key, registry row, session foldering,
// workspace mirror) is byte-identical. The partial is removed on success and
// on failure alike.
func (h *Handler) handleUploadCommit(w http.ResponseWriter, r *http.Request, id string) {
	h.mu.Lock()
	seq, ok := h.seqs[id]
	if ok {
		// The sequence is done either way: free its slot and reservation.
		delete(h.seqs, id)
		h.reserved -= seq.declared
	}
	h.mu.Unlock()
	if !ok {
		notFound(w)
		return
	}

	data, err := os.ReadFile(seq.path)
	_ = os.Remove(seq.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// The partial exists but is unreadable: never dispatch half-read
		// bytes, never expose the failure's detail.
		slog.WarnContext(r.Context(), "httpapi: read partial", "error", err)
		badRequest(w, errIncomplete)
		return
	}
	payload := base64.StdEncoding.EncodeToString(data)

	switch seq.target {
	case targetKnowledge:
		doc, err := h.knowledge.Upload(r.Context(), seq.name, seq.mime, payload, seq.scope, seq.agentID, seq.description)
		if err != nil {
			h.commitRejected(w, err)
			return
		}
		writeJSON(w, http.StatusOK, knowledgeCommitReceipt{ID: doc.ID, Name: seq.name, Mime: seq.mime})
	default:
		att, err := h.chat.SaveAttachment(r.Context(), seq.sessionID, seq.name, seq.mime, payload)
		if err != nil {
			h.commitRejected(w, err)
			return
		}
		writeJSON(w, http.StatusOK, att)
	}
}

// commitRejected maps a backend rejection onto the wire (spec: rejected WITH
// a reason): the stores' own rejection sentinels carry the reason — lane,
// limit, kind — and never a filesystem detail, so the reason is echoed as
// the 413 body. Anything else (an unknown agent, a store fault) is a fixed
// 400: no internal detail ever crosses the boundary (design D6).
func (h *Handler) commitRejected(w http.ResponseWriter, err error) {
	if errors.Is(err, attachments.ErrRejected) || errors.Is(err, knowledge.ErrRejected) {
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, errRejected, http.StatusBadRequest)
}

// handleUploadAbort discards one sequence: the partial file is removed and
// the slot and reservation are freed. Unknown id → the fixed 404.
func (h *Handler) handleUploadAbort(w http.ResponseWriter, _ *http.Request, id string) {
	h.mu.Lock()
	seq, ok := h.seqs[id]
	if ok {
		h.discard(id, seq)
	}
	h.mu.Unlock()
	if !ok {
		notFound(w)
		return
	}
	writeJSON(w, http.StatusOK, abortReceipt{Aborted: true})
}

// discard removes one live sequence: its partial file, its map entry, and
// its reservation. h.mu must be held.
func (h *Handler) discard(id string, seq *sequence) {
	delete(h.seqs, id)
	h.reserved -= seq.declared
	_ = os.Remove(seq.path)
}

// sweep discards every uncommitted sequence whose last activity is older
// than the retention window (design D3). Committed files are structurally
// out of reach: a committed sequence left the map at commit, and the sweep
// only ever removes partial files under the handler's own root — never the
// attachments, knowledge, or workspace directories.
func (h *Handler) sweep(now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, seq := range h.seqs {
		if now.Sub(seq.lastActivity) > uploadRetention {
			h.discard(id, seq)
		}
	}
}

// refusePlainName reports whether name is not a plain basename — the
// generated-document discipline (chat_documents.go): anything carrying
// directory components, including traversal and absolute paths, is refused
// before any filesystem call. Backslash names are refused too: an upload's
// name is never a windows-style path.
func refusePlainName(name string) bool {
	return name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\`) || filepath.Base(name) != name
}

// newUploadID mints one sequence id: 128 bits of random hex — the capability
// key convention (attachments.newCapabilityKey), so an id is as unguessable
// as the keys it eventually hands out.
func newUploadID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate upload id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
