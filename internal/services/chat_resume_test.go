package services

// The archived turn fence and the resume swap surface (refine-roster-
// session-history tasks 1.1 and 2.3, spec conversations "Archived threads
// accept no turns" and "Resume swaps the live thread"): Send and Regenerate
// refuse an archived session before any turn dispatch, and ResumeSession
// delegates the swap to the runtime, mapping its result and refusals.

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// stageArchivedSession creates one session in the fake store and archives it
// — the staged archived row the send fence reads.
func stageArchivedSession(t *testing.T, st *fake.Store) *store.Session {
	t.Helper()
	session := &store.Session{AgentID: "agent1"}
	require.NoError(t, st.Sessions().Create(context.Background(), session))
	require.NoError(t, st.Sessions().Archive(context.Background(), session.ID, time.Time{}))
	return session
}

// TestChatService_Send_ArchivedRefusal pins the archived fence (design D5,
// spec conversations "Archived threads accept no turns"): a send naming an
// archived session is refused with the named sentinel before any dispatch,
// and nothing mutates — no turn runs, the archived row keeps its stamp.
func TestChatService_Send_ArchivedRefusal(t *testing.T) {
	st := fake.New()
	session := stageArchivedSession(t, st)
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: st}, &recordingEmitter{})

	_, err := svc.Send(context.Background(), session.ID, "hi", nil)
	require.ErrorIs(t, err, agents.ErrSessionArchived)
	require.Contains(t, err.Error(), "the session is archived", "the refusal names the archive")
	require.Empty(t, turns.sent, "no turn was dispatched into the archived session")

	// The archived row is unchanged: still stamped, still reachable.
	got, err := st.Sessions().ByID(context.Background(), session.ID)
	require.NoError(t, err)
	require.False(t, got.ArchivedAt.IsZero(), "the refusal left the archive intact")
}

// TestChatService_Send_LiveIdReachesRuntime pins the fence's pass-through:
// a live session's send dispatches to the runtime (the recorded id proves
// the guard let it through; the real-runtime completion is
// TestChatService_Send_ReturnsTurnID).
func TestChatService_Send_LiveIdReachesRuntime(t *testing.T) {
	st := fake.New()
	session := &store.Session{AgentID: "agent1"}
	require.NoError(t, st.Sessions().Create(context.Background(), session))
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: st}, &recordingEmitter{})

	_, _ = svc.Send(context.Background(), session.ID, "hi", nil)
	require.Equal(t, []string{session.ID}, turns.sent, "the live id dispatched to the runtime")
}

// TestChatService_Regenerate_ArchivedRefusal pins the fence over
// regeneration: a regeneration is a real turn, so an archived session
// refuses it exactly like a send, before any dispatch.
func TestChatService_Regenerate_ArchivedRefusal(t *testing.T) {
	st := fake.New()
	session := stageArchivedSession(t, st)
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: st}, &recordingEmitter{})

	_, err := svc.Regenerate(context.Background(), session.ID, "turn1")
	require.ErrorIs(t, err, agents.ErrSessionArchived)
	require.Contains(t, err.Error(), "the session is archived", "the refusal names the archive")
	require.Empty(t, turns.regenerated, "no regeneration was dispatched into the archived session")

	got, err := st.Sessions().ByID(context.Background(), session.ID)
	require.NoError(t, err)
	require.False(t, got.ArchivedAt.IsZero(), "the refusal left the archive intact")
}

// TestChatService_Regenerate_LiveIdReachesRuntime pins the fence's
// pass-through for regeneration: a live session's regenerate dispatches to
// the runtime.
func TestChatService_Regenerate_LiveIdReachesRuntime(t *testing.T) {
	st := fake.New()
	session := &store.Session{AgentID: "agent1"}
	require.NoError(t, st.Sessions().Create(context.Background(), session))
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: st}, &recordingEmitter{})

	_, _ = svc.Regenerate(context.Background(), session.ID, "turn1")
	require.Equal(t, []string{session.ID + "|turn1"}, turns.regenerated,
		"the live id's regeneration dispatched to the runtime")
}

// TestChatService_ResumeSession_MapsResult pins the banner's resume surface
// (refine-roster-session-history "Resume unarchives a thread", the
// 2026-11-21 revision): the runtime's resumed session maps onto the
// frontend's landing shape, and the requested resume reaches the runtime as
// asked.
func TestChatService_ResumeSession_MapsResult(t *testing.T) {
	turns := newFakeAgentManager()
	turns.resumeSession = sessions.Session{ID: "resumed-in", AgentID: "agent1"}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	res, err := svc.ResumeSession(context.Background(), "agent1", "target")
	require.NoError(t, err)
	require.Equal(t, "resumed-in", res.Live.ID)
	require.Equal(t, []string{"agent1|target"}, turns.resumed, "the resume reached the runtime as asked")
}

// TestChatService_ResumeSession_Refusals pins the guard mapping: each
// runtime refusal — the already-live target, the foreign or absent one —
// surfaces as its sentinel so the frontend can distinguish and render the
// reason, and a refused resume reaches no runtime call.
func TestChatService_ResumeSession_Refusals(t *testing.T) {
	cases := []struct {
		name      string
		resumeErr error
		sentinel  error
		inText    string
	}{
		{
			name:      "already-live target",
			resumeErr: fmt.Errorf("resume session: %w", agents.ErrResumeLive),
			sentinel:  agents.ErrResumeLive,
			inText:    "the session is already live",
		},
		{
			name:      "foreign or absent target",
			resumeErr: fmt.Errorf("resume session: %w", store.ErrNotFound),
			sentinel:  store.ErrNotFound,
			inText:    "not found",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			turns := newFakeAgentManager()
			turns.resumeErr = tc.resumeErr
			svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

			_, err := svc.ResumeSession(context.Background(), "agent1", "target")
			require.ErrorIs(t, err, tc.sentinel)
			require.Contains(t, err.Error(), tc.inText, "the refusal names its reason")
			require.Empty(t, turns.resumed, "a refusal resumes nothing")
		})
	}
}
