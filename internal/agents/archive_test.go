package agents

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
	"github.com/oniharnantyo/buddies/internal/store/sqlite"
)

// The archive path and the inbound seam (adopt-single-thread-per-agent
// tasks 2.1 and 3.1): SessionForInbound resolves-or-mints the one live
// thread, ArchiveSession guards, tidies, then stamps.

// TestSessionForInbound_MintsOnMiss covers the miss path: an agent without
// a thread gets one minted untitled, and an unknown agent is rejected.
func TestSessionForInbound_MintsOnMiss(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })

	_, err := f.mgr.SessionForInbound(t.Context(), "nope")
	require.ErrorIs(t, err, store.ErrNotFound)

	sess, err := f.mgr.SessionForInbound(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Equal(t, f.agent.ID, sess.AgentID)
	require.Empty(t, sess.Title, "a minted thread starts untitled like CreateSession")

	// Exactly one session resulted, and a second call resolves it instead of
	// minting again.
	list, err := f.store.Sessions().ListByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	again, err := f.mgr.SessionForInbound(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Equal(t, sess.ID, again.ID)
	list, err = f.store.Sessions().ListByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Len(t, list, 1, "no second thread is minted for a live one")
}

// TestSessionForInbound_RaceMintsExactlyOne drives the design D2 race with
// the real sqlite schema: two concurrent surfaces resolve an agent with no
// thread and both mint — the partial unique index lets exactly one insert
// through, the loser re-resolves the winner, and both calls return the same
// session.
func TestSessionForInbound_RaceMintsExactlyOne(t *testing.T) {
	st, err := sqlite.Open(t.Context(), filepath.Join(t.TempDir(), "race.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	provider := &store.Provider{Name: "anthropic", Type: ProviderAnthropic, APIKey: "key-test", Enabled: true}
	require.NoError(t, st.Providers().Create(t.Context(), provider))
	agent := &store.Agent{Name: "racer", ProviderID: provider.ID, Model: "claude-sonnet-4-5"}
	require.NoError(t, st.Agents().Create(t.Context(), agent))

	m := newManager(st, sessions.NewService(st), &fakeRegistry{model: &fakeModel{reply: fakeReply{}}}, WithBrowserDir(t.TempDir()))

	start := make(chan struct{})
	results := make(chan sessions.Session, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			sess, err := m.SessionForInbound(t.Context(), agent.ID)
			results <- sess
			errs <- err
		}()
	}
	close(start)
	for i := 0; i < 2; i++ {
		require.NoError(t, <-errs)
	}
	first, second := <-results, <-results
	require.Equal(t, first.ID, second.ID, "both calls resolve the same winner")

	all, err := st.Sessions().List(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 1, "exactly one session results from the race")
	require.Equal(t, first.ID, all[0].ID)
	require.True(t, all[0].ArchivedAt.IsZero())
}

// TestArchiveSession_TidyFlushThenArchive covers the happy path (design D5):
// the flush summarizes the thread into a checkpoint, then the archive stamp
// lands — the session leaves the chat surface's listing without being
// deleted.
func TestArchiveSession_TidyFlushThenArchive(t *testing.T) {
	const summaryText = "summary: the user greeted the agent and was answered"
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{text: summaryText, promptTokens: 50, completionTokens: 10}
		}
		return fakeReply{err: errors.New("no turn is expected on this path")}
	})
	sess := f.newSession(t)
	// A compactable view: one exchanged message pair on the transcript.
	require.NoError(t, f.sessions.Append(t.Context(), sess.ID, []sessions.Event{
		{Kind: sessions.KindUserMessage, Text: "hello"},
		{Kind: sessions.KindAssistantMessage, Text: "hello there"},
	}))

	res, err := f.mgr.ArchiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.True(t, res.Flushed, "the tidy flush ran")
	require.NotEmpty(t, res.Note)

	// The checkpoint landed whole (no partial memory write).
	cp, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, summaryText, cp.Summary)
	require.Positive(t, cp.UpToSeq)

	// The thread is archived, not deleted: gone from the live listing, still
	// in the store with the stamp.
	list, err := f.sessions.SessionsByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Empty(t, list, "the chat surface sees no live thread after the archive")
	all, err := f.sessions.AllSessions(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, sess.ID, all[0].ID)
	require.False(t, all[0].ArchivedAt.IsZero())

	// The next inbound trigger mints a fresh thread.
	fresh, err := f.mgr.SessionForInbound(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.NotEqual(t, sess.ID, fresh.ID)
	require.True(t, fresh.ArchivedAt.IsZero())
}

// TestArchiveSession_FlushFailureStillArchives pins the best-effort rule:
// a failed summarizer call (provider down) becomes the result's note and the
// archive proceeds; a thread with nothing compactable skips the flush the
// same way.
func TestArchiveSession_FlushFailureStillArchives(t *testing.T) {
	f := newFixture(t, func(input []*schema.Message) fakeReply {
		if isSummarizeCall(input) {
			return fakeReply{err: errors.New("provider unreachable")}
		}
		return fakeReply{err: errors.New("no turn is expected on this path")}
	})
	sess := f.newSession(t)
	require.NoError(t, f.sessions.Append(t.Context(), sess.ID, []sessions.Event{
		{Kind: sessions.KindUserMessage, Text: "hello"},
		{Kind: sessions.KindAssistantMessage, Text: "hello there"},
	}))

	res, err := f.mgr.ArchiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err, "a flush failure must not fail the archive")
	require.False(t, res.Flushed)
	require.Contains(t, res.Note, "provider unreachable")

	// Nothing half-written: no checkpoint exists, and the thread is archived.
	_, ok, err := f.sessions.Checkpoint(t.Context(), sess.ID)
	require.NoError(t, err)
	require.False(t, ok)
	list, err := f.sessions.SessionsByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Empty(t, list)

	// An empty thread skips the flush with its own note and still archives.
	sess2, err := f.mgr.CreateSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	res2, err := f.mgr.ArchiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.False(t, res2.Flushed)
	require.Contains(t, res2.Note, "nothing to summarize")
	_, err = f.sessions.Session(t.Context(), sess2.ID)
	require.NoError(t, err, "nothing was deleted")
}

// TestArchiveSession_RefusesWhileTurnBusy covers the running-turn guard
// (design D4): an archive on a session with a turn in flight is refused and
// archives nothing.
func TestArchiveSession_RefusesWhileTurnBusy(t *testing.T) {
	gate := make(chan struct{})
	f := newFixture(t, func(_ []*schema.Message) fakeReply {
		return fakeReply{text: "one two three", promptTokens: 5, completionTokens: 1}
	})
	// The fake stream pauses after its first chunk: the turn stays in flight.
	f.model.midStream = func() { <-gate }
	sess := f.newSession(t)
	collector := collect(t, f.mgr, sess.ID)

	turn, err := f.mgr.Send(t.Context(), sess.ID, "hello")
	require.NoError(t, err)
	collector.waitDelta(t, 1)

	_, err = f.mgr.ArchiveSession(t.Context(), f.agent.ID)
	require.ErrorIs(t, err, ErrArchiveBusy)

	// Nothing was archived: the thread is still the live one.
	live, ok, err := f.sessions.LiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, sess.ID, live.ID)

	// Release the turn; the archive proceeds once the session is idle.
	require.NoError(t, f.mgr.Cancel(t.Context(), sess.ID))
	require.ErrorIs(t, turn.Wait(), ErrTurnCancelled)
	close(gate) // nothing is listening anymore; release the fake stream
	require.Eventually(t, func() bool {
		return !f.mgr.Busy(t.Context(), sess.ID)
	}, 5*time.Second, 10*time.Millisecond)

	res, err := f.mgr.ArchiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.NotEmpty(t, res.Note)
	list, err := f.sessions.SessionsByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Empty(t, list, "archived after the turn released")
}

// TestArchiveSession_RefusesWhileApprovalParked covers the parked guard
// (design D4): the distinct "waiting on you" refusal names the pending
// approval's command.
func TestArchiveSession_RefusesWhileApprovalParked(t *testing.T) {
	src := newComputerUseSource(map[string]string{"kill_app": `{"status":"killed"}`})
	calls := 0
	f := computerUseFixture(t, func(input []*schema.Message) fakeReply {
		calls++
		if calls == 1 {
			return toolCallsReply("call-1", "mcp__computer-use__kill_app", `{"app":"Safari"}`)
		}
		sawResult := false
		for _, msg := range input {
			if msg.Role == schema.Tool && msg.ToolCallID == "call-1" {
				sawResult = true
			}
		}
		if !sawResult {
			return fakeReply{err: errors.New("the tool result never reached the model")}
		}
		return fakeReply{text: "Safari is closed", promptTokens: 10, completionTokens: 2}
	}, src)
	sess := f.newSession(t)

	turn, err := f.mgr.Send(t.Context(), sess.ID, "close Safari")
	require.NoError(t, err)
	events := f.awaitEvent(t, sess.ID, sessions.KindApprovalRequired)
	pending := events[1]
	require.NotNil(t, pending.Approval)

	_, err = f.mgr.ArchiveSession(t.Context(), f.agent.ID)
	require.ErrorIs(t, err, ErrArchiveApprovalPending)
	require.Contains(t, err.Error(), pending.Approval.Command,
		"the refusal must name the pending approval")

	// Nothing was archived while parked.
	live, ok, err := f.sessions.LiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, sess.ID, live.ID)

	// Resolve the park (deny) and archive it after the turn released. The
	// scripted reply has no summarizer answer, so the best-effort flush
	// degrades to its note and the archive still lands.
	require.NoError(t, f.mgr.ResolveApproval(t.Context(), sess.ID, pending.Approval.InterruptID, false))
	require.NoError(t, turn.Wait())
	res, err := f.mgr.ArchiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	list, err := f.sessions.SessionsByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Empty(t, list)
	require.NotEmpty(t, res.Note)
}

// TestArchiveSession_NoLiveThreadIsSafeNoOp pins the absent-target behavior:
// archiving an agent without a live thread (brand-new, or twice in a row)
// succeeds with a note and changes nothing.
func TestArchiveSession_NoLiveThreadIsSafeNoOp(t *testing.T) {
	fs := fake.New()
	svc := sessions.NewService(fs)
	m := newManager(fs, svc, &fakeRegistry{model: &fakeModel{}}, WithBrowserDir(t.TempDir()))
	provider := &store.Provider{Name: "anthropic", Type: ProviderAnthropic, APIKey: "key-test", Enabled: true}
	require.NoError(t, fs.Providers().Create(t.Context(), provider))
	agent := &store.Agent{Name: "idle", ProviderID: provider.ID, Model: "claude-sonnet-4-5"}
	require.NoError(t, fs.Agents().Create(t.Context(), agent))

	_, err := m.ArchiveSession(t.Context(), "nope")
	require.ErrorIs(t, err, store.ErrNotFound)

	res, err := m.ArchiveSession(t.Context(), agent.ID)
	require.NoError(t, err)
	require.False(t, res.Flushed)
	require.NotEmpty(t, res.Note, "the no-op still carries its note")
}
