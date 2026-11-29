package groups

// The chapter boundary and per-thread reads (add-group-threads design D5/D6,
// tasks 2.2/2.3): StartThread archives the group's live thread and mints an
// untitled successor under the group's busy guard, Threads lists the
// chapters, and GroupThreadTranscript pages one thread's rows read-only.
// Transcript (transcript.go) pages the live chapter; task and message-id
// references keep their group-wide reads — tasks straddle chapters by design
// (design risk note).

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/oniharnantyo/buddies/internal/store"
)

// The start-thread refusals (add-group-threads design D5, the archive
// guard's sentinel pattern): a busy group refuses the chapter boundary with
// a named reason — a member turn in flight, or a task in flight (an open
// task in the store's GroupTaskOpenStates vocabulary). Wrap targets — test
// with errors.Is; the surface shows the reason verbatim.
var (
	// ErrStartBusyTurn is returned by StartThread while a member turn is in
	// flight for the group: the boundary waits until the turn's terminal
	// outcome lands.
	ErrStartBusyTurn = errors.New("a member turn is in flight")
	// ErrStartBusyTask is returned by StartThread while the group has an
	// open task (queued, running, waiting, or paused): the boundary waits
	// until the group's work settles.
	ErrStartBusyTask = errors.New("a group task is in flight")
)

// StartThread begins a new chapter (add-group-threads design D5): the
// group's live thread archives with its transcript and summary intact, an
// untitled successor mints, and every member's acceptance cursor re-baselines
// (ThroughSeq 0, SummaryVersion 0) so the next packet covers the new thread
// from its beginning — all in the store's one transaction. Member sessions
// are untouched. The action refuses while a group turn or task is in flight
// (ErrStartBusyTurn / ErrStartBusyTask, the archive guard's named refusals)
// and mutates nothing on refusal. store.ErrNotFound when the group is
// absent.
func (s *Service) StartThread(ctx context.Context, groupID string) (*store.AgentGroupThread, error) {
	l := s.groupLock(groupID)
	l.Lock()
	defer l.Unlock()

	if _, err := s.deps.Store.Groups().GroupByID(ctx, groupID); err != nil {
		return nil, fmt.Errorf("start thread: %w", err)
	}

	// The busy guard (design D5): a member turn in flight is an in-memory
	// inflight record; a task in flight is any open task. Refusal mutates
	// nothing. Under the group's write lock neither can appear between the
	// guard and the transaction — turn ends and dispatches take the same
	// lock.
	s.mu.Lock()
	busyTurn := false
	for key := range s.inflight {
		if key.GroupID == groupID {
			busyTurn = true
			break
		}
	}
	s.mu.Unlock()
	if busyTurn {
		return nil, fmt.Errorf("start thread: %w", ErrStartBusyTurn)
	}
	tasks, err := s.deps.Store.Groups().ListTasksByGroup(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("start thread: %w", err)
	}
	for i := range tasks {
		if taskOpen(&tasks[i]) {
			return nil, fmt.Errorf("start thread: %w", ErrStartBusyTask)
		}
	}

	minted, err := s.deps.Store.Groups().StartThread(ctx, groupID, &store.AgentGroupThread{GroupID: groupID})
	if err != nil {
		return nil, fmt.Errorf("start thread: %w", err)
	}
	// The rail's thread set changed: the same list-level signal a roster
	// change fires, so open surfaces refetch.
	s.fireGroupChanged()
	slog.Debug("groups: thread started", "group", groupID, "thread", minted.ID)
	return minted, nil
}

// Threads returns the group's threads — archived chapters included — most
// recent first (add-group-threads design D1). The result is never nil;
// store.ErrNotFound when the group is absent.
func (s *Service) Threads(ctx context.Context, groupID string) ([]store.AgentGroupThread, error) {
	if _, err := s.deps.Store.Groups().GroupByID(ctx, groupID); err != nil {
		return nil, fmt.Errorf("group threads: %w", err)
	}
	threads, err := s.deps.Store.Groups().ThreadsByGroup(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("group threads: %w", err)
	}
	return threads, nil
}

// GroupThreadTranscript returns one window of one thread's transcript — the
// archived chapter's read-only browse (add-group-threads design D6): the
// newest limit rows strictly below beforeSeq, or the newest overall when
// beforeSeq is 0, in transcript order. No other thread's rows leak in;
// store.ErrNotFound when the thread is absent.
func (s *Service) GroupThreadTranscript(ctx context.Context, threadID string, beforeSeq int64, limit int) ([]store.AgentGroupMessage, error) {
	if _, err := s.deps.Store.Groups().ThreadByID(ctx, threadID); err != nil {
		return nil, fmt.Errorf("group thread transcript: %w", err)
	}
	rows, err := s.deps.Store.Groups().ListMessagesByThread(ctx, threadID, beforeSeq, limit)
	if err != nil {
		return nil, fmt.Errorf("group thread transcript: %w", err)
	}
	return rows, nil
}

// DeleteGroupThread removes one archived thread and its messages permanently
// — the read-only archive's per-entry delete (add-group-threads spec
// "Deleting an archived thread"); the group's live thread is refused by the
// store with store.ErrLiveThread (archive it by starting a successor
// instead). store.ErrNotFound when the thread is absent. The group's write
// lock serializes the delete against a concurrent StartThread, so a thread
// archived mid-delete refuses instead of vanishing.
func (s *Service) DeleteGroupThread(ctx context.Context, threadID string) error {
	t, err := s.deps.Store.Groups().ThreadByID(ctx, threadID)
	if err != nil {
		return fmt.Errorf("delete group thread: %w", err)
	}
	l := s.groupLock(t.GroupID)
	l.Lock()
	defer l.Unlock()

	if err := s.deps.Store.Groups().DeleteThread(ctx, threadID); err != nil {
		return fmt.Errorf("delete group thread: %w", err)
	}
	return nil
}
