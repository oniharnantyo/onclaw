# Proposal: refine-roster-space-search

## Why

The buddy roster (the session layer's left column) reads cramped and carries
affordances the surface no longer needs: rows are dense at a 224px default
width with a 24px avatar, every row holds two always-visible buttons (new
chat, details) that crowd the trailing corner, the search filters agents but
silently ignores groups, and conversation creation lives in two scattered
places (the Groups header's `+`, the Agents menu) while fresh-threading rides
per-row buttons the composer's `/new` command already covers. The Grok-bot
contact-roster alignment (see the buddy-panel / main-chat-surface wave) wants
a quieter, airier roster: more space per row, one search that reaches
everything in the column, and one create control.

## What Changes

- Widen the roster's default width from 224px to 280px (drag-resize bounds
  176–400 and the persisted preference key are unchanged).
- Increase row density breathing room: taller two-line rows and a larger
  row avatar (24 → 28px), reusing the existing SideRow description variant.
- The column search SHALL filter agents **and** groups: group rows whose
  title-or-name does not match are hidden while the filter is active, and
  the empty-state line names both ("No matching agents or groups").
- One create control in the column header (beside the `SESSIONS` label)
  offering **New agent** (the existing three-step wizard modal) and
  **New group** (the existing group creation pane) from the same `+`;
  the Groups section header's own `+` is removed.
- **BREAKING** (affordance removal, not data): the per-row new-chat control
  is removed. `/new` in the composer (already shipped, `conversations`
  guards unchanged) becomes the fresh-thread path; the archive flow and its
  refusal behavior are unchanged.

The per-row details affordance is intentionally NOT touched by this change —
it is retired by `refine-right-bar-agent-home` when the right bar becomes the
agent's details surface.

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `chat-view`: the "Buddy roster in the chat column" requirement loses the
  per-row new-chat control and gains the roomier row grammar; the "Roster
  search" requirement extends the filter to group rows; a new "Roster
  header create control" requirement consolidates agent and group creation
  into one header affordance.

## Impact

- `frontend/src/features/chat/components/SessionRail.tsx` — width default,
  row density classes, search filter over groups, header create control,
  new-chat control removal.
- `frontend/src/components/ui/SideRow.tsx` — description-variant row height /
  avatar slot sizing only if the density change requires it (expected: no).
- `frontend/src/features/chat/components/buddy/BuddyPanel.tsx` — untouched
  (details affordance survives in this change).
- Test suites: `SessionRail*.test.tsx`, `SideRow.test.tsx` — the new-chat
  control's tests retire; search and create-control tests extend.
- No backend, bindings, store, or migration changes; no new dependencies.
