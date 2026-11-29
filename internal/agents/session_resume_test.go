package agents

// The resume path (refine-roster-session-history "Resume unarchives a
// thread", the 2026-11-21 multi-live revision): the chosen archived session
// unarchives and joins the agent's live set alongside its other live
// threads — no swap, no outgoing guard, no tidy flush.

import (
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
)

// stageArchivedTarget mints one extra session for the fixture's agent and
// archives it through the real path — the staged resume target.
func stageArchivedTarget(t *testing.T, f *fixture) sessions.Session {
	t.Helper()
	target, err := f.mgr.CreateSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.NoError(t, f.sessions.Archive(t.Context(), target.ID))
	return target
}

// liveCount counts the agent's live rows in the listing — the multi-live
// shape assertions lean on it.
func liveCount(t *testing.T, f *fixture) int {
	t.Helper()
	rows, err := f.sessions.SessionsByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	n := 0
	for _, row := range rows {
		if row.ArchivedAt.IsZero() {
			n++
		}
	}
	return n
}

// TestResumeSession_UnarchivesIntoLiveSet covers the happy path: the chosen
// archived session goes live again while the agent's existing live thread is
// untouched — both read back live, and the result names the resumed session
// exactly as the store holds it.
func TestResumeSession_UnarchivesIntoLiveSet(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })
	live := f.newSession(t)
	target := stageArchivedTarget(t, f)

	resumed, err := f.mgr.ResumeSession(t.Context(), f.agent.ID, target.ID)
	require.NoError(t, err)
	require.Equal(t, target.ID, resumed.ID, "the result names the resumed session")
	require.True(t, resumed.ArchivedAt.IsZero(), "the resumed session reads back live")

	// The previously live thread is untouched — nothing was archived.
	got, err := f.sessions.Session(t.Context(), live.ID)
	require.NoError(t, err)
	require.True(t, got.ArchivedAt.IsZero(), "the existing live thread was not archived")
	require.Equal(t, 2, liveCount(t, f), "both sessions are live after the resume")
}

// TestResumeSession_RefusesLiveTarget pins the already-live refusal: there
// is nothing to resume and nothing changes.
func TestResumeSession_RefusesLiveTarget(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })
	sess := f.newSession(t)

	_, err := f.mgr.ResumeSession(t.Context(), f.agent.ID, sess.ID)
	require.ErrorIs(t, err, ErrResumeLive)

	live, ok, err := f.sessions.LiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, sess.ID, live.ID, "the refusal left the live thread standing")
}

// TestResumeSession_ForeignAndMissingTargets pins the row rules: an absent
// target, a target belonging to another agent, and an unknown agent are all
// the not-found sentinel — a foreign thread is invisible to the agent.
func TestResumeSession_ForeignAndMissingTargets(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })
	sess := f.newSession(t)
	outsider := &store.Agent{Name: "outsider", ProviderID: f.agent.ProviderID, Model: f.agent.Model}
	require.NoError(t, f.store.Agents().Create(t.Context(), outsider))
	foreign, err := f.mgr.CreateSession(t.Context(), outsider.ID)
	require.NoError(t, err)

	_, err = f.mgr.ResumeSession(t.Context(), f.agent.ID, foreign.ID)
	require.ErrorIs(t, err, store.ErrNotFound, "a foreign target is invisible to the agent")
	_, err = f.mgr.ResumeSession(t.Context(), f.agent.ID, "nope")
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = f.mgr.ResumeSession(t.Context(), "no-agent", sess.ID)
	require.ErrorIs(t, err, store.ErrNotFound)

	// Nothing changed: the agent's live thread still stands.
	live, ok, err := f.sessions.LiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, sess.ID, live.ID)
}

// TestResumeSession_AllowedWhileAnotherSessionStreams pins the multi-live
// grammar: resuming an archived session while one of the agent's OTHER live
// threads has a turn in flight succeeds — the stream is untouched, because
// the resume moves no thread out of the way.
func TestResumeSession_AllowedWhileAnotherSessionStreams(t *testing.T) {
	gate := make(chan struct{})
	f := newFixture(t, func(_ []*schema.Message) fakeReply {
		return fakeReply{text: "one two three", promptTokens: 5, completionTokens: 1}
	})
	// The fake stream pauses after its first chunk: the turn stays in flight.
	f.model.midStream = func() { <-gate }
	streaming := f.newSession(t)
	target := stageArchivedTarget(t, f)
	collector := collect(t, f.mgr, streaming.ID)

	turn, err := f.mgr.Send(t.Context(), streaming.ID, "hello")
	require.NoError(t, err)
	collector.waitDelta(t, 1)

	resumed, err := f.mgr.ResumeSession(t.Context(), f.agent.ID, target.ID)
	require.NoError(t, err, "resuming while another session streams is allowed under multi-live")
	require.Equal(t, target.ID, resumed.ID)
	require.Equal(t, 2, liveCount(t, f), "both sessions are live mid-stream")

	// The streaming turn was untouched: it keeps running on its own session.
	live, ok, err := f.sessions.LiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.True(t, ok)

	// Release the turn; it reaches its terminal normally.
	require.NoError(t, f.mgr.Cancel(t.Context(), streaming.ID))
	require.ErrorIs(t, turn.Wait(), ErrTurnCancelled)
	close(gate) // nothing is listening anymore; release the fake stream
	require.Eventually(t, func() bool {
		return !f.mgr.Busy(t.Context(), streaming.ID)
	}, 5*time.Second, 10*time.Millisecond)
	require.True(t, live.ArchivedAt.IsZero())
}

// TestResumeSession_NoLiveThreadResumes pins the degenerate shape: an agent
// with no live thread (an archive with no later send) resumes the same way —
// the plain unarchive makes the target live.
func TestResumeSession_NoLiveThreadResumes(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })
	sess := f.newSession(t)
	require.NoError(t, f.sessions.Archive(t.Context(), sess.ID))

	resumed, err := f.mgr.ResumeSession(t.Context(), f.agent.ID, sess.ID)
	require.NoError(t, err)
	require.Equal(t, sess.ID, resumed.ID)

	live, ok, err := f.sessions.LiveSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, sess.ID, live.ID, "the unarchived session is the live thread again")
}
