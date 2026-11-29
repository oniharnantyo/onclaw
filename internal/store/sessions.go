package store

import (
	"context"
	"time"
)

// SessionsStore manages chat sessions: one row per conversation, owned by an
// agent. The session registry is the queryable index behind the chat menu's
// per-agent session list; the conversation content itself lives in the
// append-only session event log.
type SessionsStore interface {
	// Create stores a new session, assigning ID and stamping CreatedAt when
	// empty. LastActivityAt defaults to CreatedAt when zero. Several live
	// sessions per agent are allowed (schema v27 dropped the v25 partial
	// unique index); a unique violation — an ID collision — is the
	// ErrDuplicate sentinel.
	Create(ctx context.Context, session *Session) error
	// ByID returns the session with the given ID; ErrNotFound when absent.
	ByID(ctx context.Context, id string) (*Session, error)
	// LiveByAgent returns the agent's most recently active live
	// (non-archived) session — the ambient-inbound routing target now that
	// several live sessions per agent may coexist (refine-roster-session-
	// history "Live threads"); ErrNotFound when the agent has none
	// (adopt-single-thread-per-agent task 1.3).
	LiveByAgent(ctx context.Context, agentID string) (*Session, error)
	// Archive marks the session archived at at (zero stamped to now):
	// ErrNotFound when the session is absent or already archived
	// (adopt-single-thread-per-agent design D1).
	Archive(ctx context.Context, id string, at time.Time) error
	// Unarchive clears the session's archived marker (refine-roster-session-
	// history task 2.1; the revision's resume primitive): the stamp is
	// removed and the session is live again. ErrNotFound when the session is
	// absent; an already-live session (archived_at NULL) is a no-op success —
	// the resume manager validates archived-first, so the primitive stays
	// minimal.
	Unarchive(ctx context.Context, id string) error
	// ListByAgent returns the agent's sessions — archived rows included —
	// most recent activity first. The result is never nil.
	ListByAgent(ctx context.Context, agentID string) ([]Session, error)
	// List returns every session, most recent activity first. The result is
	// never nil.
	List(ctx context.Context) ([]Session, error)
	// Touch advances the session's LastActivityAt; ErrNotFound when absent.
	Touch(ctx context.Context, id string, at time.Time) error
	// SetTitle rewrites the session's title; ErrNotFound when absent.
	SetTitle(ctx context.Context, id, title string) error
	// SetOverrides rewrites the session's model and reasoning-effort
	// overrides in one write; an empty value clears the override back to
	// inherit. ErrNotFound when absent.
	SetOverrides(ctx context.Context, id, model, effort string) error
	// Delete removes the session row. An unknown session is a safe no-op
	// (spec chat-view: the delete removes the session and its transcript —
	// an already-absent session has nothing to remove). The event log is
	// deleted separately through SessionEventStore.DeleteAll.
	Delete(ctx context.Context, id string) error
}
