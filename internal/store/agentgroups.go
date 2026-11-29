package store

import "context"

// AgentGroupStore persists the agent-group aggregates (add-agent-groups
// design D1): the group rows, the membership roster, the shared transcript
// with per-group sequences, the per-member acceptance cursors, the
// revision-guarded task system, and the versioned transcript summary —
// per thread since schema v26 (add-group-threads design D5). Absent rows
// read as ErrNotFound; violated key uniqueness (member PK, message id,
// task PK, a lost live-thread mint) reads as ErrDuplicate; refused
// mutation of the live thread reads as ErrLiveThread. Member+lead
// bookkeeping is service logic — the store only persists what it is told.
type AgentGroupStore interface {
	// CreateGroup stores a new group, assigning ID and stamping the
	// timestamps when empty. LeadAgentID is nil until the first member
	// arrives (design D5).
	CreateGroup(ctx context.Context, g *AgentGroup) error
	// GroupByID returns the group with the given ID; ErrNotFound when
	// absent.
	GroupByID(ctx context.Context, id string) (*AgentGroup, error)
	// UpdateGroup rewrites the group's editable columns (name, title,
	// instructions, lead, archived, revision), keeping the original
	// CreatedAt; ErrNotFound when absent.
	UpdateGroup(ctx context.Context, g *AgentGroup) error
	// ListGroups returns every group ordered by creation time, then id.
	// The result is never nil.
	ListGroups(ctx context.Context) ([]AgentGroup, error)
	// DeleteGroup removes the group and — through the foreign-key
	// cascades — its members, transcript, cursors, tasks, and summary;
	// ErrNotFound when absent.
	DeleteGroup(ctx context.Context, id string) error

	// AddMember adds one roster row, stamping AddedAt when empty; the
	// member is already in the group (PK group_id, agent_id) returns
	// ErrDuplicate.
	AddMember(ctx context.Context, m AgentGroupMember) error
	// RemoveMember drops one roster row; ErrNotFound when absent.
	RemoveMember(ctx context.Context, groupID, agentID string) error
	// ListMembers returns the group's roster ordered by added time, then
	// agent id. The result is never nil.
	ListMembers(ctx context.Context, groupID string) ([]AgentGroupMember, error)

	// AppendMessage appends one transcript row, allocating the next
	// per-group Seq (MAX(seq)+1) and stamping OccurredAt when empty;
	// MessageID is assigned when empty. ThreadID is persisted exactly as
	// given — the caller resolves the live thread and stamps it
	// (add-group-threads design D4); the store does no lookup. A
	// MessageID already stored for the group (UNIQUE group_id,
	// message_id) returns ErrDuplicate.
	AppendMessage(ctx context.Context, m *AgentGroupMessage) error
	// UpdateMessage rewrites one transcript row in place, identified by
	// (group_id, message_id) and keeping its Seq and thread assignment —
	// the regenerate path (design D7); ErrNotFound when absent.
	UpdateMessage(ctx context.Context, m *AgentGroupMessage) error
	// ListMessages returns one window of the group's transcript: the
	// newest limit messages with Seq strictly below beforeSeq — or the
	// newest limit messages overall when beforeSeq is 0 — ordered by Seq
	// ascending, so the window replays in transcript order. The result is
	// empty (not nil) when the window is empty.
	ListMessages(ctx context.Context, groupID string, beforeSeq int64, limit int) ([]AgentGroupMessage, error)
	// LastSeq returns the group's highest allocated transcript Seq — 0
	// for a group without messages.
	LastSeq(ctx context.Context, groupID string) (int64, error)

	// Threads (add-group-threads design D1/D5): one live thread per group
	// enforced by schema v26's partial unique index, archived threads
	// retained read-only. Per-group message sequences continue across
	// chapters; thread membership is an assignment on each message.
	// ThreadsByGroup returns the group's threads, archived included, most
	// recent first (CreatedAt descending, then id descending). The result
	// is never nil.
	ThreadsByGroup(ctx context.Context, groupID string) ([]AgentGroupThread, error)
	// LiveThreadByGroup returns the group's live thread; ErrNotFound when
	// the group has none.
	LiveThreadByGroup(ctx context.Context, groupID string) (*AgentGroupThread, error)
	// ThreadByID returns the thread with the given ID; ErrNotFound when
	// absent.
	ThreadByID(ctx context.Context, id string) (*AgentGroupThread, error)
	// InsertThread stores a new thread, assigning ID and stamping
	// CreatedAt when empty. An insert carrying a live thread that loses
	// the race against another live thread for the group (schema v26's
	// partial unique index) returns ErrDuplicate — callers re-resolve the
	// winner (design D4).
	InsertThread(ctx context.Context, t *AgentGroupThread) error
	// StartThread begins a chapter: the group's live thread (if any) is
	// stamped archived, the untitled seed mints as the new live thread,
	// and every member's acceptance cursor re-baselines (ThroughSeq 0,
	// SummaryVersion 0) so the next packet covers the new thread from its
	// beginning — all in one transaction. The outgoing thread keeps its
	// transcript and summary; member sessions are untouched. Returns the
	// minted thread. ErrNotFound when the group is absent.
	StartThread(ctx context.Context, groupID string, seed *AgentGroupThread) (*AgentGroupThread, error)
	// TitleThread sets the thread's title only while it is currently
	// untitled — the idempotent guard in the write's WHERE clause, so the
	// first user message wins and later calls are no-ops. ErrNotFound
	// when the thread is absent.
	TitleThread(ctx context.Context, threadID, title string) error
	// DeleteThread removes the thread row and all its messages (the
	// session-delete parity: the messages go with the thread);
	// ErrNotFound when absent, ErrLiveThread when the thread is the
	// group's live one (archive it by starting a successor instead).
	DeleteThread(ctx context.Context, threadID string) error
	// ListMessagesByThread returns one window of one thread's transcript
	// — the same newest-window semantics as ListMessages, filtered to
	// that thread's rows. Unknown threads read as an empty (not nil)
	// window.
	ListMessagesByThread(ctx context.Context, threadID string, beforeSeq int64, limit int) ([]AgentGroupMessage, error)

	// GetCursor returns one member's acceptance cursor; ErrNotFound when
	// the member has none.
	GetCursor(ctx context.Context, groupID, agentID string) (*AgentGroupContext, error)
	// SetCursor upserts one member's acceptance cursor: an absent
	// (group_id, agent_id) pair inserts, a present pair rewrites
	// session_id, through_seq, and summary_version in place.
	SetCursor(ctx context.Context, c AgentGroupContext) error

	// CreateTask stores a new task, assigning TaskID when empty; a TaskID
	// already stored returns ErrDuplicate. State is persisted before
	// dispatch (design D8) — a crash never double-dispatches.
	CreateTask(ctx context.Context, t *AgentGroupTask) error
	// TaskByID returns the task with the given ID; ErrNotFound when
	// absent.
	TaskByID(ctx context.Context, taskID string) (*AgentGroupTask, error)
	// UpdateTask rewrites the task's mutable columns (owner, state, stop
	// reason, revision, assignment count, error), keeping the chain
	// fields (parent, root, request message); ErrNotFound when absent.
	UpdateTask(ctx context.Context, t *AgentGroupTask) error
	// ListTasksByGroup returns the group's tasks ordered by task id. The
	// result is never nil.
	ListTasksByGroup(ctx context.Context, groupID string) ([]AgentGroupTask, error)
	// ListOpenTasks returns every non-terminal task across all groups
	// (the restart drain's worklist), ordered by task id. The result is
	// never nil.
	ListOpenTasks(ctx context.Context) ([]AgentGroupTask, error)

	// GetSummary returns the group's transcript summary — its live
	// thread's summary since schema v26 (add-group-threads design D5);
	// ErrNotFound when none exists yet or the group has no live thread.
	GetSummary(ctx context.Context, groupID string) (*AgentGroupSummary, error)
	// SaveSummary upserts the group's transcript summary onto the group's
	// live thread (s.GroupID names the group): the caller owns the
	// versioning — an absent thread inserts, a present one rewrites
	// version, through_seq, and text in place. ErrNotFound when the group
	// has no live thread.
	SaveSummary(ctx context.Context, s *AgentGroupSummary) error
}
