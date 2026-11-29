package agents

// The inbound and fresh-start seams (refine-roster-session-history "Live
// threads"/"New chat starts a thread", the 2026-11-21 multi-live revision):
// SessionForInbound resolves the agent's most recently active live thread,
// and StartSession mints the fresh thread /new asks for — no archive, no
// guard.

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/sqlite"
)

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

	// A second call resolves the same thread instead of minting again.
	again, err := f.mgr.SessionForInbound(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Equal(t, sess.ID, again.ID)
	list, err := f.store.Sessions().ListByAgent(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Len(t, list, 1, "no second thread is minted for a live one")
}

// TestSessionForInbound_ResolvesMostRecentLive pins the multi-live routing
// rule (design D9): with several live threads the most recently ACTIVE one
// is the ambient-inbound target, and archived rows never participate.
func TestSessionForInbound_ResolvesMostRecentLive(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })

	older, err := f.mgr.CreateSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	newer, err := f.mgr.CreateSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.NoError(t, f.store.Sessions().Touch(t.Context(), older.ID, newer.LastActivityAt.Add(time.Minute)))

	// The older thread's fresher activity makes it the inbound target.
	sess, err := f.mgr.SessionForInbound(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Equal(t, older.ID, sess.ID, "the most recently active live thread is the target")

	// An archived row never wins, however recently it was active.
	require.NoError(t, f.sessions.Archive(t.Context(), older.ID))
	sess, err = f.mgr.SessionForInbound(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Equal(t, newer.ID, sess.ID, "the archived row is invisible to the routing")
}

// TestSessionForInbound_ConcurrentMintsCoexist drives the multi-live race
// with the real sqlite schema: two concurrent surfaces resolve an agent with
// no thread and both mint — the v25 unique index is gone (migration 000027),
// so both inserts succeed and both threads go live; the next resolution
// picks one deterministically.
func TestSessionForInbound_ConcurrentMintsCoexist(t *testing.T) {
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
		require.NoError(t, <-errs, "no concurrent resolution ever fails — the v25 unique index is gone")
	}
	first, second := <-results, <-results

	// Every result is a live session of the agent, whatever the interleaving:
	// the calls may serialize (one resolve-or-mint wins) or overlap (two live
	// rows coexist — schema v27 allows it). Neither interleaving may lose a
	// call, mint a foreign row, or mint an archived row.
	all, err := st.Sessions().List(t.Context())
	require.NoError(t, err)
	require.NotEmpty(t, all)
	require.LessOrEqual(t, len(all), 2, "at most one mint per concurrent call")
	for _, row := range all {
		require.Equal(t, agent.ID, row.AgentID)
		require.True(t, row.ArchivedAt.IsZero(), "every mint is live")
	}
	known := make(map[string]bool, len(all))
	for _, row := range all {
		known[row.ID] = true
	}
	for _, got := range []sessions.Session{first, second} {
		require.Equal(t, agent.ID, got.AgentID)
		require.True(t, got.ArchivedAt.IsZero())
		require.True(t, known[got.ID], "the returned session exists in the store")
	}

	// A third call resolves the most recently active live thread.
	third, err := m.SessionForInbound(t.Context(), agent.ID)
	require.NoError(t, err)
	live, err := st.Sessions().LiveByAgent(t.Context(), agent.ID)
	require.NoError(t, err)
	require.Equal(t, live.ID, third.ID)
}

// TestStartSession_MintsFreshParallelThread covers the /new seam (design D9,
// spec conversations "New chat starts a thread"): each call mints a new
// untitled live session immediately, nothing is archived, and the fresh mint
// becomes the ambient-inbound target as the most recently created live row.
func TestStartSession_MintsFreshParallelThread(t *testing.T) {
	f := newFixture(t, func(_ []*schema.Message) fakeReply { return fakeReply{} })
	existing := f.newSession(t)

	fresh, err := f.mgr.StartSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.NotEqual(t, existing.ID, fresh.ID, "the mint is a new session")
	require.Empty(t, fresh.Title, "a minted thread starts untitled")
	require.True(t, fresh.ArchivedAt.IsZero(), "the mint is live")

	// The existing thread was untouched — nothing is archived.
	got, err := f.sessions.Session(t.Context(), existing.ID)
	require.NoError(t, err)
	require.True(t, got.ArchivedAt.IsZero())
	require.Equal(t, 2, liveCount(t, f), "both threads are live after the mint")

	// A second mint makes a second parallel thread.
	second, err := f.mgr.StartSession(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.NotEqual(t, fresh.ID, second.ID)
	require.Equal(t, 3, liveCount(t, f))

	// Ambient inbound lands in the newest mint (most recently created).
	sess, err := f.mgr.SessionForInbound(t.Context(), f.agent.ID)
	require.NoError(t, err)
	require.Equal(t, second.ID, sess.ID)

	// An unknown agent is rejected.
	_, err = f.mgr.StartSession(t.Context(), "nope")
	require.ErrorIs(t, err, store.ErrNotFound)
}
