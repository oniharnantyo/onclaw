package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

// sessionsStore is the sessions aggregate's adapter. parent is the owning
// *Store, set only on the connection-rooted instance (newStore): stores
// whose writes need their own transaction wrap them through it. The
// transaction-derived instance (tx.go) leaves it nil and joins the caller's
// ambient transaction.
type sessionsStore struct {
	e      executor
	parent *Store
}

// sessionColumns is the read projection shared by every session read; the
// order mirrors scanSession. archived_at is nullable (NULL = live, design
// D1) and reads back as the zero time for a live session. The trailing
// preview column is Session.Preview, derived at read time and never stored
// (chat-session-previews design D2): the text of the session's latest
// user_message or assistant_message event with non-empty text, newest seq
// first. substr bounds the scan (a payload guard); the final whitespace
// collapse, trim, and rune-safe truncation happen in Go via
// store.DerivePreview. NULL reads back as an empty preview.
const sessionColumns = `id, agent_id, title, model, effort, created_at, last_activity_at, archived_at,
(
	SELECT substr(json_extract(CAST(e.payload AS TEXT), '$.text'), 1, 400)
	FROM session_events e
	WHERE e.session_id = sessions.id
	  AND e.kind IN ('user_message', 'assistant_message')
	  AND COALESCE(json_extract(CAST(e.payload AS TEXT), '$.text'), '') != ''
	ORDER BY e.seq DESC
	LIMIT 1
) AS preview`

func (s *sessionsStore) Create(ctx context.Context, session *store.Session) error {
	if session == nil {
		return fmt.Errorf("create session: nil session")
	}

	now := nowUTC()
	if session.CreatedAt.IsZero() {
		session.CreatedAt = now
	}
	if session.LastActivityAt.IsZero() {
		session.LastActivityAt = session.CreatedAt
	}
	if session.ID == "" {
		id, err := newID()
		if err != nil {
			return fmt.Errorf("create session: %w", err)
		}
		session.ID = id
	}

	_, err := s.e.ExecContext(ctx, `
INSERT INTO sessions (id, agent_id, title, model, effort, created_at, last_activity_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		session.ID, session.AgentID, session.Title, session.Model, session.Effort,
		formatTime(session.CreatedAt), formatTime(session.LastActivityAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			// An ID collision (several live sessions per agent are allowed
			// since schema v27 dropped the v25 partial unique index). The
			// mint paths surface this sentinel; a collision is effectively
			// unreachable with random ids.
			return fmt.Errorf("create session: %w", store.ErrDuplicate)
		}
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (s *sessionsStore) ByID(ctx context.Context, id string) (*store.Session, error) {
	row := s.e.QueryRowContext(ctx, `
SELECT `+sessionColumns+`
FROM sessions WHERE id = ?`, id)

	session, err := scanSession(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("session %s: %w", id, store.ErrNotFound)
		}
		return nil, readErr("get session", err)
	}
	return session, nil
}

// LiveByAgent returns the agent's most recently active live (non-archived)
// session — the ambient-inbound routing target now that several live
// sessions per agent may coexist (schema v27); ErrNotFound when the agent
// has none (adopt-single-thread-per-agent 1.3).
func (s *sessionsStore) LiveByAgent(ctx context.Context, agentID string) (*store.Session, error) {
	row := s.e.QueryRowContext(ctx, `
SELECT `+sessionColumns+`
FROM sessions
WHERE agent_id = ? AND archived_at IS NULL
ORDER BY last_activity_at DESC, created_at DESC, id ASC
LIMIT 1`, agentID)

	session, err := scanSession(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("live session for %s: %w", agentID, store.ErrNotFound)
		}
		return nil, readErr("get live session", err)
	}
	return session, nil
}

// Archive marks the session archived at at (zero stamped to now): ErrNotFound
// when the session is absent or already archived (adopt-single-thread-per-
// agent design D1).
func (s *sessionsStore) Archive(ctx context.Context, id string, at time.Time) error {
	if at.IsZero() {
		at = nowUTC()
	}
	res, err := s.e.ExecContext(ctx, `
UPDATE sessions SET archived_at = ? WHERE id = ? AND archived_at IS NULL`,
		formatTime(at), id)
	if err != nil {
		return fmt.Errorf("archive session %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("archive session %s: %w", id, store.ErrNotFound)
	}
	return nil
}

// Unarchive clears the session's archived marker (refine-roster-session-
// history task 2.1; the 2026-11-21 revision's resume primitive): the stamp
// is removed and the session is live again. ErrNotFound when the session is
// absent; an already-live session (archived_at NULL) affects zero rows and
// succeeds — the resume manager validates archived-first, so the primitive
// stays minimal. The agent's other live sessions are untouched: several
// live rows per agent are allowed (schema v27).
func (s *sessionsStore) Unarchive(ctx context.Context, id string) error {
	res, err := s.e.ExecContext(ctx, `
UPDATE sessions SET archived_at = NULL WHERE id = ? AND archived_at IS NOT NULL`, id)
	if err != nil {
		return fmt.Errorf("unarchive session %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Zero rows is either an absent session or an already-live one; the
		// read separates them — absent is the not-found sentinel, live is the
		// documented no-op.
		if _, err := s.ByID(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *sessionsStore) ListByAgent(ctx context.Context, agentID string) ([]store.Session, error) {
	rows, err := s.e.QueryContext(ctx, `
SELECT `+sessionColumns+`
FROM sessions
WHERE agent_id = ?
ORDER BY last_activity_at DESC, created_at DESC, id ASC`, agentID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	sessions := make([]store.Session, 0)
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("list sessions: %w", err)
		}
		sessions = append(sessions, *session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return sessions, nil
}

func (s *sessionsStore) List(ctx context.Context) ([]store.Session, error) {
	rows, err := s.e.QueryContext(ctx, `
SELECT `+sessionColumns+`
FROM sessions
ORDER BY last_activity_at DESC, created_at DESC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	sessions := make([]store.Session, 0)
	for rows.Next() {
		session, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("list sessions: %w", err)
		}
		sessions = append(sessions, *session)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return sessions, nil
}

func (s *sessionsStore) Touch(ctx context.Context, id string, at time.Time) error {
	res, err := s.e.ExecContext(ctx, `
UPDATE sessions SET last_activity_at = ? WHERE id = ?`, formatTime(at), id)
	if err != nil {
		return fmt.Errorf("touch session %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("touch session %s: %w", id, store.ErrNotFound)
	}
	return nil
}

func (s *sessionsStore) SetTitle(ctx context.Context, id, title string) error {
	res, err := s.e.ExecContext(ctx, `
UPDATE sessions SET title = ? WHERE id = ?`, title, id)
	if err != nil {
		return fmt.Errorf("set session title %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("set session title %s: %w", id, store.ErrNotFound)
	}
	return nil
}

func (s *sessionsStore) SetOverrides(ctx context.Context, id, model, effort string) error {
	res, err := s.e.ExecContext(ctx, `
UPDATE sessions SET model = ?, effort = ? WHERE id = ?`, model, effort, id)
	if err != nil {
		return fmt.Errorf("set session overrides %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("set session overrides %s: %w", id, store.ErrNotFound)
	}
	return nil
}

func (s *sessionsStore) Delete(ctx context.Context, id string) error {
	_, err := s.e.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete session %s: %w", id, err)
	}
	return nil
}

func scanSession(sc scanner) (*store.Session, error) {
	var session store.Session
	var createdAt, lastActivityAt string
	var archivedAt sql.NullString
	// The preview column is NULL when the log holds no qualifying message —
	// an empty preview (chat-session-previews design D2).
	var preview sql.NullString
	if err := sc.Scan(&session.ID, &session.AgentID, &session.Title,
		&session.Model, &session.Effort,
		&createdAt, &lastActivityAt, &archivedAt, &preview); err != nil {
		return nil, err
	}
	var err error
	if session.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if session.LastActivityAt, err = parseTime(lastActivityAt); err != nil {
		return nil, err
	}
	// A NULL archived_at is a live session — the zero time (the
	// devices.last_seen_at mapping precedent).
	if archivedAt.Valid {
		if session.ArchivedAt, err = parseTime(archivedAt.String); err != nil {
			return nil, err
		}
	}
	// The preview is derived, never stored: collapse whitespace, trim, and
	// cut to 200 runes (store.DerivePreview).
	session.Preview = store.DerivePreview(preview.String)
	return &session, nil
}
