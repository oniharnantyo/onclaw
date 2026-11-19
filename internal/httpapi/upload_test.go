package httpapi

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/attachments"
	"github.com/oniharnantyo/buddies/internal/knowledge"
	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/oniharnantyo/buddies/internal/sessions"
)

// The chunked-upload route tests (add-remote-file-transfer tasks 1.2/1.3/
// 1.5/1.6): the happy commit with its binding-path parity assertion, the
// knowledge dispatch, the early 413s (declared size at init, reservation at
// the first violating chunk, the chunk-body cap), ordered chunks, abort,
// retention expiry against committed-file safety, and the resource bounds.

// newAttachmentInit is a valid attachment init payload for tests.
func newAttachmentInit(name, mime string, size int64) uploadInit {
	return uploadInit{Name: name, Mime: mime, Size: size}
}

// TestUploadCommit_AttachmentParity is the D2 acceptance path: init, two
// ordered chunks, commit — and the fake records EXACTLY the SaveAttachment
// call the binding path makes: the same sessionID, the same name and mime,
// and the same base64 payload for the concatenated bytes. The commit response
// is the returned sessions.Attachment, capability key included.
func TestUploadCommit_AttachmentParity(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	const sessionID = "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6"
	id := mustInitUpload(t, srv, uploadInit{
		Name: "report.pdf", Mime: "application/pdf", Size: 11, SessionID: sessionID,
	})
	require.Equal(t, int64(6), mustPutChunk(t, srv, id, 0, []byte("hello ")))
	require.Equal(t, int64(11), mustPutChunk(t, srv, id, 1, []byte("world")))

	var att sessions.Attachment
	status := doJSON(t, srv, http.MethodPost, routePrefix+"uploads/"+id+"/commit", nil, &att)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "ffffffffffffffffffffffffffffffff", att.Key, "the store's capability key is returned")
	require.Equal(t, "report.pdf", att.Name)
	require.Equal(t, "application/pdf", att.Mime)
	require.Equal(t, int64(11), att.Size)

	// Parity (design D2): the chunked pipe handed the bound service the
	// exact call the binding path makes for the same file.
	require.Len(t, chat.saveCalls, 1, "exactly one SaveAttachment call")
	call := chat.saveCalls[0]
	require.Equal(t, sessionID, call.SessionID)
	require.Equal(t, "report.pdf", call.Name)
	require.Equal(t, "application/pdf", call.Mime)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("hello world")), call.Data,
		"the payload is the concatenated chunks, base64-encoded exactly as the binding path sends it")

	// The partial is gone and the reservation is freed.
	require.Empty(t, rootEntries(t, h), "a committed sequence leaves no partial file")
	require.Empty(t, h.seqs)
	require.Zero(t, h.reserved)
}

// TestUploadCommit_KnowledgeTarget pins the knowledge dispatch (design D2):
// the catalog metadata rides the init (nested or flat) and lands in the
// Knowledge.Upload call verbatim; the response is the route-owned {id, name,
// mime} receipt the frontend contract reads.
func TestUploadCommit_KnowledgeTarget(t *testing.T) {
	h, _, know, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// The nested knowledge object form.
	id := mustInitUpload(t, srv, uploadInit{
		Name: "manual.pdf", Mime: "application/pdf", Size: 4, Target: targetKnowledge,
		Knowledge: &knowledgeFields{Scope: knowledge.ScopeGlobal, Description: "the manual"},
	})
	mustPutChunk(t, srv, id, 0, []byte("%PDF"))
	// The commit response carries EXACTLY the keys {id, name, mime}: the
	// store record's `filename` tag never leaks, and name is the init name
	// (the frontend's CommitKnowledge contract).
	var receipt map[string]any
	status := doJSON(t, srv, http.MethodPost, routePrefix+"uploads/"+id+"/commit", nil, &receipt)
	require.Equal(t, http.StatusOK, status)
	require.Len(t, receipt, 3, "exactly the keys id, name, mime are emitted")
	require.Equal(t, "doc-1", receipt["id"])
	require.Equal(t, "manual.pdf", receipt["name"], "the init name even though the store record holds filename")
	require.Equal(t, "application/pdf", receipt["mime"])

	require.Len(t, know.uploads, 1)
	require.Equal(t, uploadCall{
		Filename: "manual.pdf", Mime: "application/pdf",
		Data:  base64.StdEncoding.EncodeToString([]byte("%PDF")),
		Scope: knowledge.ScopeGlobal, Description: "the manual",
	}, know.uploads[0])

	// The flat-fields form (the pinned contract's "ride along" reading).
	id2 := mustInitUpload(t, srv, uploadInit{
		Name: "notes.txt", Mime: "text/plain", Size: 2, Target: targetKnowledge,
		Scope: knowledge.ScopeAgent, AgentID: "agent-7", Description: "notes",
	})
	mustPutChunk(t, srv, id2, 0, []byte("ok"))
	require.Equal(t, http.StatusOK, mustCommitUpload(t, srv, id2))
	require.Len(t, know.uploads, 2)
	require.Equal(t, knowledge.ScopeAgent, know.uploads[1].Scope)
	require.Equal(t, "agent-7", know.uploads[1].AgentID)

	// The committed sequence is gone.
	require.Empty(t, rootEntries(t, h))
}

// TestUploadCommit_KnowledgeMixedForm pins the mixed-form init the frontend
// emits (add-remote-file-transfer): the description rides BOTH the flat
// field and the nested knowledge block, with identical values, and the
// "object wins" precedence honors the nested block — scope, agent, and
// description all reach Knowledge.Upload from it, the description is not
// clobbered to "".
func TestUploadCommit_KnowledgeMixedForm(t *testing.T) {
	h, _, know, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	id := mustInitUpload(t, srv, uploadInit{
		Name: "mixed.pdf", Mime: "application/pdf", Size: 1, Target: targetKnowledge,
		Description: "the nested description",
		Knowledge: &knowledgeFields{
			Scope: knowledge.ScopeAgent, AgentID: "agent-9", Description: "the nested description",
		},
	})
	mustPutChunk(t, srv, id, 0, []byte("x"))
	require.Equal(t, http.StatusOK, mustCommitUpload(t, srv, id))
	require.Len(t, know.uploads, 1)
	require.Equal(t, uploadCall{
		Filename: "mixed.pdf", Mime: "application/pdf",
		Data:  base64.StdEncoding.EncodeToString([]byte("x")),
		Scope: knowledge.ScopeAgent, AgentID: "agent-9", Description: "the nested description",
	}, know.uploads[0])

	require.Empty(t, rootEntries(t, h))
}

// TestUploadInit_RejectsBeforeAnythingStored pins the init-side refusals
// (design D3/D6): a declared size over the lane cap is a 413 with the fixed
// body and NOTHING is stored — no sequence, no reservation, no partial file
// — and every malformed payload is a 400 before any filesystem work.
func TestUploadInit_RejectsBeforeAnythingStored(t *testing.T) {
	h, _, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Declared over the lane cap: the earliest possible refusal (design D3).
	status, body := do(t, srv, http.MethodPost, routePrefix+"uploads",
		[]byte(`{"name":"big.pdf","mime":"application/pdf","size":90000000}`))
	require.Equal(t, http.StatusRequestEntityTooLarge, status)
	require.Equal(t, errOverLimit+"\n", body, "the fixed body leaks no lane arithmetic")

	// Malformed payloads.
	for _, tc := range []struct {
		name string
		body string
	}{
		{"name with slash", `{"name":"a/b.txt","mime":"text/plain","size":1}`},
		{"name traversal", `{"name":"../x.txt","mime":"text/plain","size":1}`},
		{"name backslash", `{"name":"a\\b.txt","mime":"text/plain","size":1}`},
		{"empty name", `{"name":"","mime":"text/plain","size":1}`},
		{"dot name", `{"name":"..","mime":"text/plain","size":1}`},
		{"empty mime", `{"name":"a.txt","mime":"","size":1}`},
		{"negative size", `{"name":"a.txt","mime":"text/plain","size":-1}`},
		{"bad session id", `{"name":"a.txt","mime":"text/plain","size":1,"sessionID":"../evil"}`},
		{"short session id", `{"name":"a.txt","mime":"text/plain","size":1,"sessionID":"abc"}`},
		{"bad target", `{"name":"a.txt","mime":"text/plain","size":1,"target":"vault"}`},
		{"bad scope", `{"name":"a.txt","mime":"text/plain","size":1,"target":"knowledge","knowledge":{"scope":"team"}}`},
		{"agent scope without agent", `{"name":"a.txt","mime":"text/plain","size":1,"target":"knowledge","scope":"agent"}`},
		{"invalid json", `{"name":`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, _ := do(t, srv, http.MethodPost, routePrefix+"uploads", []byte(tc.body))
			require.Equal(t, http.StatusBadRequest, status, "%s must be a 400", tc.name)
		})
	}

	// Nothing was stored by any of the refusals above.
	require.Empty(t, h.seqs, "no sequence survives a refused init")
	require.Zero(t, h.reserved)
	require.Empty(t, rootEntries(t, h), "refused inits create no partial files")
}

// TestUploadChunk_ViolatesReservation pins the earliest-violating-chunk
// rejection (design D3): the chunk that pushes the sequence past its
// reservation is a 413 and the WHOLE sequence is discarded — the partial is
// removed and the follow-up commit finds nothing.
func TestUploadChunk_ViolatesReservation(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	id := mustInitUpload(t, srv, newAttachmentInit("clip.bin", "application/octet-stream", 10))
	mustPutChunk(t, srv, id, 0, make([]byte, 8))

	status, body := do(t, srv, http.MethodPut, routePrefix+"uploads/"+id+"/chunks/1", make([]byte, 8))
	require.Equal(t, http.StatusRequestEntityTooLarge, status)
	require.Equal(t, errOverLimit+"\n", body)

	// The sequence is discarded: the partial is removed, the reservation is
	// freed, and the commit finds nothing.
	require.Empty(t, rootEntries(t, h))
	require.Empty(t, h.seqs)
	require.Zero(t, h.reserved)
	require.Equal(t, http.StatusNotFound, mustCommitUpload(t, srv, id))
	require.Empty(t, chat.saveCalls, "a discarded sequence never dispatches")
}

// TestUploadChunk_OverChunkBodyCap pins the chunk-body bound (design D6):
// a single PUT over maxChunkBytes is a 413 regardless of the reservation —
// a transport breach, not a reservation one, so the sequence survives and a
// correctly sized retry continues (the reservation breach is what discards).
func TestUploadChunk_OverChunkBodyCap(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	id := mustInitUpload(t, srv, newAttachmentInit("big.bin", "application/octet-stream", 8<<20))

	status, body := do(t, srv, http.MethodPut, routePrefix+"uploads/"+id+"/chunks/0", make([]byte, maxChunkBytes+1))
	require.Equal(t, http.StatusRequestEntityTooLarge, status)
	require.Equal(t, errChunkTooBig+"\n", body)
	require.Len(t, h.seqs, 1, "the transport breach refuses the chunk, not the sequence")

	// A correctly sized retry continues from the same index.
	require.Equal(t, int64(maxChunkBytes), mustPutChunk(t, srv, id, 0, make([]byte, maxChunkBytes)))
	require.Equal(t, http.StatusOK, mustCommitUpload(t, srv, id))
	require.Len(t, chat.saveCalls, 1)
}

// TestUploadChunk_Order pins ordered chunks (spec: "ordered chunk uploads"):
// a chunk whose index is not the next expected is a 409 with the fixed body,
// the sequence survives untouched, and the correct chunk still commits.
func TestUploadChunk_Order(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	id := mustInitUpload(t, srv, newAttachmentInit("a.txt", "text/plain", 5))

	for _, wrong := range []int64{1, 2, 99} {
		status, body := do(t, srv, http.MethodPut,
			routePrefix+"uploads/"+id+"/chunks/"+fmt.Sprint(wrong), []byte("x"))
		require.Equal(t, http.StatusConflict, status, "index %d must conflict", wrong)
		require.Equal(t, errOutOfOrder+"\n", body)
	}

	mustPutChunk(t, srv, id, 0, []byte("hello"))
	// Replaying an old index is out of order too.
	status, _ := do(t, srv, http.MethodPut, routePrefix+"uploads/"+id+"/chunks/0", []byte("hello"))
	require.Equal(t, http.StatusConflict, status)

	require.Equal(t, http.StatusOK, mustCommitUpload(t, srv, id))
	require.Len(t, chat.saveCalls, 1)
	require.Equal(t, base64.StdEncoding.EncodeToString([]byte("hello")), chat.saveCalls[0].Data,
		"the 409s wrote nothing")
}

// TestUploadChunk_UnknownOrExpiredID pins the fixed 404: a chunk, commit, or
// abort naming an id no live sequence holds — never minted, already
// committed, aborted, or swept — is the same refusal, and a malformed id
// shape never even reaches the map.
func TestUploadChunk_UnknownOrExpiredID(t *testing.T) {
	h, _, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	const unknown = "0123456789abcdef0123456789abcdef"
	const malformed = "../../etc/passwd"

	for _, tc := range []struct{ method, target string }{
		{http.MethodPut, routePrefix + "uploads/" + unknown + "/chunks/0"},
		{http.MethodPost, routePrefix + "uploads/" + unknown + "/commit"},
		{http.MethodDelete, routePrefix + "uploads/" + unknown},
		{http.MethodPut, routePrefix + "uploads/" + malformed + "/chunks/0"},
		{http.MethodDelete, routePrefix + "uploads/" + malformed},
	} {
		status, body := do(t, srv, tc.method, tc.target, []byte("x"))
		require.Equal(t, http.StatusNotFound, status, "%s %s must be a fixed 404", tc.method, tc.target)
		require.Equal(t, errNotFound+"\n", body)
	}
	require.Empty(t, rootEntries(t, h), "unknown ids create nothing")
}

// TestUploadAbort_DiscardsAndFrees pins the abort route: the partial is
// removed, the slot and reservation are freed, and the freed capacity is
// immediately available to a new sequence.
func TestUploadAbort_DiscardsAndFrees(t *testing.T) {
	h, chat, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Fill every sequence slot.
	ids := make([]string, maxConcurrentUploads)
	for i := range ids {
		ids[i] = mustInitUpload(t, srv, newAttachmentInit(fmt.Sprintf("f%d.bin", i), "application/octet-stream", 1024))
	}
	mustPutChunk(t, srv, ids[0], 0, []byte("partial-bytes"))

	var receipt abortReceipt
	status := doJSON(t, srv, http.MethodDelete, routePrefix+"uploads/"+ids[0], nil, &receipt)
	require.Equal(t, http.StatusOK, status)
	require.True(t, receipt.Aborted)

	require.Empty(t, rootEntries(t, h), "an aborted sequence leaves no partial file")
	require.Len(t, h.seqs, maxConcurrentUploads-1, "the slot is freed")

	// The freed slot accepts a new sequence.
	mustInitUpload(t, srv, newAttachmentInit("next.bin", "application/octet-stream", 1024))

	// The aborted id is gone.
	require.Equal(t, http.StatusNotFound, mustCommitUpload(t, srv, ids[0]))
	require.Empty(t, chat.saveCalls)
}

// TestRetention_ExpiresUncommittedSequences pins the retention window
// (design D3, injected clock): an uncommitted sequence idle past
// uploadRetention is discarded — by the lazy sweep on the next route touch —
// its partial is removed and its reservation freed. An expired id answers
// the same fixed 404 as an unknown one.
func TestRetention_ExpiresUncommittedSequences(t *testing.T) {
	h, chat, _, clock := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	id := mustInitUpload(t, srv, newAttachmentInit("stale.bin", "application/octet-stream", 100))
	mustPutChunk(t, srv, id, 0, []byte("stale-bytes"))

	// Idle past the retention window...
	clock.Advance(uploadRetention + time.Minute)

	// ...the next route touch sweeps it: the chunk is the fixed 404.
	status, body := do(t, srv, http.MethodPut, routePrefix+"uploads/"+id+"/chunks/1", []byte("x"))
	require.Equal(t, http.StatusNotFound, status)
	require.Equal(t, errNotFound+"\n", body)

	require.Empty(t, h.seqs, "the expired sequence is gone")
	require.Zero(t, h.reserved, "the reservation is freed")
	require.Empty(t, rootEntries(t, h), "the partial file is removed")

	// The commit is equally gone, and nothing ever dispatched.
	require.Equal(t, http.StatusNotFound, mustCommitUpload(t, srv, id))
	require.Empty(t, chat.saveCalls)

	// The freed capacity serves a fresh sequence.
	mustInitUpload(t, srv, newAttachmentInit("fresh.bin", "application/octet-stream", 100))
}

// TestRetention_CommittedFilesSafeUnderSweep pins the line design D3 calls
// out: retention applies to UNCOMMITTED sequences only. A committed
// attachment survives sweeps far past the window and still downloads.
func TestRetention_CommittedFilesSafeUnderSweep(t *testing.T) {
	h, chat, _, clock := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Commit one file the real way.
	id := mustInitUpload(t, srv, newAttachmentInit("kept.png", "image/png", 4))
	mustPutChunk(t, srv, id, 0, []byte("keep"))
	require.Equal(t, http.StatusOK, mustCommitUpload(t, srv, id))
	key := chat.saveCalls[0].Data // the stored payload, for the download below

	// Hours pass — far past the retention window.
	clock.Advance(10 * time.Hour)
	h.sweep(clock.Now())

	// The committed file is untouched: its payload still serves through the
	// attachment route byte-identically, and nothing about the sweep
	// reached the backend's store.
	content := services.AttachmentContent{
		Key: "ffffffffffffffffffffffffffffffff", Name: "kept.png", Mime: "image/png",
		Size: 4, Data: key,
	}
	chat.contents[content.Key] = content
	status, body := do(t, srv, http.MethodGet, routePrefix+"attachments/"+content.Key, nil)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "keep", body, "the committed file serves after the sweep")
}

// TestBounds_ConcurrentSequences pins the concurrency bound (design D6,
// spec "Route resource bounds"): init beyond maxConcurrentUploads is a 429
// with the fixed body while every running sequence continues to completion.
func TestBounds_ConcurrentSequences(t *testing.T) {
	h, _, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	ids := make([]string, maxConcurrentUploads)
	for i := range ids {
		ids[i] = mustInitUpload(t, srv, newAttachmentInit(fmt.Sprintf("f%d.bin", i), "application/octet-stream", 16))
	}

	// One sequence too many.
	status, body := do(t, srv, http.MethodPost, routePrefix+"uploads",
		[]byte(`{"name":"extra.bin","mime":"application/octet-stream","size":16}`))
	require.Equal(t, http.StatusTooManyRequests, status)
	require.Equal(t, errTooManySeqs+"\n", body)

	// The running sequences are unaffected: chunks flow and commits land.
	mustPutChunk(t, srv, ids[0], 0, []byte("still-alive"))
	require.Equal(t, http.StatusOK, mustCommitUpload(t, srv, ids[0]))

	// A freed slot accepts a new sequence again.
	mustInitUpload(t, srv, newAttachmentInit("next.bin", "application/octet-stream", 16))
}

// TestBounds_InFlightBytes pins the total-bytes bound (design D6): init
// beyond maxTotalInFlightBytes is a 429 (the concurrency bound is NOT the
// one that fires here) while the reserved sequences continue.
func TestBounds_InFlightBytes(t *testing.T) {
	h, _, _, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// Three 20 MB PDFs reserve 60 MB of the 64 MB budget — three of four
	// sequence slots.
	for i := 0; i < 3; i++ {
		mustInitUpload(t, srv, newAttachmentInit(fmt.Sprintf("big%d.pdf", i), "application/pdf", attachments.MaxPDFBytes))
	}
	require.Equal(t, int64(3*attachments.MaxPDFBytes), h.reserved)

	// A fourth sequence needs 16 MB more: 76 MB in flight is over the bound
	// while a slot is still free — the bytes bound is what fires.
	status, body := do(t, srv, http.MethodPost, routePrefix+"uploads",
		[]byte(`{"name":"more.pdf","mime":"application/pdf","size":16777216}`))
	require.Equal(t, http.StatusTooManyRequests, status)
	require.Equal(t, errTooManyByte+"\n", body)

	// The reserved sequences continue unaffected.
	mustPutChunk(t, srv, anySeqID(h), 0, make([]byte, maxChunkBytes))

	// Aborting one frees its reservation; the same 16 MB now fits.
	require.Equal(t, http.StatusOK, mustAbort(t, srv, anySeqID(h)))
	mustInitUpload(t, srv, newAttachmentInit("more.pdf", "application/pdf", 16<<20))
}

// anySeqID returns any one live sequence's id (map order is not load-bearing
// for the bounds tests).
func anySeqID(h *Handler) string {
	for id := range h.seqs {
		return id
	}
	return ""
}

// mustAbort runs one abort and returns its status.
func mustAbort(t *testing.T, srv *httptest.Server, id string) int {
	t.Helper()
	return doJSON(t, srv, http.MethodDelete, routePrefix+"uploads/"+id, nil, nil)
}

// TestCommit_BackendRejection pins the commit's rejection mapping (spec:
// rejected WITH a reason): the stores' own rejection sentinel echoes its
// reason as the 413 body — the reason carries lane/limit text, never a
// filesystem detail — and every other backend fault is the fixed 400.
func TestCommit_BackendRejection(t *testing.T) {
	h, chat, know, _ := newTestHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	// The attachment store's own rejection: the reason comes through.
	chat.saveErr = fmt.Errorf("save attachment: %w: image attachments are limited to 5 MB (got 6 MB)",
		attachments.ErrRejected)
	id := mustInitUpload(t, srv, newAttachmentInit("big.png", "image/png", 4))
	mustPutChunk(t, srv, id, 0, []byte("x"))
	status, body := do(t, srv, http.MethodPost, routePrefix+"uploads/"+id+"/commit", nil)
	require.Equal(t, http.StatusRequestEntityTooLarge, status)
	require.Contains(t, body, "image attachments are limited to 5 MB", "the rejection reason is echoed")
	require.NotContains(t, body, "/", "the reason leaks no path")

	// The knowledge store's rejection behaves the same.
	know.uploadErr = fmt.Errorf("upload document: %w: unsupported document kind", knowledge.ErrRejected)
	id = mustInitUpload(t, srv, uploadInit{
		Name: "x.exe", Mime: "application/octet-stream", Size: 4, Target: targetKnowledge,
		Knowledge: &knowledgeFields{Scope: knowledge.ScopeGlobal},
	})
	mustPutChunk(t, srv, id, 0, []byte("x"))
	status, _ = do(t, srv, http.MethodPost, routePrefix+"uploads/"+id+"/commit", nil)
	require.Equal(t, http.StatusRequestEntityTooLarge, status)

	// Any other backend fault is the fixed 400 — no internal detail.
	chat.saveErr = fmt.Errorf("save attachment: open /home/user/.buddies/attachments/xx: permission denied")
	id = mustInitUpload(t, srv, newAttachmentInit("y.png", "image/png", 4))
	mustPutChunk(t, srv, id, 0, []byte("x"))
	status, body = do(t, srv, http.MethodPost, routePrefix+"uploads/"+id+"/commit", nil)
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, errRejected+"\n", body, "a store fault leaks nothing")

	// Every rejected commit removed its partial and freed its reservation.
	require.Empty(t, rootEntries(t, h))
	require.Empty(t, h.seqs)
	require.Zero(t, h.reserved)
}

// TestStop_RemovesPartialsRoot pins Stop's contract: the janitor stops and
// the partials root is removed. Idempotent.
func TestStop_RemovesPartialsRoot(t *testing.T) {
	h, _, _, _ := newTestHandler(t)
	root := h.root

	h.Stop()
	h.Stop() // idempotent
	require.NoDirExists(t, root, "Stop removes the partials root")
}
