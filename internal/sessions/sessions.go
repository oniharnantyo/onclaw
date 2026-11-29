package sessions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

// service is the store-backed Service implementation.
type service struct {
	store store.Store
}

func (s *service) CreateSession(ctx context.Context, agentID, title string) (Session, error) {
	session := &store.Session{AgentID: agentID, Title: title}
	if err := s.store.Sessions().Create(ctx, session); err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	return *session, nil
}

func (s *service) Session(ctx context.Context, id string) (Session, error) {
	session, err := s.store.Sessions().ByID(ctx, id)
	if err != nil {
		return Session{}, fmt.Errorf("load session: %w", err)
	}
	return *session, nil
}

// SessionsByAgent returns the agent's live (non-archived) sessions, most
// recent activity first — the chat surface's read (adopt-single-thread-per-
// agent task 1.3). Archived rows are filtered here: the store primitive
// returns every row, the service carries the live-only policy.
func (s *service) SessionsByAgent(ctx context.Context, agentID string) ([]Session, error) {
	sessions, err := s.store.Sessions().ListByAgent(ctx, agentID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	live := make([]Session, 0, len(sessions))
	for _, session := range sessions {
		if session.ArchivedAt.IsZero() {
			live = append(live, session)
		}
	}
	return live, nil
}

func (s *service) AllSessions(ctx context.Context) ([]Session, error) {
	sessions, err := s.store.Sessions().List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return sessions, nil
}

// LiveSession returns the agent's live (non-archived) session — the most
// recently active one when several exist — or (zero, false, nil) when the
// agent has none. See the Service interface for the full contract.
func (s *service) LiveSession(ctx context.Context, agentID string) (Session, bool, error) {
	session, err := s.store.Sessions().LiveByAgent(ctx, agentID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Session{}, false, nil
		}
		return Session{}, false, fmt.Errorf("live session: %w", err)
	}
	return *session, true, nil
}

// Archive marks the session archived (adopt-single-thread-per-agent design
// D1); the store stamps the archived-at instant. See the Service interface
// for the full contract.
func (s *service) Archive(ctx context.Context, id string) error {
	if err := s.store.Sessions().Archive(ctx, id, time.Time{}); err != nil {
		return fmt.Errorf("archive session: %w", err)
	}
	return nil
}

// Archived reports whether the session's archived marker is stamped
// (refine-roster-session-history task 1.1) — the send path's turn guard
// reads this instead of duplicating the row load. See the Service interface
// for the full contract.
func (s *service) Archived(ctx context.Context, id string) (bool, error) {
	session, err := s.store.Sessions().ByID(ctx, id)
	if err != nil {
		return false, fmt.Errorf("archived session: %w", err)
	}
	return !session.ArchivedAt.IsZero(), nil
}

func (s *service) SetTitle(ctx context.Context, id, title string) error {
	if err := s.store.Sessions().SetTitle(ctx, id, title); err != nil {
		return fmt.Errorf("set session title: %w", err)
	}
	return nil
}

func (s *service) SetOverrides(ctx context.Context, id, model, effort string) error {
	if err := s.store.Sessions().SetOverrides(ctx, id, model, effort); err != nil {
		return fmt.Errorf("set session overrides: %w", err)
	}
	return nil
}

// Delete removes the session, its event log, and its compaction checkpoint
// atomically. An unknown session is a safe no-op: the deletes of absent rows
// succeed and the absent checkpoint's ErrNotFound is absorbed (spec
// chat-view: delete removes the session and its transcript — nothing to
// remove is nothing to do). Interrupt checkpoints of the session's past
// turns are keyed by turn id and simply orphan; a deleted session can never
// resume them.
func (s *service) Delete(ctx context.Context, id string) error {
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.SessionEvents().DeleteAll(ctx, id); err != nil {
			return err
		}
		if err := tx.Sessions().Delete(ctx, id); err != nil {
			return err
		}
		if err := tx.Checkpoints().Delete(ctx, CheckpointID(id)); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}
