package agents

// The archive path (adopt-single-thread-per-agent design D4/D5): the
// /new seam that marks an agent's live thread archived — guarded against an
// in-flight turn, tidied with one best-effort compaction flush, then
// stamped. Nothing is deleted; the agent's next inbound trigger mints a
// fresh thread through SessionForInbound.

import (
	"context"
	"errors"
	"fmt"

	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
)

// SessionForInbound resolves the agent's live thread for an inbound trigger
// (design D3): the live session returns as-is, a missing one is minted
// untitled, and a mint that loses the one-live-thread race (design D2) is
// resolved to the winner — exactly one session results from a race. See the
// Manager interface for the full contract.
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
		// A concurrent surface minted first (design D2): the schema's partial
		// unique index rejected the second live insert — re-resolve the
		// winner. The winner must exist: it won the insert that ours lost to.
		if errors.Is(err, store.ErrDuplicate) {
			winner, wok, werr := m.sessions.LiveSession(ctx, agentID)
			if werr != nil {
				return sessions.Session{}, fmt.Errorf("session for inbound: %w", werr)
			}
			if wok {
				return winner, nil
			}
		}
		return sessions.Session{}, fmt.Errorf("session for inbound: %w", err)
	}
	return minted, nil
}

// ArchiveSession archives the agent's live thread (design D4/D5): the busy
// guard refuses a turn in flight (naming a parked approval), the tidy flush
// summarizes the thread best-effort, then the archived stamp lands. See the
// Manager interface for the full contract.
func (m *manager) ArchiveSession(ctx context.Context, agentID string) (ArchiveResult, error) {
	agent, err := m.store.Agents().ByID(ctx, agentID)
	if err != nil {
		return ArchiveResult{}, fmt.Errorf("archive session: %w", err)
	}
	sess, ok, err := m.sessions.LiveSession(ctx, agentID)
	if err != nil {
		return ArchiveResult{}, fmt.Errorf("archive session: %w", err)
	}
	// Nothing live to archive — a brand-new agent or a post-archive double
	// fire — is a safe no-op (the delete precedent for an absent target).
	if !ok {
		return ArchiveResult{Note: "nothing to archive"}, nil
	}

	// The guard (design D4, the delete precedent): a turn in flight blocks
	// the archive; a parked approval gets the distinct "waiting on you"
	// refusal naming it.
	if command, parked, busy := m.turnBlocker(sess.ID); busy {
		if parked {
			return ArchiveResult{}, fmt.Errorf("archive session: %w: awaiting approval of %q",
				ErrArchiveApprovalPending, command)
		}
		return ArchiveResult{}, fmt.Errorf("archive session: %w", ErrArchiveBusy)
	}

	// The tidy flush (design D5) runs before the write and never blocks it:
	// every failure becomes the caller-surfaced note, and no partial write
	// survives a failure (RunCompaction's checkpoint lands whole or not at
	// all).
	res := m.tidyFlush(ctx, *agent, sess)

	if err := m.sessions.Archive(ctx, sess.ID); err != nil {
		return ArchiveResult{}, fmt.Errorf("archive session: %w", err)
	}
	return res, nil
}

// turnBlocker reports the live thread's in-flight turn state: busy with the
// parked approval's command when the turn is parked on one, busy with an
// empty command for an ordinary running turn, and idle otherwise.
func (m *manager) turnBlocker(sessionID string) (command string, parked, busy bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rt, inFlight := m.running[sessionID]
	if !inFlight {
		return "", false, false
	}
	if rt.pending != nil {
		return rt.pending.command, true, true
	}
	return "", false, true
}

// tidyFlush runs the archive's best-effort compaction pass (design D5): one
// RunCompaction call over the thread's full history — the checkpoint
// persists, the memory flush rides the summarizer prompt. Every failure
// becomes the note; the archive always proceeds.
func (m *manager) tidyFlush(ctx context.Context, agent store.Agent, sess sessions.Session) ArchiveResult {
	events, err := m.sessions.Events(ctx, sess.ID)
	if err != nil {
		return ArchiveResult{Note: fmt.Sprintf("archived without a tidy flush: could not read the transcript: %v", err)}
	}
	upToSeq := compactableUpTo(events)
	if !hasCompactableView(events, upToSeq) {
		return ArchiveResult{Note: "archived without a tidy flush: nothing to summarize"}
	}
	// The same effective configuration resolution as Send (design D1/D2):
	// the session's overrides win per field; empty inherits the agent's.
	override := ModelOverride{Model: sess.Model, Effort: sess.Effort}
	if override.Effort == "" {
		override.Effort = agent.Effort
	}
	mdl, err := m.registry.Build(ctx, agent, override, m.observationContextFor(agent, sess.ID))
	if err != nil {
		return ArchiveResult{Note: fmt.Sprintf("archived without a tidy flush: %v", err)}
	}
	if _, err := m.runCompaction(ctx, sess.ID, newTurnID(), mdl, events, upToSeq); err != nil {
		return ArchiveResult{Note: fmt.Sprintf("archived without a tidy flush: %v", err)}
	}
	return ArchiveResult{
		Flushed: true,
		Note:    "tidied: the conversation was summarized before archiving",
	}
}
