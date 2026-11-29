package fake_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
	"github.com/stretchr/testify/require"
)

// TestSessions_LifecycleAndOrdering covers the session registry contract:
// store-assigned IDs, per-agent listing ordered by latest activity, touch,
// title updates, and the not-found paths.
func TestSessions_LifecycleAndOrdering(t *testing.T) {
	ctx := context.Background()
	s := fake.New()

	first := &store.Session{AgentID: "agent-1", Title: "First"}
	require.NoError(t, s.Sessions().Create(ctx, first))
	require.NotEmpty(t, first.ID)
	require.False(t, first.CreatedAt.IsZero())
	require.Equal(t, first.CreatedAt, first.LastActivityAt, "activity defaults to creation time")

	second := &store.Session{AgentID: "agent-1"}
	require.NoError(t, s.Sessions().Create(ctx, second))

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
	require.Equal(t, other.ID, otherList[0].ID)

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

// TestSessions_ListAcrossAgents covers the all-sessions listing: one call
// returns every agent's sessions, most recent activity first, and the empty
// result is non-nil.
func TestSessions_ListAcrossAgents(t *testing.T) {
	ctx := context.Background()
	s := fake.New()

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

// TestSessions_UnarchiveAndMultiLive mirrors the sqlite adapter's unarchive
// and multi-live coverage against the fake (refine-roster-session-history
// section 7, the 2026-11-21 revision): several live rows per agent coexist,
// the unarchive clears a stamp without touching the agent's other live rows,
// and an absent row is the not-found sentinel.
func TestSessions_UnarchiveAndMultiLive(t *testing.T) {
	ctx := context.Background()
	s := fake.New()

	first := &store.Session{AgentID: "agent-1", Title: "First"}
	require.NoError(t, s.Sessions().Create(ctx, first))
	stamped := &store.Session{AgentID: "agent-1", Title: "Stamped"}
	require.NoError(t, s.Sessions().Create(ctx, stamped))
	require.NoError(t, s.Sessions().Archive(ctx, stamped.ID, time.Time{}))

	// A second live row mints freely beside the first — no unique index
	// refuses it.
	second := &store.Session{AgentID: "agent-1", Title: "Second"}
	require.NoError(t, s.Sessions().Create(ctx, second))
	rows, err := s.Sessions().ListByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Len(t, rows, 3)
	liveCount := 0
	for _, row := range rows {
		if row.ArchivedAt.IsZero() {
			liveCount++
		}
	}
	require.Equal(t, 2, liveCount, "both live rows coexist")

	// The live read resolves the most recently active live row.
	live, err := s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, second.ID, live.ID)

	// Unarchive clears a stamp and joins the live set without touching the
	// other live rows; an absent row is not-found and an already-live row
	// unarchives as a no-op.
	require.NoError(t, s.Sessions().Unarchive(ctx, stamped.ID))
	got, err := s.Sessions().ByID(ctx, stamped.ID)
	require.NoError(t, err)
	require.True(t, got.ArchivedAt.IsZero(), "the unarchived row reads back unstamped")
	rows, err = s.Sessions().ListByAgent(ctx, "agent-1")
	require.NoError(t, err)
	liveCount = 0
	for _, row := range rows {
		if row.ArchivedAt.IsZero() {
			liveCount++
		}
	}
	require.Equal(t, 3, liveCount, "the unarchive joined the live set without touching the others")
	require.ErrorIs(t, s.Sessions().Unarchive(ctx, "nope"), store.ErrNotFound)
	require.NoError(t, s.Sessions().Unarchive(ctx, stamped.ID), "an already-live row unarchives as a no-op")
}

// messagePayload builds a persisted message event's payload in the sessions
// layer's shape: {"text": ...}, omitted when empty.
func messagePayload(t *testing.T, text string) []byte {
	t.Helper()
	payload, err := json.Marshal(struct {
		Text string `json:"text,omitempty"`
	}{Text: text})
	require.NoError(t, err)
	return payload
}

// TestSessions_PreviewDerivedFromEventLog pins the fake's preview parity with
// the sqlite adapter (chat-session-previews design D2): the latest
// user_message/assistant_message text, whitespace-collapsed and cut at 200
// runes, is derived on every read and never stored — clearing the log clears
// the preview.
func TestSessions_PreviewDerivedFromEventLog(t *testing.T) {
	ctx := context.Background()
	s := fake.New()

	session := &store.Session{AgentID: "agent-1"}
	require.NoError(t, s.Sessions().Create(ctx, session))

	// An empty log reads an empty preview.
	got, err := s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.Empty(t, got.Preview)

	// The latest message wins regardless of author; whitespace collapses;
	// long text cuts at 200 runes with an ellipsis, rune-safely.
	long := strings.Repeat("héllo ", 60) // 360 runes, the é is two bytes
	require.NoError(t, s.SessionEvents().AppendEvents(ctx, session.ID, []store.SessionEvent{
		{EventID: "u1", TurnID: "turn-1", Kind: "user_message",
			Payload: messagePayload(t, "  line one\n\nline\ttwo  ")},
		{EventID: "a1", TurnID: "turn-1", Kind: "assistant_message",
			Payload: messagePayload(t, long)},
	}))
	expected := string([]rune(long)[:200]) + "…"
	got, err = s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.Len(t, []rune(got.Preview), 201, "exactly 200 runes plus the ellipsis")
	require.Equal(t, expected, got.Preview)
	live, err := s.Sessions().LiveByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, expected, live.Preview)
	list, err := s.Sessions().ListByAgent(ctx, "agent-1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, expected, list[0].Preview)
	all, err := s.Sessions().List(ctx)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, expected, all[0].Preview)

	// Derived, not stored: deleting the session's events clears the preview.
	require.NoError(t, s.SessionEvents().DeleteAll(ctx, session.ID))
	got, err = s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.Empty(t, got.Preview)
}
