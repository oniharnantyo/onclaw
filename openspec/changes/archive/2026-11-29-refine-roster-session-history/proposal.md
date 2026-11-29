# Proposal: refine-roster-session-history

## Why

`adopt-single-thread-per-agent` retired the roster's per-agent session lists, and the v25 backfill archived every thread except the newest — none of that history is reachable from the chat column. The data never went away: the backend `AllSessions` listing includes archived rows, and the frontend store already holds them (the rail's preview join filters them out). This change restores the per-agent session list under an arrow-down expansion and gives archived threads a read path.

Revised 2026-11-21 (user ask: "allow more than one session live"): the one-live-thread-per-agent invariant is retired. The first cut kept the invariant and swapped on resume; now an agent holds any number of live sessions — `/new` mints a fresh live thread instead of archiving, resume is a plain unarchive, and ambient inbound routes to the most recently active live thread.

## What Changes

- Agent roster rows gain a disclosure chevron in the trailing corner (beside the presence dot), rotating right-collapsed ↔ down-expanded, revealing that agent's sessions through the `grid-template-rows` reveal grammar.
- The expanded list shows the agent's sessions: live sessions first (all listed, most-recent first, accent dot each — the running pulse on whichever child streams), then archived rows most-recent-first with a relative last-activity time, behind a "Load more sessions" control (initial window 4, batches of 8).
- Each child — live or archived — carries the hover delete affordance (trash cross-fading over the time) guarded by the existing type-agnostic confirmation dialog; deleting the streaming live child refuses visibly.
- **BREAKING** (behavior restoration, not data): clicking an archived session opens it read-only in the conversation column — the composer is replaced by an archived banner with no input, so a send can never target an archived thread from the surface. The speaking header follows the archived session (title + Archived chip, no presence word). Live children open with the full composer; switching between them moves the conversation without archiving or minting anything.
- A **Resume** action on the archived banner unarchives the viewed session: it goes live alongside the agent's other live threads, nothing is archived or refused. (The first cut's resume-by-swap — the outgoing thread's tidy flush, the busy guards, the swap transaction — is removed.)
- The backend `Send` path refuses an archived `sessionID` outright (the fence today is only the frontend's missing entry point — no backend guard exists, and any direct caller could currently run a turn into an archived thread).
- **BREAKING** (multi-live): the composer `/new` mints a fresh untitled live session and moves the conversation to it — no archive, no busy refusal; the previous thread stays live and listed. Telegram `/new` mints and pins the chat the same way. Ambient inbound (webhook deliveries, scheduled fires, telegram messages on unpinned chats, desktop sends with no explicit session) resolves to the agent's most recently active live session, minting only when the agent has none.
- Schema migration 000027 drops the v25 partial unique index `idx_sessions_agent_live`; `archived_at` and the backfill stay — legacy archived rows keep browsing, resuming, and refusing turns exactly as before. The archive path (`ArchiveSession`, its tidy flush, and its two guard sentinels) is removed; archiving becomes legacy-only state nothing writes anymore.
- Expansion is rail-local view state: exactly one branch expanded at a time, anchored to the active agent on every context move; searching keeps today's filter behavior (rows hidden, nothing toggled).
- The stale store comment claiming the all-sessions listing is "LIVE-ONLY" is corrected (the listing includes archived rows; only the preview join filters them).
- Group threads (`add-group-threads`) are untouched: chapters keep their single-live archive+mint model.

## Capabilities

### New Capabilities

(none — this restores behavior inside existing capabilities)

### Modified Capabilities

- `chat-view`: the roster requirement's "no expand/collapse grammar, no session switching" grammar is replaced by the per-agent expansion (trailing chevron, live children over archived children, load-more, delete); new requirements for archived-session browsing (read-only open, banner fence, load-more), resume-as-unarchive on the conversation surface, and multi-live switching.
- `conversations`: "one live thread per agent", "new chat archives the thread", "new-chat guards", and "tidy-then-archive memory flush" are removed and replaced by "live threads" (N live per agent, most-recent-live ambient routing), "new chat starts a thread" (immediate mint), "archived threads accept no turns" (unchanged fence), and "resume unarchives a thread".
- `channels`: telegram `/new` mints and pins a fresh session instead of archiving.

## Impact

- **Frontend**: `frontend/src/features/chat/components/SessionRail.tsx` + the shared `RosterBranch.tsx` (multi-live children, live delete), chat store (`newChat` mints and lands; `resumeSession` unarchives; the archive sentinels go), conversation column (archived banner copy + resume action), `SideRow` unchanged.
- **Backend**: `internal/agents` — `StartSession` mint, `ResumeSession` as unarchive, `ArchiveSession`/tidy flush/`SwapLive` removed; `internal/store/sqlite` — migration 000027, `SwapLive` removed; `internal/services/chat.go` — `ArchiveSession` binding removed, `StartSession` bound, `ResumeSession` result loses the flush fields; `internal/channels/telegram` — `/new` repointed.
- **Bindings**: regenerated (`task common:generate:bindings`) after the wire changes.
- **Ordering**: lands after the in-flight `refine-right-bar-agent-home` / `refine-roster-space-search` wave (this file is owned by them); `add-group-threads` builds on the expansion grammar this change introduces.
- **Testing**: rail/branch unit tests (multi-live children, live delete), store tests (mint-and-land, unarchive-and-land), backend tests (StartSession, resume refusals, most-recent-live routing), live smokes for browse/mint/unarchive/multi-live/refusals.
