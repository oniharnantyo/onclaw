package httpapi

import (
	"context"
	"time"

	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/oniharnantyo/buddies/internal/sessions"
)

// The backend seams (add-remote-file-transfer design D2): the chunked routes
// call the SAME bound service methods the frontend's binding path calls, so
// a committed file lands in identical downstream state — the same capability
// keys, the same registry rows, the same workspace mirrors. The interfaces
// keep this package a driver adapter over the services; the concrete
// services never import it.

// ChatBackend is the slice of the chat service the file routes consume: the
// attachment store entry (upload commit), the capability-keyed content read,
// the jailed workspace binary read, and the generated-document read (the
// Save-As degradation path, design D5).
type ChatBackend interface {
	SaveAttachment(ctx context.Context, sessionID, name, mime, data string) (sessions.Attachment, error)
	AttachmentContent(ctx context.Context, key string) (services.AttachmentContent, error)
	WorkspaceFileBinary(ctx context.Context, agentID, relPath string) (services.WorkspaceFileBinaryContent, error)
	GeneratedDocumentContent(ctx context.Context, agentID, sessionID, name string) (services.AttachmentContent, error)
}

// KnowledgeBackend is the slice of the knowledge service the file routes
// consume: the corpus store entry (knowledge-targeted commits) and the
// catalog content read.
type KnowledgeBackend interface {
	Upload(ctx context.Context, filename, mime, data, scope, agentID, description string) (services.KnowledgeDocument, error)
	Content(ctx context.Context, id string) (string, error)
}

// DisplayBackend is the machine-display seam the display route consumes
// (add-machine-sandbox design D3, task 3.1): it resolves an agent's machine
// display upstream — the raw RFB 3.8 TCP address the panel proxy relays
// (spike.md §1.2) — fresh on every connection, so port remaps after any
// branch or restore are never cached (spike.md risk 3). ok false covers an
// unknown agent and one without a machine display, both answered by the
// route's fixed 404; a typed refusal carries a fixed user-facing reason
// (DisplayRefusal). The concrete machine sandbox is wired by the server
// entrypoint; nil keeps every /v1/machines/ request on the fixed 404.
type DisplayBackend interface {
	DisplayTarget(ctx context.Context, agentID string) (upstream string, ok bool, err error)
}

// TakeoverStreamBackend is the takeover-stream seam the WS lane consumes
// (add-remote-takeover-viewer design D3, tasks 2.1/2.2): the concrete stream
// session lives in the browseruse backend — it owns the held session's CDP
// connection, the screencast pump outside the per-tab operation queue, and
// the input dispatch with session-binding checks — while the lane only
// relays. The server entrypoint wires it; nil keeps the /v1/takeover/ route
// inert (the fixed 404).
type TakeoverStreamBackend interface {
	// Stream binds the lane to a live takeover stream session. frames yields
	// encoded binary frame messages and CLOSES on teardown (resolve,
	// disconnect, protection, error); input receives raw client JSON
	// messages; ok=false for unknown/ended sessions.
	Stream(ctx context.Context, sessionID string) (frames <-chan []byte, input chan<- []byte, ok bool, err error)
}

// Deps wires one file-route handler. Chat and Knowledge are required; Now is
// the retention clock, nil meaning time.Now (tests inject a movable clock);
// Display is the machine-display resolver, nil meaning the machine routes
// stay inert (the fixed 404); Takeover is the takeover-stream backend, nil
// meaning the takeover route stays inert (the fixed 404).
type Deps struct {
	Chat      ChatBackend
	Knowledge KnowledgeBackend
	Display   DisplayBackend
	Takeover  TakeoverStreamBackend
	Now       func() time.Time
}

// The bound services satisfy the seams structurally: a signature drift on
// the service side fails the build here, at the seam, not at the mount.
var (
	_ ChatBackend      = (*services.ChatService)(nil)
	_ KnowledgeBackend = (*services.KnowledgeService)(nil)
)
