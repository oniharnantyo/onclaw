# Proposal: chat-session-previews

## Why

The chat sessions rail's rows are single-line name-only rows: an agent's row
shows the avatar, the name, and — only while a turn is in flight — a
presence word. At rest the roster is a list of names with no sense of what
happened in each conversation. The reference grammar the user asked for
(messenger-style session lists) is a two-line row: the conversation's title
and a snippet of its latest message, with the status dot riding the row's
trailing corner.

## What Changes

- Session rows in the chat sessions rail become two-line rows: the agent's
  name as the title and a preview snippet of the agent's live thread's last
  message as the secondary line (single line, truncated).
- The backend's session rows gain an additive `Preview` field computed at
  query time from the session event log's latest user or assistant message
  text — no schema migration; bindings are regenerated.
- Presence keeps its rank: a working or waiting row's presence word and dot
  override the snippet; the presence dot moves from the secondary line to
  the row's trailing corner. Idle rows show the snippet; an agent with no
  live thread stays quiet.
- Preview freshness rides the app-wide `turns:changed` seam the store
  already consumes: the all-session listing refreshes when the running set
  changes, so a background agent's snippet follows its finished turn.
- Group rows, the column search, the per-row new-chat and details
  controls, and the drag-resize grammar are untouched.

## Capabilities

### Modified

- `chat-view` — the buddy roster requirement's row grammar widens to
  two-line preview rows (presence rank preserved, trailing presence dot).

### Added

- `data-store` — session rows carry a query-time-computed preview of the
  session's latest message text.

## Impact

- `internal/store` (Session struct + SessionsStore contract), `internal/
  store/sqlite` (query-time JOIN), `internal/store/fake` (parity), bindings
  regenerated.
- `frontend/src/features/chat/components/SessionRail.tsx` (row grammar,
  freshness), `frontend/src/components/ui/SideRow.tsx` (two-line variant).
- Tests: store tests (preview derivation), SessionRail suites (row
  rendering, presence override, freshness), SideRow variant test.
