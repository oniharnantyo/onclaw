package agents

import (
	"context"
	"fmt"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"github.com/oniharnantyo/buddies/internal/agents/compaction"
	"github.com/oniharnantyo/buddies/internal/sessions"
)

const (
	compactionThreshold   = compaction.CompactionThreshold
	charsPerToken         = compaction.CharsPerToken
	summarizeSystemPrompt = compaction.SummarizeSystemPrompt
)

func compactionNeeded(used, limit int) bool {
	return compaction.CompactionNeeded(used, limit)
}

func compactableUpTo(events []sessions.Event) int64 {
	return compaction.CompactableUpTo(events)
}

func hasCompactableView(events []sessions.Event, upToSeq int64) bool {
	return compaction.HasCompactableView(events, upToSeq)
}

func (m *manager) runCompaction(
	ctx context.Context,
	sessionID, turnID string,
	mdl model.BaseModel[*schema.AgenticMessage],
	events []sessions.Event,
	upToSeq int64,
) (sessions.Event, error) {
	return compaction.RunCompaction(ctx, sessionID, turnID, mdl, events, upToSeq, m.sessions)
}

func renderTranscript(events []sessions.Event, upToSeq int64) string {
	return compaction.RenderTranscript(events, upToSeq)
}

// CompactSession compacts the session on the user's explicit request
// (add-manual-compaction design D1, spec agent-runtime "Manual compaction"):
// the boundary is taken at the log's last complete turn edge, the session's
// effective model resolves through the same path the turn gate uses, and
// RunCompaction summarizes the view up to the boundary. The checkpoint
// persists whole or not at all (RunCompaction's rule), the durable facts
// ride the summarizer's memory flush, and the marker lands on the transcript
// and the live subscriptions exactly as for an automatic compaction. No
// threshold gate applies: a manual compaction runs below the automatic 80%
// threshold. See the Manager interface for the refusal and no-op contract.
func (m *manager) CompactSession(ctx context.Context, sessionID string) (CompactResult, error) {
	sess, err := m.sessions.Session(ctx, sessionID)
	if err != nil {
		return CompactResult{}, fmt.Errorf("compact session: %w", err)
	}
	agentRow, err := m.store.Agents().ByID(ctx, sess.AgentID)
	if err != nil {
		return CompactResult{}, fmt.Errorf("compact session: %w", err)
	}
	agent := *agentRow

	// The guard (the archive precedent): a turn in flight would slice the
	// boundary across a live turn — refused with the two-flavor refusal, a
	// parked approval named.
	if command, parked, busy := m.turnBlocker(sess.ID); busy {
		if parked {
			return CompactResult{}, fmt.Errorf("compact session: %w: awaiting approval of %q",
				ErrCompactApprovalPending, command)
		}
		return CompactResult{}, fmt.Errorf("compact session: %w", ErrCompactBusy)
	}

	events, err := m.sessions.Events(ctx, sess.ID)
	if err != nil {
		return CompactResult{}, fmt.Errorf("compact session: %w", err)
	}
	upToSeq := compactableUpTo(events)
	// Nothing message-bearing to summarize (a fresh thread, or nothing new
	// beyond the last compaction) is a quiet no-op — never an empty
	// checkpoint.
	if !hasCompactableView(events, upToSeq) {
		return CompactResult{Note: "nothing to compact yet"}, nil
	}

	// The same effective configuration resolution as Send (design D1/D2):
	// the session's overrides win per field; empty inherits the agent's.
	override := ModelOverride{Model: sess.Model, Effort: sess.Effort}
	if override.Effort == "" {
		override.Effort = agent.Effort
	}
	mdl, err := m.registry.Build(ctx, agent, override, m.observationContextFor(agent, sess.ID))
	if err != nil {
		return CompactResult{}, fmt.Errorf("compact session: %w", err)
	}

	// RunCompaction persists the checkpoint itself — whole or not at all —
	// so a summarizer failure leaves the log and any existing checkpoint
	// untouched.
	marker, err := m.runCompaction(ctx, sess.ID, newTurnID(), mdl, events, upToSeq)
	if err != nil {
		return CompactResult{}, fmt.Errorf("compact session: %w", err)
	}
	// The marker enters the transcript (spec: the visible marker the UI
	// already renders appears as for an automatic compaction) and rides the
	// live subscriptions, like the runner's record path.
	if err := m.sessions.Append(ctx, sess.ID, []sessions.Event{marker}); err != nil {
		return CompactResult{}, fmt.Errorf("compact session: %w", err)
	}
	m.broadcast(sess.ID, marker)
	return CompactResult{Compacted: true, Note: "compacted: the conversation was summarized"}, nil
}

// turnBlocker reports the session's in-flight turn state: busy with the
// parked approval's command when the turn is parked on one, busy with an
// empty command for an ordinary running turn, and idle otherwise. Compact
// Session is its remaining caller (the archive path's guard retired with
// the swap, refine-roster-session-history 2026-11-21 revision).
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
