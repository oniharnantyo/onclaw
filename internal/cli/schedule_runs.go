package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/agents/hooks"
	"github.com/oniharnantyo/buddies/internal/notifications"
	"github.com/oniharnantyo/buddies/internal/scheduler"
	"github.com/oniharnantyo/buddies/internal/sessions"
)

// RunCompletionAnnouncer is the optional seam told about finished scheduled
// runs (add-telegram-channel design D13): the channel's announcer formats
// "schedule name — outcome — excerpt" to the home chat through its normal
// outbound path.
type RunCompletionAnnouncer interface {
	AnnounceRunCompletion(ctx context.Context, scheduleName, outcome, excerpt string) error
}

// Scheduled-run terminal outcomes, as the announcer receives them (design
// D13). A failed run's terminal error text rides the excerpt when the turn
// produced no assistant message — the failure is otherwise announced bare.
const (
	outcomeCompleted = "completed"
	outcomeCancelled = "cancelled"
	outcomeFailed    = "failed"
)

// maxExcerptRunes caps the assistant-message excerpt handed to the announcer
// (design D13: ≤400 characters, never splitting a rune).
const maxExcerptRunes = 400

// scheduleRuns implements scheduler.Runs over the agent runtime and the
// sessions service (add-scheduler design D7). Its fields are bound after the
// runtime exists because the runtime's scheduler tool needs the scheduler
// service that needs this adapter; nothing calls it before Assemble returns
// (ticks start on the gateway's first Running transition).
type scheduleRuns struct {
	runtime  agents.Manager
	sessions sessions.Service
	// announcer, when bound in Assemble alongside the fields above, is told
	// about finished runs (design D13). Nil — today's default — means no
	// completion announcements: Submit behaves exactly as before.
	announcer RunCompletionAnnouncer
	// notifEngine, when bound in Assemble alongside the fields above, gates
	// run completions into the notifications engine's Schedules category
	// (add-desktop-notifications design D2). Nil — the tests' default —
	// means no desktop notifications: announceCompletion behaves exactly as
	// before.
	notifEngine *notifications.Engine
	// busy holds the fires whose shared thread had a turn in flight at
	// Submit (adopt-single-thread-per-agent task 2.2): the per-session FIFO
	// drained through turnFinished — fireQueue's doc carries the rules. The
	// zero value is ready, so the composite literals need no constructor.
	busy fireQueue
}

var _ scheduler.Runs = (*scheduleRuns)(nil)

// Create resolves the agent's live thread (adopt-single-thread-per-agent
// task 2.2 — the fire runs in the ordinary chat surface's thread, not a
// per-run session), titles it before the first message ONLY when the thread
// is a fresh mint (an existing thread keeps its title), and returns the
// session id.
func (r *scheduleRuns) Create(ctx context.Context, agentID, title string) (string, error) {
	sess, err := r.runtime.SessionForInbound(ctx, agentID)
	if err != nil {
		return "", fmt.Errorf("create scheduled session for agent %s: %w", agentID, err)
	}
	if sess.Title != "" {
		return sess.ID, nil // an existing thread: never retitle it
	}
	if err := r.sessions.SetTitle(ctx, sess.ID, title); err != nil {
		return "", fmt.Errorf("title scheduled session %s: %w", sess.ID, err)
	}
	return sess.ID, nil
}

// Submit sends the prompt as the session's next turn with origin scheduler
// (design D6), so hooks can tell an unattended run from a user turn. It
// returns once the turn is accepted; the transcript persists as usual. When
// the thread already has a turn in flight, the prompt queues (task 2.2's
// busy-queue — the fire's recorded outcome stays ran: queueing never loses
// it) and submits when the thread frees. When an announcer is bound, the
// turn's terminal state is announced in the background (design D13) —
// best-effort, never part of the fire's outcome.
func (r *scheduleRuns) Submit(ctx context.Context, sessionID, prompt string) error {
	turn, err := r.runtime.Submit(ctx, agents.SendRequest{
		SessionID: sessionID,
		Message:   prompt,
		Origin:    hooks.OriginScheduler,
	})
	if errors.Is(err, agents.ErrTurnInProgress) {
		r.busy.enqueueBusy(sessionID, r.queuedSubmit(ctx, sessionID, prompt), func() bool {
			return r.runtime.Busy(context.Background(), sessionID)
		})
		return nil
	}
	if err != nil {
		return fmt.Errorf("submit scheduled run for session %s: %w", sessionID, err)
	}
	if r.announcer != nil && turn != nil {
		// The turn outlives the fire tick, and so does the announcement: the
		// submit context's cancellation is dropped (the runtime's own
		// record paths do the same), not inherited.
		go r.announceCompletion(context.WithoutCancel(ctx), sessionID, turn)
	}
	return nil
}

// queuedSubmit builds the busy-queue entry for one fire on sessionID: the
// deliver is the direct path's exact send (origin scheduler), and the
// completion announcement rides the drain when an announcer is bound — a
// queued run announces like a direct one.
func (r *scheduleRuns) queuedSubmit(ctx context.Context, sessionID, prompt string) queuedFire {
	qf := queuedFire{
		prompt: prompt,
		ctx:    context.WithoutCancel(ctx),
		deliver: func(ctx context.Context, prompt string) (*agents.Turn, error) {
			return r.runtime.Submit(ctx, agents.SendRequest{
				SessionID: sessionID,
				Message:   prompt,
				Origin:    hooks.OriginScheduler,
			})
		},
	}
	if r.announcer != nil {
		qf.after = func(ctx context.Context, turn *agents.Turn) {
			go r.announceCompletion(ctx, sessionID, turn)
		}
	}
	return qf
}

// turnFinished is the drain trigger Assemble wires into the runtime's
// WithTurnFinished callback: every non-group turn terminal reports here —
// foreign origins included, which is exactly what a queued fire on the
// shared thread waits for.
func (r *scheduleRuns) turnFinished(sessionID string) {
	r.busy.drain(sessionID)
}

// announceCompletion waits for the run's terminal state and reports it to
// the announcer (add-telegram-channel design D13): the schedule name is the
// session title (the fire path titles the session at Create), the excerpt is
// the turn's final assistant message. Best-effort: every failure is logged
// and dropped — RecordFire outcomes are never touched.
func (r *scheduleRuns) announceCompletion(ctx context.Context, sessionID string, turn *agents.Turn) {
	waitErr := turn.Wait()
	outcome := outcomeCompleted
	switch {
	case errors.Is(waitErr, agents.ErrTurnCancelled):
		outcome = outcomeCancelled
	case waitErr != nil:
		outcome = outcomeFailed
	}

	sess, err := r.sessions.Session(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "schedule runs: completion announce skipped, session unreadable",
			"session_id", sessionID, "error", err)
		return
	}

	excerpt := turnExcerpt(ctx, r.sessions, sessionID, turn.TurnID())
	if excerpt == "" && outcome == outcomeFailed {
		excerpt = truncateRunes(waitErr.Error(), maxExcerptRunes)
	}

	// The desktop mirror of the announcement (add-desktop-notifications
	// design D2/D5): the run's completion lands in the Schedules category.
	// The notification id deviates from design D5's sched:<scheduleID>:
	// <runID> — the RunCompletionAnnouncer seam carries no schedule id and
	// widening it would touch the Telegram implementation, which the design
	// forbids. A fire session is 1:1 with its run, so sessionID+turnID are
	// the deterministic key this site holds, and the route — the fire's
	// session — is the spec's click target. The title resolves through the
	// schedule/session resolver in notifications_wiring.go: the fire titles
	// the session "<schedule name> — <fire time>". Best-effort, like every
	// notification path: the enqueue never touches the announce outcome.
	if r.notifEngine != nil {
		r.notifEngine.Enqueue(notifications.Candidate{
			ID:       notifications.ScheduleNotificationID(sessionID, turn.TurnID()),
			Category: notifications.CategorySchedules,
			NameKey:  sessionID,
			Outcome:  outcome,
			Detail:   excerpt,
			Route:    notifications.Route{Kind: notifications.RouteSession, ID: sessionID},
			ThreadID: sessionID,
		})
	}

	if err := r.announcer.AnnounceRunCompletion(ctx, sess.Title, outcome, excerpt); err != nil {
		slog.WarnContext(ctx, "schedule runs: completion announce failed",
			"session_id", sessionID, "error", err)
	}
}

// turnExcerpt replays the session's persisted events and returns the turn's
// final assistant message, truncated to maxExcerptRunes without splitting a
// rune. Empty when the turn produced none. Events persisted before turn ids
// existed count as the session's — a fire session (scheduled or webhook)
// holds a single turn. Shared by the scheduler and webhook completion
// announcers (add-webhook-triggers design D2).
func turnExcerpt(ctx context.Context, sessSvc sessions.Service, sessionID, turnID string) string {
	evs, err := sessSvc.Events(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "schedule runs: completion excerpt read failed",
			"session_id", sessionID, "error", err)
		return ""
	}
	var last string
	for _, ev := range evs {
		if ev.Kind != sessions.KindAssistantMessage {
			continue
		}
		if turnID != "" && ev.TurnID != "" && ev.TurnID != turnID {
			continue // another turn's reply
		}
		last = ev.Text
	}
	return truncateRunes(last, maxExcerptRunes)
}

// truncateRunes clips s to its first max runes; a rune is never split.
func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
