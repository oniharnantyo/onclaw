package fake

import (
	"context"
	"fmt"
	"sort"

	"github.com/oniharnantyo/buddies/internal/store"
)

// agentGroupPair is the composite identity of a membership or acceptance
// cursor row: (group id, agent id).
type agentGroupPair struct {
	GroupID string
	AgentID string
}

type agentGroupStore struct{ s *Store }

// Group CRUD

// CreateGroup stores a new group, assigning ID and stamping the timestamps
// when empty.
func (f agentGroupStore) CreateGroup(_ context.Context, g *store.AgentGroup) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if g.ID == "" {
		g.ID = nextID()
	}
	if _, ok := f.s.agentGroups[g.ID]; ok {
		return fmt.Errorf("create group %s: %w", g.ID, store.ErrDuplicate)
	}
	stamp(&g.CreatedAt, &g.UpdatedAt)
	f.s.agentGroups[g.ID] = *g
	return nil
}

// GroupByID returns the group with the given ID; ErrNotFound when absent.
func (f agentGroupStore) GroupByID(_ context.Context, id string) (*store.AgentGroup, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	g, ok := f.s.agentGroups[id]
	if !ok {
		return nil, fmt.Errorf("get group %s: %w", id, store.ErrNotFound)
	}
	out := cloneAgentGroup(g)
	return &out, nil
}

// UpdateGroup rewrites the group's editable columns, keeping the original
// CreatedAt; ErrNotFound when absent.
func (f agentGroupStore) UpdateGroup(_ context.Context, g *store.AgentGroup) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	stored, ok := f.s.agentGroups[g.ID]
	if !ok {
		return fmt.Errorf("update group %s: %w", g.ID, store.ErrNotFound)
	}
	g.CreatedAt = stored.CreatedAt
	if g.UpdatedAt.IsZero() {
		g.UpdatedAt = nowUTC()
	}
	f.s.agentGroups[g.ID] = *g
	return nil
}

// ListGroups returns every group ordered by creation time, then id. The
// result is never nil.
func (f agentGroupStore) ListGroups(_ context.Context) ([]store.AgentGroup, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	out := make([]store.AgentGroup, 0, len(f.s.agentGroups))
	for _, g := range f.s.agentGroups {
		out = append(out, cloneAgentGroup(g))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// DeleteGroup removes the group and its members, transcript, threads,
// cursors, tasks, and thread-keyed summaries; ErrNotFound when absent.
func (f agentGroupStore) DeleteGroup(_ context.Context, id string) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if _, ok := f.s.agentGroups[id]; !ok {
		return fmt.Errorf("delete group %s: %w", id, store.ErrNotFound)
	}
	delete(f.s.agentGroups, id)
	for pair := range f.s.agentGroupMembers {
		if pair.GroupID == id {
			delete(f.s.agentGroupMembers, pair)
		}
	}
	delete(f.s.agentGroupMessages, id)
	for pair := range f.s.agentGroupContexts {
		if pair.GroupID == id {
			delete(f.s.agentGroupContexts, pair)
		}
	}
	for taskID, t := range f.s.agentGroupTasks {
		if t.GroupID == id {
			delete(f.s.agentGroupTasks, taskID)
		}
	}
	// Summaries are keyed by their owning thread id (schema v26): drop the
	// group's summaries before their threads leave the map, mirroring the
	// FK cascade.
	for threadID := range f.s.agentGroupSummaries {
		if t, ok := f.s.agentGroupThreads[threadID]; ok && t.GroupID == id {
			delete(f.s.agentGroupSummaries, threadID)
		}
	}
	for threadID, t := range f.s.agentGroupThreads {
		if t.GroupID == id {
			delete(f.s.agentGroupThreads, threadID)
		}
	}
	return nil
}

// Members

// AddMember adds one roster row; a duplicate (group_id, agent_id) is the
// ErrDuplicate sentinel.
func (f agentGroupStore) AddMember(_ context.Context, m store.AgentGroupMember) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	key := agentGroupPair{GroupID: m.GroupID, AgentID: m.AgentID}
	if _, ok := f.s.agentGroupMembers[key]; ok {
		return fmt.Errorf("add group member %s/%s: %w", m.GroupID, m.AgentID, store.ErrDuplicate)
	}
	if m.AddedAt.IsZero() {
		m.AddedAt = nowUTC()
	}
	f.s.agentGroupMembers[key] = m
	return nil
}

// RemoveMember drops one roster row; ErrNotFound when absent.
func (f agentGroupStore) RemoveMember(_ context.Context, groupID, agentID string) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	key := agentGroupPair{GroupID: groupID, AgentID: agentID}
	if _, ok := f.s.agentGroupMembers[key]; !ok {
		return fmt.Errorf("remove group member %s/%s: %w", groupID, agentID, store.ErrNotFound)
	}
	delete(f.s.agentGroupMembers, key)
	return nil
}

// ListMembers returns the group's roster ordered by added time, then agent
// id. The result is never nil.
func (f agentGroupStore) ListMembers(_ context.Context, groupID string) ([]store.AgentGroupMember, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	out := make([]store.AgentGroupMember, 0)
	for pair, m := range f.s.agentGroupMembers {
		if pair.GroupID == groupID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].AddedAt.Equal(out[j].AddedAt) {
			return out[i].AddedAt.Before(out[j].AddedAt)
		}
		return out[i].AgentID < out[j].AgentID
	})
	return out, nil
}

// Messages

// AppendMessage appends one transcript row, allocating the next per-group
// Seq and stamping OccurredAt when empty; MessageID is assigned when empty.
// A MessageID already stored for the group is ErrDuplicate.
func (f agentGroupStore) AppendMessage(_ context.Context, m *store.AgentGroupMessage) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if m.MessageID == "" {
		m.MessageID = nextID()
	}
	for i := range f.s.agentGroupMessages[m.GroupID] {
		if f.s.agentGroupMessages[m.GroupID][i].MessageID == m.MessageID {
			return fmt.Errorf("append group message %s/%s: %w", m.GroupID, m.MessageID, store.ErrDuplicate)
		}
	}
	var maxSeq int64
	if n := len(f.s.agentGroupMessages[m.GroupID]); n > 0 {
		maxSeq = f.s.agentGroupMessages[m.GroupID][n-1].Seq
	}
	m.Seq = maxSeq + 1
	if m.OccurredAt.IsZero() {
		m.OccurredAt = nowUTC()
	}
	f.s.agentGroupMessages[m.GroupID] = append(f.s.agentGroupMessages[m.GroupID], cloneAgentGroupMessage(*m))
	return nil
}

// UpdateMessage rewrites one transcript row in place, keeping its Seq —
// the regenerate path (design D7); ErrNotFound when absent.
func (f agentGroupStore) UpdateMessage(_ context.Context, m *store.AgentGroupMessage) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	msgs := f.s.agentGroupMessages[m.GroupID]
	for i := range msgs {
		if msgs[i].MessageID != m.MessageID {
			continue
		}
		m.Seq = msgs[i].Seq
		if m.OccurredAt.IsZero() {
			m.OccurredAt = nowUTC()
		}
		msgs[i] = cloneAgentGroupMessage(*m)
		return nil
	}
	return fmt.Errorf("update group message %s/%s: %w", m.GroupID, m.MessageID, store.ErrNotFound)
}

// ListMessages returns one window of the group's transcript: the newest
// limit messages with Seq strictly below beforeSeq — or the newest limit
// messages overall when beforeSeq is 0 — ordered by Seq ascending. The
// result is empty (not nil) when the window is empty.
func (f agentGroupStore) ListMessages(_ context.Context, groupID string, beforeSeq int64, limit int) ([]store.AgentGroupMessage, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	msgs := f.s.agentGroupMessages[groupID]
	out := make([]store.AgentGroupMessage, 0, len(msgs))
	for i := range msgs {
		if beforeSeq > 0 && msgs[i].Seq >= beforeSeq {
			continue
		}
		out = append(out, cloneAgentGroupMessage(msgs[i]))
	}
	// Newest window first, replayed in ascending order.
	sort.Slice(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	if len(out) > limit {
		out = out[:limit]
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// LastSeq returns the group's highest allocated transcript Seq — 0 for a
// group without messages.
func (f agentGroupStore) LastSeq(_ context.Context, groupID string) (int64, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	msgs := f.s.agentGroupMessages[groupID]
	if len(msgs) == 0 {
		return 0, nil
	}
	return msgs[len(msgs)-1].Seq, nil
}

// Threads

// liveThreadLocked returns the group's live (non-archived) thread — the
// most recent one (CreatedAt descending, id descending) when several exist,
// mirroring the sqlite adapter's live read. Caller holds the mutex.
func (f agentGroupStore) liveThreadLocked(groupID string) (store.AgentGroupThread, bool) {
	bestID := ""
	for id, t := range f.s.agentGroupThreads {
		if t.GroupID != groupID || !t.ArchivedAt.IsZero() {
			continue
		}
		if bestID == "" {
			bestID = id
			continue
		}
		best := f.s.agentGroupThreads[bestID]
		if t.CreatedAt.After(best.CreatedAt) || (t.CreatedAt.Equal(best.CreatedAt) && t.ID > best.ID) {
			bestID = id
		}
	}
	t, ok := f.s.agentGroupThreads[bestID]
	return t, ok
}

// ThreadsByGroup returns the group's threads, archived included, most
// recent first (CreatedAt descending, then id descending). The result is
// never nil.
func (f agentGroupStore) ThreadsByGroup(_ context.Context, groupID string) ([]store.AgentGroupThread, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	out := make([]store.AgentGroupThread, 0)
	for _, t := range f.s.agentGroupThreads {
		if t.GroupID == groupID {
			out = append(out, cloneAgentGroupThread(t))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// LiveThreadByGroup returns the group's live thread; ErrNotFound when the
// group has none.
func (f agentGroupStore) LiveThreadByGroup(_ context.Context, groupID string) (*store.AgentGroupThread, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	live, ok := f.liveThreadLocked(groupID)
	if !ok {
		return nil, fmt.Errorf("get live group thread %s: %w", groupID, store.ErrNotFound)
	}
	out := cloneAgentGroupThread(live)
	return &out, nil
}

// ThreadByID returns the thread with the given ID; ErrNotFound when absent.
func (f agentGroupStore) ThreadByID(_ context.Context, id string) (*store.AgentGroupThread, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	t, ok := f.s.agentGroupThreads[id]
	if !ok {
		return nil, fmt.Errorf("get group thread %s: %w", id, store.ErrNotFound)
	}
	out := cloneAgentGroupThread(t)
	return &out, nil
}

// InsertThread stores a new thread, assigning ID and stamping CreatedAt
// when empty. A live insert for a group that already holds one is the
// lost-mint duplicate (schema v26's partial unique index); archived inserts
// never conflict.
func (f agentGroupStore) InsertThread(_ context.Context, t *store.AgentGroupThread) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if t.ID == "" {
		t.ID = nextID()
	}
	if _, ok := f.s.agentGroupThreads[t.ID]; ok {
		return fmt.Errorf("insert group thread %s: %w", t.ID, store.ErrDuplicate)
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = nowUTC()
	}
	if t.ArchivedAt.IsZero() {
		if _, ok := f.liveThreadLocked(t.GroupID); ok {
			return fmt.Errorf("insert group thread %s: %w", t.ID, store.ErrDuplicate)
		}
	}
	f.s.agentGroupThreads[t.ID] = cloneAgentGroupThread(*t)
	return nil
}

// StartThread begins a chapter: the group's live thread (if any) stamps
// archived, the untitled seed mints live, and every member's acceptance
// cursor re-baselines (ThroughSeq 0, SummaryVersion 0). The stamp runs
// strictly before the mint so the one-live-thread invariant never shows two
// live rows. The outgoing chapter keeps its summary; member sessions are
// untouched. ErrNotFound when the group is absent.
func (f agentGroupStore) StartThread(_ context.Context, groupID string, seed *store.AgentGroupThread) (*store.AgentGroupThread, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if _, ok := f.s.agentGroups[groupID]; !ok {
		return nil, fmt.Errorf("start group thread %s: %w", groupID, store.ErrNotFound)
	}
	if seed == nil {
		seed = &store.AgentGroupThread{}
	}
	if seed.GroupID == "" {
		seed.GroupID = groupID
	}
	seed.Title = "" // the successor is untitled until its first user message (design D9)

	// Stamp FIRST: the outgoing thread leaving the live set can never
	// violate the one-live-thread rule, and a group without a live thread
	// is the documented no-op.
	now := nowUTC()
	for id, t := range f.s.agentGroupThreads {
		if t.GroupID == groupID && t.ArchivedAt.IsZero() {
			t.ArchivedAt = now
			f.s.agentGroupThreads[id] = t
		}
	}
	// The partial unique index's guard: a live row still standing after
	// the stamp is the lost-mint duplicate.
	if _, ok := f.liveThreadLocked(groupID); ok {
		return nil, fmt.Errorf("start group thread %s: %w", groupID, store.ErrDuplicate)
	}
	if seed.ID == "" {
		seed.ID = nextID()
	}
	if _, ok := f.s.agentGroupThreads[seed.ID]; ok {
		return nil, fmt.Errorf("start group thread %s: %w", groupID, store.ErrDuplicate)
	}
	if seed.CreatedAt.IsZero() {
		seed.CreatedAt = nowUTC()
	}
	f.s.agentGroupThreads[seed.ID] = cloneAgentGroupThread(*seed)

	// Re-baseline the members' cursors so the next packet covers the new
	// thread from its beginning (design D5).
	for pair, c := range f.s.agentGroupContexts {
		if pair.GroupID == groupID {
			c.ThroughSeq = 0
			c.SummaryVersion = 0
			f.s.agentGroupContexts[pair] = c
		}
	}
	out := cloneAgentGroupThread(*seed)
	return &out, nil
}

// TitleThread sets the thread's title only while it is currently untitled —
// the idempotent guard keeps the first user message's title (design D9).
// ErrNotFound when absent; an already-titled thread is the documented
// no-op success.
func (f agentGroupStore) TitleThread(_ context.Context, threadID, title string) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	t, ok := f.s.agentGroupThreads[threadID]
	if !ok {
		return fmt.Errorf("title group thread %s: %w", threadID, store.ErrNotFound)
	}
	if t.Title != "" {
		return nil
	}
	t.Title = title
	f.s.agentGroupThreads[threadID] = t
	return nil
}

// DeleteThread removes the thread row and all its messages; ErrNotFound
// when absent, store.ErrLiveThread when the thread is the group's live one.
// The summary cascades with the thread (schema v26's ON DELETE CASCADE).
func (f agentGroupStore) DeleteThread(_ context.Context, threadID string) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	t, ok := f.s.agentGroupThreads[threadID]
	if !ok {
		return fmt.Errorf("delete group thread %s: %w", threadID, store.ErrNotFound)
	}
	if t.ArchivedAt.IsZero() {
		return fmt.Errorf("delete group thread %s: %w", threadID, store.ErrLiveThread)
	}
	msgs := f.s.agentGroupMessages[t.GroupID]
	kept := make([]store.AgentGroupMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.ThreadID != threadID {
			kept = append(kept, m)
		}
	}
	f.s.agentGroupMessages[t.GroupID] = kept
	delete(f.s.agentGroupSummaries, threadID)
	delete(f.s.agentGroupThreads, threadID)
	return nil
}

// ListMessagesByThread returns one window of one thread's transcript — the
// same newest-window semantics as ListMessages, filtered to that thread's
// rows. Unknown threads read as an empty (not nil) window.
func (f agentGroupStore) ListMessagesByThread(_ context.Context, threadID string, beforeSeq int64, limit int) ([]store.AgentGroupMessage, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	out := make([]store.AgentGroupMessage, 0)
	t, ok := f.s.agentGroupThreads[threadID]
	if !ok {
		return out, nil
	}
	for _, m := range f.s.agentGroupMessages[t.GroupID] {
		if m.ThreadID != threadID {
			continue
		}
		if beforeSeq > 0 && m.Seq >= beforeSeq {
			continue
		}
		out = append(out, cloneAgentGroupMessage(m))
	}
	// Newest window first, replayed in ascending order.
	sort.Slice(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	if len(out) > limit {
		out = out[:limit]
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Cursors

// GetCursor returns one member's acceptance cursor; ErrNotFound when the
// member has none.
func (f agentGroupStore) GetCursor(_ context.Context, groupID, agentID string) (*store.AgentGroupContext, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	c, ok := f.s.agentGroupContexts[agentGroupPair{GroupID: groupID, AgentID: agentID}]
	if !ok {
		return nil, fmt.Errorf("get group cursor %s/%s: %w", groupID, agentID, store.ErrNotFound)
	}
	return &c, nil
}

// SetCursor upserts one member's acceptance cursor.
func (f agentGroupStore) SetCursor(_ context.Context, c store.AgentGroupContext) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	f.s.agentGroupContexts[agentGroupPair{GroupID: c.GroupID, AgentID: c.AgentID}] = c
	return nil
}

// Tasks

// CreateTask stores a new task, assigning TaskID when empty; a TaskID
// already stored is ErrDuplicate.
func (f agentGroupStore) CreateTask(_ context.Context, t *store.AgentGroupTask) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if t.TaskID == "" {
		t.TaskID = nextID()
	}
	if _, ok := f.s.agentGroupTasks[t.TaskID]; ok {
		return fmt.Errorf("create group task %s: %w", t.TaskID, store.ErrDuplicate)
	}
	f.s.agentGroupTasks[t.TaskID] = cloneAgentGroupTask(*t)
	return nil
}

// TaskByID returns the task with the given ID; ErrNotFound when absent.
func (f agentGroupStore) TaskByID(_ context.Context, taskID string) (*store.AgentGroupTask, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	t, ok := f.s.agentGroupTasks[taskID]
	if !ok {
		return nil, fmt.Errorf("get group task %s: %w", taskID, store.ErrNotFound)
	}
	out := cloneAgentGroupTask(t)
	return &out, nil
}

// UpdateTask rewrites the task's mutable columns, keeping the chain fields
// (parent, root, request message); ErrNotFound when absent.
func (f agentGroupStore) UpdateTask(_ context.Context, t *store.AgentGroupTask) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	stored, ok := f.s.agentGroupTasks[t.TaskID]
	if !ok {
		return fmt.Errorf("update group task %s: %w", t.TaskID, store.ErrNotFound)
	}
	updated := cloneAgentGroupTask(*t)
	updated.GroupID = stored.GroupID
	updated.ParentTaskID = stored.ParentTaskID
	updated.RootTaskID = stored.RootTaskID
	updated.RequestMessageID = stored.RequestMessageID
	f.s.agentGroupTasks[t.TaskID] = updated
	return nil
}

// ListTasksByGroup returns the group's tasks ordered by task id. The result
// is never nil.
func (f agentGroupStore) ListTasksByGroup(_ context.Context, groupID string) ([]store.AgentGroupTask, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	out := make([]store.AgentGroupTask, 0)
	for _, t := range f.s.agentGroupTasks {
		if t.GroupID == groupID {
			out = append(out, cloneAgentGroupTask(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	return out, nil
}

// ListOpenTasks returns every non-terminal task across all groups — the
// restart drain's worklist — ordered by task id. The result is never nil.
func (f agentGroupStore) ListOpenTasks(_ context.Context) ([]store.AgentGroupTask, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	open := make(map[string]bool, len(store.GroupTaskOpenStates))
	for _, state := range store.GroupTaskOpenStates {
		open[state] = true
	}
	out := make([]store.AgentGroupTask, 0)
	for _, t := range f.s.agentGroupTasks {
		if open[t.State] {
			out = append(out, cloneAgentGroupTask(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TaskID < out[j].TaskID })
	return out, nil
}

// Summaries

// GetSummary returns the group's transcript summary — its live thread's
// summary since schema v26 (add-group-threads design D5): the summary key
// is the thread. ErrNotFound when none exists yet or the group has no live
// thread.
func (f agentGroupStore) GetSummary(_ context.Context, groupID string) (*store.AgentGroupSummary, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	live, ok := f.liveThreadLocked(groupID)
	if !ok {
		return nil, fmt.Errorf("get group summary %s: %w", groupID, store.ErrNotFound)
	}
	sum, ok := f.s.agentGroupSummaries[live.ID]
	if !ok {
		return nil, fmt.Errorf("get group summary %s: %w", groupID, store.ErrNotFound)
	}
	sum.GroupID = groupID
	sum.ThreadID = live.ID
	return &sum, nil
}

// SaveSummary upserts the group's transcript summary onto the group's live
// thread (sum.GroupID names the group); the caller owns the versioning.
// ErrNotFound when the group has no live thread — the append choke point
// resolves-or-mints it before any turn can produce a summary.
func (f agentGroupStore) SaveSummary(_ context.Context, sum *store.AgentGroupSummary) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	live, ok := f.liveThreadLocked(sum.GroupID)
	if !ok {
		return fmt.Errorf("save group summary %s: %w", sum.GroupID, store.ErrNotFound)
	}
	sum.ThreadID = live.ID
	f.s.agentGroupSummaries[live.ID] = *sum
	return nil
}

// clone helpers: payload strings are immutable, task pointers are nullable
// strings — every value crossing the fake's boundary is copied.

func cloneAgentGroupMessage(in store.AgentGroupMessage) store.AgentGroupMessage {
	in.AuthorAgentID = cloneStringPtr(in.AuthorAgentID)
	in.TaskID = cloneStringPtr(in.TaskID)
	return in
}

func cloneAgentGroupTask(in store.AgentGroupTask) store.AgentGroupTask {
	in.ParentTaskID = cloneStringPtr(in.ParentTaskID)
	in.OwnerAgentID = cloneStringPtr(in.OwnerAgentID)
	in.StopReason = cloneStringPtr(in.StopReason)
	in.Error = cloneStringPtr(in.Error)
	return in
}

func cloneAgentGroup(in store.AgentGroup) store.AgentGroup {
	in.LeadAgentID = cloneStringPtr(in.LeadAgentID)
	return in
}

func cloneAgentGroupThread(in store.AgentGroupThread) store.AgentGroupThread {
	return in
}

func cloneStringPtr(in *string) *string {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
