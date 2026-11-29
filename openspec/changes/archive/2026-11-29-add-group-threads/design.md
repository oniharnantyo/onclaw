# Design: add-group-threads

## Context

Groups are a single perpetual log: `agent_group_messages` keyed
`(group_id, seq)` with `MAX(seq)+1` allocation, one compaction summary per
group (`agent_group_summaries`, versioned through_seq), and per-(group,
member) read positions (`agent_group_contexts`) whose `session_id` is the
member's own agent session. All appends funnel through the groups service
transcript path — the single choke point — and webhooks dispatch group
deliveries through that same path. The agents' v25 precedent (partial
unique index enforcing one live row, mint-race re-resolution in
`SessionForInbound`, atomic `Archive` with busy guards) is the template
this design ports. Depends on `refine-roster-session-history` for the rail
expansion grammar; at the spec level the changes are independent.

## Goals / Non-Goals

Goals: chaptering for groups with the agents' invariants (one live thread,
race-safe mints, guarded starts), per-thread reads and summaries, and the
rail expansion extended to group rows.

Non-Goals: no resume-swap for group threads (a chapter is context, not an
agent — deferred until a real need appears); no per-thread task scoping
(tasks stay group-scoped; their `request_message_id` references survive
archive since nothing deletes messages); no member-session changes at the
chapter boundary; no group preview grammar on the rail rows.

## Decisions

- **D1 — Explicit `group_threads` table, not an epoch watermark.** Threads
  are rows (`id`, `group_id`, `created_at`, `archived_at`) with the v25
  mirror index `UNIQUE (group_id) WHERE archived_at IS NULL`. Alternatives:
  a reset-instant watermark on the group row (derives chapters from gaps —
  no clean live index, no per-thread titles or summaries) or an integer
  epoch (same problems). Explicit rows give the live-index invariant,
  per-thread summaries, and titling for free, and read symmetrically with
  the agents' model.
- **D2 — `thread_id` column; per-group `seq` stays monotonic.** The message
  PK `(group_id, seq)` is untouched; the allocator keeps counting across
  chapters, so archived sequences never collide and cross-thread ordering
  stays total. Reads filter by thread id. Alternative (per-thread seq
  reset) rejected: PK churn and migration pain for no behavior gain.
- **D3 — Genesis backfill is live, titled, and invisible.** Migration
  v26 mints one live thread per group holding all existing rows, titled
  from the group's first historical user message. Boot looks identical to
  yesterday; chapters exist only after someone starts one. The migration
  runs the thread insert before stamping `thread_id` back onto messages,
  inside the migration's transaction.
- **D4 — Live-thread resolution lives at the append choke point.** The
  groups service's transcript append resolves-or-mints the live thread
  (read live thread → insert on miss → on `ErrDuplicate` re-read the
  winner), so user sends, coordinator lines, webhook deliveries, and task
  transcripts all inherit the rule without per-caller logic. The webhook
  dispatch path needs no change beyond the resolved id — its spec text
  updates to name the resolution.
- **D5 — `StartThread` composes archive + mint under the group busy guard.**
  Refuse while any group turn or task is in flight (the guard the group
  task machinery already exposes); then in one transaction stamp the live
  thread archived, insert the untitled successor, and re-baseline
  `agent_group_contexts` (`through_seq` 0, `summary_version` 0) for the
  group's members. Member sessions are untouched — the boundary is bookkeeping,
  not sessions. The summary becomes per-thread: `agent_group_summaries`
  re-keys to `thread_id`, so the outgoing chapter keeps its summary for
  reference and the new thread starts summary-less.
- **D6 — Read path per thread.** `transcriptPage` gains a thread parameter
  (live by default); the surface pages the live thread while the group
  conversation is open and a chosen archived thread while browsing it.
  Windowing grammar unchanged.
- **D7 — Rail grammar is the agent rows', re-owned.** Group rows get the
  same trailing chevron, pinned live child, archived children with
  relative times, window-4/load-more-8, hover delete, one-branch-at-a-time
  anchoring, and motion contract implemented by `refine-roster-session-
  history` — extracted into a shared branch component so the two row kinds
  cannot drift. Group rows stay single-line (no preview line).
- **D8 — `/new` routes by what is open.** While a group conversation is
  open, the composer's `/new` starts a group thread (the guards refuse
  mid-turn/task with a named reason); while an agent conversation is open
  it behaves exactly as today. The archived-thread banner's single action
  is the same start-thread; there is deliberately no resume button.
- **D9 — Titling rides the sessions' rule.** Minted threads are untitled
  until the first user message lands, then take its truncated leading
  text. The append path already persists user rows, so titling is a
  conditional update at the same choke point as D4.

## Risks / Trade-offs

- [Webhook storms land in a fresh chapter the user just opened] → The
  chapter boundary is user-visible in the rail (timestamps); deliveries
  route to the live thread by definition, which is the point of the
  invariant. A group whose webhooks should not cross chapters archives
  deliberately.
- [Per-thread summaries compaction restarts cold] → The new thread's first
  packets carry the group's title, instructions, and recent window — the
  same cold-start any new session gets; the old summary remains attached
  to the archived chapter.
- [Triple-stacked MODIFIED on the roster requirement] → Ordered capture
  (wave → roster history → group threads) archives each before the next
  validates; the repo's known MODIFIED-blind-spot applies only while two
  of them are pending together.
- [Tasks straddling a chapter boundary] → Tasks stay group-scoped and
  continue across chapters; their transcript references resolve by message
  id regardless of thread assignment. Recorded as accepted behavior, not a
  gap.

## Migration Plan

Migration v26 (forward-only, additive in spirit): create `group_threads`,
mint genesis live threads per group, stamp `thread_id` on
`agent_group_messages`, re-key `agent_group_summaries` to the minted
threads, re-create the partial unique index. All inside the migration
transaction; the schema-pin tests extend per repo convention. Rollback is
unnecessary (additive); the reverse would drop the table, the column, and
re-key summaries. Deploy order: schema + services first, frontend second;
a mid-state shows yesterday's behavior with the new tables dormant.

## Open Questions

(none — read-only archives, no resume-swap, delete-in, auto-titling, and
genesis-live were locked in exploration and the mockup on 2026-11-20)
