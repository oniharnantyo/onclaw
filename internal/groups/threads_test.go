package groups

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// Chapter boundary and per-thread tests (add-group-threads design D4/D5/D6,
// tasks 2.1/2.2/2.3): every append resolves-or-mints the group's live thread
// and stamps the row, a user row titles an untitled live thread, a lost mint
// race re-resolves the winner, StartThread archives-and-mints under the
// group's busy guard with named refusals, and the reads scope per thread.

// TestThread_AppendMintsLiveThreadAndTitles covers the miss path (design
// D4/D9): a group's first append mints the live thread, lands stamped in it,
// and the user row titles it from its leading text — once; a later user row
// never retitles (the store's untitled guard).
func TestThread_AppendMintsLiveThreadAndTitles(t *testing.T) {
	h := newHarness(t)
	// A member-less group: no roster change lines, so nothing has appended
	// and no live thread exists yet.
	g, err := h.svc.CreateGroup(h.ctx, "scouts", "", "", nil)
	require.NoError(t, err)
	_, err = h.st.Groups().LiveThreadByGroup(h.ctx, g.ID)
	require.ErrorIs(t, err, store.ErrNotFound, "no thread exists before the first append")

	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "first"}))

	threads, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 1, "the append minted exactly one thread")
	require.True(t, threads[0].ArchivedAt.IsZero(), "the minted thread is live")
	require.Equal(t, "first", threads[0].Title, "the user row titled the thread")

	rows := h.transcript(g.ID)
	require.Len(t, rows, 1)
	require.Equal(t, threads[0].ID, rows[0].ThreadID, "the append landed stamped in the live thread")

	// The thread is titled once: the second user row never retitles it.
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "second"}))
	threads, err = h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 1)
	require.Equal(t, "first", threads[0].Title, "a titled thread is not retitled")
}

// TestThread_CoordinatorLinesLeaveThreadUntitled pins design D9's author
// rule: coordinator change lines mint the live thread (design D4) but never
// title it — the thread stays untitled until the first USER message.
func TestThread_CoordinatorLinesLeaveThreadUntitled(t *testing.T) {
	h, g, _, _, _ := rosteredHarness(t)

	threads, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 1, "the roster change lines minted the live thread")
	require.Empty(t, threads[0].Title, "coordinator lines do not title the thread")
	require.Len(t, h.transcript(g.ID), 3, "the change lines landed in the live thread")

	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "hello crew"}))
	threads, err = h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, "hello crew", threads[0].Title, "the first user message titles the thread")
}

// TestThread_TitleTakesFirstLineTruncated pins the titling grammar (the
// sessions' titleFromMessage): the first non-empty line, trimmed, truncated
// to 80 bytes.
func TestThread_TitleTakesFirstLineTruncated(t *testing.T) {
	h := newHarness(t)

	g, err := h.svc.CreateGroup(h.ctx, "multiline", "", "", nil)
	require.NoError(t, err)
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "first line\nsecond line"}))
	threads, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, "first line", threads[0].Title, "the title is the message's first line")

	g2, err := h.svc.CreateGroup(h.ctx, "longline", "", "", nil)
	require.NoError(t, err)
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g2.ID, Text: strings.Repeat("x", 100)}))
	threads, err = h.svc.Threads(h.ctx, g2.ID)
	require.NoError(t, err)
	require.Len(t, threads[0].Title, 80, "the title truncates to the sessions' 80-byte cap")
}

// The lost-mint race rig (design D4): a store view whose Groups() steals the
// group's next live-thread mint — a competitor thread inserts first and the
// service's insert reads the lost-mint store.ErrDuplicate, exactly what a
// concurrent surface produces through schema v26's partial unique index.

// mintRacer arms the competitor insert for one group.
type mintRacer struct {
	store.AgentGroupStore
	mu      sync.Mutex
	groupID string
	armed   bool
}

func (r *mintRacer) InsertThread(ctx context.Context, t *store.AgentGroupThread) error {
	r.mu.Lock()
	steal := r.armed && t.GroupID == r.groupID
	if steal {
		r.armed = false
	}
	r.mu.Unlock()
	if !steal {
		return r.AgentGroupStore.InsertThread(ctx, t)
	}
	// The competing surface mints first; the caller's insert loses.
	if err := r.AgentGroupStore.InsertThread(ctx, &store.AgentGroupThread{GroupID: r.groupID}); err != nil {
		return err
	}
	return fmt.Errorf("insert group thread %s: %w", t.ID, store.ErrDuplicate)
}

// mintRaceStore is the racing view over the fake store.
type mintRaceStore struct {
	*fake.Store
	groups store.AgentGroupStore
}

func (r *mintRaceStore) Groups() store.AgentGroupStore { return r.groups }

// TestThread_LostMintRaceResolvesWinner drives the design D4 race: two
// surfaces race the mint, exactly one thread results, and the losing append
// lands in the WINNING thread rather than failing (the SessionForInbound
// pattern).
func TestThread_LostMintRaceResolvesWinner(t *testing.T) {
	h := newHarness(t)
	g, err := h.svc.CreateGroup(h.ctx, "scouts", "", "", nil)
	require.NoError(t, err)

	// Arm the race and swap in a service that mints through the racing
	// view; the fake runtime and events stay shared.
	racer := &mintRacer{AgentGroupStore: h.st.Groups(), groupID: g.ID, armed: true}
	raceView := &mintRaceStore{Store: h.st, groups: racer}
	h.svc = New(Deps{Store: raceView, Sessions: sessions.NewService(h.st), Manager: h.rt, Ref: agents.NewGroupTurnRef(), Events: h.ev})

	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "first through the race"}))

	threads, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 1, "exactly one thread results from the race")
	winner := threads[0]

	rows := h.transcript(g.ID)
	require.Len(t, rows, 1)
	require.Equal(t, winner.ID, rows[0].ThreadID, "the losing append landed in the winning thread")
	require.Equal(t, "first through the race", winner.Title, "the winner's append titles it")

	// The next append resolves the (now existing) winner without minting.
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "second"}))
	threads, err = h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 1, "no second thread mints once the winner stands")
	require.Equal(t, winner.ID, threads[0].ID)
}

// TestService_StartThread_Success drives the chapter boundary (design D5):
// the outgoing chapter archives with its transcript and summary intact, the
// untitled successor mints live, the members' cursors re-baseline, and the
// member sessions are untouched.
func TestService_StartThread_Success(t *testing.T) {
	h, g, atlas, _, _ := rosteredHarness(t)
	p := dispatchTo(t, h, g.ID, atlas, "dig the archive")
	h.rt.finishTurn(0, nil)
	h.settleTask(h.groupTasks(g.ID)[0].TaskID, store.GroupTaskStateCompleted)

	// The outgoing chapter holds a summary before the member's next commit
	// accepts it (the summary build rides the turn end).
	require.NoError(t, h.st.Groups().SaveSummary(h.ctx, &store.AgentGroupSummary{
		GroupID: g.ID, Version: 1, ThroughSeq: p.Packet.ThroughSeq, Text: "outgoing summary",
	}))
	require.NoError(t, h.svc.CommitCursor(h.ctx, g.ID, atlas.ID, p.Packet.ThroughSeq))
	before, err := h.st.Groups().GetCursor(h.ctx, g.ID, atlas.ID)
	require.NoError(t, err)
	require.Equal(t, p.Packet.ThroughSeq, before.ThroughSeq)
	require.Equal(t, int64(1), before.SummaryVersion)
	createsBefore := len(h.rt.creates)

	outgoing, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, outgoing, 1)

	minted, err := h.svc.StartThread(h.ctx, g.ID)
	require.NoError(t, err)
	require.Empty(t, minted.Title, "the successor starts untitled")
	require.True(t, minted.ArchivedAt.IsZero(), "the successor is live")
	require.NotEqual(t, outgoing[0].ID, minted.ID)

	threads, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, threads, 2)
	require.Equal(t, minted.ID, threads[0].ID, "the successor lists most recent first")
	require.False(t, threads[1].ArchivedAt.IsZero(), "the outgoing chapter archived")
	require.Equal(t, outgoing[0].ID, threads[1].ID)

	// The outgoing transcript is intact and the fresh chapter reads empty.
	old, err := h.svc.GroupThreadTranscript(h.ctx, outgoing[0].ID, 0, 100)
	require.NoError(t, err)
	require.NotEmpty(t, old)
	for _, row := range old {
		require.Equal(t, outgoing[0].ID, row.ThreadID)
	}
	require.Empty(t, h.transcript(g.ID), "the live conversation pages the new chapter only")

	// The members re-baseline; the sessions are untouched (design D5).
	cur, err := h.st.Groups().GetCursor(h.ctx, g.ID, atlas.ID)
	require.NoError(t, err)
	require.Equal(t, int64(0), cur.ThroughSeq, "the read position re-baselined")
	require.Equal(t, int64(0), cur.SummaryVersion, "the summary version re-baselined")
	require.Equal(t, before.SessionID, cur.SessionID, "the member session is untouched")
	require.Len(t, h.rt.creates, createsBefore, "no member session was created or archived")
	_, err = h.st.Sessions().ByID(h.ctx, before.SessionID)
	require.NoError(t, err)

	// The successor starts summary-less; the outgoing summary stays keyed to
	// the archived chapter (invisible through the live-keyed read).
	_, err = h.st.Groups().GetSummary(h.ctx, g.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestService_StartThread_RefusesMidTurn pins the turn guard (design D5):
// a member turn in flight refuses the start with the named sentinel and
// mutates nothing.
func TestService_StartThread_RefusesMidTurn(t *testing.T) {
	h, g, atlas, _, _ := rosteredHarness(t)
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "@Atlas work"}))

	threadsBefore, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	cursorBefore, err := h.st.Groups().GetCursor(h.ctx, g.ID, atlas.ID)
	require.NoError(t, err)

	_, err = h.svc.StartThread(h.ctx, g.ID)
	require.ErrorIs(t, err, ErrStartBusyTurn, "the turn in flight refuses the start")

	threadsAfter, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, threadsBefore, threadsAfter, "refusal mutated no thread")
	cursorAfter, err := h.st.Groups().GetCursor(h.ctx, g.ID, atlas.ID)
	require.NoError(t, err)
	require.Equal(t, cursorBefore, cursorAfter, "refusal mutated no cursor")
}

// TestService_StartThread_RefusesWithQueuedTask pins the task guard (design
// D5): an open task without a live turn (here a queued dispatch whose
// submit failed) refuses the start with its own named sentinel and mutates
// nothing.
func TestService_StartThread_RefusesWithQueuedTask(t *testing.T) {
	h, g, _, _, _ := rosteredHarness(t)
	h.rt.mu.Lock()
	h.rt.submitErr = errors.New("runtime down")
	h.rt.mu.Unlock()
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "@Atlas work"}))
	require.Equal(t, 0, h.rt.submitCount())
	require.Equal(t, store.GroupTaskStateQueued, h.groupTasks(g.ID)[0].State, "the task is open without an inflight turn")

	threadsBefore, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)

	_, err = h.svc.StartThread(h.ctx, g.ID)
	require.ErrorIs(t, err, ErrStartBusyTask, "the open task refuses the start")

	threadsAfter, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, threadsBefore, threadsAfter, "refusal mutated no thread")
	require.Equal(t, store.GroupTaskStateQueued, h.groupTasks(g.ID)[0].State, "refusal mutated no task")
}

// TestService_StartThread_UnknownGroup pins the existence check.
func TestService_StartThread_UnknownGroup(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.StartThread(h.ctx, "missing")
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestService_Transcript_LiveScoped pins the read scoping (design D6): the
// open conversation pages the live chapter only, an archived chapter pages
// read-only in isolation, and the listing orders most recent first.
func TestService_Transcript_LiveScoped(t *testing.T) {
	h := newHarness(t)
	g, err := h.svc.CreateGroup(h.ctx, "scouts", "", "", nil)
	require.NoError(t, err)
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "first"}))

	threads, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	outgoing := threads[0]
	minted, err := h.svc.StartThread(h.ctx, g.ID)
	require.NoError(t, err)
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "second"}))

	// The live read surfaces only the new chapter.
	rows, err := h.svc.Transcript(h.ctx, g.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "second", payloadText(rows[0]))
	require.Equal(t, minted.ID, rows[0].ThreadID)

	// The archived chapter pages read-only in isolation: its own rows, in
	// order, no successor rows leaking in.
	old, err := h.svc.GroupThreadTranscript(h.ctx, outgoing.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, old, 1)
	require.Equal(t, "first", payloadText(old[0]))
	require.Equal(t, outgoing.ID, old[0].ThreadID)

	// The listing: live successor first, outgoing chapter after it.
	list, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, minted.ID, list[0].ID)
	require.Equal(t, outgoing.ID, list[1].ID)
}

// TestService_GroupThreadTranscript_Isolation pins the page isolation the
// other way: a second chapter's rows never leak into an archived page, and
// an unknown thread is the package's ErrNotFound.
func TestService_GroupThreadTranscript_Isolation(t *testing.T) {
	h := newHarness(t)
	g, err := h.svc.CreateGroup(h.ctx, "scouts", "", "", nil)
	require.NoError(t, err)
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "in the archive"}))
	outgoing, err := h.svc.Threads(h.ctx, g.ID)
	require.NoError(t, err)
	minted, err := h.svc.StartThread(h.ctx, g.ID)
	require.NoError(t, err)
	require.NoError(t, h.svc.Send(h.ctx, SendRequest{GroupID: g.ID, Text: "in the successor"}))

	rows, err := h.svc.GroupThreadTranscript(h.ctx, outgoing[0].ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "in the archive", payloadText(rows[0]), "no cross-thread leakage")

	_, err = h.svc.GroupThreadTranscript(h.ctx, minted.ID, 0, 10)
	require.NoError(t, err)
	require.Len(t, h.transcript(g.ID), 1)
	_, err = h.svc.GroupThreadTranscript(h.ctx, "no-such-thread", 0, 10)
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestService_Transcript_NoLiveThreadEmptyPage pins the empty-read
// treatment: a group with no live thread reads as an empty page, not an
// error — matching how the packet builder treats empty reads.
func TestService_Transcript_NoLiveThreadEmptyPage(t *testing.T) {
	h := newHarness(t)
	g, err := h.svc.CreateGroup(h.ctx, "quiet", "", "", nil)
	require.NoError(t, err)

	rows, err := h.svc.Transcript(h.ctx, g.ID, 0, 10)
	require.NoError(t, err)
	require.NotNil(t, rows)
	require.Empty(t, rows)
}
