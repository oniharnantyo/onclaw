package agents

import (
	"context"

	"github.com/oniharnantyo/buddies/internal/agents/hooks"
	"github.com/oniharnantyo/buddies/internal/agents/mcp"
	"github.com/oniharnantyo/buddies/internal/agents/subagents"
	"github.com/oniharnantyo/buddies/internal/agents/tools/docgen"
	"github.com/oniharnantyo/buddies/internal/attachments"
	"github.com/oniharnantyo/buddies/internal/knowledge"
	"github.com/oniharnantyo/buddies/internal/scheduler"
	"github.com/oniharnantyo/buddies/internal/sessions"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/workspaces"
)

// SendRequest is the full send shape: one turn dispatch's session, user text,
// attachment capability keys, and the run's origin. Send is the (sessionID,
// message) shorthand over it; Submit takes the whole shape so non-UI callers
// (the scheduler, design D6) can name who started the run.
type SendRequest struct {
	// SessionID is the chat session the turn runs in.
	SessionID string
	// Message is the user text (empty for an attachment-only send).
	Message string
	// AttachmentKeys names uploaded files riding the message (spec
	// chat-attachments); empty for a plain text send.
	AttachmentKeys []string
	// Origin names who started the run (design D6) — hooks.OriginUser when
	// empty — and is stamped on every hook event the run raises.
	Origin string
}

// Manager is the agent runtime's public surface: it creates chat sessions
// for stored agents, executes turns asynchronously, exposes per-session
// live subscriptions, and reports context-window usage. It speaks no eino
// types (see doc.go).
//
// Concurrency: Send serializes turns per session — a second Send on a
// session with an in-flight turn fails with ErrTurnInProgress; senders queue
// and resend after the running Turn completes. Distinct sessions run
// concurrently. Group dispatches (SubmitGroup) queue on the agent's turn
// lane while the agent has any turn in flight anywhere — own chat or group
// thread — and drain in arrival order when the lane frees (add-agent-groups
// design D6); they never fail with ErrTurnInProgress.
type Manager interface {
	// CreateSession registers a new, untitled chat session for the agent;
	// store.ErrNotFound when the agent does not exist. The runtime titles
	// the session from its first message.
	CreateSession(ctx context.Context, agentID string) (sessions.Session, error)
	// SessionForInbound resolves the agent's live (non-archived) thread for
	// an inbound trigger (adopt-single-thread-per-agent design D3; the
	// refine-roster-session-history 2026-11-21 revision re-keys it) — the
	// one routing seam every entry surface shares: the desktop send path,
	// scheduled fires, webhook deliveries, and telegram dispatch. The
	// agent's most recently active live session returns as-is (several live
	// sessions per agent may coexist — schema v27 dropped the v25 partial
	// unique index); when none exists one is minted (untitled, like
	// CreateSession). store.ErrNotFound when the agent does not exist.
	// Group member sessions do not pass through this seam (design D3).
	SessionForInbound(ctx context.Context, agentID string) (sessions.Session, error)
	// StartSession mints the fresh live thread the new-chat action asks for
	// (refine-roster-session-history "New chat starts a thread", the
	// 2026-11-21 revision): a new untitled live session is created
	// immediately and nothing else changes — no archive, no busy guard (the
	// new session's turn slot is free by construction; a turn streaming on
	// another of the agent's threads is untouched). The minted session is
	// the agent's most recently created live one, so ambient inbound lands
	// in it. store.ErrNotFound when the agent does not exist. The runtime
	// titles the session from its first message.
	StartSession(ctx context.Context, agentID string) (sessions.Session, error)
	// ResumeSession unarchives the chosen archived session (refine-roster-
	// session-history "Resume unarchives a thread", the 2026-11-21
	// multi-live revision): the archive stamp clears and the session joins
	// the agent's live set alongside its other live threads — no other
	// session is archived, mutated, or refused, and the resumed transcript
	// continues where it left off. Ordered refusals: the target must exist,
	// belong to the agent, and be archived — an already-live target fails
	// with ErrResumeLive and a foreign or absent one with store.ErrNotFound
	// (store.ErrNotFound for an unknown agent too).
	ResumeSession(ctx context.Context, agentID, sessionID string) (sessions.Session, error)
	// CompactSession compacts the session on the user's explicit request
	// (add-manual-compaction design D1, spec agent-runtime "Manual
	// compaction"): the log boundary is taken at the last complete turn
	// edge, the session's effective model resolves through the same path the
	// turn gate uses (the session row's model/effort overrides win per
	// field; empty inherits the agent's), and RunCompaction summarizes the
	// view up to the boundary — the checkpoint persists whole or not at all,
	// the durable facts ride the summarizer's memory flush, and the
	// compaction marker lands on the transcript and the live subscriptions
	// exactly as for an automatic compaction. No threshold gate applies: a
	// manual compaction runs below the automatic 80% threshold. A turn in
	// flight refuses the invocation — ErrCompactApprovalPending naming the
	// parked approval's command, ErrCompactBusy otherwise — with the log and
	// the checkpoint left intact; a session with no compactable view (a
	// fresh thread, or nothing message-bearing beyond the last compaction)
	// is a quiet no-op — Compacted false with a note, no checkpoint written.
	// A summarizer failure surfaces as the error and mutates nothing
	// (RunCompaction's whole-or-nothing rule). store.ErrNotFound for an
	// unknown session, or when the session's agent no longer exists.
	CompactSession(ctx context.Context, sessionID string) (CompactResult, error)
	// Send submits one user message (with optional attachment capability
	// keys, design D5) and returns promptly, while the turn proceeds in the
	// background. The turn persists its events regardless of any subscriber;
	// the returned Turn carries the terminal outcome. Fails with
	// store.ErrNotFound for an unknown session, ErrTurnInProgress when the
	// session is busy, and a rejection error for more than
	// attachments.MaxPerMessage keys or a key that was never uploaded.
	// Message-only sends keep the (sessionID, message) call shape; an empty
	// message with attachment keys is the attachment-only send (spec
	// chat-attachments). Model and provider failures do NOT fail Send: they
	// surface as the turn's terminal error and a persisted turn_error event.
	Send(ctx context.Context, sessionID, message string, attachmentKeys ...string) (*Turn, error)
	// Submit dispatches one turn from the full request shape (design D6,
	// spec add-scheduler "Scheduled runs are distinguishable to hooks") and
	// returns promptly, while the turn proceeds in the background — the same
	// path Send takes, with the run's origin made explicit: req.Origin names
	// who started the run (hooks.OriginUser when empty) and is stamped on
	// every hook event the run raises, so a hook can treat an unattended run
	// differently. The turn persists its events regardless of any
	// subscriber; the returned Turn carries the terminal outcome. Fails
	// exactly like Send: store.ErrNotFound for an unknown session,
	// ErrTurnInProgress when the session is busy, and a rejection error for
	// bad attachments. Model and provider failures do NOT fail Submit: they
	// surface as the turn's terminal error and a persisted turn_error event.
	Submit(ctx context.Context, req SendRequest) (*Turn, error)
	// SubmitGroup dispatches one group member turn (add-agent-groups design
	// D3/D6) and returns promptly: the req.Packet — built by the group turn
	// source — is the turn's whole model input (the member session's log is
	// never replayed into a group turn), and the turn runs on the member's
	// own session through the normal turn path (busy slot, turn events,
	// checkpointing). The dispatch queues on the agent's turn lane while the
	// agent has any turn in flight — own chat or group thread — and starts
	// in arrival order when the lane frees; it never fails with
	// ErrTurnInProgress. The returned Turn carries the dispatched turn's
	// terminal outcome, for a queued dispatch included. Fails with
	// store.ErrNotFound for an unknown session and ErrGroupTurnsUnavailable
	// when no group turn source is wired. Model, provider, and tool-source
	// failures do NOT fail SubmitGroup: they surface as the turn's terminal
	// error.
	SubmitGroup(ctx context.Context, req GroupTurnRequest) (*Turn, error)
	// SummarizeText runs one direct summarizer call on the agent's
	// configured model (add-agent-groups design D3): the compaction
	// summarizer prompt with the caller's instruction appended leads the
	// system message, text is the material to summarize, and the model's
	// reply text returns. It acquires neither the agent's turn lane nor any
	// session's busy slot — group summary maintenance calls it after a
	// member turn completes, and a lane acquisition there would deadlock
	// against the very turn that triggered it. Fails with store.ErrNotFound
	// for an unknown agent; model failures surface as the error.
	SummarizeText(ctx context.Context, agentID, instruction, text string) (string, error)
	// Regenerate re-runs a turn's prompt as a new alternative answer (design
	// D7, spec chat-view "Regenerate and branch variants"): the original
	// turn's user text (and attachments, re-sent from disk — never
	// re-uploaded) drives a NEW turn whose reply events carry the
	// variant_of marker; the original prompt is not re-persisted. Fails with
	// store.ErrNotFound for an unknown session, ErrTurnInProgress when the
	// session is busy, and an error when the turn has no persisted user
	// message to re-run.
	Regenerate(ctx context.Context, sessionID, turnID string) (*Turn, error)
	// Subscribe registers a live subscription for the session's events;
	// store.ErrNotFound when the session does not exist. Events emitted
	// before Subscribe (or dropped under backpressure) are recovered by
	// replaying the session's events from the store.
	Subscribe(ctx context.Context, sessionID string) (Subscription, error)
	// Resync re-fires the running turn's composite in-flight snapshot
	// (enhance-resumable-streams design D5) to ALL of the session's live
	// subscribers — the multi-tab reconcile: every attached surface folds the
	// same one-event state and rebaselines its delta count. Idle or unknown
	// sessions are a safe no-op. Cheap and side-effect-free: the snapshot is
	// one mutex build, it never persists, and the running turn is untouched.
	Resync(ctx context.Context, sessionID string) error
	// ContextUsage reports the session's context-window fill state against
	// the agent's resolved limit (its override when set, the model catalog
	// window otherwise); store.ErrNotFound for an unknown session.
	ContextUsage(ctx context.Context, sessionID string) (ContextUsage, error)
	// Cancel stops the session's in-flight turn: the run is cancelled (the
	// runtime's safe-point cancel first, an escalation to the turn's context
	// after the grace period), a terminal turn_cancelled event is persisted
	// with any partial output retained, and the session is released so the
	// next send dispatches normally. Cancelling a turn parked on a pending
	// approval discards the run and clears the pending approval. Cancelling
	// with no turn in flight drops the session's queued group dispatches
	// instead (add-agent-groups design D6) — their Turns complete with
	// ErrTurnCancelled and never run — and with nothing queued it is a safe
	// no-op (spec agent-runtime "Turn cancellation").
	Cancel(ctx context.Context, sessionID string) error
	// ResolveApproval submits the user's decision for the session's pending
	// approval (spec chat-approvals "Decision side-channel"). Approving
	// resumes the interrupted turn from its checkpoint so the command
	// executes and the turn runs to completion; denying feeds a refusal back
	// to the model in place of the execution and the turn continues. A
	// decision for an interrupt that is not pending fails with
	// ErrApprovalNotPending and changes nothing.
	ResolveApproval(ctx context.Context, sessionID, interruptID string, approved bool) error
	// ResolveInput submits the user-typed secret for the session's pending
	// browser attention request (add-browser-login-handover design D3,
	// spec chat-approvals "Browser attention requests"). The value is handed
	// to the parked tool call for delivery to the browser engine and is NEVER
	// persisted: the input_resolved receipt records the outcome, the redacted
	// length, and the optional saved-login id only. text is dropped (and the
	// error surfaces) when the request cannot be completed: an interrupt that
	// is not pending, a takeover-kind request, or a pending request whose
	// process was lost fails with ErrInputNotPending and changes nothing.
	ResolveInput(ctx context.Context, sessionID, interruptID, text, identifier string, savedAs bool, savedLoginID string) error
	// BeginTakeover approves the session's pending browser takeover request
	// (design D8): the parked tool call hands the profile's browser over to
	// the user (headed relaunch on the child, or the streamed takeover on a
	// display-less host — the result then carries the stream session id the
	// takeover card's canvas mode and the WS lane ride,
	// add-remote-takeover-viewer; empty on the headed and client paths) and
	// the card flips active when this returns nil. A request that is not a
	// live pending takeover fails with ErrInputNotPending and changes nothing.
	BeginTakeover(ctx context.Context, sessionID, interruptID string) (BeginTakeoverResult, error)
	// BeginTakeoverViaClient approves the session's pending browser takeover
	// request through the connected client (add-client-takeover): the parked
	// tool call holds the session without the headed relaunch and the
	// harvested jar returns via DeliverClientTakeoverJar. The card flips
	// active exactly when this returns nil; the same stale-id rules as
	// BeginTakeover apply.
	BeginTakeoverViaClient(ctx context.Context, sessionID, interruptID string) error
	// ResolveAttention ends the session's pending browser takeover (design
	// D8): outcome is "completed" (the user pressed Done) or "cancelled" —
	// the receipt lands on the transcript and the parked tool call returns
	// its ending result. An interrupt that is not a live pending request
	// fails with ErrInputNotPending and changes nothing.
	ResolveAttention(ctx context.Context, sessionID, interruptID, outcome string) error
	// Busy reports whether the session has a turn in flight — running or
	// parked on a pending approval (spec chat-view: the running indicator,
	// and the delete refusal for a session with a turn in flight).
	Busy(ctx context.Context, sessionID string) bool
	// TurnState reports whether the session has a turn in flight (running or
	// parked on an approval) and its turn ID. When idle or unknown, reports
	// false and empty turnID.
	TurnState(ctx context.Context, sessionID string) (busy bool, turnID string)
	// RunningSessions reports the session IDs with a turn in flight —
	// running or parked on a pending approval (add-grouped-session-rail
	// design D2) — so the UI can reconstruct the busy set without a
	// per-session subscription. The result is empty, never nil, when no turn
	// is in flight.
	RunningSessions(ctx context.Context) []string
	// ParkedSessions reports the session IDs whose in-flight turn is parked
	// on a pending approval (adopt-single-thread-per-agent): the app-wide
	// view the roster's waiting state reads — the same source the archive
	// guard's parked refusal consults (turnBlocker). The result is empty,
	// never nil, when nothing is parked.
	ParkedSessions(ctx context.Context) []string
}

// Option configures the agent runtime at construction.
type Option func(*manager)

// WithPromptDocs supplies the persona-document source turns compose from
// (the agent's identity, soul and bootstrap documents, read fresh each
// turn). Unset — the default — turns run without persona documents
// (null-object behavior: agents without documents still chat).
func WithPromptDocs(d PromptDocs) Option {
	return func(m *manager) { m.prompts = d }
}

// WithWorkspaces supplies the workspace source turns root the jailed tools
// at (filesystem, shell, delete_file, task plan tools — resolved per agent slug, see
// gate.go). Unset — the default — no workspace-rooted tool is ever offered:
// agents keep chatting with the workspace-free tools only.
func WithWorkspaces(w *workspaces.Manager) Option {
	return func(m *manager) { m.workspaces = w }
}

// WithMCPManager supplies the MCP connection cache turns draw the agent's
// opted-in servers' tools from through the mcp.ToolSource seam (design D7,
// see mcp.go). Unset — the default — a no-op source contributes zero MCP
// tools: agents keep chatting without MCP.
func WithMCPManager(source mcp.ToolSource) Option {
	return func(m *manager) {
		if source != nil {
			m.mcpManager = source
		}
	}
}

// WithComputerSandbox supplies the sandbox-resolution seam behind the
// computer-use toolset registration (add-sandbox-seam design D5, see
// computer_sandbox.go): registration consults the agent's resolution instead
// of the build tag. Unset — the default — registered system servers ride the
// allowlist rule alone.
func WithComputerSandbox(cs ComputerUseSandbox) Option {
	return func(m *manager) {
		if cs != nil {
			m.computer = cs
		}
	}
}

// WithBrowserSandbox supplies the sandbox-resolution seam behind the
// browser-use calls' machine-backed execution site (add-machine-sandbox
// task 2.4, see browser_sandbox.go): machine-backed agents' calls stamp the
// guest CDP endpoint and attach to the machine's own Chromium; every other
// agent keeps the local launcher. Unset — the default — browser calls stay
// byte-identical to the pre-machine behavior.
func WithBrowserSandbox(bs BrowserSandbox) Option {
	return func(m *manager) {
		if bs != nil {
			m.browser = bs
		}
	}
}

// WithSkills supplies the global skills library directory turns draw skills
// from (design D6): each turn resolves a two-tier backend over this
// directory plus the agent's workspace skills directory (agent tier wins on
// a name conflict), gated by the store's registry enable flags and the
// agent's skill allowlist (see skills.go). Unset — the default — turns
// carry no skill metadata: agents keep chatting without skills.
func WithSkills(globalDir string) Option {
	return func(m *manager) {
		if globalDir != "" {
			m.skillsDir = globalDir
		}
	}
}

// WithAttachments supplies the attachment store turns read uploaded content
// from (design D5): a turn whose message carries attachment keys resolves
// their metadata against it and reads the bytes for the multi-part model
// input. Unset — the default — turns reject attachment keys: agents keep
// chatting without attachments.
func WithAttachments(dir string) Option {
	return func(m *manager) {
		if dir != "" {
			m.attachments = attachments.NewStore(dir, m.store.Attachments())
		}
	}
}

// WithKnowledge supplies the knowledge corpus store turns save documents
// into through save_document and mount read-only at /knowledge
// (add-knowledge-corpus design D3/D4). Unset — the default — the save_document
// tool is withheld and no turn exposes the corpus: agents keep chatting
// without knowledge.
func WithKnowledge(dir string) Option {
	return func(m *manager) {
		if dir != "" {
			m.knowledge = knowledge.NewStore(dir, m.store.Documents())
		}
	}
}

// WithBrowserDir supplies the browser tool's home directory (spec
// add-browser-tool D10): profile user-data directories root at
// <browserDir>/profiles and screenshots at <browserDir>/screenshots. Unset —
// the default — the browser tool keeps its own fallback location.
func WithBrowserDir(dir string) Option {
	return func(m *manager) {
		if dir != "" {
			m.browserDir = dir
		}
	}
}

// WithScheduler supplies the schedule service the scheduler tool drives
// (spec add-scheduler): the turn-scoped tool created in buildDirectTool is a
// thin client over it (add-scheduler design D1/D8). Unset — the default —
// the scheduler tool is withheld from the catalog entirely: agents keep
// chatting without scheduling.
func WithScheduler(s *scheduler.Service) Option {
	return func(m *manager) {
		if s != nil {
			m.scheduler = s
		}
	}
}

// WithHooks supplies the hook dispatcher turns resolve their lifecycle-hook
// chain from (design D4, spec agent-hooks; see hooks.go). Unset — the
// default — a no-op dispatcher resolves an empty chain: turns run without
// hooks, and nothing about the turn path changes.
func WithHooks(d *hooks.Dispatcher) Option {
	return func(m *manager) {
		if d != nil {
			m.hooks = d
		}
	}
}

// WithTurnTransition supplies the callback fired on every in-flight
// transition (add-grouped-session-rail design D2): busy=true when a turn
// claims the session's busy slot (Send, Submit, Regenerate), busy=false when
// the record clears on a terminal outcome (completed, error, cancelled —
// including a cancel of a turn parked on an approval). Parking on a pending
// approval and resolving it are not transitions — the turn stays in flight
// throughout. Production wires it to the host's event emitter; the runtime
// core is where UI dispatch, scheduler fire, and gateway trigger converge.
// Unset — the default — transitions go unobserved.
func WithTurnTransition(cb func(sessionID string, busy bool)) Option {
	return func(m *manager) {
		if cb != nil {
			m.onTransition = cb
		}
	}
}

// TurnOutcome discriminates a turn's terminal outcome
// (add-desktop-notifications design D2): what the WithTurnFinished callback
// reports, mapped from the turn's terminal error.
type TurnOutcome string

const (
	// TurnCompleted marks a turn that ran to its normal completion.
	TurnCompleted TurnOutcome = "completed"
	// TurnFailed marks a turn whose terminal error was a failure — a model,
	// provider, or composition error surfaced as the turn's outcome.
	TurnFailed TurnOutcome = "failed"
	// TurnCancelled marks a turn stopped on the user's request, in flight or
	// parked on a pending approval.
	TurnCancelled TurnOutcome = "cancelled"
)

// ParkKind discriminates why a session parked with its turn still in flight
// (add-desktop-notifications design D2): what the WithSessionParked callback
// reports. A park fires no transition — the turn stays busy throughout — so
// without this callback the strongest attention trigger would be invisible.
type ParkKind string

const (
	// ParkApproval marks a turn parked on a pending shell-command approval.
	ParkApproval ParkKind = "approval"
	// ParkInput marks a turn parked on a browser attention request — a
	// secret submission or a takeover handover.
	ParkInput ParkKind = "input"
)

// WithTurnFinished supplies the callback fired once per non-group turn's
// terminal outcome (add-desktop-notifications design D2): the session, the
// dispatch's origin, the outcome mapped from the terminal error, and the turn
// id. It fires after the busy record clears, exactly at the turn-terminal
// sites — completed, failed, and cancelled alike, whatever the origin (a
// scheduler-origin run reports truthfully; the consumer filters). Group-lane
// turns never fire: their task-level terminal is the group report, and a
// turn-level report would double-notify. Unset — the default — finished
// turns go unobserved.
func WithTurnFinished(cb func(sessionID string, origin hooks.Origin, outcome TurnOutcome, turnID string)) Option {
	return func(m *manager) {
		if cb != nil {
			m.onTurnFinished = cb
		}
	}
}

// WithSessionParked supplies the callback fired when a turn parks the session
// on an attention request (add-desktop-notifications design D2): the session,
// the park kind, the interrupt id (design D5's deterministic
// park:<sessionID>:<interruptID> notification id's key), and the detail
// describing the request — the command awaiting approval, or the prompt/method
// of a browser attention card. It fires only at the park installs; the
// resolve, cancel, and completion paths never fire it. Unset — the default —
// parks go unobserved.
func WithSessionParked(cb func(sessionID string, kind ParkKind, interruptID, detail string)) Option {
	return func(m *manager) {
		if cb != nil {
			m.onSessionParked = cb
		}
	}
}

// WithSessionUnparked supplies the callback fired when a live-parked approval
// resolves and the turn stays in flight (adopt-single-thread-per-agent): the
// session, read after the busy record's pending approval cleared, so an emit
// that recomputes the app-wide parked set at fire time sees it already
// unparked. The park itself announces through WithSessionParked; a resolution
// that ends the turn (a cancel, a terminal) announces through
// WithTurnTransition instead — those are the parked set's only signals, since
// parks and live resolutions fire no in-flight transition. Unset — the
// default — unparks go unobserved.
func WithSessionUnparked(cb func(sessionID string)) Option {
	return func(m *manager) {
		if cb != nil {
			m.onSessionUnparked = cb
		}
	}
}

// NewManager wires the agent runtime onto the store: sessions persist
// through the sessions service and models build through the provider
// registry over the store's provider configurations. Options apply
// construction-time configuration (WithPromptDocs, WithWorkspaces, WithHooks).
func NewManager(s store.Store, opts ...Option) Manager {
	return newManager(s, sessions.NewService(s), newModelRegistry(s), opts...)
}

// newManager is the injection seam for the store, session service, and
// model registry. It exists so tests can substitute a fake model registry;
// production callers use NewManager.
func newManager(s store.Store, svc sessions.Service, registry modelRegistry, opts ...Option) *manager {
	m := &manager{
		store:           s,
		sessions:        svc,
		registry:        registry,
		resolver:        NewCapabilityResolver(s),
		mcpManager:      noopMCPServer{},
		hooks:           hooks.NewNoopDispatcher(),
		docgen:          docgen.NewConverter(),
		baseCtx:         context.Background(),
		subs:            make(map[string]map[int]*streamSub),
		running:         make(map[string]*runningTurn),
		resolving:       make(map[string]bool),
		pendingInputs:   make(map[string]*pendingInput),
		resolvingInputs: make(map[string]bool),
		sessionTasks:    make(map[string]*subagents.TaskRegistry),
		agentLanes:      make(map[string]*agentLane),
		beaconInterval:  streamBeaconInterval,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}
