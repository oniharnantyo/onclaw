package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/attachments"
	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
	"github.com/oniharnantyo/buddies/internal/workspaces"
)

// fakeSubscription is a hand-written agents.Subscription stand-in backed by
// an unbuffered channel.
type fakeSubscription struct {
	mu     sync.Mutex
	events chan sessions.Event
	closed bool
}

func newFakeSubscription() *fakeSubscription {
	return &fakeSubscription{events: make(chan sessions.Event)}
}

func (s *fakeSubscription) Events() <-chan sessions.Event { return s.events }

func (s *fakeSubscription) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.events)
}

func (s *fakeSubscription) emit(ev sessions.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.events <- ev
}

// fakeAgentManager is a hand-written agents.Manager fake for the
// session-registry and subscription paths. Send and Submit support only the
// failure path: a successful send needs a real *agents.Turn, which is
// exercised in TestChatService_Send_ReturnsTurnID against the real runtime.
type fakeAgentManager struct {
	mu   sync.Mutex
	subs map[string][]*fakeSubscription

	createSessionErr error
	subscribeErr     error
	sendErr          error
	regenerateErr    error
	cancelErr        error
	resolveErr       error
	resyncErr        error

	resolveInputErr       error
	beginTakeoverErr      error
	beginTakeoverStreamID string
	resolveAttentionErr   error

	contextUsage    agents.ContextUsage
	contextUsageErr error

	// inboundSession is what SessionForInbound resolves (the live-thread
	// seam); archiveResult and archiveErr back the ArchiveSession mapping,
	// and archived records the agents whose thread archived.
	inboundSession sessions.Session
	archiveResult  agents.ArchiveResult
	archiveErr     error
	archived       []string

	// compactResult and compactErr back the CompactSession mapping, and
	// compacted records the sessions whose compaction was requested.
	compactResult agents.CompactResult
	compactErr    error
	compacted     []string

	cancelled         []string
	resolvedApprove   []string
	resolvedDeny      []string
	resolvedIDs       []string
	regenerated       []string
	resolvedInputs    []string // "session|interrupt|text|identifier|savedAs|savedLoginID"
	begunTakeovers    []string // "session|interrupt"
	resolvedAttention []string // "session|interrupt|outcome"
	resynced          []string // session ids, in call order
	busy              map[string]bool
	running           []string
	parked            []string
}

func newFakeAgentManager() *fakeAgentManager {
	return &fakeAgentManager{subs: make(map[string][]*fakeSubscription), busy: make(map[string]bool)}
}

func (m *fakeAgentManager) CreateSession(_ context.Context, agentID string) (sessions.Session, error) {
	if m.createSessionErr != nil {
		return sessions.Session{}, m.createSessionErr
	}
	return sessions.Session{ID: "session-" + agentID, AgentID: agentID}, nil
}

// SessionForInbound answers the fake's resolved live thread: when
// inboundSession carries one, CreateSession must adopt it as-is (the
// desktop joins the thread another surface minted); otherwise it mirrors
// CreateSession's shape so the existing session-registry tests read
// unchanged.
func (m *fakeAgentManager) SessionForInbound(_ context.Context, agentID string) (sessions.Session, error) {
	if m.createSessionErr != nil {
		return sessions.Session{}, m.createSessionErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.inboundSession.ID != "" {
		return m.inboundSession, nil
	}
	return sessions.Session{ID: "session-" + agentID, AgentID: agentID}, nil
}

// ArchiveSession records the archived agent and answers the fake's archive
// result; archiveErr injects the guarded refusals.
func (m *fakeAgentManager) ArchiveSession(_ context.Context, agentID string) (agents.ArchiveResult, error) {
	if m.archiveErr != nil {
		return agents.ArchiveResult{}, m.archiveErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.archived = append(m.archived, agentID)
	return m.archiveResult, nil
}

// CompactSession records the compacted session and answers the fake's
// compact result; compactErr injects the guarded refusals and summarizer
// failures.
func (m *fakeAgentManager) CompactSession(_ context.Context, sessionID string) (agents.CompactResult, error) {
	if m.compactErr != nil {
		return agents.CompactResult{}, m.compactErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.compacted = append(m.compacted, sessionID)
	return m.compactResult, nil
}

func (m *fakeAgentManager) Send(_ context.Context, _, _ string, _ ...string) (*agents.Turn, error) {
	if m.sendErr != nil {
		return nil, m.sendErr
	}
	return nil, errors.New("fakeAgentManager: successful Send not supported; use the real runtime")
}

func (m *fakeAgentManager) Submit(_ context.Context, _ agents.SendRequest) (*agents.Turn, error) {
	if m.sendErr != nil {
		return nil, m.sendErr
	}
	return nil, errors.New("fakeAgentManager: successful Submit not supported; use the real runtime")
}

// SubmitGroup and SummarizeText are no-op interface fillers: the session
// registry and subscription paths under test never group-dispatch or
// summarize.
func (m *fakeAgentManager) SubmitGroup(_ context.Context, _ agents.GroupTurnRequest) (*agents.Turn, error) {
	return nil, nil
}

func (m *fakeAgentManager) SummarizeText(_ context.Context, _, _, _ string) (string, error) {
	return "", nil
}

func (m *fakeAgentManager) Regenerate(_ context.Context, sessionID, turnID string) (*agents.Turn, error) {
	if m.regenerateErr != nil {
		return nil, m.regenerateErr
	}
	m.mu.Lock()
	m.regenerated = append(m.regenerated, sessionID+"|"+turnID)
	m.mu.Unlock()
	return nil, errors.New("fakeAgentManager: successful Regenerate not supported; use the real runtime")
}

func (m *fakeAgentManager) Busy(_ context.Context, sessionID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.busy[sessionID]
}

func (m *fakeAgentManager) TurnState(_ context.Context, sessionID string) (bool, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy[sessionID] {
		return true, "turn-" + sessionID
	}
	return false, ""
}

func (m *fakeAgentManager) RunningSessions(_ context.Context) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.running...)
}

func (m *fakeAgentManager) ParkedSessions(_ context.Context) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.parked...)
}

func (m *fakeAgentManager) Subscribe(_ context.Context, sessionID string) (agents.Subscription, error) {
	if m.subscribeErr != nil {
		return nil, m.subscribeErr
	}
	sub := newFakeSubscription()
	m.mu.Lock()
	m.subs[sessionID] = append(m.subs[sessionID], sub)
	m.mu.Unlock()
	return sub, nil
}

func (m *fakeAgentManager) Resync(_ context.Context, sessionID string) error {
	if m.resyncErr != nil {
		return m.resyncErr
	}
	m.mu.Lock()
	m.resynced = append(m.resynced, sessionID)
	m.mu.Unlock()
	return nil
}

func (m *fakeAgentManager) ContextUsage(_ context.Context, _ string) (agents.ContextUsage, error) {
	return m.contextUsage, m.contextUsageErr
}

func (m *fakeAgentManager) Cancel(_ context.Context, sessionID string) error {
	if m.cancelErr != nil {
		return m.cancelErr
	}
	m.mu.Lock()
	m.cancelled = append(m.cancelled, sessionID)
	m.mu.Unlock()
	return nil
}

func (m *fakeAgentManager) ResolveApproval(_ context.Context, sessionID, interruptID string, approved bool) error {
	if m.resolveErr != nil {
		return m.resolveErr
	}
	m.mu.Lock()
	m.resolvedIDs = append(m.resolvedIDs, sessionID+"|"+interruptID)
	if approved {
		m.resolvedApprove = append(m.resolvedApprove, interruptID)
	} else {
		m.resolvedDeny = append(m.resolvedDeny, interruptID)
	}
	m.mu.Unlock()
	return nil
}

func (m *fakeAgentManager) ResolveInput(_ context.Context, sessionID, interruptID, text, identifier string, savedAs bool, savedLoginID string) error {
	if m.resolveInputErr != nil {
		return m.resolveInputErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resolvedInputs = append(m.resolvedInputs,
		fmt.Sprintf("%s|%s|%s|%s|%t|%s", sessionID, interruptID, text, identifier, savedAs, savedLoginID))
	return nil
}

func (m *fakeAgentManager) BeginTakeover(_ context.Context, sessionID, interruptID string) (agents.BeginTakeoverResult, error) {
	if m.beginTakeoverErr != nil {
		return agents.BeginTakeoverResult{}, m.beginTakeoverErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.begunTakeovers = append(m.begunTakeovers, sessionID+"|"+interruptID)
	return agents.BeginTakeoverResult{StreamSessionID: m.beginTakeoverStreamID}, nil
}

func (m *fakeAgentManager) BeginTakeoverViaClient(_ context.Context, sessionID, interruptID string) error {
	if m.beginTakeoverErr != nil {
		return m.beginTakeoverErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.begunTakeovers = append(m.begunTakeovers, "client|"+sessionID+"|"+interruptID)
	return nil
}

func (m *fakeAgentManager) ResolveAttention(_ context.Context, sessionID, interruptID, outcome string) error {
	if m.resolveAttentionErr != nil {
		return m.resolveAttentionErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resolvedAttention = append(m.resolvedAttention, sessionID+"|"+interruptID+"|"+outcome)
	return nil
}

// emit delivers ev to every subscription of the session.
func (m *fakeAgentManager) emit(sessionID string, ev sessions.Event) {
	m.mu.Lock()
	subs := append([]*fakeSubscription(nil), m.subs[sessionID]...)
	m.mu.Unlock()
	for _, sub := range subs {
		sub.emit(ev)
	}
}

// subscriptionAt returns the i-th subscription created for the session.
func (m *fakeAgentManager) subscriptionAt(t *testing.T, sessionID string, i int) *fakeSubscription {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	require.Greater(t, len(m.subs[sessionID]), i)
	return m.subs[sessionID][i]
}

// fakeSessionsService is a hand-written sessions.Service fake covering the
// chat service's registry and transcript paths; registry reads delegate to
// the store fake.
type fakeSessionsService struct {
	store store.Store
	// events, when non-nil, replaces the default transcript the Events
	// returns — the browser-attention tests stage input_required payloads.
	events []sessions.Event
}

func (s *fakeSessionsService) CreateSession(ctx context.Context, agentID, title string) (sessions.Session, error) {
	session := &store.Session{AgentID: agentID, Title: title}
	if err := s.store.Sessions().Create(ctx, session); err != nil {
		return sessions.Session{}, err
	}
	return *session, nil
}

func (s *fakeSessionsService) Session(ctx context.Context, id string) (sessions.Session, error) {
	row, err := s.store.Sessions().ByID(ctx, id)
	if err != nil {
		return sessions.Session{}, err
	}
	return *row, nil
}

func (s *fakeSessionsService) SessionsByAgent(ctx context.Context, agentID string) ([]sessions.Session, error) {
	return s.store.Sessions().ListByAgent(ctx, agentID)
}

func (s *fakeSessionsService) AllSessions(ctx context.Context) ([]sessions.Session, error) {
	rows, err := s.store.Sessions().List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]sessions.Session, 0, len(rows))
	for _, row := range rows {
		out = append(out, row)
	}
	return out, nil
}

func (s *fakeSessionsService) LiveSession(ctx context.Context, agentID string) (sessions.Session, bool, error) {
	row, err := s.store.Sessions().LiveByAgent(ctx, agentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return sessions.Session{}, false, nil
		}
		return sessions.Session{}, false, err
	}
	return *row, true, nil
}

func (s *fakeSessionsService) Archive(ctx context.Context, id string) error {
	return s.store.Sessions().Archive(ctx, id, time.Time{})
}

func (s *fakeSessionsService) SetTitle(ctx context.Context, id, title string) error {
	return s.store.Sessions().SetTitle(ctx, id, title)
}

func (s *fakeSessionsService) SetOverrides(ctx context.Context, id, model, effort string) error {
	return s.store.Sessions().SetOverrides(ctx, id, model, effort)
}

func (s *fakeSessionsService) Append(_ context.Context, _ string, _ []sessions.Event) error {
	return nil
}

func (s *fakeSessionsService) Events(_ context.Context, sessionID string) ([]sessions.Event, error) {
	if s.events != nil {
		return s.events, nil
	}
	return []sessions.Event{{
		ID:         "ev1",
		TurnID:     "turn1",
		Kind:       sessions.KindUserMessage,
		OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Text:       "hello from " + sessionID,
	}}, nil
}

func (s *fakeSessionsService) EventsPage(_ context.Context, sessionID string, _ int64, _ int) ([]sessions.Event, error) {
	return s.Events(nil, sessionID)
}

func (s *fakeSessionsService) Delete(_ context.Context, _ string) error { return nil }

func (s *fakeSessionsService) SaveCheckpoint(_ context.Context, _ string, _ sessions.Checkpoint) error {
	return nil
}

func (s *fakeSessionsService) Checkpoint(_ context.Context, _ string) (sessions.Checkpoint, bool, error) {
	return sessions.Checkpoint{}, false, nil
}

// newTestChatService wires a ChatService over the given manager and session
// service with throwaway attachment and workspace roots; the attachment and
// workspace-preview surfaces are exercised by their own tests against real
// stores, these cases only need the delegation paths.
func newTestChatService(t *testing.T, turns agents.Manager, fakes sessions.Service, emitter Emitter) *ChatService {
	t.Helper()
	st := fake.New()
	return NewChatService(turns, fakes, emitter, st,
		attachments.NewStore(t.TempDir(), st.Attachments()),
		workspaces.NewManager(t.TempDir()))
}

func TestChatService_CreateSession_Success(t *testing.T) {
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	session, err := svc.CreateSession(context.Background(), "agent1")
	require.NoError(t, err)
	require.Equal(t, "session-agent1", session.ID)
	require.Equal(t, "agent1", session.AgentID)
}

func TestChatService_CreateSession_DelegatesError(t *testing.T) {
	turns := newFakeAgentManager()
	turns.createSessionErr = store.ErrNotFound
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	_, err := svc.CreateSession(context.Background(), "missing")
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestChatService_CreateSession_AdoptsLiveThread pins the desktop send
// path's re-point (adopt-single-thread-per-agent design D3): when another
// surface — a telegram message, a scheduled fire — minted first, the
// resolved live thread returns as-is and no second session races in.
func TestChatService_CreateSession_AdoptsLiveThread(t *testing.T) {
	turns := newFakeAgentManager()
	turns.inboundSession = sessions.Session{ID: "live-thread", AgentID: "agent1"}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	session, err := svc.CreateSession(context.Background(), "agent1")
	require.NoError(t, err)
	require.Equal(t, "live-thread", session.ID)
	require.Equal(t, "agent1", session.AgentID)
}

// TestChatService_ArchiveSession_MapsResult pins the desktop /new surface
// (adopt-single-thread-per-agent design D5): the runtime's archive result —
// the tidy flush's outcome and its note — maps onto the frontend's render
// shape.
func TestChatService_ArchiveSession_MapsResult(t *testing.T) {
	turns := newFakeAgentManager()
	turns.archiveResult = agents.ArchiveResult{
		Flushed: true,
		Note:    "tidied: the conversation was summarized before archiving",
	}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	res, err := svc.ArchiveSession(context.Background(), "agent1")
	require.NoError(t, err)
	require.True(t, res.Flushed)
	require.Equal(t, "tidied: the conversation was summarized before archiving", res.Note)
	require.Equal(t, []string{"agent1"}, turns.archived)
}

// TestChatService_ArchiveSession_BusyRefusal pins the guard mapping: the
// busy refusal surfaces as its sentinel (the delete guard's precedent) so
// the frontend can distinguish it and render the reason.
func TestChatService_ArchiveSession_BusyRefusal(t *testing.T) {
	turns := newFakeAgentManager()
	turns.archiveErr = fmt.Errorf("archive session: %w", agents.ErrArchiveBusy)
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	_, err := svc.ArchiveSession(context.Background(), "agent1")
	require.ErrorIs(t, err, agents.ErrArchiveBusy)
	require.Empty(t, turns.archived, "a refusal archives nothing")
}

// TestChatService_ArchiveSession_ApprovalPendingRefusal pins the distinct
// "waiting on you" refusal: the sentinel carries through and the wrapped
// text names the parked approval's command.
func TestChatService_ArchiveSession_ApprovalPendingRefusal(t *testing.T) {
	turns := newFakeAgentManager()
	turns.archiveErr = fmt.Errorf("archive session: %w: awaiting approval of %q",
		agents.ErrArchiveApprovalPending, "rm -rf /tmp/scratch")
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	_, err := svc.ArchiveSession(context.Background(), "agent1")
	require.ErrorIs(t, err, agents.ErrArchiveApprovalPending)
	require.Contains(t, err.Error(), "rm -rf /tmp/scratch", "the refusal names the pending approval")
	require.Empty(t, turns.archived, "a refusal archives nothing")
}

// TestChatService_CompactSession_MapsResult pins the /compact surface
// (add-manual-compaction task 1.2): the runtime's compact result — whether
// it ran and its note — maps onto the frontend's render shape.
func TestChatService_CompactSession_MapsResult(t *testing.T) {
	turns := newFakeAgentManager()
	turns.compactResult = agents.CompactResult{
		Compacted: true,
		Note:      "compacted: the conversation was summarized",
	}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	res, err := svc.CompactSession(context.Background(), "s1")
	require.NoError(t, err)
	require.True(t, res.Compacted)
	require.Equal(t, "compacted: the conversation was summarized", res.Note)
	require.Equal(t, []string{"s1"}, turns.compacted)
}

// TestChatService_CompactSession_BusyRefusal pins the guard mapping: the
// busy refusal surfaces as its sentinel (the archive guard's precedent) so
// the frontend can distinguish it and render the reason.
func TestChatService_CompactSession_BusyRefusal(t *testing.T) {
	turns := newFakeAgentManager()
	turns.compactErr = fmt.Errorf("compact session: %w", agents.ErrCompactBusy)
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	_, err := svc.CompactSession(context.Background(), "s1")
	require.ErrorIs(t, err, agents.ErrCompactBusy)
	require.Contains(t, err.Error(), "the session has a turn in flight")
	require.Empty(t, turns.compacted, "a refusal compacts nothing")
}

// TestChatService_CompactSession_ApprovalPendingRefusal pins the distinct
// "waiting on you" refusal: the sentinel carries through and the wrapped
// text names the parked approval's command.
func TestChatService_CompactSession_ApprovalPendingRefusal(t *testing.T) {
	turns := newFakeAgentManager()
	turns.compactErr = fmt.Errorf("compact session: %w: awaiting approval of %q",
		agents.ErrCompactApprovalPending, "rm -rf /tmp/scratch")
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	_, err := svc.CompactSession(context.Background(), "s1")
	require.ErrorIs(t, err, agents.ErrCompactApprovalPending)
	require.Contains(t, err.Error(), "the session is waiting on a pending approval")
	require.Contains(t, err.Error(), "rm -rf /tmp/scratch", "the refusal names the pending approval")
	require.Empty(t, turns.compacted, "a refusal compacts nothing")
}

// TestChatService_CompactSession_QuietNoOp pins the quiet no-op mapping:
// Compacted false with the runtime's note returns as a nil-error result
// (add-manual-compaction spec "Nothing to compact").
func TestChatService_CompactSession_QuietNoOp(t *testing.T) {
	turns := newFakeAgentManager()
	turns.compactResult = agents.CompactResult{Compacted: false, Note: "nothing to compact yet"}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	res, err := svc.CompactSession(context.Background(), "s1")
	require.NoError(t, err)
	require.False(t, res.Compacted)
	require.Equal(t, "nothing to compact yet", res.Note)
	require.Equal(t, []string{"s1"}, turns.compacted)
}

func TestChatService_Sessions_ReturnsAgentSessions(t *testing.T) {
	st := fake.New()
	session := &store.Session{AgentID: "agent1"}
	require.NoError(t, st.Sessions().Create(context.Background(), session))

	svc := newTestChatService(t, newFakeAgentManager(), &fakeSessionsService{store: st}, &recordingEmitter{})

	list, err := svc.Sessions(context.Background(), "agent1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, session.ID, list[0].ID)
}

func TestChatService_Transcript_ReplaysEvents(t *testing.T) {
	svc := newTestChatService(t, newFakeAgentManager(), &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	events, err := svc.Transcript(context.Background(), "s1")
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, sessions.KindUserMessage, events[0].Kind)
	require.Equal(t, "hello from s1", events[0].Text)
}

// TestChatService_Send_ReturnsTurnID drives Send against the real runtime:
// provider resolution happens asynchronously, so Send returns a turn id
// promptly even without a configured provider.
func TestChatService_Send_ReturnsTurnID(t *testing.T) {
	st := fake.New()
	agent := &store.Agent{Name: "Scout"}
	require.NoError(t, st.Agents().Create(context.Background(), agent))

	runtime := agents.NewManager(st)
	svc := newTestChatService(t, runtime, &fakeSessionsService{store: st}, &recordingEmitter{})

	session, err := svc.CreateSession(context.Background(), agent.ID)
	require.NoError(t, err)

	turnID, err := svc.Send(context.Background(), session.ID, "hi", nil)
	require.NoError(t, err)
	require.NotEmpty(t, turnID)
}

func TestChatService_Send_PropagatesBusy(t *testing.T) {
	turns := newFakeAgentManager()
	turns.sendErr = agents.ErrTurnInProgress
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	_, err := svc.Send(context.Background(), "s1", "hi", nil)
	require.ErrorIs(t, err, agents.ErrTurnInProgress)
}

func TestChatService_Subscribe_ForwardsSessionEvents(t *testing.T) {
	turns := newFakeAgentManager()
	emitter := &recordingEmitter{}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, emitter)

	require.NoError(t, svc.Subscribe(context.Background(), "s1"))

	want := sessions.Event{TurnID: "turn1", Kind: sessions.KindTextDelta, Text: "he"}
	turns.emit("s1", want)

	var got sessions.Event
	require.Eventually(t, func() bool {
		recorded := emitter.recorded()
		if len(recorded) == 0 {
			return false
		}
		ev, ok := recorded[len(recorded)-1].Data[0].(sessions.Event)
		require.True(t, ok)
		got = ev
		return true
	}, time.Second, time.Millisecond)

	recorded := emitter.recorded()
	require.Equal(t, SessionEventName("s1"), recorded[0].Name)
	require.Equal(t, want, got)
}

func TestChatService_Subscribe_ReplacesPrevious(t *testing.T) {
	turns := newFakeAgentManager()
	emitter := &recordingEmitter{}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, emitter)

	require.NoError(t, svc.Subscribe(context.Background(), "s1"))
	first := turns.subscriptionAt(t, "s1", 0)

	require.NoError(t, svc.Subscribe(context.Background(), "s1"))
	turns.subscriptionAt(t, "s1", 1)

	// The replaced subscription must be closed so its forwarder stops.
	select {
	case _, open := <-first.Events():
		require.False(t, open, "replaced subscription should be closed")
	case <-time.After(time.Second):
		t.Fatal("replaced subscription was not closed")
	}

	// Only the live subscription's forwarder sees the event: exactly one
	// emission reaches the emitter.
	turns.emit("s1", sessions.Event{Kind: sessions.KindTextDelta})
	require.Eventually(t, func() bool {
		return len(emitter.recorded()) == 1
	}, time.Second, time.Millisecond)
	// The replaced subscription's channel must not have been fed.
	require.Empty(t, first.Events())
}

func TestChatService_Unsubscribe_ClosesAndIsIdempotent(t *testing.T) {
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	require.NoError(t, svc.Subscribe(context.Background(), "s1"))
	sub := turns.subscriptionAt(t, "s1", 0)

	ctx := context.Background()
	require.NoError(t, svc.Unsubscribe(ctx, "s1"))
	require.NoError(t, svc.Unsubscribe(ctx, "s1")) // no-op the second time

	select {
	case _, open := <-sub.Events():
		require.False(t, open, "unsubscribed subscription should be closed")
	case <-time.After(time.Second):
		t.Fatal("unsubscribed subscription was not closed")
	}
}

func TestChatService_Subscribe_NotFound(t *testing.T) {
	turns := newFakeAgentManager()
	turns.subscribeErr = store.ErrNotFound
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	err := svc.Subscribe(context.Background(), "missing")
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestChatService_ContextUsage_Passthrough(t *testing.T) {
	turns := newFakeAgentManager()
	turns.contextUsage = agents.ContextUsage{Used: 4200, Limit: 200000}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	usage, err := svc.ContextUsage(context.Background(), "s1")
	require.NoError(t, err)
	require.Equal(t, agents.ContextUsage{Used: 4200, Limit: 200000}, usage)
}

func TestChatService_ContextUsage_PropagatesError(t *testing.T) {
	turns := newFakeAgentManager()
	turns.contextUsageErr = store.ErrNotFound
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	_, err := svc.ContextUsage(context.Background(), "missing")
	require.ErrorIs(t, err, store.ErrNotFound)
}

// TestChatService_Cancel_DelegatesToRuntime covers the bound cancel: the
// session id reaches the runtime and runtime errors propagate.
func TestChatService_Cancel_DelegatesToRuntime(t *testing.T) {
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	require.NoError(t, svc.Cancel(context.Background(), "s1"))
	require.Equal(t, []string{"s1"}, turns.cancelled)
}

// TestChatService_Resync_DelegatesToRuntime covers the bound resync
// (enhance-resumable-streams design D5): the session id reaches the runtime
// and runtime failures propagate.
func TestChatService_Resync_DelegatesToRuntime(t *testing.T) {
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	require.NoError(t, svc.Resync(context.Background(), "s1"))
	require.Equal(t, []string{"s1"}, turns.resynced)

	turns.resyncErr = errors.New("boom")
	err := svc.Resync(context.Background(), "s1")
	require.ErrorContains(t, err, "resync session")
	require.ErrorContains(t, err, "boom")
}

// TestChatService_ResolveApproval_DelegatesToRuntime covers the bound
// resolve: session, interrupt id, and decision reach the runtime; conflicts
// propagate.
func TestChatService_ResolveApproval_DelegatesToRuntime(t *testing.T) {
	turns := newFakeAgentManager()
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	require.NoError(t, svc.ResolveApproval(context.Background(), "s1", "int-1", true))
	require.NoError(t, svc.ResolveApproval(context.Background(), "s1", "int-2", false))
	require.Equal(t, []string{"s1|int-1", "s1|int-2"}, turns.resolvedIDs)
	require.Equal(t, []string{"int-1"}, turns.resolvedApprove)
	require.Equal(t, []string{"int-2"}, turns.resolvedDeny)

	turns.resolveErr = agents.ErrApprovalNotPending
	err := svc.ResolveApproval(context.Background(), "s1", "int-1", true)
	require.ErrorIs(t, err, agents.ErrApprovalNotPending, "the stale-id conflict propagates to the caller")
}

func TestChatService_TurnState_RunningAndIdle(t *testing.T) {
	turns := newFakeAgentManager()
	turns.busy["s1"] = true
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	res, err := svc.TurnState(context.Background(), "s1")
	require.NoError(t, err)
	require.True(t, res.Busy)
	require.Equal(t, "turn-s1", res.TurnID)

	idleRes, err := svc.TurnState(context.Background(), "s2")
	require.NoError(t, err)
	require.False(t, idleRes.Busy)
	require.Empty(t, idleRes.TurnID)
}

func TestChatService_AllSessions_ListsEveryAgent(t *testing.T) {
	st := fake.New()
	first := &store.Session{AgentID: "agent1"}
	require.NoError(t, st.Sessions().Create(context.Background(), first))
	second := &store.Session{AgentID: "agent2"}
	require.NoError(t, st.Sessions().Create(context.Background(), second))

	svc := newTestChatService(t, newFakeAgentManager(), &fakeSessionsService{store: st}, &recordingEmitter{})

	list, err := svc.AllSessions(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.NotNil(t, list)
}

func TestChatService_RunningSessions_ReturnsBusySet(t *testing.T) {
	turns := newFakeAgentManager()
	turns.running = []string{"s1", "s2"}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	running, err := svc.RunningSessions(context.Background())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"s1", "s2"}, running)
}

func TestChatService_ParkedSessions_ReturnsParkedSet(t *testing.T) {
	turns := newFakeAgentManager()
	turns.parked = []string{"s9"}
	svc := newTestChatService(t, turns, &fakeSessionsService{store: fake.New()}, &recordingEmitter{})

	parked, err := svc.ParkedSessions(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"s9"}, parked)
}
