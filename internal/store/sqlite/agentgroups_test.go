package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/stretchr/testify/require"
)

// newGroupFixture creates an agent (the FK target for lead/owner columns)
// and a group led by it.
func newGroupFixture(t *testing.T, ctx context.Context, s *Store, name string) (*store.Agent, *store.AgentGroup) {
	t.Helper()
	agent := &store.Agent{Name: name + "-agent"}
	require.NoError(t, s.Agents().Create(ctx, agent))
	g := &store.AgentGroup{Name: name, Title: name + " title", Instructions: "be helpful"}
	require.NoError(t, s.Groups().CreateGroup(ctx, g))
	return agent, g
}

// strPtr is a nullable-string literal for test seeds.
func strPtr(s string) *string { return &s }

// TestAgentGroups_GroupCRUD round-trips the group aggregate: create assigns
// ID and stamps, update rewrites keeping CreatedAt, list orders by creation,
// delete cascades the member rows.
func TestAgentGroups_GroupCRUD(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	t.Run("create assigns id and stamps", func(t *testing.T) {
		g := &store.AgentGroup{Name: "crew"}
		require.NoError(t, s.Groups().CreateGroup(ctx, g))
		require.NotEmpty(t, g.ID)
		require.False(t, g.CreatedAt.IsZero())
		require.False(t, g.UpdatedAt.IsZero())
		require.Nil(t, g.LeadAgentID, "a fresh group has no lead")
	})

	t.Run("round-trip and update keep created_at", func(t *testing.T) {
		agent, g := newGroupFixture(t, ctx, s, "atlas-crew")

		got, err := s.Groups().GroupByID(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, "atlas-crew", got.Name)
		require.Equal(t, "atlas-crew title", got.Title)
		require.Equal(t, "be helpful", got.Instructions)

		got.Title = "renamed"
		got.Archived = true
		got.LeadAgentID = strPtr(agent.ID)
		got.Revision = 3
		require.NoError(t, s.Groups().UpdateGroup(ctx, got))

		again, err := s.Groups().GroupByID(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, "renamed", again.Title)
		require.True(t, again.Archived)
		require.NotNil(t, again.LeadAgentID)
		require.Equal(t, agent.ID, *again.LeadAgentID)
		require.EqualValues(t, 3, again.Revision)
		require.True(t, again.CreatedAt.Equal(g.CreatedAt), "update must keep CreatedAt")
	})

	t.Run("update absent row is ErrNotFound", func(t *testing.T) {
		err := s.Groups().UpdateGroup(ctx, &store.AgentGroup{ID: "missing"})
		require.ErrorIs(t, err, store.ErrNotFound)
	})

	t.Run("list orders by creation", func(t *testing.T) {
		groups, err := s.Groups().ListGroups(ctx)
		require.NoError(t, err)
		require.GreaterOrEqual(t, len(groups), 2)
		for i := 1; i < len(groups); i++ {
			require.False(t, groups[i].CreatedAt.Before(groups[i-1].CreatedAt))
		}
	})

	t.Run("delete cascades members", func(t *testing.T) {
		_, g := newGroupFixture(t, ctx, s, "doomed-crew")
		require.NoError(t, s.Groups().AddMember(ctx, store.AgentGroupMember{GroupID: g.ID, AgentID: "a1"}))
		require.NoError(t, s.Groups().AppendMessage(ctx, &store.AgentGroupMessage{
			GroupID: g.ID, MessageID: "m1", Kind: store.GroupMessageKindMessage,
			AuthorKind: store.GroupAuthorKindUser,
		}))

		require.NoError(t, s.Groups().DeleteGroup(ctx, g.ID))
		_, err := s.Groups().GroupByID(ctx, g.ID)
		require.ErrorIs(t, err, store.ErrNotFound)
		members, err := s.Groups().ListMembers(ctx, g.ID)
		require.NoError(t, err)
		require.Empty(t, members)
		msgs, err := s.Groups().ListMessages(ctx, g.ID, 0, 10)
		require.NoError(t, err)
		require.Empty(t, msgs)
	})

	t.Run("delete absent row is ErrNotFound", func(t *testing.T) {
		require.ErrorIs(t, s.Groups().DeleteGroup(ctx, "missing"), store.ErrNotFound)
	})
}

// TestAgentGroups_Members covers the roster: duplicate add is ErrDuplicate
// (PK group_id, agent_id), remove is ErrNotFound when absent, list orders
// by added time.
func TestAgentGroups_Members(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, g := newGroupFixture(t, ctx, s, "roster-crew")

	require.NoError(t, s.Groups().AddMember(ctx, store.AgentGroupMember{GroupID: g.ID, AgentID: "a2"}))
	require.NoError(t, s.Groups().AddMember(ctx, store.AgentGroupMember{GroupID: g.ID, AgentID: "a1"}))
	require.ErrorIs(t, s.Groups().AddMember(ctx, store.AgentGroupMember{GroupID: g.ID, AgentID: "a2"}), store.ErrDuplicate,
		"PK(group_id, agent_id) must reject a duplicate member add")

	members, err := s.Groups().ListMembers(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, members, 2)
	require.Equal(t, "a2", members[0].AgentID, "first added comes first")
	require.Equal(t, "a1", members[1].AgentID)
	require.False(t, members[0].AddedAt.IsZero())

	require.NoError(t, s.Groups().RemoveMember(ctx, g.ID, "a2"))
	members, err = s.Groups().ListMembers(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	require.Equal(t, "a1", members[0].AgentID)

	require.ErrorIs(t, s.Groups().RemoveMember(ctx, g.ID, "a2"), store.ErrNotFound)
}

// TestAgentGroups_Messages covers the transcript: per-group gapless seq
// allocation independent across groups, the UNIQUE(group_id, message_id)
// dedupe, in-place rewrite keeping seq, paging windows, and LastSeq.
func TestAgentGroups_Messages(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, g1 := newGroupFixture(t, ctx, s, "chat-crew")
	_, g2 := newGroupFixture(t, ctx, s, "other-crew")

	appendMsg := func(groupID, messageID string) *store.AgentGroupMessage {
		t.Helper()
		m := &store.AgentGroupMessage{
			GroupID: groupID, MessageID: messageID,
			Kind: store.GroupMessageKindMessage, AuthorKind: store.GroupAuthorKindUser,
			Payload: `{"text":"hi"}`,
		}
		require.NoError(t, s.Groups().AppendMessage(ctx, m))
		return m
	}

	t.Run("per-group seq allocation is gapless and group-scoped", func(t *testing.T) {
		m1 := appendMsg(g1.ID, "u1")
		m2 := appendMsg(g1.ID, "u2")
		other := appendMsg(g2.ID, "u1")
		require.EqualValues(t, 1, m1.Seq)
		require.EqualValues(t, 2, m2.Seq)
		require.EqualValues(t, 1, other.Seq, "each group's seq starts at 1")

		seq, err := s.Groups().LastSeq(ctx, g1.ID)
		require.NoError(t, err)
		require.EqualValues(t, 2, seq)
		emptySeq, err := s.Groups().LastSeq(ctx, "no-such-group")
		require.NoError(t, err)
		require.EqualValues(t, 0, emptySeq, "an unknown group has no messages")
	})

	t.Run("duplicate message id is ErrDuplicate", func(t *testing.T) {
		err := s.Groups().AppendMessage(ctx, &store.AgentGroupMessage{
			GroupID: g1.ID, MessageID: "u1",
			Kind: store.GroupMessageKindMessage, AuthorKind: store.GroupAuthorKindUser,
		})
		require.ErrorIs(t, err, store.ErrDuplicate, "UNIQUE(group_id, message_id) must reject a re-append")
	})

	t.Run("update message rewrites in place keeping seq", func(t *testing.T) {
		m := appendMsg(g1.ID, "u3")
		m.Kind = store.GroupMessageKindResult
		m.Payload = `{"text":"redone"}`
		require.NoError(t, s.Groups().UpdateMessage(ctx, m))
		require.EqualValues(t, 3, m.Seq, "regenerate keeps the original seq")

		got, err := s.Groups().ListMessages(ctx, g1.ID, 0, 10)
		require.NoError(t, err)
		require.Len(t, got, 3)
		require.Equal(t, "u3", got[2].MessageID)
		require.Equal(t, store.GroupMessageKindResult, got[2].Kind)
		require.Equal(t, `{"text":"redone"}`, got[2].Payload)
	})

	t.Run("update absent message is ErrNotFound", func(t *testing.T) {
		err := s.Groups().UpdateMessage(ctx, &store.AgentGroupMessage{
			GroupID: g1.ID, MessageID: "missing",
			Kind: store.GroupMessageKindMessage, AuthorKind: store.GroupAuthorKindUser,
		})
		require.ErrorIs(t, err, store.ErrNotFound)
	})

	t.Run("paging windows replay in ascending order", func(t *testing.T) {
		// g1 currently holds seq 1..3 (u1, u2, u3). Append two more.
		appendMsg(g1.ID, "u4")
		appendMsg(g1.ID, "u5")

		page, err := s.Groups().ListMessages(ctx, g1.ID, 0, 3)
		require.NoError(t, err)
		require.Len(t, page, 3)
		require.Equal(t, []string{"u3", "u4", "u5"}, []string{page[0].MessageID, page[1].MessageID, page[2].MessageID},
			"beforeSeq=0 takes the newest window, replayed ascending")

		page, err = s.Groups().ListMessages(ctx, g1.ID, 3, 3)
		require.NoError(t, err)
		require.Len(t, page, 2)
		require.Equal(t, []string{"u1", "u2"}, []string{page[0].MessageID, page[1].MessageID},
			"seq strictly below the bound")
	})

	t.Run("invalid message kind violates the CHECK", func(t *testing.T) {
		err := s.Groups().AppendMessage(ctx, &store.AgentGroupMessage{
			GroupID: g1.ID, MessageID: "bad-kind", Kind: "shout",
			AuthorKind: store.GroupAuthorKindUser,
		})
		require.Error(t, err)
	})
}

// TestAgentGroups_Cursors covers the acceptance-cursor upsert: absent pairs
// insert, present pairs rewrite in place.
func TestAgentGroups_Cursors(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, g := newGroupFixture(t, ctx, s, "cursor-crew")

	_, err := s.Groups().GetCursor(ctx, g.ID, "a1")
	require.ErrorIs(t, err, store.ErrNotFound, "a member without a cursor reads as absent")

	require.NoError(t, s.Groups().SetCursor(ctx, store.AgentGroupContext{
		GroupID: g.ID, AgentID: "a1", SessionID: "sess-1", ThroughSeq: 5, SummaryVersion: 1,
	}))
	got, err := s.Groups().GetCursor(ctx, g.ID, "a1")
	require.NoError(t, err)
	require.Equal(t, "sess-1", got.SessionID)
	require.EqualValues(t, 5, got.ThroughSeq)
	require.EqualValues(t, 1, got.SummaryVersion)

	require.NoError(t, s.Groups().SetCursor(ctx, store.AgentGroupContext{
		GroupID: g.ID, AgentID: "a1", SessionID: "sess-1", ThroughSeq: 9, SummaryVersion: 2,
	}))
	got, err = s.Groups().GetCursor(ctx, g.ID, "a1")
	require.NoError(t, err)
	require.EqualValues(t, 9, got.ThroughSeq, "the upsert rewrites in place")
	require.EqualValues(t, 2, got.SummaryVersion)
}

// TestAgentGroups_Tasks covers the task system: create/update round-trip,
// the 7-state CHECK, the open-state worklist, and not-found paths.
func TestAgentGroups_Tasks(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	agent, g := newGroupFixture(t, ctx, s, "task-crew")

	t.Run("create and update round-trip", func(t *testing.T) {
		task := &store.AgentGroupTask{
			GroupID: g.ID, RootTaskID: g.ID,
			RequestMessageID: "m1", Instruction: "scout the docs",
			ExpectedResult: "a summary", State: store.GroupTaskStateQueued,
		}
		require.NoError(t, s.Groups().CreateTask(ctx, task))
		require.NotEmpty(t, task.TaskID)

		task.State = store.GroupTaskStateRunning
		task.OwnerAgentID = strPtr(agent.ID)
		task.Revision = 2
		task.AssignmentCount = 1
		require.NoError(t, s.Groups().UpdateTask(ctx, task))

		got, err := s.Groups().TaskByID(ctx, task.TaskID)
		require.NoError(t, err)
		require.Equal(t, g.ID, got.GroupID)
		require.Equal(t, store.GroupTaskStateRunning, got.State)
		require.NotNil(t, got.OwnerAgentID)
		require.Equal(t, agent.ID, *got.OwnerAgentID)
		require.EqualValues(t, 2, got.Revision)
		require.Equal(t, 1, got.AssignmentCount)
		require.Equal(t, "scout the docs", got.Instruction)
	})

	t.Run("invalid state violates the CHECK", func(t *testing.T) {
		err := s.Groups().CreateTask(ctx, &store.AgentGroupTask{
			GroupID: g.ID, RootTaskID: g.ID, State: "teleported",
		})
		require.Error(t, err, "the 7-state CHECK must reject an invalid state")
	})

	t.Run("nullable stop reason round-trips", func(t *testing.T) {
		task := &store.AgentGroupTask{
			GroupID: g.ID, RootTaskID: g.ID, State: store.GroupTaskStatePaused,
			StopReason: strPtr("user stopped it"), Error: strPtr(""),
		}
		require.NoError(t, s.Groups().CreateTask(ctx, task))

		got, err := s.Groups().TaskByID(ctx, task.TaskID)
		require.NoError(t, err)
		require.NotNil(t, got.StopReason)
		require.Equal(t, "user stopped it", *got.StopReason)
	})

	t.Run("list open tasks spans groups and states", func(t *testing.T) {
		require.NoError(t, s.Groups().CreateTask(ctx, &store.AgentGroupTask{
			GroupID: g.ID, RootTaskID: g.ID, State: store.GroupTaskStateWaiting,
		}))
		require.NoError(t, s.Groups().CreateTask(ctx, &store.AgentGroupTask{
			GroupID: g.ID, RootTaskID: g.ID, State: store.GroupTaskStateCompleted,
		}))

		tasks, err := s.Groups().ListTasksByGroup(ctx, g.ID)
		require.NoError(t, err)
		// The running, paused, and completed tasks created by the earlier
		// subtests plus the waiting one created above.
		require.Len(t, tasks, 4)

		open, err := s.Groups().ListOpenTasks(ctx)
		require.NoError(t, err)
		states := make([]string, 0, len(open))
		for _, task := range open {
			states = append(states, task.State)
		}
		require.Contains(t, states, store.GroupTaskStateRunning)
		require.Contains(t, states, store.GroupTaskStateWaiting)
		require.NotContains(t, states, store.GroupTaskStateCompleted)
	})

	t.Run("absent rows are ErrNotFound", func(t *testing.T) {
		_, err := s.Groups().TaskByID(ctx, "missing")
		require.ErrorIs(t, err, store.ErrNotFound)
		err = s.Groups().UpdateTask(ctx, &store.AgentGroupTask{TaskID: "missing", State: store.GroupTaskStateQueued})
		require.ErrorIs(t, err, store.ErrNotFound)
	})
}

// TestAgentGroups_Summaries covers the versioned summary upsert. Since
// schema v26 (add-group-threads design D5) the summary is the live
// thread's: reads and writes resolve the group's live thread, so a group
// without one reads summary-less and a save needs the thread first.
func TestAgentGroups_Summaries(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, g := newGroupFixture(t, ctx, s, "summary-crew")

	_, err := s.Groups().GetSummary(ctx, g.ID)
	require.ErrorIs(t, err, store.ErrNotFound, "no summary exists before the first save")
	require.ErrorIs(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
		GroupID: g.ID, Version: 1, ThroughSeq: 4, Text: "early chatter",
	}), store.ErrNotFound, "a summary cannot land on a group without a live thread")

	live := &store.AgentGroupThread{GroupID: g.ID}
	require.NoError(t, s.Groups().InsertThread(ctx, live))

	require.NoError(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
		GroupID: g.ID, Version: 1, ThroughSeq: 4, Text: "early chatter",
	}))
	got, err := s.Groups().GetSummary(ctx, g.ID)
	require.NoError(t, err)
	require.EqualValues(t, 1, got.Version)
	require.EqualValues(t, 4, got.ThroughSeq)
	require.Equal(t, "early chatter", got.Text)
	require.Equal(t, live.ID, got.ThreadID, "the summary keys to the live thread")
	require.Equal(t, g.ID, got.GroupID)

	require.NoError(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
		GroupID: g.ID, Version: 2, ThroughSeq: 12, Text: "the whole story",
	}))
	got, err = s.Groups().GetSummary(ctx, g.ID)
	require.NoError(t, err)
	require.EqualValues(t, 2, got.Version, "the upsert rewrites version in place")
	require.EqualValues(t, 12, got.ThroughSeq)
	require.Equal(t, "the whole story", got.Text)
}

// appendThreadMessage appends one transcript row stamped to the given
// thread, letting the caller pin the message id.
func appendThreadMessage(t *testing.T, ctx context.Context, s *Store, threadID, messageID, authorKind, payload string) *store.AgentGroupMessage {
	t.Helper()
	group, err := s.Groups().ThreadByID(ctx, threadID)
	require.NoError(t, err)
	m := &store.AgentGroupMessage{
		GroupID: group.GroupID, MessageID: messageID, ThreadID: threadID,
		Kind: store.GroupMessageKindMessage, AuthorKind: authorKind, Payload: payload,
	}
	require.NoError(t, s.Groups().AppendMessage(ctx, m))
	return m
}

// TestAgentGroups_Threads covers the thread registry (add-group-threads
// design D1/D2/D9): store-assigned ids and stamps, the one-live-thread
// invariant (a lost live mint is ErrDuplicate via the partial unique
// index), most-recent-first listing with archived inclusion, the untitled
// guard on TitleThread, per-thread message reads with no cross-thread
// leakage, and delete parity — an archived thread's messages go with it
// while the live thread is refused.
func TestAgentGroups_Threads(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, g := newGroupFixture(t, ctx, s, "thread-crew")
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	archiveStamp := older.Add(time.Hour)

	// A live thread (newer, so the listing order is deterministic) and an
	// archived one: the archived insert never conflicts with the partial
	// unique index.
	live := &store.AgentGroupThread{GroupID: g.ID, CreatedAt: archiveStamp}
	require.NoError(t, s.Groups().InsertThread(ctx, live))
	require.NotEmpty(t, live.ID)
	require.False(t, live.CreatedAt.IsZero(), "CreatedAt is stamped when empty")
	require.True(t, live.CreatedAt.Equal(archiveStamp), "a given CreatedAt is preserved")
	archived := &store.AgentGroupThread{GroupID: g.ID, CreatedAt: older, ArchivedAt: archiveStamp}
	require.NoError(t, s.Groups().InsertThread(ctx, archived))
	require.False(t, archived.CreatedAt.IsZero(), "a given CreatedAt survives the insert")

	// The one-live-thread invariant: minting a second live thread for the
	// group is the ErrDuplicate sentinel (schema v26's partial unique
	// index, the lost-mint race guard).
	require.ErrorIs(t, s.Groups().InsertThread(ctx, &store.AgentGroupThread{GroupID: g.ID}), store.ErrDuplicate)

	// Live and by-id reads round-trip the archived marker.
	gotLive, err := s.Groups().LiveThreadByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, live.ID, gotLive.ID)
	require.True(t, gotLive.ArchivedAt.IsZero())
	byID, err := s.Groups().ThreadByID(ctx, archived.ID)
	require.NoError(t, err)
	require.False(t, byID.ArchivedAt.IsZero(), "the archived row reads back stamped")
	require.True(t, byID.ArchivedAt.Equal(archiveStamp))
	_, err = s.Groups().ThreadByID(ctx, "nope")
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = s.Groups().LiveThreadByGroup(ctx, "no-such-group")
	require.ErrorIs(t, err, store.ErrNotFound, "a group without a live thread reads as absent")

	// Listing: archived included, most recent first (CreatedAt DESC, id
	// DESC); an unknown group's list is empty but not nil.
	threads, err := s.Groups().ThreadsByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 2)
	require.Equal(t, live.ID, threads[0].ID, "the live thread is the newest")
	require.Equal(t, archived.ID, threads[1].ID)
	empty, err := s.Groups().ThreadsByGroup(ctx, "no-such-group")
	require.NoError(t, err)
	require.NotNil(t, empty)
	require.Empty(t, empty)

	// Titling: absent is not-found; the first write lands; a later write is
	// the idempotent no-op that keeps the first title (design D9).
	require.ErrorIs(t, s.Groups().TitleThread(ctx, "nope", "x"), store.ErrNotFound)
	require.NoError(t, s.Groups().TitleThread(ctx, live.ID, "Find the map"))
	titled, err := s.Groups().ThreadByID(ctx, live.ID)
	require.NoError(t, err)
	require.Equal(t, "Find the map", titled.Title)
	require.NoError(t, s.Groups().TitleThread(ctx, live.ID, "a later message"),
		"an already-titled thread titles as a no-op")
	titled, err = s.Groups().ThreadByID(ctx, live.ID)
	require.NoError(t, err)
	require.Equal(t, "Find the map", titled.Title, "the first title wins")

	// Per-thread transcript reads: the live thread's rows and the archived
	// thread's rows never leak into each other, per-group Seq stays
	// monotonic across threads, and the windowing replays ascending. The
	// archived chapter held the group's first seq; the live thread's rows
	// continue it.
	old := appendThreadMessage(t, ctx, s, archived.ID, "u0", store.GroupAuthorKindUser, `{"text":"chapter zero"}`)
	m1 := appendThreadMessage(t, ctx, s, live.ID, "u1", store.GroupAuthorKindUser, `{"text":"first"}`)
	appendThreadMessage(t, ctx, s, live.ID, "u2", store.GroupAuthorKindAgent, `{"text":"second"}`)
	m3 := appendThreadMessage(t, ctx, s, live.ID, "u3", store.GroupAuthorKindUser, `{"text":"third"}`)
	require.EqualValues(t, 1, old.Seq, "the archived chapter held the first seq")
	require.EqualValues(t, 2, m1.Seq)
	require.EqualValues(t, 4, m3.Seq, "the per-group seq continues across threads")

	page, err := s.Groups().ListMessagesByThread(ctx, live.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, page, 3)
	require.Equal(t, []string{"u1", "u2", "u3"}, []string{page[0].MessageID, page[1].MessageID, page[2].MessageID})
	for _, m := range page {
		require.Equal(t, live.ID, m.ThreadID)
	}
	archivedPage, err := s.Groups().ListMessagesByThread(ctx, archived.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, archivedPage, 1, "no cross-thread leakage")
	require.Equal(t, "u0", archivedPage[0].MessageID)

	window, err := s.Groups().ListMessagesByThread(ctx, live.ID, 0, 2)
	require.NoError(t, err)
	require.Equal(t, []string{"u2", "u3"}, []string{window[0].MessageID, window[1].MessageID},
		"beforeSeq=0 takes the newest window, replayed ascending")
	window, err = s.Groups().ListMessagesByThread(ctx, live.ID, 4, 10)
	require.NoError(t, err)
	require.Equal(t, []string{"u1", "u2"}, []string{window[0].MessageID, window[1].MessageID},
		"seq strictly below the bound")
	unknown, err := s.Groups().ListMessagesByThread(ctx, "nope", 0, 10)
	require.NoError(t, err)
	require.NotNil(t, unknown)
	require.Empty(t, unknown, "an unknown thread reads as an empty window")

	// Delete: the live thread is refused with the named sentinel and
	// nothing changes; an archived thread deletes with its messages.
	require.ErrorIs(t, s.Groups().DeleteThread(ctx, live.ID), store.ErrLiveThread)
	require.ErrorIs(t, s.Groups().DeleteThread(ctx, "nope"), store.ErrNotFound)
	msgs, err := s.Groups().ListMessages(ctx, g.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, msgs, 4, "the refused delete left every message standing")

	require.NoError(t, s.Groups().DeleteThread(ctx, archived.ID))
	_, err = s.Groups().ThreadByID(ctx, archived.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	msgs, err = s.Groups().ListMessages(ctx, g.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, msgs, 3, "the archived thread's messages went with it")
	page, err = s.Groups().ListMessagesByThread(ctx, live.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, page, 3, "the live thread's messages are untouched")
}

// TestAgentGroups_StartThread covers the chapter boundary (add-group-threads
// design D5): the outgoing thread archives with its transcript and summary,
// an untitled successor mints live, the members' cursors re-baseline while
// their session rows and the cursor's session binding are untouched, an
// absent group is refused with nothing changed, and the swap repeats.
func TestAgentGroups_StartThread(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/start-thread.db"
	stAny, err := Open(ctx, path)
	require.NoError(t, err)
	s := stAny.(*Store)
	t.Cleanup(func() { _ = s.Close() })

	agent, g := newGroupFixture(t, ctx, s, "chapter-crew")
	outgoing := &store.AgentGroupThread{GroupID: g.ID}
	require.NoError(t, s.Groups().InsertThread(ctx, outgoing))
	for _, id := range []string{"u1", "u2"} {
		appendThreadMessage(t, ctx, s, outgoing.ID, id, store.GroupAuthorKindUser, `{"text":"hi"}`)
	}
	require.NoError(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
		GroupID: g.ID, Version: 2, ThroughSeq: 2, Text: "the whole story",
	}))

	// The member's cursor points at its own session row — the chapter
	// boundary must not touch either.
	session := &store.Session{AgentID: agent.ID}
	require.NoError(t, s.Sessions().Create(ctx, session))
	require.NoError(t, s.Groups().SetCursor(ctx, store.AgentGroupContext{
		GroupID: g.ID, AgentID: agent.ID, SessionID: session.ID, ThroughSeq: 7, SummaryVersion: 3,
	}))

	minted, err := s.Groups().StartThread(ctx, g.ID, &store.AgentGroupThread{GroupID: g.ID})
	require.NoError(t, err)
	require.NotEmpty(t, minted.ID)
	require.Empty(t, minted.Title, "the successor is untitled until its first user message")
	require.True(t, minted.ArchivedAt.IsZero())

	// The outgoing chapter: archived, transcript and summary retained.
	stamped, err := s.Groups().ThreadByID(ctx, outgoing.ID)
	require.NoError(t, err)
	require.False(t, stamped.ArchivedAt.IsZero(), "the outgoing thread reads back stamped")
	outgoingPage, err := s.Groups().ListMessagesByThread(ctx, outgoing.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, outgoingPage, 2, "the outgoing chapter keeps its transcript")
	db := openRaw(t, path)
	var summaries int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM agent_group_summaries WHERE thread_id = ?`, outgoing.ID).Scan(&summaries))
	require.Equal(t, 1, summaries, "the outgoing thread kept its summary")

	// The group's summary read follows the live thread: the new chapter is
	// summary-less (a fresh cold start, design D5).
	_, err = s.Groups().GetSummary(ctx, g.ID)
	require.ErrorIs(t, err, store.ErrNotFound)

	// Exactly one live thread remains.
	live, err := s.Groups().LiveThreadByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, minted.ID, live.ID)
	threads, err := s.Groups().ThreadsByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 2)
	liveCount := 0
	for _, th := range threads {
		if th.ArchivedAt.IsZero() {
			liveCount++
		}
	}
	require.Equal(t, 1, liveCount, "exactly one live thread remains after the start")

	// The cursor re-baselined; its session binding and the member's own
	// session row are untouched.
	cursor, err := s.Groups().GetCursor(ctx, g.ID, agent.ID)
	require.NoError(t, err)
	require.EqualValues(t, 0, cursor.ThroughSeq, "the read position re-baselined")
	require.EqualValues(t, 0, cursor.SummaryVersion, "the summary version re-baselined")
	require.Equal(t, session.ID, cursor.SessionID, "the cursor's session binding survives")
	kept, err := s.Sessions().ByID(ctx, session.ID)
	require.NoError(t, err)
	require.True(t, kept.ArchivedAt.IsZero(), "the member's session is untouched")

	// The boundary repeats: the successor archives, another chapter mints.
	second, err := s.Groups().StartThread(ctx, g.ID, nil)
	require.NoError(t, err)
	require.NotEmpty(t, second.ID)
	again, err := s.Groups().LiveThreadByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, second.ID, again.ID)
	prev, err := s.Groups().ThreadByID(ctx, minted.ID)
	require.NoError(t, err)
	require.False(t, prev.ArchivedAt.IsZero(), "the previous chapter archived")

	// An absent group is the not-found sentinel — and a refusal changes
	// nothing on a real group.
	_, err = s.Groups().StartThread(ctx, "nope", nil)
	require.ErrorIs(t, err, store.ErrNotFound)
	live, err = s.Groups().LiveThreadByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, second.ID, live.ID, "the refused start left the live thread standing")
}

// TestAgentGroups_StartThread_JoinsTransaction proves the chapter boundary
// is one transaction all the way out: a StartThread inside a caller's
// WithTx that fails after the start rolls the archive stamp, the mint, and
// the cursor re-baseline back, leaving the exact shape the start found.
func TestAgentGroups_StartThread_JoinsTransaction(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	_, g := newGroupFixture(t, ctx, s, "atomic-crew")
	outgoing := &store.AgentGroupThread{GroupID: g.ID}
	require.NoError(t, s.Groups().InsertThread(ctx, outgoing))
	require.NoError(t, s.Groups().SetCursor(ctx, store.AgentGroupContext{
		GroupID: g.ID, AgentID: "a1", SessionID: "sess-1", ThroughSeq: 5, SummaryVersion: 2,
	}))

	sentinel := errors.New("boom after the start")
	err := s.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.Groups().StartThread(ctx, g.ID, nil); err != nil {
			return err
		}
		return sentinel
	})
	require.ErrorIs(t, err, sentinel)

	// Everything rolled back: the outgoing thread is live again, no
	// successor exists, and the cursor kept its position.
	live, err := s.Groups().LiveThreadByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, outgoing.ID, live.ID, "the rolled-back start left the original live thread standing")
	threads, err := s.Groups().ThreadsByGroup(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 1, "the rolled-back mint left no successor behind")
	cursor, err := s.Groups().GetCursor(ctx, g.ID, "a1")
	require.NoError(t, err)
	require.EqualValues(t, 5, cursor.ThroughSeq, "the rolled-back re-baseline left the cursor alone")
	require.EqualValues(t, 2, cursor.SummaryVersion)
}

// seedV25Message inserts one pre-v26 transcript row with raw SQL — the
// v25 schema predates the thread_id column, and the current store's insert
// writes it, so the migration fixture seeds the way pre-upgrade rows
// actually got there.
func seedV25Message(t *testing.T, db *sql.DB, groupID, messageID string, seq int64, authorKind, payload, occurredAt string) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), `
INSERT INTO agent_group_messages (group_id, message_id, seq, kind, author_kind, author_agent_id, task_id, payload, occurred_at)
VALUES (?, ?, ?, ?, ?, NULL, NULL, ?, ?)`,
		groupID, messageID, seq, store.GroupMessageKindMessage, authorKind, payload, occurredAt)
	require.NoError(t, err)
}

// TestAgentGroups_MigrateForwardFromV25 covers add-group-threads task 1.1's
// upgrade path: a database at schema v25 holding groups with existing
// messages migrates to v26 — every group gains exactly one live genesis
// thread holding all of its messages with sequence and authorship
// preserved, titled from the first historical user message, summaries
// re-keyed to the minted threads, and nothing deleted.
func TestAgentGroups_MigrateForwardFromV25(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/v25.db"

	// Build a database at schema v25: every embedded migration but 000026.
	var upToV25 []migration
	for _, m := range mustEmbeddedMigrations(t) {
		if m.Version <= 25 {
			upToV25 = append(upToV25, m)
		}
	}
	require.Len(t, upToV25, 25)

	st25, err := openWith(ctx, path, upToV25)
	require.NoError(t, err)
	crewA := &store.AgentGroup{Name: "migrated-crew"}
	require.NoError(t, st25.Groups().CreateGroup(ctx, crewA))
	crewB := &store.AgentGroup{Name: "agent-only-crew"}
	require.NoError(t, st25.Groups().CreateGroup(ctx, crewB))
	crewC := &store.AgentGroup{Name: "long-title-crew"}
	require.NoError(t, st25.Groups().CreateGroup(ctx, crewC))
	crewD := &store.AgentGroup{Name: "quiet-crew"}
	require.NoError(t, st25.Groups().CreateGroup(ctx, crewD))
	quietCreated := crewD.CreatedAt
	require.NoError(t, st25.Close())

	// Pre-existing transcripts, seeded raw. crewA carries a coordinator
	// line, then the user message that titles the genesis thread (leading
	// line only), then an agent reply; crewB holds agent rows only — it
	// stays untitled; crewC's user text is 200 multi-byte runes — the
	// title cuts at 80 characters.
	db := openRaw(t, path)
	seedV25Message(t, db, crewA.ID, "c1", 1, store.GroupAuthorKindCoordinator, "", "2026-01-01T09:00:00Z")
	seedV25Message(t, db, crewA.ID, "u1", 2, store.GroupAuthorKindUser, `{"text":"Find the hidden\nmap pieces fast"}`, "2026-01-01T09:01:00Z")
	seedV25Message(t, db, crewA.ID, "a1", 3, store.GroupAuthorKindAgent, `{"text":"on it"}`, "2026-01-01T09:02:00Z")
	seedV25Message(t, db, crewB.ID, "a1", 1, store.GroupAuthorKindAgent, `{"text":"someone talk"}`, "2026-01-01T10:00:00Z")
	longText := strings.Repeat("é", 200)
	seedV25Message(t, db, crewC.ID, "u1", 1, store.GroupAuthorKindUser, `{"text":"`+longText+`"}`, "2026-01-01T11:00:00Z")
	// A pre-existing summary for crewA: the migration re-keys it onto the
	// group's genesis thread.
	_, err = db.ExecContext(ctx, `
INSERT INTO agent_group_summaries (group_id, version, through_seq, text)
VALUES (?, 3, 2, 'the old chapter so far')`, crewA.ID)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	// Opening with the full embedded list applies 000026 and keeps the
	// data.
	st, err := Open(ctx, path)
	require.NoError(t, err, "a v25 database must migrate on open")
	t.Cleanup(func() { _ = st.Close() })

	raw := openRaw(t, path)
	var version int
	require.NoError(t, raw.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version))
	require.Equal(t, 27, version, "the embedded migrations through 000027 must be recorded as applied")

	// Zero visible change at boot: no rows deleted, sequences intact.
	groups, err := st.Groups().ListGroups(ctx)
	require.NoError(t, err)
	require.Len(t, groups, 4)
	msgs, err := st.Groups().ListMessages(ctx, crewA.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, msgs, 3, "the migration must not delete messages")
	require.EqualValues(t, 1, msgs[0].Seq)
	require.EqualValues(t, 3, msgs[2].Seq, "the per-group sequences are preserved")
	require.Equal(t, store.GroupAuthorKindCoordinator, msgs[0].AuthorKind, "authorship is preserved")
	require.Equal(t, store.GroupAuthorKindUser, msgs[1].AuthorKind)
	require.Equal(t, "c1", msgs[0].MessageID)
	lastSeq, err := st.Groups().LastSeq(ctx, crewA.ID)
	require.NoError(t, err)
	require.EqualValues(t, 3, lastSeq)

	// Each group gains exactly one live genesis thread holding all of its
	// messages; the message rows carry the assignment.
	genesis := make(map[string]*store.AgentGroupThread, 3)
	for _, g := range groups {
		live, err := st.Groups().LiveThreadByGroup(ctx, g.ID)
		require.NoError(t, err, "the migration mints a live genesis thread per group")
		genesis[g.ID] = live
		threads, err := st.Groups().ThreadsByGroup(ctx, g.ID)
		require.NoError(t, err)
		require.Len(t, threads, 1, "exactly one thread was minted")
		page, err := st.Groups().ListMessagesByThread(ctx, live.ID, 0, 10)
		require.NoError(t, err)
		require.Len(t, page, len(msgsFor(t, ctx, st.Groups(), g.ID)), "the genesis thread holds all of the group's messages")
		for _, m := range page {
			require.Equal(t, live.ID, m.ThreadID, "every message is stamped to its group's genesis thread")
		}
	}

	// The genesis titles: crewA's from its first historical USER message's
	// leading line; crewB untitled (no user rows); crewC cut at 80
	// characters rune-safely.
	require.Equal(t, "Find the hidden", genesis[crewA.ID].Title)
	require.Empty(t, genesis[crewB.ID].Title, "a group without user messages stays untitled")
	require.Len(t, []rune(genesis[crewC.ID].Title), 80, "a long first message titles at the 80-character bound")
	require.Equal(t, strings.Repeat("é", 80), genesis[crewC.ID].Title)
	// The genesis thread's created_at is the chapter's start — the first
	// message's occurrence.
	first, err := time.Parse(time.RFC3339Nano, "2026-01-01T09:00:00Z")
	require.NoError(t, err)
	require.True(t, genesis[crewA.ID].CreatedAt.Equal(first), "the genesis created_at is the first message's occurrence")

	// The summary re-keyed to the genesis thread: still readable through
	// the group, keyed to the minted thread row.
	sum, err := st.Groups().GetSummary(ctx, crewA.ID)
	require.NoError(t, err)
	require.EqualValues(t, 3, sum.Version, "the summary kept its version")
	require.Equal(t, "the old chapter so far", sum.Text)
	require.Equal(t, genesis[crewA.ID].ID, sum.ThreadID, "the summary re-keyed to the genesis thread")
	_, err = st.Groups().GetSummary(ctx, crewB.ID)
	require.ErrorIs(t, err, store.ErrNotFound, "a group without a summary reads summary-less")

	// A message-less group still mints its untitled genesis thread, dated
	// from the group's own creation.
	quiet := genesis[crewD.ID]
	require.NotNil(t, quiet)
	require.Empty(t, quiet.Title, "a group without messages stays untitled")
	require.True(t, quiet.CreatedAt.Equal(quietCreated),
		"the genesis created_at falls back to the group's creation when no messages exist")
	page, err := st.Groups().ListMessagesByThread(ctx, quiet.ID, 0, 10)
	require.NoError(t, err)
	require.Empty(t, page, "the quiet group's genesis thread holds no messages")
}

// msgsFor counts a group's transcript through the store (the fixture's
// expected message count for the genesis-holds-all assertion).
func msgsFor(t *testing.T, ctx context.Context, groups store.AgentGroupStore, groupID string) []store.AgentGroupMessage {
	t.Helper()
	msgs, err := groups.ListMessages(ctx, groupID, 0, 100)
	require.NoError(t, err)
	return msgs
}
