# Proposal

## Why

buddies' chat model is per-conversation: the UI can mint sessions freely, and every scheduler fire, webhook delivery, and telegram DM creates more. The rail becomes a session manager and a buddy's work scatters across rows — scheduled work lands in sessions the user never opened. Grok Bot's model — one chat per bot, the thread as the running story — matches this product's own ethos (buddies you message like teammates who keep context in memory) and is what the roster grammar was already reaching for.

## What Changes

- **One live thread per agent** — every entry surface submits to the agent's live thread instead of minting sessions: desktop send path, telegram DM chats, scheduled fires, and agent-targeted webhook deliveries. Group member sessions are run-scoped and unchanged. **BREAKING** for the scheduler, webhooks, and channels session semantics listed below.
- **Trigger routing rule** — an inbound turn (any surface) resolves to the agent's latest non-archived session, minting one only when none exists. Overlapping trigger fires queue on the session's existing busy machinery instead of each getting their own session.
- **`/new` archives** — the composer's `/new` (and the roster's new-chat control) marks the live thread archived (`ArchivedAt`), refuses while a turn is in flight or an approval is pending, runs the existing compaction summarizer first so durable facts flush to agent memory ("tidy-then-archive"), and lands on the session-less empty state; the next inbound turn mints the fresh thread.
- **Migration** — pre-existing sessions: the agent's latest stays live, all others are archived in place. Nothing is deleted; archived threads keep their logs, checkpoints, and workspace directories.
- **Roster replaces the session rail** — the chat column's accordion (groups, session entries, load-more, per-entry delete, session search) becomes a flat buddy roster: one row per agent with avatar, name, presence dot plus a working word, and a new-chat control. Archived threads have no UI path in this change (deferred follow-up).
- **Out of scope**: manual `/compact` and compaction divider rendering (`add-manual-compaction`), the Grok visual pass (`refine-main-chat-surface`), a buddy details tab in the right bar (`add-buddy-panel`), an archived-history browser.

## Capabilities

### New Capabilities

- `conversations`: the one-live-thread-per-agent model — live-thread routing for every entry surface, archive semantics and guards for new chat, tidy-then-archive memory flush, and migration of pre-existing sessions.

### Modified Capabilities

- `chat-view`: "Sessions organized per agent" (accordion groups, session entries, load-more, per-entry delete) replaced by the flat buddy roster with a per-agent new-chat control; "Session search filter" replaced by roster search over agents.
- `scheduler`: "One session per run" — a fire now submits its prompt as a turn in the agent's live thread; overlapping fires queue per the session's busy rules instead of minting parallel sessions; last-run still records the session it produced.
- `webhooks`: agent-targeted delivery starts a turn in the agent's live thread instead of a fresh titled session per delivery; the delivery log links to the thread; duplicate deliveries still fire nothing.
- `channels`: telegram DM chats bind to the agent's live thread instead of a per-chat session; per-chat queueing, origin stamping, reply delivery, and `/stop` `/new` commands keep their semantics.

## Impact

- **Backend**: `internal/store` (schema migration adding the archive marker to sessions), `internal/sessions` (routing seam + archive), `internal/agents` (manager send/mint path), `internal/cli/schedule_runs.go`, `internal/cli/webhook_runs.go`, `internal/channels/telegram` (session resolution), `internal/services` (ChatService send/new surface).
- **Frontend**: `frontend/src/features/chat/store.ts` (selectAgent/newSession semantics, session-less default), `SessionRail.tsx` (roster rebuild), `ChatComposer.tsx` (`/new` interception → archive flow), regenerated bindings.
- **Data**: SQLite migration; archived sessions retain full logs, checkpoints, and `sessions/<id>/` workspace directories.
- **Tests**: store schema pins, scheduler/webhook run-path tests, telegram session-resolution tests, chat store tests for the session-less flow.
