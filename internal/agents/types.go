package agents

import "errors"

// ContextUsage is a session's context-window fill state: tokens used by the
// working context relative to the model's declared context limit. Used is
// display-grade accounting derived from persisted usage — the last
// completed turn's final input plus its output — not a billing figure.
type ContextUsage struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
	// LastInput and LastOutput are the last completed turn's input and
	// output token counts (design D7) — read from the same usage block Used
	// derives from, so the chat view can show the last turn's cost. Both
	// zero before any completed turn.
	LastInput  int `json:"last_input"`
	LastOutput int `json:"last_output"`
}

// Sentinel errors surfaced by the runtime. Callers test them with errors.Is;
// concrete failures wrap them with %w and context.
var (
	// ErrTurnInProgress is returned by Send when the session already has a
	// turn running. Senders queue the message and retry when the running
	// Turn completes.
	ErrTurnInProgress = errors.New("a turn is already running for this session")
	// ErrProviderNotConfigured is returned when an agent references a
	// provider that is missing, disabled, or has no API credential.
	ErrProviderNotConfigured = errors.New("provider not configured")
	// ErrProviderUnsupported is returned when the agent's provider has a
	// type the runtime has no connector for.
	ErrProviderUnsupported = errors.New("provider type not supported")
	// ErrModelNotListed is returned when a turn's model override is not in
	// the provider's model listing (the free-form-id types accept anything).
	ErrModelNotListed = errors.New("model not in provider listing")
	// ErrEffortUnsupported is returned when a turn's reasoning effort is not
	// in the effective model's capability set.
	ErrEffortUnsupported = errors.New("reasoning effort not supported by model")
	// ErrTurnCancelled is the terminal outcome of a cancelled turn: the run
	// was stopped on the user's request and a turn_cancelled event is on the
	// transcript with any partial output retained.
	ErrTurnCancelled = errors.New("turn cancelled")
	// ErrApprovalNotPending is returned by ResolveApproval when the named
	// interrupt is not the session's pending approval — a stale id, an
	// already-resolved decision, or a session with nothing pending. The
	// pending state is left intact (spec chat-approvals: conflict error).
	ErrApprovalNotPending = errors.New("no pending approval for this interrupt")
	// ErrInputNotPending is returned by ResolveInput, BeginTakeover, and
	// ResolveAttention when the named interrupt is not a live browser
	// attention request — a stale id, an already-resolved receipt, or a
	// pending request whose process (and in-memory value) is gone after a
	// restart. The pending state is left intact; the card resolves expired
	// client-side (design D3).
	ErrInputNotPending = errors.New("no pending browser input for this interrupt")
	// ErrArchiveBusy is returned by ArchiveSession when the agent's live
	// thread has a turn in flight (adopt-single-thread-per-agent design D4,
	// the delete precedent). The archived state is left intact; the caller
	// retries after the turn completes.
	ErrArchiveBusy = errors.New("the live thread has a turn in flight")
	// ErrArchiveApprovalPending is returned by ArchiveSession when the
	// agent's live thread is parked on a pending approval — the distinct
	// "waiting on you" refusal (design D4). The wrapped error names the
	// approval's command; the archived state is left intact.
	ErrArchiveApprovalPending = errors.New("the live thread is waiting on a pending approval")
	// ErrCompactBusy is returned by CompactSession when the session has a
	// turn in flight (spec agent-runtime "Manual compaction": the boundary
	// would slice a live turn). The log and the checkpoint are left intact;
	// the caller retries after the turn completes.
	ErrCompactBusy = errors.New("the session has a turn in flight")
	// ErrCompactApprovalPending is returned by CompactSession when the
	// session's turn is parked on a pending approval — the distinct
	// "waiting on you" refusal (the archive guard's two flavors). The
	// wrapped error names the approval's command; the log and the checkpoint
	// are left intact.
	ErrCompactApprovalPending = errors.New("the session is waiting on a pending approval")
)

// ArchiveResult is one ArchiveSession's outcome (adopt-single-thread-per-
// agent design D5): whether the tidy flush ran and the note describing what
// the caller may surface — the flush's result, or why it was skipped. The
// archive itself always proceeded when err is nil.
type ArchiveResult struct {
	// Flushed reports whether the tidy flush summarized the thread's history
	// into a compaction checkpoint.
	Flushed bool
	// Note is the human-readable flush outcome — success note or skip
	// reason. Empty never.
	Note string
}

// CompactResult is one CompactSession's outcome (add-manual-compaction
// design D1): whether a compaction ran and the note describing what the
// caller may surface — the success note, or the quiet no-op's reason.
// Refusals (a turn in flight) and summarizer failures return as errors,
// never as a result; Compacted false with a nil error is the quiet no-op.
type CompactResult struct {
	// Compacted reports whether the compaction ran: the checkpoint was
	// persisted and the marker event landed on the transcript.
	Compacted bool
	// Note is the human-readable outcome — success note or skip reason.
	// Empty never.
	Note string
}
