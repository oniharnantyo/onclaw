package agents

// The resume path (refine-roster-session-history "Resume unarchives a
// thread", the 2026-11-21 multi-live revision): the archived banner's seam
// that makes a chosen archived session live again — a plain unarchive. The
// first cut's swap (outgoing archive, busy guard, tidy flush, SwapLive
// transaction) is retired with the v25 one-live invariant it served: the
// agent's other live threads are untouched by construction, so there is
// nothing to guard or flush.

import (
	"context"
	"fmt"

	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
)

// ResumeSession unarchives the chosen archived session (design D6): the
// archive stamp clears and the session joins the agent's live set alongside
// its other live threads. Ordered refusals — the target must exist, belong
// to the agent, and be archived: an already-live target fails with
// ErrResumeLive, and a foreign or absent target (or an unknown agent) with
// store.ErrNotFound. Nothing else changes: no other session is archived,
// mutated, or refused. See the Manager interface for the full contract.
func (m *manager) ResumeSession(ctx context.Context, agentID, sessionID string) (sessions.Session, error) {
	if _, err := m.store.Agents().ByID(ctx, agentID); err != nil {
		return sessions.Session{}, fmt.Errorf("resume session: %w", err)
	}

	// The target: existing, the agent's own, and archived. A foreign session
	// is invisible to the agent (the not-found shape); an already-live one is
	// the distinct ErrResumeLive refusal — there is nothing to resume and
	// nothing changes.
	target, err := m.sessions.Session(ctx, sessionID)
	if err != nil {
		return sessions.Session{}, fmt.Errorf("resume session: %w", err)
	}
	if target.AgentID != agentID {
		return sessions.Session{}, fmt.Errorf("resume session: %w", store.ErrNotFound)
	}
	if target.ArchivedAt.IsZero() {
		return sessions.Session{}, fmt.Errorf("resume session: %w", ErrResumeLive)
	}

	// The unarchive: the stamp clears and the session is live again. The
	// agent's other live sessions are untouched.
	if err := m.store.Sessions().Unarchive(ctx, target.ID); err != nil {
		return sessions.Session{}, fmt.Errorf("resume session: %w", err)
	}

	// The result names the resumed session as the store now holds it.
	resumed, err := m.sessions.Session(ctx, target.ID)
	if err != nil {
		return sessions.Session{}, fmt.Errorf("resume session: %w", err)
	}
	return resumed, nil
}
