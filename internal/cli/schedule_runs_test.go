package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/agents/hooks"
	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// errInject is the marker error the fakes return.
var errInject = errors.New("injected failure")

// fakeAgentsManager is a tiny agents.Manager fake: only SessionForInbound
// and Submit matter for the adapters; every other method is unexpected here.
type fakeAgentsManager struct {
	sessions sessions.Service

	createErr error
	submitErr error
	// skipPersist makes the mint return a session id that was never
	// registered with the sessions service, so the adapter's SetTitle fails.
	skipPersist bool

	created []string
	submits []agents.SendRequest

	// busy tracks the sessions holding a turn in flight — the queue tests
	// arm and clear it to drive the busy-queue deterministically.
	busy map[string]bool

	// turn, when armed, is what Submit returns instead of the inert zero
	// turn (whose done channel is nil and never resolves); announcer tests
	// arm one to drive the turn's terminal outcome.
	turn *agents.Turn
}

// CreateSession keeps the raw mint (the groups service's member-session
// path uses it through groups.Manager); the adapters themselves resolve
// through SessionForInbound.
func (m *fakeAgentsManager) CreateSession(ctx context.Context, agentID string) (sessions.Session, error) {
	if m.createErr != nil {
		return sessions.Session{}, m.createErr
	}
	if m.skipPersist {
		return sessions.Session{ID: "ghost", AgentID: agentID}, nil
	}
	sess, err := m.sessions.CreateSession(ctx, agentID, "")
	if err != nil {
		return sessions.Session{}, err
	}
	m.created = append(m.created, sess.ID)
	return sess, nil
}

// SessionForInbound mirrors the manager's live-thread seam (task 2.2): the
// agent's live session returns as-is, a missing one mints (recorded in
// created). StartSession stays unexpected: the trigger adapters never
// archive.
func (m *fakeAgentsManager) SessionForInbound(ctx context.Context, agentID string) (sessions.Session, error) {
	if m.createErr != nil {
		return sessions.Session{}, m.createErr
	}
	if m.skipPersist {
		return sessions.Session{ID: "ghost", AgentID: agentID}, nil
	}
	if sess, ok, err := m.sessions.LiveSession(ctx, agentID); err != nil {
		return sessions.Session{}, err
	} else if ok {
		return sess, nil
	}
	sess, err := m.sessions.CreateSession(ctx, agentID, "")
	if err != nil {
		return sessions.Session{}, err
	}
	m.created = append(m.created, sess.ID)
	return sess, nil
}
func (m *fakeAgentsManager) StartSession(context.Context, string) (sessions.Session, error) {
	return sessions.Session{}, panicUnexpected()
}
func (m *fakeAgentsManager) ResumeSession(context.Context, string, string) (sessions.Session, error) {
	return sessions.Session{}, panicUnexpected()
}
func (m *fakeAgentsManager) CompactSession(context.Context, string) (agents.CompactResult, error) {
	return agents.CompactResult{}, panicUnexpected()
}

func (m *fakeAgentsManager) Submit(_ context.Context, req agents.SendRequest) (*agents.Turn, error) {
	if m.submitErr != nil {
		return nil, m.submitErr
	}
	if m.busy[req.SessionID] {
		return nil, agents.ErrTurnInProgress
	}
	// Accepted submits only: the log mirrors what production Submit
	// accepts, so queue-drain assertions count real dispatches.
	m.submits = append(m.submits, req)
	if m.turn != nil {
		return m.turn, nil
	}
	return &agents.Turn{}, nil
}

func (m *fakeAgentsManager) Send(context.Context, string, string, ...string) (*agents.Turn, error) {
	return nil, panicUnexpected()
}
func (m *fakeAgentsManager) Regenerate(context.Context, string, string) (*agents.Turn, error) {
	return nil, panicUnexpected()
}
func (m *fakeAgentsManager) Subscribe(context.Context, string) (agents.Subscription, error) {
	return nil, panicUnexpected()
}
func (m *fakeAgentsManager) Resync(context.Context, string) error {
	return panicUnexpected()
}
func (m *fakeAgentsManager) ContextUsage(context.Context, string) (agents.ContextUsage, error) {
	return agents.ContextUsage{}, panicUnexpected()
}
func (m *fakeAgentsManager) Cancel(context.Context, string) error { return panicUnexpected() }
func (m *fakeAgentsManager) ResolveApproval(context.Context, string, string, bool) error {
	return panicUnexpected()
}
func (m *fakeAgentsManager) ResolveInput(context.Context, string, string, string, string, bool, string) error {
	return panicUnexpected()
}
func (m *fakeAgentsManager) BeginTakeover(context.Context, string, string) (agents.BeginTakeoverResult, error) {
	return agents.BeginTakeoverResult{}, panicUnexpected()
}
func (m *fakeAgentsManager) BeginTakeoverViaClient(context.Context, string, string) error {
	return panicUnexpected()
}
func (m *fakeAgentsManager) ResolveAttention(context.Context, string, string, string) error {
	return panicUnexpected()
}

// Busy reads the armed busy map: the busy-queue's lost-wakeup guard probes
// it after an enqueue.
func (m *fakeAgentsManager) Busy(_ context.Context, sessionID string) bool {
	return m.busy[sessionID]
}
func (m *fakeAgentsManager) TurnState(context.Context, string) (bool, string) {
	panicUnexpected()
	return false, ""
}
func (m *fakeAgentsManager) RunningSessions(context.Context) []string {
	panicUnexpected()
	return nil
}
func (m *fakeAgentsManager) ParkedSessions(context.Context) []string {
	panicUnexpected()
	return nil
}

// SubmitGroup and SummarizeText are no-op interface fillers: the schedule
// adapter paths under test never group-dispatch or summarize.
func (m *fakeAgentsManager) SubmitGroup(context.Context, agents.GroupTurnRequest) (*agents.Turn, error) {
	return nil, nil
}
func (m *fakeAgentsManager) SummarizeText(context.Context, string, string, string) (string, error) {
	return "", nil
}

func panicUnexpected() error {
	panic("unexpected call")
}

// armTurn makes Submit return a real, finishable Turn carrying id. The
// returned func resolves it with the given terminal outcome — the same
// writes the runtime's unexported finish performs, done reflectively here
// because agents.Turn's fields (and finish) are unexported.
func (m *fakeAgentsManager) armTurn(t *testing.T, id string) func(error) {
	t.Helper()
	turn := &agents.Turn{}
	v := reflect.ValueOf(turn).Elem()
	setTurnField(t, v, "id", id)
	done := make(chan struct{})
	setTurnField(t, v, "done", done)
	m.turn = turn
	return func(err error) {
		setTurnField(t, v, "err", err)
		close(done)
	}
}

// setTurnField writes one unexported agents.Turn field for the controllable
// turn armTurn builds; tests never touch live runtime turns. A nil val (the
// completed outcome) writes the field's zero value.
func setTurnField(t *testing.T, v reflect.Value, name string, val any) {
	t.Helper()
	f := v.FieldByName(name)
	require.True(t, f.IsValid(), "agents.Turn has no field %q", name)
	rv := reflect.ValueOf(val)
	if !rv.IsValid() {
		rv = reflect.Zero(f.Type())
	}
	reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Set(rv.Convert(f.Type()))
}

// syncBuffer is a race-safe buffer for capturing the default logger's
// output: the adapter's announce goroutine writes it while the test reads.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// announceCall is one AnnounceRunCompletion invocation's recorded shape.
type announceCall struct {
	scheduleName string
	outcome      string
	excerpt      string
}

// fakeAnnouncer records announcements on a channel so tests wait for the
// adapter's goroutine deterministically instead of polling.
type fakeAnnouncer struct {
	err   error
	calls chan announceCall
}

func newFakeAnnouncer() *fakeAnnouncer {
	return &fakeAnnouncer{calls: make(chan announceCall, 8)}
}

func (a *fakeAnnouncer) AnnounceRunCompletion(_ context.Context, scheduleName, outcome, excerpt string) error {
	a.calls <- announceCall{scheduleName: scheduleName, outcome: outcome, excerpt: excerpt}
	return a.err
}

// waitCall returns the next recorded announcement, failing the test when the
// announcer goroutine never calls.
func (a *fakeAnnouncer) waitCall(t *testing.T) announceCall {
	t.Helper()
	select {
	case c := <-a.calls:
		return c
	case <-time.After(2 * time.Second):
		t.Fatal("completion announce never arrived")
		return announceCall{}
	}
}

// newScheduleRuns wires the adapter over the fake manager and the real
// sessions service over the fake store.
func newScheduleRuns(t *testing.T) (*scheduleRuns, *fakeAgentsManager) {
	t.Helper()
	svc := sessions.NewService(fake.New())
	mgr := &fakeAgentsManager{sessions: svc, busy: make(map[string]bool)}
	return &scheduleRuns{runtime: mgr, sessions: svc}, mgr
}

// newAnnouncingScheduleRuns binds a fake announcer and creates the titled
// scheduled session the fire path's Create produces, returning its id.
func newAnnouncingScheduleRuns(t *testing.T) (*scheduleRuns, *fakeAgentsManager, *fakeAnnouncer, string) {
	t.Helper()
	runs, mgr := newScheduleRuns(t)
	ann := newFakeAnnouncer()
	runs.announcer = ann
	id, err := runs.Create(context.Background(), "agt-1", "Standup — 09:00")
	require.NoError(t, err)
	return runs, mgr, ann, id
}

func TestScheduleRuns_Create_TitlesSessionAndReturnsID(t *testing.T) {
	runs, mgr := newScheduleRuns(t)

	id, err := runs.Create(context.Background(), "agt-1", "Standup — 2026-10-21 09:00")
	require.NoError(t, err)
	require.Equal(t, id, mgr.created[0], "an agent with no thread mints one")

	// The title was set BEFORE returning (the runner only auto-titles
	// untitled sessions), so the persisted session carries it.
	sess, err := runs.sessions.Session(context.Background(), id)
	require.NoError(t, err)
	require.Equal(t, "agt-1", sess.AgentID)
	require.Equal(t, "Standup — 2026-10-21 09:00", sess.Title)
}

// TestScheduleRuns_Create_ExistingThreadKeepsTitle pins the task 2.2
// re-point's title rule: a fire landing on the agent's existing live thread
// adopts it — same session id, title untouched.
func TestScheduleRuns_Create_ExistingThreadKeepsTitle(t *testing.T) {
	runs, mgr := newScheduleRuns(t)
	ctx := context.Background()

	sess, err := mgr.sessions.CreateSession(ctx, "agt-1", "")
	require.NoError(t, err)
	require.NoError(t, mgr.sessions.SetTitle(ctx, sess.ID, "Daily chat"))

	id, err := runs.Create(ctx, "agt-1", "Standup — 2026-10-21 09:00")
	require.NoError(t, err)
	require.Equal(t, sess.ID, id, "the fire lands in the live thread")
	require.Empty(t, mgr.created, "no mint for an existing thread")

	got, err := runs.sessions.Session(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "Daily chat", got.Title, "an existing thread is never retitled")
}

// TestScheduleRuns_Submit_BusyThreadQueuesInArrivalOrder pins the task 2.2
// queueing rule: an overlapping fire's prompt queues while the shared
// thread is busy — lost nothing, outcome still ran — and submits in
// arrival order when the in-flight turn's terminal triggers the drain.
func TestScheduleRuns_Submit_BusyThreadQueuesInArrivalOrder(t *testing.T) {
	runs, mgr := newScheduleRuns(t)
	ctx := context.Background()

	id, err := runs.Create(ctx, "agt-1", "Standup — 09:00")
	require.NoError(t, err)

	require.NoError(t, runs.Submit(ctx, id, "first fire"))
	require.Len(t, mgr.submits, 1)
	mgr.busy[id] = true // the submitted turn holds the thread's busy slot

	require.NoError(t, runs.Submit(ctx, id, "overlapping fire"),
		"queueing never fails the fire")
	require.Len(t, mgr.submits, 1, "a busy thread defers the fire")

	// The runtime's turn-finished trigger (Assemble wires it) drains
	// deterministically — no sleeps.
	mgr.busy[id] = false
	runs.turnFinished(id)

	require.Len(t, mgr.submits, 2)
	require.Equal(t, "first fire", mgr.submits[0].Message)
	require.Equal(t, "overlapping fire", mgr.submits[1].Message, "FIFO order")
	require.Equal(t, id, mgr.submits[1].SessionID, "the queued fire lands in the same thread")
	require.Equal(t, hooks.OriginScheduler, mgr.submits[1].Origin)
}

// TestScheduleRuns_Submit_QueuedFireWaitsOutAForeignTurn pins the
// busy-again path: a drain trigger landing while the thread is claimed
// again (a foreign turn raced in) returns the entry to the head; the next
// trigger retries it.
func TestScheduleRuns_Submit_QueuedFireWaitsOutAForeignTurn(t *testing.T) {
	runs, mgr := newScheduleRuns(t)
	ctx := context.Background()

	id, err := runs.Create(ctx, "agt-1", "Standup — 09:00")
	require.NoError(t, err)
	require.NoError(t, runs.Submit(ctx, id, "first fire"))
	mgr.busy[id] = true
	require.NoError(t, runs.Submit(ctx, id, "second fire"))

	runs.turnFinished(id) // the thread was claimed again: retry on the next trigger
	require.Len(t, mgr.submits, 1, "the queued fire waits out the foreign turn")

	mgr.busy[id] = false
	runs.turnFinished(id)
	require.Len(t, mgr.submits, 2)
	require.Equal(t, "second fire", mgr.submits[1].Message, "the queued prompt was not lost")
}

// TestScheduleRuns_Submit_QueuedFireAnnouncesCompletion pins the announce
// parity: a queued run's completion announces exactly like a direct one —
// the drain's submit arms the same background announcement.
func TestScheduleRuns_Submit_QueuedFireAnnouncesCompletion(t *testing.T) {
	runs, mgr, ann, id := newAnnouncingScheduleRuns(t)
	finish := mgr.armTurn(t, "turn-1")
	ctx := context.Background()

	require.NoError(t, runs.Submit(ctx, id, "first fire"))
	mgr.busy[id] = true
	require.NoError(t, runs.Submit(ctx, id, "queued fire"))
	mgr.busy[id] = false
	runs.turnFinished(id)
	finish(nil)

	// Both fires announce through the one armed turn's terminal.
	c1 := ann.waitCall(t)
	require.Equal(t, "completed", c1.outcome)
	c2 := ann.waitCall(t)
	require.Equal(t, "completed", c2.outcome)
}

func TestScheduleRuns_Create_WrapsErrors(t *testing.T) {
	t.Run("create session", func(t *testing.T) {
		runs, mgr := newScheduleRuns(t)
		mgr.createErr = errInject

		id, err := runs.Create(context.Background(), "agt-1", "title")
		require.Empty(t, id)
		require.ErrorIs(t, err, errInject)
		require.Contains(t, err.Error(), "create scheduled session")
	})

	t.Run("set title", func(t *testing.T) {
		runs, mgr := newScheduleRuns(t)
		mgr.skipPersist = true // the returned session does not exist downstream

		id, err := runs.Create(context.Background(), "agt-1", "title")
		require.Empty(t, id)
		require.Contains(t, err.Error(), "title scheduled session")
	})
}

func TestScheduleRuns_Submit_SendsSchedulerOrigin(t *testing.T) {
	runs, mgr := newScheduleRuns(t)

	require.NoError(t, runs.Submit(context.Background(), "sess-1", "summarize the standup"))
	require.Len(t, mgr.submits, 1)
	req := mgr.submits[0]
	require.Equal(t, "sess-1", req.SessionID)
	require.Equal(t, "summarize the standup", req.Message)
	require.Empty(t, req.AttachmentKeys)
	require.Equal(t, hooks.OriginScheduler, req.Origin)
}

func TestScheduleRuns_Submit_WrapsErrors(t *testing.T) {
	runs, mgr := newScheduleRuns(t)
	mgr.submitErr = errInject

	err := runs.Submit(context.Background(), "sess-1", "prompt")
	require.ErrorIs(t, err, errInject)
	require.Contains(t, err.Error(), fmt.Sprintf("submit scheduled run for session %s", "sess-1"))
}

func TestScheduleRuns_Submit_NilAnnouncerIsInert(t *testing.T) {
	runs, mgr := newScheduleRuns(t)

	id, err := runs.Create(context.Background(), "agt-1", "Standup — 09:00")
	require.NoError(t, err)
	finish := mgr.armTurn(t, "turn-1")

	require.NoError(t, runs.Submit(context.Background(), id, "prompt"))
	finish(nil) // no announcer bound: resolving the turn must not announce or panic
}

func TestScheduleRuns_Submit_AnnouncesCompletionAfterDone(t *testing.T) {
	runs, mgr, ann, id := newAnnouncingScheduleRuns(t)
	finish := mgr.armTurn(t, "turn-1")
	require.NoError(t, runs.sessions.Append(context.Background(), id, []sessions.Event{
		{TurnID: "turn-0", Kind: sessions.KindAssistantMessage, Text: "an earlier turn's reply"},
		{TurnID: "turn-1", Kind: sessions.KindAssistantMessage, Text: "standup posted"},
	}))

	require.NoError(t, runs.Submit(context.Background(), id, "post the standup"))

	// The turn has not resolved yet, so the goroutine must still be waiting
	// on Done (deterministic: done only closes at finish).
	select {
	case c := <-ann.calls:
		t.Fatalf("announced before Done: %+v", c)
	case <-time.After(25 * time.Millisecond):
	}

	finish(nil)

	c := ann.waitCall(t)
	require.Equal(t, "Standup — 09:00", c.scheduleName)
	require.Equal(t, "completed", c.outcome)
	require.Equal(t, "standup posted", c.excerpt) // this turn's reply, not turn-0's
}

func TestScheduleRuns_Submit_AnnounceExcerptTruncatedTo400Runes(t *testing.T) {
	runs, mgr, ann, id := newAnnouncingScheduleRuns(t)
	finish := mgr.armTurn(t, "turn-1")
	require.NoError(t, runs.sessions.Append(context.Background(), id, []sessions.Event{
		{TurnID: "turn-1", Kind: sessions.KindAssistantMessage, Text: strings.Repeat("日", maxExcerptRunes+50)},
	}))

	require.NoError(t, runs.Submit(context.Background(), id, "prompt"))
	finish(nil)

	c := ann.waitCall(t)
	require.Len(t, []rune(c.excerpt), maxExcerptRunes)
}

func TestTruncateRunes_NeverSplitsARune(t *testing.T) {
	t.Run("shorter strings pass through", func(t *testing.T) {
		require.Equal(t, "done", truncateRunes("done", maxExcerptRunes))
	})

	t.Run("exactly max is unchanged", func(t *testing.T) {
		s := strings.Repeat("x", maxExcerptRunes)
		require.Equal(t, s, truncateRunes(s, maxExcerptRunes))
	})

	t.Run("ascii overflow clips to max", func(t *testing.T) {
		got := truncateRunes(strings.Repeat("x", maxExcerptRunes+1), maxExcerptRunes)
		require.Len(t, got, maxExcerptRunes)
	})

	t.Run("multibyte overflow clips to max runes", func(t *testing.T) {
		got := truncateRunes(strings.Repeat("日", maxExcerptRunes+1), maxExcerptRunes)
		require.Len(t, []rune(got), maxExcerptRunes)
	})
}

func TestScheduleRuns_Submit_AnnouncerErrorIsLoggedAndSwallowed(t *testing.T) {
	runs, mgr, ann, id := newAnnouncingScheduleRuns(t)
	ann.err = errInject

	// Capture the default logger: the failure must surface in the log, not
	// vanish. Nothing in this package runs parallel, so the swap is safe.
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	finish := mgr.armTurn(t, "turn-1")
	require.NoError(t, runs.Submit(context.Background(), id, "prompt"))
	finish(nil)

	c := ann.waitCall(t)
	require.Equal(t, "completed", c.outcome)
	// The log lands after AnnounceRunCompletion returns, which is
	// asynchronous to the recorded call received above.
	require.Eventually(t, func() bool {
		return strings.Contains(buf.String(), "completion announce failed") &&
			strings.Contains(buf.String(), errInject.Error())
	}, 2*time.Second, 5*time.Millisecond, "the announcer failure was logged")
}

func TestScheduleRuns_Submit_AnnouncesFailedAndCancelledOutcomes(t *testing.T) {
	t.Run("failed turn announces the failure text as excerpt", func(t *testing.T) {
		runs, mgr, ann, id := newAnnouncingScheduleRuns(t)
		finish := mgr.armTurn(t, "turn-1")

		require.NoError(t, runs.Submit(context.Background(), id, "prompt"))
		finish(errInject)

		c := ann.waitCall(t)
		require.Equal(t, "failed", c.outcome)
		// No assistant message exists; the terminal error is the only
		// content a failed run can announce.
		require.Equal(t, errInject.Error(), c.excerpt)
	})

	t.Run("cancelled turn announces cancelled", func(t *testing.T) {
		runs, mgr, ann, id := newAnnouncingScheduleRuns(t)
		finish := mgr.armTurn(t, "turn-1")

		require.NoError(t, runs.Submit(context.Background(), id, "prompt"))
		finish(agents.ErrTurnCancelled)

		c := ann.waitCall(t)
		require.Equal(t, "cancelled", c.outcome)
		require.Empty(t, c.excerpt)
	})
}

func TestScheduleRuns_Submit_AnnounceSkippedWhenSessionUnreadable(t *testing.T) {
	runs, mgr := newScheduleRuns(t)
	ann := newFakeAnnouncer()
	runs.announcer = ann
	finish := mgr.armTurn(t, "turn-1")

	// The session id was never registered with the sessions service (the
	// skipPersist path): best-effort means log and drop, never call.
	require.NoError(t, runs.Submit(context.Background(), "ghost", "prompt"))
	finish(nil)

	select {
	case c := <-ann.calls:
		t.Fatalf("announced for an unreadable session: %+v", c)
	case <-time.After(25 * time.Millisecond):
	}
}
