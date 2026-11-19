package cli

// The trigger adapters' busy-queue (adopt-single-thread-per-agent, tasks
// 2.2/2.3): with every surface submitting into one live thread per agent, a
// fire whose thread has a turn in flight is rejected with
// agents.ErrTurnInProgress where it previously minted its own session. The
// specs' queueing rule — fires queue in arrival order and queueing must not
// lose a prompt — lands here: the prompt joins a per-session FIFO and
// submits when the in-flight turn finishes. The runtime's turn-finished
// callback is the drain trigger; one prompt submits per trigger and the
// submitted turn's own finish triggers the next, so FIFO pacing needs no
// polling loop and at most one queued submit is ever in flight per session.
// Shared by scheduleRuns and webhookRuns.

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/oniharnantyo/buddies/internal/agents"
)

// queuedFire is one prompt waiting for a busy thread: the fire tick's
// context with cancellation dropped (the queued turn outlives the tick —
// the adapters' announce rule), and the deliver that submits it with the
// surface's origin. deliver answers agents.ErrTurnInProgress when the
// thread was claimed again between the trigger and the submit; after, when
// non-nil, rides a successful submit (the completion announcement the
// direct path would have started).
type queuedFire struct {
	ctx     context.Context
	prompt  string
	deliver func(ctx context.Context, prompt string) (*agents.Turn, error)
	after   func(ctx context.Context, turn *agents.Turn)
}

// fireQueue is one trigger adapter's per-session FIFO of busy-rejected
// fires. The zero value is ready; the map fills lazily so the adapters'
// composite literals need no constructor.
type fireQueue struct {
	mu     sync.Mutex
	queued map[string][]queuedFire
}

// enqueueBusy appends the fire to its session's FIFO in arrival order, then
// runs the lost-wakeup guard: the drain trigger can land between the busy
// rejection and this append (the busy record clears before the runtime's
// callback fires), so a thread that reads idle after the append drains
// immediately. busy is the runtime's Busy probe for the session.
func (q *fireQueue) enqueueBusy(sessionID string, f queuedFire, busy func() bool) {
	q.mu.Lock()
	if q.queued == nil {
		q.queued = make(map[string][]queuedFire)
	}
	q.queued[sessionID] = append(q.queued[sessionID], f)
	q.mu.Unlock()
	if !busy() {
		q.drain(sessionID)
	}
}

// drain submits the head of the session's queue — the turn-finished
// trigger's action and the enqueue guard's. It submits at most one prompt
// per call: the submitted turn's own turn-finished event triggers the next
// drain, so arrival order holds without a drainer loop. A prompt whose
// submit hits a busy thread again (a foreign turn raced in between the
// trigger and the submit) returns to the head; the thread's next trigger
// retries it. A non-busy failure drops the entry with a logged warning —
// the same failure the direct submit path would have surfaced, best-effort
// like the adapters' every background path. Concurrent drains are safe: the
// pop is atomic, and a second drain over an emptied queue is a no-op.
func (q *fireQueue) drain(sessionID string) {
	q.mu.Lock()
	qs := q.queued[sessionID]
	if len(qs) == 0 {
		q.mu.Unlock()
		return
	}
	f := qs[0]
	q.queued[sessionID] = qs[1:]
	q.mu.Unlock()

	turn, err := f.deliver(f.ctx, f.prompt)
	if errors.Is(err, agents.ErrTurnInProgress) {
		q.pushBack(sessionID, f)
		return
	}
	if err != nil {
		slog.WarnContext(f.ctx, "trigger fire queue: queued prompt failed",
			"session_id", sessionID, "error", err)
		return
	}
	if f.after != nil {
		f.after(f.ctx, turn)
	}
}

// pushBack returns a busy-again entry to the head — arrival order holds.
func (q *fireQueue) pushBack(sessionID string, f queuedFire) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.queued[sessionID] = append([]queuedFire{f}, q.queued[sessionID]...)
}
