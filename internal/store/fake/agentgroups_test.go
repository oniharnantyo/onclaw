package fake_test

import (
	"context"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
	"github.com/stretchr/testify/require"
)

// fakeGroupFixture creates an agent and a group led by it.
func fakeGroupFixture(t *testing.T, ctx context.Context, s *fake.Store, name string) (*store.Agent, *store.AgentGroup) {
	t.Helper()
	agent := &store.Agent{Name: name + "-agent"}
	require.NoError(t, s.Agents().Create(ctx, agent))
	g := &store.AgentGroup{Name: name, Title: name + " title", Instructions: "be helpful"}
	require.NoError(t, s.Groups().CreateGroup(ctx, g))
	return agent, g
}

// fakeStrPtr is a nullable-string literal for test seeds.
func fakeStrPtr(s string) *string { return &s }

// TestAgentGroups_Fake_CRUDAndConformance mirrors the sqlite adapter's
// agent-group lifecycle over the fake: group CRUD, roster uniqueness,
// per-group seq allocation with the message-id dedupe, cursor upsert, the
// revision-guarded task worklist, and the versioned summary.
func TestAgentGroups_Fake_CRUDAndConformance(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	t.Run("group CRUD and copy-on-read", func(t *testing.T) {
		agent, g := fakeGroupFixture(t, ctx, s, "atlas-crew")
		require.NotEmpty(t, g.ID)
		require.Nil(t, g.LeadAgentID, "a fresh group has no lead")

		got, err := s.Groups().GroupByID(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, "atlas-crew", got.Name)

		got.Title = "renamed"
		got.Archived = true
		got.LeadAgentID = fakeStrPtr(agent.ID)
		got.Revision = 3
		require.NoError(t, s.Groups().UpdateGroup(ctx, got))

		again, err := s.Groups().GroupByID(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, "renamed", again.Title)
		require.True(t, again.Archived)
		require.Equal(t, agent.ID, *again.LeadAgentID)
		require.True(t, again.CreatedAt.Equal(g.CreatedAt), "update must keep CreatedAt")

		// Mutating a returned group must not alias the fake's state.
		*again.LeadAgentID = "mutated"
		third, err := s.Groups().GroupByID(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, agent.ID, *third.LeadAgentID, "returned groups must be copies")

		require.ErrorIs(t, s.Groups().UpdateGroup(ctx, &store.AgentGroup{ID: "missing"}), store.ErrNotFound)
		require.ErrorIs(t, s.Groups().DeleteGroup(ctx, "missing"), store.ErrNotFound)
	})

	t.Run("members reject duplicates", func(t *testing.T) {
		_, g := fakeGroupFixture(t, ctx, s, "roster-crew")

		require.NoError(t, s.Groups().AddMember(ctx, store.AgentGroupMember{GroupID: g.ID, AgentID: "a2"}))
		require.NoError(t, s.Groups().AddMember(ctx, store.AgentGroupMember{GroupID: g.ID, AgentID: "a1"}))
		require.ErrorIs(t, s.Groups().AddMember(ctx, store.AgentGroupMember{GroupID: g.ID, AgentID: "a2"}), store.ErrDuplicate)

		members, err := s.Groups().ListMembers(ctx, g.ID)
		require.NoError(t, err)
		require.Len(t, members, 2)
		require.Equal(t, "a2", members[0].AgentID, "first added comes first")

		require.NoError(t, s.Groups().RemoveMember(ctx, g.ID, "a2"))
		require.ErrorIs(t, s.Groups().RemoveMember(ctx, g.ID, "a2"), store.ErrNotFound)
	})

	t.Run("messages: per-group seq, dedupe, rewrite, paging", func(t *testing.T) {
		_, g1 := fakeGroupFixture(t, ctx, s, "chat-crew")
		_, g2 := fakeGroupFixture(t, ctx, s, "other-crew")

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

		m1 := appendMsg(g1.ID, "u1")
		m2 := appendMsg(g1.ID, "u2")
		other := appendMsg(g2.ID, "u1")
		require.EqualValues(t, 1, m1.Seq)
		require.EqualValues(t, 2, m2.Seq)
		require.EqualValues(t, 1, other.Seq, "each group's seq starts at 1")

		seq, err := s.Groups().LastSeq(ctx, g1.ID)
		require.NoError(t, err)
		require.EqualValues(t, 2, seq)

		err = s.Groups().AppendMessage(ctx, &store.AgentGroupMessage{
			GroupID: g1.ID, MessageID: "u1",
			Kind: store.GroupMessageKindMessage, AuthorKind: store.GroupAuthorKindUser,
		})
		require.ErrorIs(t, err, store.ErrDuplicate, "UNIQUE(group_id, message_id) must reject a re-append")

		m2.Kind = store.GroupMessageKindResult
		m2.Payload = `{"text":"redone"}`
		taskID := "t-1"
		m2.TaskID = &taskID
		require.NoError(t, s.Groups().UpdateMessage(ctx, m2))
		require.EqualValues(t, 2, m2.Seq, "regenerate keeps the original seq")

		page, err := s.Groups().ListMessages(ctx, g1.ID, 0, 1)
		require.NoError(t, err)
		require.Len(t, page, 1)
		require.Equal(t, "u2", page[0].MessageID)
		require.Equal(t, `{"text":"redone"}`, page[0].Payload)

		// Mutating a returned message's task pointer must not alias the fake
		// (payload strings are immutable; pointer fields prove the copies).
		*page[0].TaskID = "X"
		fresh, err := s.Groups().ListMessages(ctx, g1.ID, 0, 1)
		require.NoError(t, err)
		require.Equal(t, `{"text":"redone"}`, fresh[0].Payload, "returned messages must be copies")
		require.Equal(t, "t-1", *fresh[0].TaskID, "returned messages must be copies")

		require.ErrorIs(t, s.Groups().UpdateMessage(ctx, &store.AgentGroupMessage{
			GroupID: g1.ID, MessageID: "missing",
			Kind: store.GroupMessageKindMessage, AuthorKind: store.GroupAuthorKindUser,
		}), store.ErrNotFound)
	})

	t.Run("cursors upsert", func(t *testing.T) {
		_, g := fakeGroupFixture(t, ctx, s, "cursor-crew")

		_, err := s.Groups().GetCursor(ctx, g.ID, "a1")
		require.ErrorIs(t, err, store.ErrNotFound)

		require.NoError(t, s.Groups().SetCursor(ctx, store.AgentGroupContext{
			GroupID: g.ID, AgentID: "a1", SessionID: "sess-1", ThroughSeq: 5, SummaryVersion: 1,
		}))
		require.NoError(t, s.Groups().SetCursor(ctx, store.AgentGroupContext{
			GroupID: g.ID, AgentID: "a1", SessionID: "sess-1", ThroughSeq: 9, SummaryVersion: 2,
		}))
		got, err := s.Groups().GetCursor(ctx, g.ID, "a1")
		require.NoError(t, err)
		require.EqualValues(t, 9, got.ThroughSeq, "the upsert rewrites in place")
		require.EqualValues(t, 2, got.SummaryVersion)
	})

	t.Run("tasks: round-trip, open worklist, not-found", func(t *testing.T) {
		agent, g := fakeGroupFixture(t, ctx, s, "task-crew")

		task := &store.AgentGroupTask{
			GroupID: g.ID, RootTaskID: g.ID, RequestMessageID: "m1",
			Instruction: "scout the docs", ExpectedResult: "a summary",
			State: store.GroupTaskStateQueued,
		}
		require.NoError(t, s.Groups().CreateTask(ctx, task))
		require.NotEmpty(t, task.TaskID)

		task.State = store.GroupTaskStateRunning
		task.OwnerAgentID = fakeStrPtr(agent.ID)
		task.Revision = 2
		task.AssignmentCount = 1
		require.NoError(t, s.Groups().UpdateTask(ctx, task))

		got, err := s.Groups().TaskByID(ctx, task.TaskID)
		require.NoError(t, err)
		require.Equal(t, store.GroupTaskStateRunning, got.State)
		require.Equal(t, agent.ID, *got.OwnerAgentID)
		require.EqualValues(t, 2, got.Revision)

		require.NoError(t, s.Groups().CreateTask(ctx, &store.AgentGroupTask{
			GroupID: g.ID, RootTaskID: g.ID, State: store.GroupTaskStateCompleted,
		}))

		open, err := s.Groups().ListOpenTasks(ctx)
		require.NoError(t, err)
		require.Len(t, open, 1, "only the non-terminal task is open")
		require.Equal(t, task.TaskID, open[0].TaskID)

		tasks, err := s.Groups().ListTasksByGroup(ctx, g.ID)
		require.NoError(t, err)
		require.Len(t, tasks, 2)

		_, err = s.Groups().TaskByID(ctx, "missing")
		require.ErrorIs(t, err, store.ErrNotFound)
		require.ErrorIs(t, s.Groups().UpdateTask(ctx, &store.AgentGroupTask{
			TaskID: "missing", State: store.GroupTaskStateQueued,
		}), store.ErrNotFound)
	})

	t.Run("summaries version in place", func(t *testing.T) {
		_, g := fakeGroupFixture(t, ctx, s, "summary-crew")

		_, err := s.Groups().GetSummary(ctx, g.ID)
		require.ErrorIs(t, err, store.ErrNotFound)
		require.ErrorIs(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
			GroupID: g.ID, Version: 1, ThroughSeq: 4, Text: "early chatter",
		}), store.ErrNotFound, "a summary cannot land on a group without a live thread")

		live := &store.AgentGroupThread{GroupID: g.ID}
		require.NoError(t, s.Groups().InsertThread(ctx, live))

		require.NoError(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
			GroupID: g.ID, Version: 1, ThroughSeq: 4, Text: "early chatter",
		}))
		require.NoError(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
			GroupID: g.ID, Version: 2, ThroughSeq: 12, Text: "the whole story",
		}))
		got, err := s.Groups().GetSummary(ctx, g.ID)
		require.NoError(t, err)
		require.EqualValues(t, 2, got.Version)
		require.EqualValues(t, 12, got.ThroughSeq)
		require.Equal(t, "the whole story", got.Text)
		require.Equal(t, live.ID, got.ThreadID, "the summary keys to the live thread")
	})
}

// fakeThreadMessage appends one transcript row stamped to the given thread.
func fakeThreadMessage(t *testing.T, ctx context.Context, s *fake.Store, threadID, messageID string) *store.AgentGroupMessage {
	t.Helper()
	group, err := s.Groups().ThreadByID(ctx, threadID)
	require.NoError(t, err)
	m := &store.AgentGroupMessage{
		GroupID: group.GroupID, MessageID: messageID, ThreadID: threadID,
		Kind: store.GroupMessageKindMessage, AuthorKind: store.GroupAuthorKindUser,
	}
	require.NoError(t, s.Groups().AppendMessage(ctx, m))
	return m
}

// TestAgentGroups_Fake_ThreadsAndStartThread mirrors the sqlite adapter's
// thread coverage against the fake (add-group-threads task 1.2): the
// one-live-thread invariant (a lost live mint is the duplicate sentinel),
// most-recent-first listing with archived inclusion, the untitled guard,
// per-thread reads without cross-thread leakage, delete parity, and the
// chapter boundary's semantics — archive + mint + cursor re-baseline with
// member sessions untouched and absent groups refused.
func TestAgentGroups_Fake_ThreadsAndStartThread(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)

	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	archiveStamp := older.Add(time.Hour)

	t.Run("thread lifecycle and one-live rule", func(t *testing.T) {
		_, g := fakeGroupFixture(t, ctx, s, "thread-crew")
		live := &store.AgentGroupThread{GroupID: g.ID, CreatedAt: archiveStamp}
		require.NoError(t, s.Groups().InsertThread(ctx, live))
		require.NotEmpty(t, live.ID)
		require.False(t, live.CreatedAt.IsZero())
		archived := &store.AgentGroupThread{GroupID: g.ID, CreatedAt: older, ArchivedAt: archiveStamp}
		require.NoError(t, s.Groups().InsertThread(ctx, archived), "an archived insert never conflicts")

		// The one-live-thread invariant: a lost live mint is the duplicate
		// sentinel (schema v26's partial unique index, the race guard).
		require.ErrorIs(t, s.Groups().InsertThread(ctx, &store.AgentGroupThread{GroupID: g.ID}), store.ErrDuplicate)

		gotLive, err := s.Groups().LiveThreadByGroup(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, live.ID, gotLive.ID)
		require.True(t, gotLive.ArchivedAt.IsZero())
		byID, err := s.Groups().ThreadByID(ctx, archived.ID)
		require.NoError(t, err)
		require.False(t, byID.ArchivedAt.IsZero())
		_, err = s.Groups().ThreadByID(ctx, "nope")
		require.ErrorIs(t, err, store.ErrNotFound)
		_, err = s.Groups().LiveThreadByGroup(ctx, "no-such-group")
		require.ErrorIs(t, err, store.ErrNotFound)

		threads, err := s.Groups().ThreadsByGroup(ctx, g.ID)
		require.NoError(t, err)
		require.Len(t, threads, 2)
		require.Equal(t, live.ID, threads[0].ID, "most recent first")
		require.Equal(t, archived.ID, threads[1].ID, "archived included")
		empty, err := s.Groups().ThreadsByGroup(ctx, "no-such-group")
		require.NoError(t, err)
		require.NotNil(t, empty)
		require.Empty(t, empty)

		// Titling: absent is not-found, the first write lands, a later
		// write is the idempotent no-op keeping the first title.
		require.ErrorIs(t, s.Groups().TitleThread(ctx, "nope", "x"), store.ErrNotFound)
		require.NoError(t, s.Groups().TitleThread(ctx, live.ID, "Find the map"))
		require.NoError(t, s.Groups().TitleThread(ctx, live.ID, "a later message"))
		titled, err := s.Groups().ThreadByID(ctx, live.ID)
		require.NoError(t, err)
		require.Equal(t, "Find the map", titled.Title, "the first title wins")

		// Per-thread reads: seq continues across threads and nothing leaks.
		fakeThreadMessage(t, ctx, s, archived.ID, "u0")
		m1 := fakeThreadMessage(t, ctx, s, live.ID, "u1")
		m2 := fakeThreadMessage(t, ctx, s, live.ID, "u2")
		require.EqualValues(t, 2, m1.Seq, "the archived chapter held the first seq")
		require.EqualValues(t, 3, m2.Seq)
		page, err := s.Groups().ListMessagesByThread(ctx, live.ID, 0, 10)
		require.NoError(t, err)
		require.Len(t, page, 2)
		require.Equal(t, []string{"u1", "u2"}, []string{page[0].MessageID, page[1].MessageID})
		archivedPage, err := s.Groups().ListMessagesByThread(ctx, archived.ID, 0, 10)
		require.NoError(t, err)
		require.Len(t, archivedPage, 1, "no cross-thread leakage")
		unknown, err := s.Groups().ListMessagesByThread(ctx, "nope", 0, 10)
		require.NoError(t, err)
		require.NotNil(t, unknown)
		require.Empty(t, unknown)

		// Delete: live refused with the named sentinel, archived goes with
		// its messages.
		require.ErrorIs(t, s.Groups().DeleteThread(ctx, live.ID), store.ErrLiveThread)
		require.ErrorIs(t, s.Groups().DeleteThread(ctx, "nope"), store.ErrNotFound)
		msgs, err := s.Groups().ListMessages(ctx, g.ID, 0, 10)
		require.NoError(t, err)
		require.Len(t, msgs, 3, "the refused delete left every message standing")
		require.NoError(t, s.Groups().DeleteThread(ctx, archived.ID))
		_, err = s.Groups().ThreadByID(ctx, archived.ID)
		require.ErrorIs(t, err, store.ErrNotFound)
		msgs, err = s.Groups().ListMessages(ctx, g.ID, 0, 10)
		require.NoError(t, err)
		require.Len(t, msgs, 2, "the archived thread's messages went with it")
	})

	t.Run("start thread re-baselines and keeps the outgoing chapter", func(t *testing.T) {
		agent, g := fakeGroupFixture(t, ctx, s, "chapter-crew")
		outgoing := &store.AgentGroupThread{GroupID: g.ID}
		require.NoError(t, s.Groups().InsertThread(ctx, outgoing))
		fakeThreadMessage(t, ctx, s, outgoing.ID, "u1")
		require.NoError(t, s.Groups().SaveSummary(ctx, &store.AgentGroupSummary{
			GroupID: g.ID, Version: 2, ThroughSeq: 1, Text: "the whole story",
		}))

		// The member's cursor points at its own session row — the boundary
		// must not touch either.
		session := &store.Session{AgentID: agent.ID}
		require.NoError(t, s.Sessions().Create(ctx, session))
		require.NoError(t, s.Groups().SetCursor(ctx, store.AgentGroupContext{
			GroupID: g.ID, AgentID: agent.ID, SessionID: session.ID, ThroughSeq: 7, SummaryVersion: 3,
		}))

		minted, err := s.Groups().StartThread(ctx, g.ID, &store.AgentGroupThread{GroupID: g.ID})
		require.NoError(t, err)
		require.NotEmpty(t, minted.ID)
		require.Empty(t, minted.Title, "the successor is untitled")
		require.True(t, minted.ArchivedAt.IsZero())

		stamped, err := s.Groups().ThreadByID(ctx, outgoing.ID)
		require.NoError(t, err)
		require.False(t, stamped.ArchivedAt.IsZero(), "the outgoing thread archived")
		outgoingPage, err := s.Groups().ListMessagesByThread(ctx, outgoing.ID, 0, 10)
		require.NoError(t, err)
		require.Len(t, outgoingPage, 1, "the outgoing chapter keeps its transcript")

		// The summary is per thread: the new live thread reads summary-less
		// (the outgoing chapter's row stays keyed to its own thread id).
		_, err = s.Groups().GetSummary(ctx, g.ID)
		require.ErrorIs(t, err, store.ErrNotFound, "the new chapter starts summary-less")

		// The cursor re-baselined; the session binding and the member's own
		// session row are untouched.
		cursor, err := s.Groups().GetCursor(ctx, g.ID, agent.ID)
		require.NoError(t, err)
		require.EqualValues(t, 0, cursor.ThroughSeq)
		require.EqualValues(t, 0, cursor.SummaryVersion)
		require.Equal(t, session.ID, cursor.SessionID, "the cursor's session binding survives")
		kept, err := s.Sessions().ByID(ctx, session.ID)
		require.NoError(t, err)
		require.True(t, kept.ArchivedAt.IsZero(), "the member's session is untouched")

		// Exactly one live thread remains, and the boundary repeats.
		live, err := s.Groups().LiveThreadByGroup(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, minted.ID, live.ID)
		second, err := s.Groups().StartThread(ctx, g.ID, nil)
		require.NoError(t, err)
		again, err := s.Groups().LiveThreadByGroup(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, second.ID, again.ID)

		// An absent group is the not-found sentinel — and a refusal changes
		// nothing on a real group.
		_, err = s.Groups().StartThread(ctx, "nope", nil)
		require.ErrorIs(t, err, store.ErrNotFound)
		live, err = s.Groups().LiveThreadByGroup(ctx, g.ID)
		require.NoError(t, err)
		require.Equal(t, second.ID, live.ID, "the refused start left the live thread standing")
	})
}
