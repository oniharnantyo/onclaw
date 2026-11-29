package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/oniharnantyo/buddies/internal/store"
)

// agentGroupStore is the agent-group aggregate's adapter. parent is the
// owning *Store, set only on the connection-rooted instance (newStore):
// StartThread and DeleteThread need it to wrap their multi-statement writes
// in one WithTx transaction. The transaction-derived instance (tx.go)
// leaves it nil and both run inline, joining the caller's ambient
// transaction — the sessionsStore.SwapLive pattern.
type agentGroupStore struct {
	e      executor
	parent *Store
}

const agentGroupColumns = `id, name, title, instructions, lead_agent_id, archived, revision, created_at, updated_at`

const agentGroupMemberColumns = `group_id, agent_id, added_at`

const agentGroupMessageColumns = `group_id, message_id, seq, kind, author_kind, author_agent_id, task_id, payload, thread_id, occurred_at`

const agentGroupContextColumns = `group_id, agent_id, session_id, through_seq, summary_version`

const agentGroupTaskColumns = `task_id, group_id, parent_task_id, root_task_id, owner_agent_id, request_message_id, instruction, expected_result, state, stop_reason, revision, assignment_count, error`

const agentGroupSummaryColumns = `thread_id, version, through_seq, text`

const agentGroupThreadColumns = `id, group_id, title, created_at, archived_at`

// appendMessageSQL inserts one transcript row. The sequence is allocated
// inside the statement (MAX(seq)+1 for the group): under SQLite's
// single-writer rule two concurrent appends serialize, so sequences are
// gapless per group and strictly monotonic — including across threads,
// which is what keeps archived chapters collision-free (add-group-threads
// design D2). ?NNN placeholders let group_id appear once in the column
// list and again in the seq subquery. ThreadID persists exactly as given —
// the caller resolves the live thread and stamps it (design D4); the empty
// id stores as NULL. A duplicate (group_id, message_id) violates the
// UNIQUE key and surfaces as store.ErrDuplicate.
const appendMessageSQL = `
INSERT INTO agent_group_messages (group_id, message_id, seq, kind, author_kind, author_agent_id, task_id, payload, thread_id, occurred_at)
VALUES (?1, ?2,
        (SELECT COALESCE(MAX(seq), 0) + 1 FROM agent_group_messages WHERE group_id = ?1),
        ?3, ?4, ?5, ?6, ?7, ?9, ?8)`

// Group CRUD

// CreateGroup stores a new group, assigning ID and stamping the timestamps
// when empty.
func (s *agentGroupStore) CreateGroup(ctx context.Context, g *store.AgentGroup) error {
	if g.ID == "" {
		id, err := newID()
		if err != nil {
			return fmt.Errorf("create group: %w", err)
		}
		g.ID = id
	}
	stampCreated(&g.CreatedAt, &g.UpdatedAt)

	_, err := s.e.ExecContext(ctx, `
INSERT INTO agent_groups (`+agentGroupColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.Name, g.Title, g.Instructions, nullAgentID(g.LeadAgentID),
		boolInt(g.Archived), g.Revision, formatTime(g.CreatedAt), formatTime(g.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("create group %s: %w", g.ID, store.ErrDuplicate)
		}
		return fmt.Errorf("create group %s: %w", g.ID, err)
	}
	return nil
}

// GroupByID returns the group row with the given ID.
func (s *agentGroupStore) GroupByID(ctx context.Context, id string) (*store.AgentGroup, error) {
	row := s.e.QueryRowContext(ctx, `SELECT `+agentGroupColumns+` FROM agent_groups WHERE id = ?`, id)
	g, err := scanAgentGroup(row)
	if err != nil {
		return nil, readErr("get group", err)
	}
	return g, nil
}

// UpdateGroup rewrites the group's editable columns, keeping the original
// created_at.
func (s *agentGroupStore) UpdateGroup(ctx context.Context, g *store.AgentGroup) error {
	if g.UpdatedAt.IsZero() {
		g.UpdatedAt = nowUTC()
	}
	res, err := s.e.ExecContext(ctx, `
UPDATE agent_groups SET
name = ?, title = ?, instructions = ?, lead_agent_id = ?, archived = ?,
revision = ?, updated_at = ?
WHERE id = ?`,
		g.Name, g.Title, g.Instructions, nullAgentID(g.LeadAgentID),
		boolInt(g.Archived), g.Revision, formatTime(g.UpdatedAt), g.ID,
	)
	if err != nil {
		return fmt.Errorf("update group %s: %w", g.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("update group %s: %w", g.ID, store.ErrNotFound)
	}
	return nil
}

// ListGroups returns every group ordered by creation time, then id.
func (s *agentGroupStore) ListGroups(ctx context.Context) ([]store.AgentGroup, error) {
	rows, err := s.e.QueryContext(ctx, `SELECT `+agentGroupColumns+` FROM agent_groups ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	defer rows.Close()

	out := make([]store.AgentGroup, 0)
	for rows.Next() {
		g, err := scanAgentGroup(rows)
		if err != nil {
			return nil, fmt.Errorf("list groups: %w", err)
		}
		out = append(out, *g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list groups: %w", err)
	}
	return out, nil
}

// DeleteGroup removes the group; the foreign-key cascades remove its
// members, transcript, cursors, tasks, and summary with it.
func (s *agentGroupStore) DeleteGroup(ctx context.Context, id string) error {
	res, err := s.e.ExecContext(ctx, `DELETE FROM agent_groups WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete group %s: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("delete group %s: %w", id, store.ErrNotFound)
	}
	return nil
}

// Members

// AddMember adds one roster row; a duplicate (group_id, agent_id) is the
// ErrDuplicate sentinel (PK group_id, agent_id).
func (s *agentGroupStore) AddMember(ctx context.Context, m store.AgentGroupMember) error {
	if m.AddedAt.IsZero() {
		m.AddedAt = nowUTC()
	}
	_, err := s.e.ExecContext(ctx, `
INSERT INTO agent_group_members (`+agentGroupMemberColumns+`)
VALUES (?, ?, ?)`,
		m.GroupID, m.AgentID, formatTime(m.AddedAt),
	)
	if err != nil {
		// (group_id, agent_id) is the PRIMARY KEY: one roster row per
		// member.
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("add group member %s/%s: %w", m.GroupID, m.AgentID, store.ErrDuplicate)
		}
		return fmt.Errorf("add group member %s/%s: %w", m.GroupID, m.AgentID, err)
	}
	return nil
}

// RemoveMember drops one roster row.
func (s *agentGroupStore) RemoveMember(ctx context.Context, groupID, agentID string) error {
	res, err := s.e.ExecContext(ctx,
		`DELETE FROM agent_group_members WHERE group_id = ? AND agent_id = ?`, groupID, agentID)
	if err != nil {
		return fmt.Errorf("remove group member %s/%s: %w", groupID, agentID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("remove group member %s/%s: %w", groupID, agentID, store.ErrNotFound)
	}
	return nil
}

// ListMembers returns the group's roster ordered by added time, then agent
// id.
func (s *agentGroupStore) ListMembers(ctx context.Context, groupID string) ([]store.AgentGroupMember, error) {
	rows, err := s.e.QueryContext(ctx, `
SELECT `+agentGroupMemberColumns+` FROM agent_group_members
WHERE group_id = ? ORDER BY added_at, agent_id`, groupID)
	if err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}
	defer rows.Close()

	out := make([]store.AgentGroupMember, 0)
	for rows.Next() {
		var m store.AgentGroupMember
		var addedAt string
		if err := rows.Scan(&m.GroupID, &m.AgentID, &addedAt); err != nil {
			return nil, fmt.Errorf("list group members: %w", err)
		}
		if m.AddedAt, err = parseTime(addedAt); err != nil {
			return nil, fmt.Errorf("list group members: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list group members: %w", err)
	}
	return out, nil
}

// Messages

// AppendMessage appends one transcript row, allocating the next per-group
// Seq and stamping OccurredAt when empty; MessageID is assigned when empty.
// ThreadID persists exactly as given (add-group-threads design D4) — the
// caller resolves the live thread and stamps it. A MessageID already stored
// for the group is ErrDuplicate.
func (s *agentGroupStore) AppendMessage(ctx context.Context, m *store.AgentGroupMessage) error {
	if m.MessageID == "" {
		id, err := newID()
		if err != nil {
			return fmt.Errorf("append group message: %w", err)
		}
		m.MessageID = id
	}
	if m.OccurredAt.IsZero() {
		m.OccurredAt = nowUTC()
	}
	if _, err := s.e.ExecContext(ctx, appendMessageSQL,
		m.GroupID, m.MessageID, m.Kind, m.AuthorKind, nullAgentID(m.AuthorAgentID),
		nullAgentID(m.TaskID), m.Payload, formatTime(m.OccurredAt), nullString(m.ThreadID),
	); err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("append group message %s/%s: %w", m.GroupID, m.MessageID, store.ErrDuplicate)
		}
		return fmt.Errorf("append group message %s/%s: %w", m.GroupID, m.MessageID, err)
	}
	if err := s.e.QueryRowContext(ctx, `
SELECT seq FROM agent_group_messages WHERE group_id = ? AND message_id = ?`,
		m.GroupID, m.MessageID).Scan(&m.Seq); err != nil {
		return fmt.Errorf("append group message %s/%s: %w", m.GroupID, m.MessageID, err)
	}
	return nil
}

// UpdateMessage rewrites one transcript row in place, keeping its Seq —
// the regenerate path (design D7).
func (s *agentGroupStore) UpdateMessage(ctx context.Context, m *store.AgentGroupMessage) error {
	if m.OccurredAt.IsZero() {
		m.OccurredAt = nowUTC()
	}
	res, err := s.e.ExecContext(ctx, `
UPDATE agent_group_messages SET
kind = ?, author_kind = ?, author_agent_id = ?, task_id = ?, payload = ?,
occurred_at = ?
WHERE group_id = ? AND message_id = ?`,
		m.Kind, m.AuthorKind, nullAgentID(m.AuthorAgentID), nullAgentID(m.TaskID),
		m.Payload, formatTime(m.OccurredAt), m.GroupID, m.MessageID,
	)
	if err != nil {
		return fmt.Errorf("update group message %s/%s: %w", m.GroupID, m.MessageID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("update group message %s/%s: %w", m.GroupID, m.MessageID, store.ErrNotFound)
	}
	if err := s.e.QueryRowContext(ctx, `
SELECT seq FROM agent_group_messages WHERE group_id = ? AND message_id = ?`,
		m.GroupID, m.MessageID).Scan(&m.Seq); err != nil {
		return fmt.Errorf("update group message %s/%s: %w", m.GroupID, m.MessageID, err)
	}
	return nil
}

// ListMessages returns one window of the group's transcript, replayed in
// ascending Seq order.
func (s *agentGroupStore) ListMessages(ctx context.Context, groupID string, beforeSeq int64, limit int) ([]store.AgentGroupMessage, error) {
	query := `SELECT ` + agentGroupMessageColumns + ` FROM agent_group_messages WHERE group_id = ?`
	args := []any{groupID}
	if beforeSeq > 0 {
		query += ` AND seq < ?`
		args = append(args, beforeSeq)
	}
	// Newest window first, replayed in ascending order.
	query += ` ORDER BY seq DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.e.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list group messages: %w", err)
	}
	defer rows.Close()

	out := make([]store.AgentGroupMessage, 0)
	for rows.Next() {
		m, err := scanAgentGroupMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("list group messages: %w", err)
		}
		out = append(out, *m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list group messages: %w", err)
	}
	// Reverse into replay (ascending) order.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// LastSeq returns the group's highest allocated transcript Seq — 0 for a
// group without messages.
func (s *agentGroupStore) LastSeq(ctx context.Context, groupID string) (int64, error) {
	var seq int64
	if err := s.e.QueryRowContext(ctx, `
SELECT COALESCE(MAX(seq), 0) FROM agent_group_messages WHERE group_id = ?`,
		groupID).Scan(&seq); err != nil {
		return 0, fmt.Errorf("last group seq %s: %w", groupID, err)
	}
	return seq, nil
}

// Threads

// ThreadsByGroup returns the group's threads, archived included, most
// recent first (CreatedAt descending, then id descending). The result is
// never nil.
func (s *agentGroupStore) ThreadsByGroup(ctx context.Context, groupID string) ([]store.AgentGroupThread, error) {
	rows, err := s.e.QueryContext(ctx, `
SELECT `+agentGroupThreadColumns+` FROM agent_group_threads
WHERE group_id = ? ORDER BY created_at DESC, id DESC`, groupID)
	if err != nil {
		return nil, fmt.Errorf("list group threads: %w", err)
	}
	defer rows.Close()

	out := make([]store.AgentGroupThread, 0)
	for rows.Next() {
		t, err := scanAgentGroupThread(rows)
		if err != nil {
			return nil, fmt.Errorf("list group threads: %w", err)
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list group threads: %w", err)
	}
	return out, nil
}

// LiveThreadByGroup returns the group's live (non-archived) thread;
// ErrNotFound when the group has none (the append choke point mints on this
// miss, add-group-threads design D4).
func (s *agentGroupStore) LiveThreadByGroup(ctx context.Context, groupID string) (*store.AgentGroupThread, error) {
	row := s.e.QueryRowContext(ctx, `
SELECT `+agentGroupThreadColumns+` FROM agent_group_threads
WHERE group_id = ? AND archived_at IS NULL
ORDER BY created_at DESC, id DESC LIMIT 1`, groupID)
	t, err := scanAgentGroupThread(row)
	if err != nil {
		return nil, readErr("get live group thread", err)
	}
	return t, nil
}

// ThreadByID returns the thread with the given ID; ErrNotFound when absent.
func (s *agentGroupStore) ThreadByID(ctx context.Context, id string) (*store.AgentGroupThread, error) {
	row := s.e.QueryRowContext(ctx, `
SELECT `+agentGroupThreadColumns+` FROM agent_group_threads WHERE id = ?`, id)
	t, err := scanAgentGroupThread(row)
	if err != nil {
		return nil, readErr("get group thread", err)
	}
	return t, nil
}

// InsertThread stores a new thread, assigning ID and stamping CreatedAt
// when empty. A live insert that loses the race against another live thread
// for the group violates schema v26's partial unique index and surfaces as
// store.ErrDuplicate — callers re-resolve the winner (add-group-threads
// design D4).
func (s *agentGroupStore) InsertThread(ctx context.Context, t *store.AgentGroupThread) error {
	if t.ID == "" {
		id, err := newID()
		if err != nil {
			return fmt.Errorf("insert group thread: %w", err)
		}
		t.ID = id
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = nowUTC()
	}
	var archivedAt any
	if !t.ArchivedAt.IsZero() {
		archivedAt = formatTime(t.ArchivedAt)
	}
	if _, err := s.e.ExecContext(ctx, `
INSERT INTO agent_group_threads (`+agentGroupThreadColumns+`)
VALUES (?, ?, ?, ?, ?)`,
		t.ID, t.GroupID, t.Title, formatTime(t.CreatedAt), archivedAt,
	); err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("insert group thread %s: %w", t.ID, store.ErrDuplicate)
		}
		return fmt.Errorf("insert group thread %s: %w", t.ID, err)
	}
	return nil
}

// StartThread begins a chapter in one transaction: the group's live thread
// (if any) stamps archived, the untitled seed mints live, and every
// member's acceptance cursor re-baselines (through_seq 0, summary_version
// 0). The stamp runs strictly before the mint so the partial unique index
// never sees two live rows, and any failure rolls the whole chapter back.
// Member sessions are untouched — different tables entirely.
func (s *agentGroupStore) StartThread(ctx context.Context, groupID string, seed *store.AgentGroupThread) (*store.AgentGroupThread, error) {
	if s.parent != nil {
		// The connection-rooted instance opens its own transaction; the
		// transaction-derived instance (parent nil) runs the body inline so
		// a caller's ambient WithTx keeps the chapter atomic with its own
		// writes.
		var minted *store.AgentGroupThread
		if err := s.parent.WithTx(ctx, func(tx store.Store) error {
			var err error
			minted, err = tx.Groups().StartThread(ctx, groupID, seed)
			return err
		}); err != nil {
			return nil, err
		}
		return minted, nil
	}
	if seed == nil {
		seed = &store.AgentGroupThread{}
	}
	if seed.GroupID == "" {
		seed.GroupID = groupID
	}
	seed.Title = "" // the successor is untitled until its first user message (design D9)
	if _, err := s.GroupByID(ctx, groupID); err != nil {
		return nil, err // ErrNotFound when the group is absent
	}
	// Stamp FIRST: the outgoing thread leaving the live set can never
	// violate the partial unique index, and a group without a live thread
	// is the documented no-op.
	if _, err := s.e.ExecContext(ctx, `
UPDATE agent_group_threads SET archived_at = ?
WHERE group_id = ? AND archived_at IS NULL`,
		formatTime(nowUTC()), groupID); err != nil {
		return nil, fmt.Errorf("start group thread %s: %w", groupID, err)
	}
	if err := s.InsertThread(ctx, seed); err != nil {
		return nil, fmt.Errorf("start group thread %s: %w", groupID, err)
	}
	// Re-baseline the members' cursors so the next packet covers the new
	// thread from its beginning (design D5). Members without a cursor row
	// were never dispatched — their defaults already read 0.
	if _, err := s.e.ExecContext(ctx, `
UPDATE agent_group_contexts SET through_seq = 0, summary_version = 0
WHERE group_id = ?`, groupID); err != nil {
		return nil, fmt.Errorf("start group thread %s: %w", groupID, err)
	}
	return seed, nil
}

// TitleThread sets the thread's title only while it is currently untitled —
// the idempotent guard in the WHERE clause keeps the first user message's
// title (design D9). ErrNotFound when the thread is absent; an
// already-titled thread is the documented no-op success.
func (s *agentGroupStore) TitleThread(ctx context.Context, threadID, title string) error {
	res, err := s.e.ExecContext(ctx, `
UPDATE agent_group_threads SET title = ? WHERE id = ? AND title = ''`,
		title, threadID)
	if err != nil {
		return fmt.Errorf("title group thread %s: %w", threadID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Zero rows is either an absent thread or an already-titled one;
		// the read separates them — absent is the not-found sentinel,
		// titled is the no-op.
		if _, err := s.ThreadByID(ctx, threadID); err != nil {
			return err
		}
	}
	return nil
}

// DeleteThread removes the thread row and all its messages; ErrNotFound
// when absent, store.ErrLiveThread when the thread is the group's live one
// (archive it by starting a successor instead). The explicit message delete
// is load-bearing — thread_id carries no foreign key, mirroring the
// sessions-events precedent — and the summary cascades with the thread row
// (schema v26's ON DELETE CASCADE).
func (s *agentGroupStore) DeleteThread(ctx context.Context, threadID string) error {
	if s.parent != nil {
		// Both deletes join one transaction: a thread is never left
		// half-deleted with orphaned messages (the sessions delete's
		// WithTx shape).
		return s.parent.WithTx(ctx, func(tx store.Store) error {
			return tx.Groups().DeleteThread(ctx, threadID)
		})
	}
	t, err := s.ThreadByID(ctx, threadID)
	if err != nil {
		return err
	}
	if t.ArchivedAt.IsZero() {
		return fmt.Errorf("delete group thread %s: %w", threadID, store.ErrLiveThread)
	}
	if _, err := s.e.ExecContext(ctx,
		`DELETE FROM agent_group_messages WHERE thread_id = ?`, threadID); err != nil {
		return fmt.Errorf("delete group thread %s: %w", threadID, err)
	}
	res, err := s.e.ExecContext(ctx,
		`DELETE FROM agent_group_threads WHERE id = ?`, threadID)
	if err != nil {
		return fmt.Errorf("delete group thread %s: %w", threadID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("delete group thread %s: %w", threadID, store.ErrNotFound)
	}
	return nil
}

// ListMessagesByThread returns one window of one thread's transcript — the
// same newest-window semantics as ListMessages, filtered to the thread's
// rows. The per-group Seq is a strictly increasing subsequence within a
// thread, so Seq order replays the chapter in transcript order. Unknown
// threads read as an empty (not nil) window.
func (s *agentGroupStore) ListMessagesByThread(ctx context.Context, threadID string, beforeSeq int64, limit int) ([]store.AgentGroupMessage, error) {
	query := `SELECT ` + agentGroupMessageColumns + ` FROM agent_group_messages WHERE thread_id = ?`
	args := []any{threadID}
	if beforeSeq > 0 {
		query += ` AND seq < ?`
		args = append(args, beforeSeq)
	}
	// Newest window first, replayed in ascending order.
	query += ` ORDER BY seq DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.e.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list group thread messages: %w", err)
	}
	defer rows.Close()

	out := make([]store.AgentGroupMessage, 0)
	for rows.Next() {
		m, err := scanAgentGroupMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("list group thread messages: %w", err)
		}
		out = append(out, *m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list group thread messages: %w", err)
	}
	// Reverse into replay (ascending) order.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Cursors

// GetCursor returns one member's acceptance cursor.
func (s *agentGroupStore) GetCursor(ctx context.Context, groupID, agentID string) (*store.AgentGroupContext, error) {
	row := s.e.QueryRowContext(ctx, `
SELECT `+agentGroupContextColumns+` FROM agent_group_contexts
WHERE group_id = ? AND agent_id = ?`, groupID, agentID)
	var c store.AgentGroupContext
	if err := row.Scan(&c.GroupID, &c.AgentID, &c.SessionID, &c.ThroughSeq, &c.SummaryVersion); err != nil {
		return nil, readErr("get group cursor", err)
	}
	return &c, nil
}

// SetCursor upserts one member's acceptance cursor.
func (s *agentGroupStore) SetCursor(ctx context.Context, c store.AgentGroupContext) error {
	_, err := s.e.ExecContext(ctx, `
INSERT INTO agent_group_contexts (`+agentGroupContextColumns+`)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(group_id, agent_id) DO UPDATE SET
session_id = excluded.session_id, through_seq = excluded.through_seq,
summary_version = excluded.summary_version`,
		c.GroupID, c.AgentID, c.SessionID, c.ThroughSeq, c.SummaryVersion,
	)
	if err != nil {
		return fmt.Errorf("set group cursor %s/%s: %w", c.GroupID, c.AgentID, err)
	}
	return nil
}

// Tasks

// CreateTask stores a new task, assigning TaskID when empty; a TaskID
// already stored is ErrDuplicate.
func (s *agentGroupStore) CreateTask(ctx context.Context, t *store.AgentGroupTask) error {
	if t.TaskID == "" {
		id, err := newID()
		if err != nil {
			return fmt.Errorf("create group task: %w", err)
		}
		t.TaskID = id
	}
	_, err := s.e.ExecContext(ctx, `
INSERT INTO agent_group_tasks (`+agentGroupTaskColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.TaskID, t.GroupID, nullAgentID(t.ParentTaskID), t.RootTaskID,
		nullAgentID(t.OwnerAgentID), t.RequestMessageID, t.Instruction,
		t.ExpectedResult, t.State, nullAgentID(t.StopReason), t.Revision,
		t.AssignmentCount, nullAgentID(t.Error),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("create group task %s: %w", t.TaskID, store.ErrDuplicate)
		}
		return fmt.Errorf("create group task %s: %w", t.TaskID, err)
	}
	return nil
}

// TaskByID returns the task row with the given ID.
func (s *agentGroupStore) TaskByID(ctx context.Context, taskID string) (*store.AgentGroupTask, error) {
	row := s.e.QueryRowContext(ctx, `SELECT `+agentGroupTaskColumns+` FROM agent_group_tasks WHERE task_id = ?`, taskID)
	t, err := scanAgentGroupTask(row)
	if err != nil {
		return nil, readErr("get group task", err)
	}
	return t, nil
}

// UpdateTask rewrites the task's mutable columns, keeping the chain fields
// (parent, root, request message).
func (s *agentGroupStore) UpdateTask(ctx context.Context, t *store.AgentGroupTask) error {
	res, err := s.e.ExecContext(ctx, `
UPDATE agent_group_tasks SET
owner_agent_id = ?, state = ?, stop_reason = ?, revision = ?,
assignment_count = ?, error = ?
WHERE task_id = ?`,
		nullAgentID(t.OwnerAgentID), t.State, nullAgentID(t.StopReason),
		t.Revision, t.AssignmentCount, nullAgentID(t.Error), t.TaskID,
	)
	if err != nil {
		return fmt.Errorf("update group task %s: %w", t.TaskID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("update group task %s: %w", t.TaskID, store.ErrNotFound)
	}
	return nil
}

// ListTasksByGroup returns the group's tasks ordered by task id.
func (s *agentGroupStore) ListTasksByGroup(ctx context.Context, groupID string) ([]store.AgentGroupTask, error) {
	rows, err := s.e.QueryContext(ctx, `
SELECT `+agentGroupTaskColumns+` FROM agent_group_tasks
WHERE group_id = ? ORDER BY task_id`, groupID)
	if err != nil {
		return nil, fmt.Errorf("list group tasks: %w", err)
	}
	return scanAgentGroupTasks(rows, "list group tasks")
}

// ListOpenTasks returns every non-terminal task across all groups — the
// restart drain's worklist.
func (s *agentGroupStore) ListOpenTasks(ctx context.Context) ([]store.AgentGroupTask, error) {
	placeholders := strings.Repeat("?, ", len(store.GroupTaskOpenStates))
	placeholders = placeholders[:len(placeholders)-2]
	args := make([]any, len(store.GroupTaskOpenStates))
	for i, state := range store.GroupTaskOpenStates {
		args[i] = state
	}
	rows, err := s.e.QueryContext(ctx, `
SELECT `+agentGroupTaskColumns+` FROM agent_group_tasks
WHERE state IN (`+placeholders+`) ORDER BY task_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list open group tasks: %w", err)
	}
	return scanAgentGroupTasks(rows, "list open group tasks")
}

// Summaries

// GetSummary returns the group's transcript summary — its live thread's
// summary since schema v26 (add-group-threads design D5): the summary key
// is the thread. ErrNotFound when none exists yet or the group has no live
// thread.
func (s *agentGroupStore) GetSummary(ctx context.Context, groupID string) (*store.AgentGroupSummary, error) {
	live, err := s.LiveThreadByGroup(ctx, groupID)
	if err != nil {
		return nil, err
	}
	row := s.e.QueryRowContext(ctx, `SELECT `+agentGroupSummaryColumns+` FROM agent_group_summaries WHERE thread_id = ?`, live.ID)
	var sum store.AgentGroupSummary
	if err := row.Scan(&sum.ThreadID, &sum.Version, &sum.ThroughSeq, &sum.Text); err != nil {
		return nil, readErr("get group summary", err)
	}
	sum.GroupID = groupID
	return &sum, nil
}

// SaveSummary upserts the group's transcript summary onto the group's live
// thread (sum.GroupID names the group); the caller owns the versioning.
// ErrNotFound when the group has no live thread — the append choke point
// resolves-or-mints it before any turn can produce a summary
// (add-group-threads design D4).
func (s *agentGroupStore) SaveSummary(ctx context.Context, sum *store.AgentGroupSummary) error {
	live, err := s.LiveThreadByGroup(ctx, sum.GroupID)
	if err != nil {
		return err
	}
	sum.ThreadID = live.ID
	if _, err := s.e.ExecContext(ctx, `
INSERT INTO agent_group_summaries (`+agentGroupSummaryColumns+`)
VALUES (?, ?, ?, ?)
ON CONFLICT(thread_id) DO UPDATE SET
version = excluded.version, through_seq = excluded.through_seq, text = excluded.text`,
		sum.ThreadID, sum.Version, sum.ThroughSeq, sum.Text,
	); err != nil {
		return fmt.Errorf("save group summary %s: %w", sum.GroupID, err)
	}
	return nil
}

// scan helpers

// scanAgentGroup scans one agent_groups row from a single- or multi-row
// result.
func scanAgentGroup(row scanner) (*store.AgentGroup, error) {
	var g store.AgentGroup
	var leadAgentID sql.NullString
	var createdAt, updatedAt string
	if err := row.Scan(&g.ID, &g.Name, &g.Title, &g.Instructions, &leadAgentID,
		&g.Archived, &g.Revision, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	if leadAgentID.Valid {
		g.LeadAgentID = &leadAgentID.String
	}
	var err error
	if g.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if g.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return nil, err
	}
	return &g, nil
}

// scanAgentGroupMessage scans one agent_group_messages row from a single-
// or multi-row result. thread_id is nullable (unstamped pre-v26 rows);
// NULL reads back as the empty ThreadID.
func scanAgentGroupMessage(row scanner) (*store.AgentGroupMessage, error) {
	var m store.AgentGroupMessage
	var authorAgentID, taskID, threadID sql.NullString
	var occurredAt string
	if err := row.Scan(&m.GroupID, &m.MessageID, &m.Seq, &m.Kind, &m.AuthorKind,
		&authorAgentID, &taskID, &m.Payload, &threadID, &occurredAt); err != nil {
		return nil, err
	}
	if authorAgentID.Valid {
		m.AuthorAgentID = &authorAgentID.String
	}
	if taskID.Valid {
		m.TaskID = &taskID.String
	}
	if threadID.Valid {
		m.ThreadID = threadID.String
	}
	var err error
	if m.OccurredAt, err = parseTime(occurredAt); err != nil {
		return nil, err
	}
	return &m, nil
}

// scanAgentGroupThread scans one agent_group_threads row from a single- or
// multi-row result. archived_at is nullable — NULL reads the zero time, a
// live thread (the devices.last_seen_at mapping precedent).
func scanAgentGroupThread(row scanner) (*store.AgentGroupThread, error) {
	var t store.AgentGroupThread
	var createdAt string
	var archivedAt sql.NullString
	if err := row.Scan(&t.ID, &t.GroupID, &t.Title, &createdAt, &archivedAt); err != nil {
		return nil, err
	}
	var err error
	if t.CreatedAt, err = parseTime(createdAt); err != nil {
		return nil, err
	}
	if archivedAt.Valid {
		if t.ArchivedAt, err = parseTime(archivedAt.String); err != nil {
			return nil, err
		}
	}
	return &t, nil
}

// scanAgentGroupTasks drains a task result set, closing it.
func scanAgentGroupTasks(rows *sql.Rows, op string) ([]store.AgentGroupTask, error) {
	defer rows.Close()

	out := make([]store.AgentGroupTask, 0)
	for rows.Next() {
		t, err := scanAgentGroupTask(rows)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", op, err)
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return out, nil
}

// scanAgentGroupTask scans one agent_group_tasks row from a single- or
// multi-row result.
func scanAgentGroupTask(row scanner) (*store.AgentGroupTask, error) {
	var t store.AgentGroupTask
	var parentTaskID, ownerAgentID, stopReason, taskErr sql.NullString
	if err := row.Scan(&t.TaskID, &t.GroupID, &parentTaskID, &t.RootTaskID,
		&ownerAgentID, &t.RequestMessageID, &t.Instruction, &t.ExpectedResult,
		&t.State, &stopReason, &t.Revision, &t.AssignmentCount, &taskErr); err != nil {
		return nil, err
	}
	if parentTaskID.Valid {
		t.ParentTaskID = &parentTaskID.String
	}
	if ownerAgentID.Valid {
		t.OwnerAgentID = &ownerAgentID.String
	}
	if stopReason.Valid {
		t.StopReason = &stopReason.String
	}
	if taskErr.Valid {
		t.Error = &taskErr.String
	}
	return &t, nil
}
