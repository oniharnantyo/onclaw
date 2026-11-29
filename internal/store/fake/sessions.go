package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

type sessionsStore struct{ s *Store }

func (x sessionsStore) Create(_ context.Context, session *store.Session) error {
	if session == nil {
		return fmt.Errorf("create session: nil session")
	}

	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	if session.CreatedAt.IsZero() {
		session.CreatedAt = nowUTC()
	}
	if session.LastActivityAt.IsZero() {
		session.LastActivityAt = session.CreatedAt
	}
	if session.ID == "" {
		session.ID = nextID()
	}
	x.s.sessions[session.ID] = cloneSession(*session)
	return nil
}

func (x sessionsStore) ByID(_ context.Context, id string) (*store.Session, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	session, ok := x.s.sessions[id]
	if !ok {
		return nil, fmt.Errorf("session %s: %w", id, store.ErrNotFound)
	}
	out := cloneSession(session)
	out.Preview = x.derivePreview(id)
	return &out, nil
}

// derivePreview picks the session's preview from its in-memory event log —
// the text of the latest user_message or assistant_message event with
// non-empty text, shaped through store.DerivePreview exactly like the sqlite
// adapter's SQL derivation (chat-session-previews design D2). The preview is
// recomputed on every read and never stored, so deleting the log clears it.
// Callers must hold the store mutex.
func (x sessionsStore) derivePreview(sessionID string) string {
	log := x.s.sessionEvents[sessionID]
	for i := len(log) - 1; i >= 0; i-- {
		switch log[i].Kind {
		case "user_message", "assistant_message":
		default:
			continue
		}
		// The payload is the sessions layer's opaque JSON; its text field is
		// all a preview ever sees.
		var payload struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(log[i].Payload, &payload); err != nil {
			continue
		}
		if payload.Text == "" {
			continue
		}
		return store.DerivePreview(payload.Text)
	}
	return ""
}

// LiveByAgent returns the agent's most recently active live (non-archived)
// session — the ambient-inbound routing target now that several live
// sessions per agent may coexist; ErrNotFound when the agent has none. The
// fake carries no live-thread constraint on Create (fixtures stage
// multi-session states the one-live-era sqlite schema rejected); this read
// still honors the archived marker.
func (x sessionsStore) LiveByAgent(_ context.Context, agentID string) (*store.Session, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	var live []store.Session
	for _, session := range x.s.sessions {
		if session.AgentID == agentID && session.ArchivedAt.IsZero() {
			live = append(live, cloneSession(session))
		}
	}
	if len(live) == 0 {
		return nil, fmt.Errorf("live session for %s: %w", agentID, store.ErrNotFound)
	}
	sort.Slice(live, func(i, j int) bool {
		if !live[i].LastActivityAt.Equal(live[j].LastActivityAt) {
			return live[i].LastActivityAt.After(live[j].LastActivityAt)
		}
		if !live[i].CreatedAt.Equal(live[j].CreatedAt) {
			return live[i].CreatedAt.After(live[j].CreatedAt)
		}
		return live[i].ID < live[j].ID
	})
	out := cloneSession(live[0])
	out.Preview = x.derivePreview(live[0].ID)
	return &out, nil
}

// Archive marks the session archived at at (zero stamped to now): ErrNotFound
// when the session is absent or already archived, mirroring the sqlite
// adapter's write.
func (x sessionsStore) Archive(_ context.Context, id string, at time.Time) error {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	session, ok := x.s.sessions[id]
	if !ok || !session.ArchivedAt.IsZero() {
		return fmt.Errorf("archive session %s: %w", id, store.ErrNotFound)
	}
	if at.IsZero() {
		at = nowUTC()
	}
	session.ArchivedAt = at
	x.s.sessions[id] = session
	return nil
}

// Unarchive clears the session's archived marker, mirroring the sqlite
// adapter's write: ErrNotFound when the session is absent, a no-op success
// for an already-live session. The agent's other live sessions are
// untouched — several live rows per agent are allowed (schema v27).
func (x sessionsStore) Unarchive(_ context.Context, id string) error {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	session, ok := x.s.sessions[id]
	if !ok {
		return fmt.Errorf("unarchive session %s: %w", id, store.ErrNotFound)
	}
	session.ArchivedAt = time.Time{}
	x.s.sessions[id] = session
	return nil
}

func (x sessionsStore) ListByAgent(_ context.Context, agentID string) ([]store.Session, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	out := make([]store.Session, 0)
	for _, session := range x.s.sessions {
		if session.AgentID == agentID {
			row := cloneSession(session)
			row.Preview = x.derivePreview(session.ID)
			out = append(out, row)
		}
	}
	// Most recent activity first; created_at DESC then ID break ties
	// deterministically, mirroring the sqlite adapter's ORDER BY.
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastActivityAt.Equal(out[j].LastActivityAt) {
			return out[i].LastActivityAt.After(out[j].LastActivityAt)
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (x sessionsStore) List(_ context.Context) ([]store.Session, error) {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	out := make([]store.Session, 0, len(x.s.sessions))
	for _, session := range x.s.sessions {
		row := cloneSession(session)
		row.Preview = x.derivePreview(session.ID)
		out = append(out, row)
	}
	// Most recent activity first; created_at DESC then ID break ties
	// deterministically, mirroring the sqlite adapter's ORDER BY.
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastActivityAt.Equal(out[j].LastActivityAt) {
			return out[i].LastActivityAt.After(out[j].LastActivityAt)
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (x sessionsStore) Touch(_ context.Context, id string, at time.Time) error {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	session, ok := x.s.sessions[id]
	if !ok {
		return fmt.Errorf("touch session %s: %w", id, store.ErrNotFound)
	}
	session.LastActivityAt = at
	x.s.sessions[id] = session
	return nil
}

func (x sessionsStore) SetTitle(_ context.Context, id, title string) error {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	session, ok := x.s.sessions[id]
	if !ok {
		return fmt.Errorf("set session title %s: %w", id, store.ErrNotFound)
	}
	session.Title = title
	x.s.sessions[id] = session
	return nil
}

func (x sessionsStore) SetOverrides(_ context.Context, id, model, effort string) error {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	session, ok := x.s.sessions[id]
	if !ok {
		return fmt.Errorf("set session overrides %s: %w", id, store.ErrNotFound)
	}
	session.Model = model
	session.Effort = effort
	x.s.sessions[id] = session
	return nil
}

func (x sessionsStore) Delete(_ context.Context, id string) error {
	x.s.mu.Lock()
	defer x.s.mu.Unlock()

	// An unknown session is a safe no-op, mirroring the sqlite adapter.
	delete(x.s.sessions, id)
	return nil
}

func cloneSession(in store.Session) store.Session { return in }
