# Proposal: add-group-threads

## Why

Groups are one perpetual transcript: `agent_group_messages` is a single append-only log keyed by `(group_id, seq)`, kept bounded only by a per-group compaction summary. Agents got the one-live-thread model — fresh thread per task, history preserved and browsable — and long-running groups now want the same chaptering: start a clean thread without losing the old log, and browse past threads from the rail. The same arrow-down expansion grammar the agent roster gained (`refine-roster-session-history`) extends naturally to the group rows.

## What Changes

- **BREAKING** (schema, additive): schema v26 adds a `group_threads` table — one row per group thread with `archived_at` (NULL = live) and a partial unique index enforcing **one live thread per group**, mirroring the agents' v25 rule — and stamps every `agent_group_messages` row with a `thread_id`. The per-group `seq` stays monotonic (the message primary key is untouched; reads filter by thread).
- Migration backfill mints one **live genesis thread** per group holding all existing messages: zero user-visible change at boot; chapters begin only when someone starts one.
- The compaction summary becomes **per-thread** (`agent_group_summaries` re-keyed to the thread); the per-(group, member) read positions and summary versions **re-baseline** when a thread starts, without touching members' personal sessions.
- The transcript append path resolves-or-mints the group's **live thread** at the single choke point (the groups service) — user sends, coordinator lines, webhook deliveries, and task work all land on the same live thread; a lost insert race re-resolves the winner exactly like the agents' `SessionForInbound`.
- A **start-thread action** (`StartThread`) archives the live thread (refused while a group turn or task is in flight, naming the reason) and mints an untitled successor; threads auto-title from their first user message, like sessions do.
- Archived threads are **read-only**: their transcripts page per-thread from the surface; there is **no resume-swap in v1** — a chapter is context, not an agent. Archived threads accept no new appends (the live-thread resolution guarantees it).
- The chat column's group rows join the roster's expansion grammar: a trailing chevron reveals the group's threads — the live thread pinned first, archived threads most-recent-first with relative times — with the same load-more windowing, per-entry delete, and one-branch-at-a-time anchoring as the agent rows.
- The composer's `/new` command, active while a group conversation is open, starts a new group thread under the same guards (and the archived-thread banner offers the same action); the surface offers no per-row group controls beyond the chevron.

## Capabilities

### New Capabilities

- `group-threads`: group thread lifecycle — one live thread per group, start-thread guard, per-thread transcript reads, per-thread summaries, auto-titling, read-only archives.

### Modified Capabilities

- `agent-groups`: the shared transcript requirement becomes per-live-thread (append resolves the live thread; sequencing and authorship unchanged); the member context-packet requirement gains the chapter re-baseline (read positions and packet windows reset when a thread starts).
- `webhooks`: group-targeted deliveries resolve the target group's live thread at append (minting when none exists), instead of appending to the one implicit log.
- `chat-view`: group rows join the roster expansion grammar (chevron, pinned live thread, archived children, load-more, delete) and the composer's `/new` covers an open group conversation.
- `data-store`: the agent-group persistence requirement carries the thread rows, message `thread_id`, and per-thread summaries; forward-only migration v26.

## Impact

- **Schema**: migration `000026_group_threads.sql` — new table + partial unique index, `thread_id` on `agent_group_messages`, `agent_group_summaries` re-key; sqlite tests pin the schema per the repo convention.
- **Backend**: `internal/store` (thread queries: list per group, live-by-group, insert, archive, swap-free archive+insert inside `StartThread`), `internal/groups` (live-thread resolution at the append choke point, `StartThread` with the busy guard, per-thread transcript reads), `internal/webhooks` (group dispatch rides the resolved live thread — no logic change expected beyond the resolved id).
- **Frontend**: chat store (group-thread listing + start action + per-thread transcript page), `SessionRail.tsx` group rows (the expansion grammar from `refine-roster-session-history`), conversation column (archived-thread banner; `/new` routing while a group is open).
- **Bindings**: regenerated after the new bound methods.
- **Ordering**: implemented after `refine-roster-session-history` (reuses its expansion grammar and the wave-cleaned rail); independent of it at the spec level.
- **Testing**: schema-pin tests, groups-service resolution/guard unit tests, webhook dispatch test, store + rail + chat-view suites, live smokes (start thread, webhook lands in live thread, read-only archive, delete).
