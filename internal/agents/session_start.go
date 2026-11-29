package agents

// The inbound and fresh-start seams (refine-roster-session-history "Live
// threads"/"New chat starts a thread", the 2026-11-21 multi-live revision):
// every entry surface shares SessionForInbound's most-recent-live
// resolution, and StartSession mints the fresh thread the new-chat action
// asks for. The archive path this file once held (ArchiveSession with its
// busy guard and tidy flush) is retired with the v25 one-live invariant —
// nothing writes the archived state anymore; the v25 backfill's rows keep
// it.

import (
	"context"
	"fmt"

	"github.com/oniharnantyo/buddies/internal/sessions"
)

// SessionForInbound resolves the agent's live thread for an inbound trigger
// (design D9 — the one routing seam every entry surface shares): the most
// recently active live session returns as-is, and a missing one is minted
// untitled. Several live sessions may coexist (schema v27 dropped the v25
// partial unique index); the resolution rides the store's LiveByAgent
// ordering. See the Manager interface for the full contract.
func (m *manager) SessionForInbound(ctx context.Context, agentID string) (sessions.Session, error) {
	if _, err := m.store.Agents().ByID(ctx, agentID); err != nil {
		return sessions.Session{}, fmt.Errorf("session for inbound: %w", err)
	}
	sess, ok, err := m.sessions.LiveSession(ctx, agentID)
	if err != nil {
		return sessions.Session{}, fmt.Errorf("session for inbound: %w", err)
	}
	if ok {
		return sess, nil
	}
	minted, err := m.sessions.CreateSession(ctx, agentID, "")
	if err != nil {
		return sessions.Session{}, fmt.Errorf("session for inbound: %w", err)
	}
	return minted, nil
}

// StartSession mints the fresh live thread the new-chat action asks for
// (design D9, spec conversations "New chat starts a thread"): a new untitled
// live session is created immediately and nothing else changes — no
// archive, no busy guard (the new session's turn slot is free by
// construction, and a turn streaming on another of the agent's threads is
// untouched). The minted session is the agent's most recently created live
// one, so ambient inbound lands in it until another thread's activity
// outranks it. store.ErrNotFound when the agent does not exist. The runtime
// titles the session from its first message.
func (m *manager) StartSession(ctx context.Context, agentID string) (sessions.Session, error) {
	if _, err := m.store.Agents().ByID(ctx, agentID); err != nil {
		return sessions.Session{}, fmt.Errorf("start session: %w", err)
	}
	sess, err := m.sessions.CreateSession(ctx, agentID, "")
	if err != nil {
		return sessions.Session{}, fmt.Errorf("start session: %w", err)
	}
	return sess, nil
}
