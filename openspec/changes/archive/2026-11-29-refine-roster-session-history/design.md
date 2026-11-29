# Design: refine-roster-session-history

## Context

`adopt-single-thread-per-agent` retired the per-agent session lists, but
every seam the old accordion used survived: the backend `AllSessions`
returns archived rows, the store already holds them (the rail's preview
join filters live rows via `ArchivedAt === zero`), `selectAgent(agentID,
sessionID)` still accepts an explicit session and its agent filter admits
archived rows, and `subscribe`/`transcriptPage` carry no archived guards.
The first cut of this change (implemented 2026-11-20) restored the list
under an arrow-down expansion with a **resume-by-swap** on the archived
banner, preserving the v25 one-live-thread invariant. The 2026-11-21
revision (user ask: "allow more than one session live") retires the
invariant itself: the v25 partial unique index drops, resume becomes a
plain unarchive, and `/new` — which under one-live marked the old thread
archived — mints a fresh live session instead, so parallel live threads
accumulate. The retired accordion grammar (chevron, windowing, load-more,
hover delete, grid-rows reveal) lives in git history at `f1146742~1` and
remains the reference shape. Group threads (`add-group-threads`) are
deliberately out of scope: chapters keep their single-live archive+mint
model.

## Goals / Non-Goals

Goals: browse per-agent history under an arrow-down expansion; read-only
archived opens; turn-proof archived sessions; **multiple live sessions per
agent** — `/new` mints a fresh live thread, resume unarchives, and ambient
inbound (webhook/cron/telegram/desktop-send-with-no-explicit-session)
lands in the most recently active live thread.

Non-Goals: no manual archive action (archiving is legacy-only — the v25
backfill's rows keep their state and grammar); no group-thread change
(chapters stay single-live per `add-group-threads`); no per-agent new-chat
"+" (the composer `/new` stays the fresh path per the wave's D5); no
changes to the preview grammar or search.

## Decisions

- **D1 — Trailing chevron.** The disclosure chevron rides the row's
  trailing corner beside the presence dot (dot inboard, chevron outboard),
  not the old leading tree slot. The wave's quiet-row direction just
  retired leading-edge affordances; a leading chevron would re-crowd the
  row's left edge and shift the avatar. Rotation right-collapsed ↔
  down-expanded rides the chevron transform; the reveal is the old rail's
  `grid-template-rows 0fr↔1fr` on the shared motion tokens, static under
  reduced motion. Alternative (leading tree chevron) rejected: it reads as
  a file tree, not a roster, and double-indents the two-line preview rows.
- **D2 — Expansion state is rail-local and anchored.** Exactly one branch
  expanded at a time in `useState`, overwritten by an effect on
  `activeAgentID` (the old rail's anchor), a chevron click toggling in
  place without store writes. Search resets nothing today and toggles
  nothing tomorrow. The children list derives from the store's existing
  `sessions` slice — no new selectors, no new listing calls.
- **D3 — Window and order.** The agent's live sessions come first, all
  listed (they are the working set — windowing them would hide active
  threads), most-recent first in the store's own order with the newest
  reading `now`; archived rows follow, in the store's existing
  `sortSessions` order (most recent activity first), initial window 4,
  load-more batches of 8 (the old rail's 5+8, trimmed one because the
  280px two-line agent rows eat more column height than the old 26px rows
  did). Alternative (window all children together) rejected: minting
  several threads would push the archived history — and the load-more —
  off the initial view unpredictably.
- **D4 — Read-only open rides the existing selection path.** Clicking an
  archived child calls `selectAgent(agentID, sessionID)` — the explicit
  session resolves (the stale "LIVE-ONLY" comment at store.ts is wrong and
  gets corrected in this change), `selectSession` subscribes and pages the
  transcript exactly as for live rows. The fence is structural: the
  composer area swaps to the archived banner (no input element at all),
  so the send path cannot target the archived row from the UI. The header
  renders the session title under an Archived chip and suppresses the
  presence word. Live children click through the same explicit-id path —
  with several live threads that is how the user switches between them.
  Alternative (disabled composer) rejected: a disabled input still invites
  typing and needs its own disabled-explanation copy.
- **D5 — Backend turn guard.** `ChatService.Send` and `Regenerate` refuse
  an archived `sessionID` (checked via the sessions service before the
  turns dispatch), surfacing the same refusal shape the frontend banner
  implies. Rationale: the frontend fence only covers the shipped UI; the
  backend check makes turn-proofness an invariant for any future surface
  (takeover clients, HTTP tools). Cost: one indexed row read per send —
  negligible next to a model call.
- **D6 — Resume is a plain unarchive.** `ResumeSession(ctx, agentID,
  sessionID)` validates the target exists, belongs to the agent, and is
  archived (`ErrResumeLive` on an already-live target), then clears the
  stamp via the store's `Unarchive`. No swap, no outgoing busy guard, no
  tidy flush — there is no outgoing thread to guard or flush, and the
  agent's other live threads are untouched by construction. The first
  cut's swap (stamp-first SwapLive transaction composing the partial
  unique index) is deleted along with the index it served. Alternative
  (keep the swap, allow a multi-live opt-out) rejected: two resume mental
  models are worse than one.
- **D7 — Delete reuses the retired seam and now covers live children.**
  Per-entry delete is the old rail's grammar (hover cross-fade over the
  relative time, confirmation dialog, backend refusal surfaces as danger
  toast) — the `deleteSession` store action and its backend path never
  left. With `/new` no longer archiving, delete is the only removal path
  for minted threads, so the affordance extends to live children; the
  store's delete-landing already handles the deleted-live case (falls to
  the most recent remaining row), and deleting the session whose turn is
  in flight refuses backend-side (`ErrTurnInProgress`) with the toast as
  the surface. Deleting the viewed archived row lands on the most recent
  live thread. Group rows keep the live chapter undeletable (the backend's
  `ErrLiveThread` stands).
- **D8 — Comment hygiene.** The stale store comment claiming the
  listing is LIVE-ONLY is corrected to state the real contract: the
  listing includes archived rows; the preview join and the default live
  resolution filter them.
- **D9 — Multi-live routing: mint on `/new`, most-recent-live for ambient
  inbound.** Migration 000027 drops `idx_sessions_agent_live`; the
  create-path `ErrDuplicate` re-resolution in `SessionForInbound` dies
  with it (the most-recent-live resolution already falls out of
  `LiveByAgent`'s ordering). `/new` mints immediately rather than landing
  session-less: under multi-live, "no live thread" can no longer be the
  fresh-start marker — `SessionForInbound` would resolve the OLD thread —
  so an explicit mint is the only rule that keeps every surface coherent:
  after `/new`, ambient webhook/cron/telegram traffic lands in the new
  thread because it is the most recently created live one. The mint is
  the manager's `StartSession` (untitled, like the send-path mint; no
  busy guard — the new session's slot is free by construction), bound on
  the chat service and repointed from telegram `/new`, which additionally
  pins the chat to the minted session. Concurrency is already per-session
  (`startTurn` keys the busy slot by sessionID; distinct sessions run
  concurrently), so two live threads of one agent can stream in parallel.
  Alternative (mint-on-first-send, the old session-less landing) rejected:
  ambient inbound would land in the previous thread until the user typed.

## Risks / Trade-offs

- [Users expect click-through archived sends] → The banner names itself
  read-only and the resume button is the explicit continuation; the
  backend refusal message names the archive if a path slips through.
- [Empty-mint clutter from repeated `/new`] → Each mint is an untitled
  live child one delete-click away; the auto-title lands on first send.
  The alternative (mint-on-send) silently misroutes ambient inbound.
- [Parallel turns on one agent's threads share model rate limits] → The
  per-session busy map serializes per thread only, as documented on the
  Manager interface; provider-side limits behave as for two agents.
- [Archived state becomes write-only history] → Accepted: the resume and
  delete paths keep the legacy rows fully usable, and a manual archive
  action is a future change if the need appears.
- [MODIFIED-delta validates against a requirement the in-flight wave has
  not archived yet] → This change is explicitly ordered after that wave;
  validate passes once `refine-roster-space-search` archives (the repo's
  known MODIFIED-blind-spot).

## Migration Plan

One schema migration: 000027 drops the partial unique index (the v25
backfill and `archived_at` stay untouched — legacy archives keep working).
Ship order: backend (migration, StartSession, resume-as-unarchive) and
bindings first, then the rail surface; a mid-state is safe — the dropped
index is inert until the frontend stops archiving, and the old archive
path keeps compiling until its last caller repoints. Rollback of the
index is impractical once several live rows exist (re-creating the unique
index fails); by then the multi-live behavior is the product.

## Open Questions

(none — the multi-live pivot, mint-on-new, most-recent-live routing, and
delete-on-live-children were locked with the user on 2026-11-21)
