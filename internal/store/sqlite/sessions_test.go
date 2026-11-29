package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/stretchr/testify/require"
)

// TestSessions_LifecycleAndOrdering mirrors the fake's session registry test
// against the real adapter: store-assigned IDs, per-agent listing ordered by
// latest activity, touch, title updates, and the not-found paths. Several
// live sessions per agent coexist (schema v27 dropped the v25 partial
// unique index); the live read resolves the most recently active one.
func TestSessions_LifecycleAndOrdering(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	first := &store.Session{AgentID: "agent-1", Title: "First"}
	require.NoError(t, s.Sessions().Create(ctx, first))
	require.NotEmpty(t, first.ID)
	require.False(t, first.CreatedAt.IsZero())
	require.Equal(t, first.CreatedAt, first.LastActivityAt, "activity defaults to creation time")
	require.True(t, first.ArchivedAt.IsZero(), "a fresh session is live")

	// Several live sessions per agent coexist (schema v27 dropped the v25
	// partial unique index): the second mint succeeds and both read back
	// live.
	second := &store.Session{AgentID: "agent-1"}
	require.NoError(t, s.Sessions().Create(ctx, second))
	live, err := s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, second.ID, live.ID, "the newest mint is the most recently active")

	// Archiving removes a row from the live read; archiving again is the
	// not-found sentinel (already archived). The live read falls to the
	// agent's other live row.
	require.NoError(t, s.Sessions().Archive(ctx, second.ID, time.Time{}))
	require.ErrorIs(t, s.Sessions().Archive(ctx, second.ID, time.Time{}), store.ErrNotFound)
	live, err = s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, first.ID, live.ID, "the remaining live row resolves")
	archived, err := s.Sessions().ByID(ctx, second.ID)
	require.NoError(t, err)
	require.False(t, archived.ArchivedAt.IsZero(), "the archived row reads back stamped")

	other := &store.Session{AgentID: "agent-2"}
	require.NoError(t, s.Sessions().Create(ctx, other))

	// Advance the first session's activity so it sorts ahead of the second.
	later := first.LastActivityAt.Add(2 * time.Minute)
	require.NoError(t, s.Sessions().Touch(ctx, first.ID, later))

	list, err := s.Sessions().ListByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, first.ID, list[0].ID, "most recent activity first")
	require.Equal(t, second.ID, list[1].ID)

	otherList, err := s.Sessions().ListByAgent(ctx, "agent-2")
	require.NoError(t, err)
	require.Len(t, otherList, 1)

	none, err := s.Sessions().ListByAgent(ctx, "agent-none")
	require.NoError(t, err)
	require.NotNil(t, none)
	require.Empty(t, none)

	require.NoError(t, s.Sessions().SetTitle(ctx, second.ID, "Second"))
	got, err := s.Sessions().ByID(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, "Second", got.Title)
	require.Equal(t, second.CreatedAt, got.CreatedAt)

	require.ErrorIs(t, s.Sessions().Touch(ctx, "nope", later), store.ErrNotFound)
	require.ErrorIs(t, s.Sessions().SetTitle(ctx, "nope", "x"), store.ErrNotFound)
	_, err = s.Sessions().ByID(ctx, "nope")
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestSessions_WithTxJoinsTransaction proves the new aggregate joins the
// ambient WithTx transaction: a rollback leaves no session rows behind.
func TestSessions_WithTxJoinsTransaction(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	sentinel := errors.New("boom")
	err := s.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Sessions().Create(ctx, &store.Session{AgentID: "a"}); err != nil {
			return err
		}
		return sentinel
	})
	require.ErrorIs(t, err, sentinel)

	list, err := s.Sessions().ListByAgent(ctx, "a")
	require.NoError(t, err)
	require.Empty(t, list, "rolled-back create must leave no rows")
}

// TestSessions_ListAcrossAgents covers the all-sessions listing: one query
// returns every agent's sessions, most recent activity first, and the empty
// result is non-nil.
func TestSessions_ListAcrossAgents(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	first := &store.Session{AgentID: "agent-1"}
	require.NoError(t, s.Sessions().Create(ctx, first))
	second := &store.Session{AgentID: "agent-2"}
	require.NoError(t, s.Sessions().Create(ctx, second))

	// Advance the second session's activity so it sorts ahead of the first.
	later := first.LastActivityAt.Add(2 * time.Minute)
	require.NoError(t, s.Sessions().Touch(ctx, second.ID, later))

	list, err := s.Sessions().List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, second.ID, list[0].ID, "most recent activity first")
	require.Equal(t, first.ID, list[1].ID)

	require.NoError(t, s.Sessions().Delete(ctx, first.ID))
	require.NoError(t, s.Sessions().Delete(ctx, second.ID))
	list, err = s.Sessions().List(ctx)
	require.NoError(t, err)
	require.NotNil(t, list)
	require.Empty(t, list)
}

// TestSessions_MigrateForwardFromV24 covers adopt-single-thread-per-agent
// task 1.1's upgrade path: a database at the previous schema version (v24)
// migrates to v25 on open — the backfill archives every session except each
// agent's most-recently-active one (nothing is deleted), and the partial
// unique index starts enforcing one live thread per agent.
func TestSessions_MigrateForwardFromV24(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/v24.db"

	// Build a database at schema v24: every embedded migration but 000025.
	var upToV24 []migration
	for _, m := range mustEmbeddedMigrations(t) {
		if m.Version <= 24 {
			upToV24 = append(upToV24, m)
		}
	}
	require.Len(t, upToV24, 24)

	st24, err := openWith(ctx, path, upToV24)
	require.NoError(t, err)
	for _, agentID := range []string{"agent-1", "agent-2"} {
		require.NoError(t, st24.Agents().Create(ctx, &store.Agent{Name: agentID, Slug: agentID}))
	}
	// agent-1 carries several pre-existing sessions; agent-2 exactly one.
	// Older sessions are stamped with older activity so the survivor is
	// deterministic; the newest one is created last with equal activity on
	// the first two, pinning the created_at/id tie-break.
	oldest := &store.Session{AgentID: "agent-1"}
	require.NoError(t, st24.Sessions().Create(ctx, oldest))
	require.NoError(t, st24.Sessions().Touch(ctx, oldest.ID, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
	mid := &store.Session{AgentID: "agent-1"}
	require.NoError(t, st24.Sessions().Create(ctx, mid))
	require.NoError(t, st24.Sessions().Touch(ctx, mid.ID, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)))
	newest := &store.Session{AgentID: "agent-1"}
	require.NoError(t, st24.Sessions().Create(ctx, newest))
	require.NoError(t, st24.Sessions().Touch(ctx, newest.ID, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)))
	solo := &store.Session{AgentID: "agent-2"}
	require.NoError(t, st24.Sessions().Create(ctx, solo))
	require.NoError(t, st24.Close())

	// Opening with the full embedded list applies 000025 and keeps the data.
	st, err := Open(ctx, path)
	require.NoError(t, err, "a v24 database must migrate on open")
	t.Cleanup(func() { _ = st.Close() })

	db := openRaw(t, path)
	var version int
	require.NoError(t, db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version))
	require.Equal(t, 27, version, "the embedded migrations through 000027 must be recorded as applied")

	// Nothing was deleted: all four rows survive the upgrade.
	require.Equal(t, 4, countRows(t, db, "sessions"), "the migration must not delete rows")

	// The backfill keeps exactly the per-agent survivor live: agent-1's
	// newest and agent-2's only session. The others read back archived.
	kept, err := st.Sessions().ByID(ctx, newest.ID)
	require.NoError(t, err)
	require.True(t, kept.ArchivedAt.IsZero(), "the most-recently-active session stays live")
	keptSolo, err := st.Sessions().ByID(ctx, solo.ID)
	require.NoError(t, err)
	require.True(t, keptSolo.ArchivedAt.IsZero(), "a sole session stays live")
	for _, archivedID := range []string{oldest.ID, mid.ID} {
		row, err := st.Sessions().ByID(ctx, archivedID)
		require.NoError(t, err)
		require.False(t, row.ArchivedAt.IsZero(), "a non-latest session must be archived")
	}

	// The live read resolves the survivor, not an archived row.
	live, err := st.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, newest.ID, live.ID)

	// The v27 revision dropped the v25 partial unique index: a second live
	// session for the agent mints freely from here (refine-roster-session-
	// history "Live threads"), and the legacy archived rows stay stamped.
	require.NoError(t, st.Sessions().Create(ctx, &store.Session{AgentID: "agent-1"}),
		"several live sessions per agent are allowed since v27")
	stamped, err := st.Sessions().ByID(ctx, oldest.ID)
	require.NoError(t, err)
	require.False(t, stamped.ArchivedAt.IsZero(), "the backfill's archive stamps stay intact")
}

// TestSessions_Unarchive covers refine-roster-session-history task 2.1's
// unarchive primitive: the stamp clears and the session is live again, an
// absent row is the not-found sentinel, and an already-live row is a no-op
// success (the resume manager validates archived-first).
func TestSessions_Unarchive(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	session := &store.Session{AgentID: "agent-1"}
	require.NoError(t, s.Sessions().Create(ctx, session))
	require.NoError(t, s.Sessions().Archive(ctx, session.ID, time.Time{}))

	// The stamp clears: the row is live again, alongside any other live
	// rows the agent holds (schema v27 allows several — the unarchive never
	// touches them).
	require.NoError(t, s.Sessions().Unarchive(ctx, session.ID))
	got, err := s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.True(t, got.ArchivedAt.IsZero(), "the unarchived row reads back unstamped")
	require.NoError(t, s.Sessions().Create(ctx, &store.Session{AgentID: "agent-1"}),
		"a second live mint succeeds alongside the unarchived row")

	// Absent is not-found; already-live is the documented no-op.
	require.ErrorIs(t, s.Sessions().Unarchive(ctx, "nope"), store.ErrNotFound)
	require.NoError(t, s.Sessions().Unarchive(ctx, session.ID), "an already-live row unarchives as a no-op")
	got, err = s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.True(t, got.ArchivedAt.IsZero())
}

// TestSessions_MultipleLiveRows covers refine-roster-session-history
// section 7 (the 2026-11-21 revision): several live rows per agent coexist
// — the v25 partial unique index is gone (migration 000027) — and
// LiveByAgent resolves the most recently ACTIVE one, archived rows never
// participating.
func TestSessions_MultipleLiveRows(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	first := &store.Session{AgentID: "agent-1", Title: "First"}
	require.NoError(t, s.Sessions().Create(ctx, first))
	second := &store.Session{AgentID: "agent-1", Title: "Second"}
	require.NoError(t, s.Sessions().Create(ctx, second))
	archived := &store.Session{AgentID: "agent-1", Title: "Archived"}
	require.NoError(t, s.Sessions().Create(ctx, archived))
	require.NoError(t, s.Sessions().Archive(ctx, archived.ID, time.Time{}))

	// Both live rows stand; the archived row is stamped.
	rows, err := s.Sessions().ListByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Len(t, rows, 3)
	liveCount := 0
	for _, row := range rows {
		if row.ArchivedAt.IsZero() {
			liveCount++
		}
	}
	require.Equal(t, 2, liveCount, "both live rows coexist — no unique index refuses the second")

	// The live read resolves the most recently active live row: second was
	// created after first, so it outranks; the archived row never wins even
	// when re-touched forward.
	live, err := s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, second.ID, live.ID)
	require.NoError(t, s.Sessions().Touch(ctx, archived.ID, first.LastActivityAt.Add(time.Hour)))
	live, err = s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, second.ID, live.ID, "an archived row never resolves as the live thread")

	// Advancing the older live row's activity re-ranks it as the inbound
	// target.
	require.NoError(t, s.Sessions().Touch(ctx, first.ID, second.LastActivityAt.Add(time.Hour)))
	live, err = s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, first.ID, live.ID, "the most recently active live row is the ambient-inbound target")

	// Unarchiving one row leaves the other live row untouched — several live
	// rows after the fact are exactly the resume shape.
	require.NoError(t, s.Sessions().Unarchive(ctx, archived.ID))
	rows, err = s.Sessions().ListByAgent(ctx, "agent-1")
	require.NoError(t, err)
	liveCount = 0
	for _, row := range rows {
		if row.ArchivedAt.IsZero() {
			liveCount++
		}
	}
	require.Equal(t, 3, liveCount, "the unarchive joined the live set without touching the others")
}

// appendMessageEvent appends one persisted message event (user_message or
// assistant_message) carrying text to the session's log. The payload mirrors
// the sessions layer's persisted shape: {"text": ...}, omitted when empty.
func appendMessageEvent(t *testing.T, ctx context.Context, s *Store, sessionID, eventID, kind, text string) {
	t.Helper()
	payload, err := json.Marshal(struct {
		Text string `json:"text,omitempty"`
	}{Text: text})
	require.NoError(t, err)
	require.NoError(t, s.SessionEvents().AppendEvents(ctx, sessionID, []store.SessionEvent{{
		EventID: eventID,
		TurnID:  "turn-1",
		Kind:    kind,
		Payload: payload,
	}}))
}

// TestSessions_PreviewDerivedFromEventLog covers chat-session-previews: the
// preview is derived from the event log at read time on every session read —
// the latest user_message/assistant_message text wins, whitespace runs and
// newlines collapse, long text cuts at 200 runes rune-safely, sessions
// without message events read empty, and deleting the log clears the
// preview again (it is never stored).
func TestSessions_PreviewDerivedFromEventLog(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	// (d) No events yet — the preview reads empty on every read path.
	session := &store.Session{AgentID: "agent-1"}
	require.NoError(t, s.Sessions().Create(ctx, session))
	fresh, err := s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.Empty(t, fresh.Preview, "a session with an empty log reads an empty preview")

	// (a) Latest message wins regardless of author: the assistant reply
	// after the user message is the preview, on every read path.
	appendMessageEvent(t, ctx, s, session.ID, "u1", "user_message", "what is the plan?")
	appendMessageEvent(t, ctx, s, session.ID, "a1", "assistant_message", "here is the plan")
	byID, err := s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.Equal(t, "here is the plan", byID.Preview, "latest message wins")
	live, err := s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, "here is the plan", live.Preview)
	list, err := s.Sessions().ListByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "here is the plan", list[0].Preview)
	all, err := s.Sessions().List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, "here is the plan", all[0].Preview)

	// (b) Whitespace runs and newlines collapse to single spaces; the edges
	// trim.
	messy := &store.Session{AgentID: "agent-2"}
	require.NoError(t, s.Sessions().Create(ctx, messy))
	appendMessageEvent(t, ctx, s, messy.ID, "u1", "user_message", "  line one\n\n \n line\ttwo  \n")
	got, err := s.Sessions().ByID(ctx, messy.ID)
	require.NoError(t, err)
	require.Equal(t, "line one line two", got.Preview, "whitespace collapses and trims")

	// (c) Long text cuts at exactly 200 runes with an ellipsis — with
	// multi-byte runes, so a byte-level cut would corrupt the text.
	long := &store.Session{AgentID: "agent-3"}
	require.NoError(t, s.Sessions().Create(ctx, long))
	longText := strings.Repeat("héllo ", 60) // 360 runes, the é is two bytes
	appendMessageEvent(t, ctx, s, long.ID, "u1", "user_message", longText)
	got, err = s.Sessions().ByID(ctx, long.ID)
	require.NoError(t, err)
	require.Equal(t, string([]rune(longText)[:200])+"…", got.Preview,
		"the preview is the first 200 runes plus an ellipsis")
	require.Len(t, []rune(got.Preview), 201, "exactly 200 runes plus the ellipsis")

	// Non-message kinds never surface (design D4), and a message with empty
	// text is skipped in favor of the older message.
	skipped := &store.Session{AgentID: "agent-4"}
	require.NoError(t, s.Sessions().Create(ctx, skipped))
	require.NoError(t, s.SessionEvents().AppendEvents(ctx, skipped.ID, []store.SessionEvent{{
		EventID: "t1", TurnID: "turn-1", Kind: "tool_activity",
		Payload: []byte(`{"tool":{"result":"terminal output"}}`),
	}}))
	appendMessageEvent(t, ctx, s, skipped.ID, "u1", "user_message", "real question")
	appendMessageEvent(t, ctx, s, skipped.ID, "a1", "assistant_message", "")
	got, err = s.Sessions().ByID(ctx, skipped.ID)
	require.NoError(t, err)
	require.Equal(t, "real question", got.Preview,
		"tool activity and empty-text messages never surface; the older message wins")

	// (e) The preview is derived, not stored: deleting the log clears it.
	require.NoError(t, s.SessionEvents().DeleteAll(ctx, session.ID))
	got, err = s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.Empty(t, got.Preview, "deleting the session's events clears the preview")
}
