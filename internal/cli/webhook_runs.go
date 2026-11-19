package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/groups"
	"github.com/oniharnantyo/buddies/internal/notifications"
	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/webhooks"
)

// webhookRuns implements webhooks.Runs over the agent runtime and the
// sessions service — the webhook twin of scheduleRuns (add-webhook-triggers
// design D2: schedule-shaped agent-target fires). Its fields are bound after
// the runtime exists because the same construction cycle that needs this
// adapter builds the runtime; nothing calls it before Assemble returns
// (deliveries start on the gateway's first Running transition).
type webhookRuns struct {
	runtime  agents.Manager
	sessions sessions.Service
	// notifEngine, when bound in Assemble alongside the fields above, gates
	// webhook-fire completions into the notifications engine's Webhooks
	// category (add-webhook-triggers spec "Agent-target completions
	// notify"). Nil — the tests' default — means no notifications:
	// announceCompletion behaves exactly as before.
	notifEngine *notifications.Engine
	// busy holds the deliveries whose shared thread had a turn in flight at
	// Submit (adopt-single-thread-per-agent task 2.3 — the scheduler
	// adapter's queueing rule, same fireQueue): the per-session FIFO
	// drained through turnFinished. The zero value is ready.
	busy fireQueue
}

var _ webhooks.Runs = (*webhookRuns)(nil)

// Create resolves the agent's live thread (adopt-single-thread-per-agent
// task 2.3 — no fresh session per delivery; the delivery log's id is the
// thread the ordinary chat surface opens), titles it before the first
// message ONLY when the thread is a fresh mint (the receiver passes
// "<endpoint name> — <delivery time>"; an existing thread keeps its title),
// and returns the session id.
func (r *webhookRuns) Create(ctx context.Context, agentID, title string) (string, error) {
	sess, err := r.runtime.SessionForInbound(ctx, agentID)
	if err != nil {
		return "", fmt.Errorf("create webhook fire session for agent %s: %w", agentID, err)
	}
	if sess.Title != "" {
		return sess.ID, nil // an existing thread: never retitle it
	}
	if err := r.sessions.SetTitle(ctx, sess.ID, title); err != nil {
		return "", fmt.Errorf("title webhook fire session %s: %w", sess.ID, err)
	}
	return sess.ID, nil
}

// Submit sends the prompt as the session's next turn with the origin the
// receiver stamps (hooks.OriginWebhook), so hooks can tell an unattended run
// from a user turn. It returns once the turn is accepted, not when it
// finishes. When the thread already has a turn in flight, the prompt queues
// (task 2.3's busy-queue — the delivery answers accepted either way:
// queueing never loses it) and submits when the thread frees, so no turn
// handle exists yet and none returns. When the notification engine is
// bound, the turn's terminal state is announced in the background —
// best-effort, never part of the delivery's recorded outcome.
func (r *webhookRuns) Submit(ctx context.Context, sessionID, prompt, origin string) (webhooks.TurnView, error) {
	turn, err := r.runtime.Submit(ctx, agents.SendRequest{
		SessionID: sessionID,
		Message:   prompt,
		Origin:    origin,
	})
	if errors.Is(err, agents.ErrTurnInProgress) {
		r.busy.enqueueBusy(sessionID, r.queuedSubmit(ctx, sessionID, prompt, origin), func() bool {
			return r.runtime.Busy(context.Background(), sessionID)
		})
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("submit webhook fire for session %s: %w", sessionID, err)
	}
	if r.notifEngine != nil && turn != nil {
		// The turn outlives the delivery's HTTP answer, and so does the
		// announcement: the submit context's cancellation is dropped (the
		// scheduler adapter's rule), not inherited.
		go r.announceCompletion(context.WithoutCancel(ctx), sessionID, turn)
	}
	return turn, nil
}

// queuedSubmit builds the busy-queue entry for one delivery on sessionID:
// the deliver is the direct path's exact send (the receiver's origin), and
// the completion notification rides the drain when the engine is bound — a
// queued fire notifies like a direct one.
func (r *webhookRuns) queuedSubmit(ctx context.Context, sessionID, prompt, origin string) queuedFire {
	qf := queuedFire{
		prompt: prompt,
		ctx:    context.WithoutCancel(ctx),
		deliver: func(ctx context.Context, prompt string) (*agents.Turn, error) {
			return r.runtime.Submit(ctx, agents.SendRequest{
				SessionID: sessionID,
				Message:   prompt,
				Origin:    origin,
			})
		},
	}
	if r.notifEngine != nil {
		qf.after = func(ctx context.Context, turn *agents.Turn) {
			go r.announceCompletion(ctx, sessionID, turn)
		}
	}
	return qf
}

// turnFinished is the drain trigger Assemble wires into the runtime's
// WithTurnFinished callback — the scheduleRuns adapter's rule: every
// non-group turn terminal, foreign origins included, drains the shared
// thread's queue.
func (r *webhookRuns) turnFinished(sessionID string) {
	r.busy.drain(sessionID)
}

// announceCompletion waits for the fire's terminal state and enqueues a
// Webhooks-category candidate (add-webhook-triggers spec "Agent-target
// completions notify", mirroring the scheduled-run completion path): the
// title resolves through the engine's agent resolver — a webhook fire is an
// agent-target run, so the name key is the session's agent, not the session —
// and the excerpt is the turn's final assistant message. There is no
// home-chat announcement: the spec scopes group deliveries to the transcript
// and agent deliveries to the desktop notification. Best-effort: every
// failure is logged and dropped — the receiver already answered 202 and the
// recorded delivery outcome is never touched.
func (r *webhookRuns) announceCompletion(ctx context.Context, sessionID string, turn *agents.Turn) {
	waitErr := turn.Wait()
	outcome := outcomeCompleted
	switch {
	case errors.Is(waitErr, agents.ErrTurnCancelled):
		outcome = outcomeCancelled
	case waitErr != nil:
		outcome = outcomeFailed
	}

	excerpt := turnExcerpt(ctx, r.sessions, sessionID, turn.TurnID())
	if excerpt == "" && outcome == outcomeFailed {
		excerpt = truncateRunes(waitErr.Error(), maxExcerptRunes)
	}

	// Best-effort by the notifications contract: the Enqueue gates and
	// delivers on its own goroutine path and never returns an error; a failed
	// delivery is logged inside the engine and cannot reach this site.
	r.notifEngine.Enqueue(notifications.Candidate{
		ID:       notifications.WebhookNotificationID(sessionID, turn.TurnID()),
		Category: notifications.CategoryWebhooks,
		Origin:   notifications.OriginWebhook,
		NameKey:  sessionAgentID(r.sessions, sessionID),
		Outcome:  outcome,
		Detail:   excerpt,
		Route:    notifications.Route{Kind: notifications.RouteSession, ID: sessionID},
		ThreadID: sessionID,
	})
}

// groupSender adapts the groups service onto webhooks.GroupSender
// (add-webhook-triggers design D2): one user-authored send of the rendered
// text — mentions, lead routing, and task behavior are the send path's own.
type groupSender struct {
	groups *groups.Service
	// msgs reads the transcript after the send so the produced message id can
	// ride the delivery log (the send path answers with an error only).
	msgs store.AgentGroupStore
}

var _ webhooks.GroupSender = (*groupSender)(nil)

// webhookGroupReadWindow bounds the post-send transcript read: the row this
// send appended sits at the window's tail unless the send's own routing
// appended more, which a group's roster size bounds far below this.
const webhookGroupReadWindow = 100

// Send appends text to the group's transcript as the user through the
// service's send path and returns the transcript message id the delivery log
// records. The send answers with an error only, so the id is resolved with a
// bounded post-send transcript read: the newest user message row appended
// after the pre-send sequence snapshot. Rows append serialized under the
// group's write lock, so our row precedes any later send's; a send that
// slips in between this Send's return and the read would shadow it — the
// id then points at the sibling row (same rendered shape), which the
// delivery log tolerates.
func (g groupSender) Send(ctx context.Context, groupID, text string) (string, error) {
	before, err := g.msgs.LastSeq(ctx, groupID)
	if err != nil {
		return "", fmt.Errorf("webhook group delivery to %s: read transcript head: %w", groupID, err)
	}
	if err := g.groups.Send(ctx, groups.SendRequest{GroupID: groupID, Text: text}); err != nil {
		return "", fmt.Errorf("webhook group delivery to %s: %w", groupID, err)
	}

	rows, err := g.msgs.ListMessages(ctx, groupID, 0, webhookGroupReadWindow)
	if err != nil {
		// The send succeeded; a failed id lookup only degrades the delivery
		// log's link, never the delivery.
		slog.WarnContext(ctx, "webhook group delivery: transcript read for message id failed",
			"group_id", groupID, "error", err)
		return "", nil
	}
	var messageID string
	for _, row := range rows {
		if row.Seq <= before {
			continue
		}
		if row.Kind != store.GroupMessageKindMessage || row.AuthorKind != store.GroupAuthorKindUser {
			continue // coordinator lines and member results are not the delivery
		}
		messageID = row.MessageID
	}
	return messageID, nil
}
