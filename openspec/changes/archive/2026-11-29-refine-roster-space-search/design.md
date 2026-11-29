# Design: refine-roster-space-search

## Context

The roster is `SessionRail.tsx` — the session layer's left column inside the
chat island. It already implements the two-line preview grammar
(chat-session-previews), the presence words via the store's `turnPhaseOf`
selector (refine-main-chat-surface), the per-row trailing buttons (new chat
at `end-1`, details at `end-8` from add-buddy-panel), drag-resize with the
`buddies.sessionRailWidth` preference, and the groups section under its own
header with a create `+` (add-agent-groups). All changes here are
presentation-level; no store, backend, or binding work.

## Goals

- A quieter, airier roster matching the Grok contact-list reference: wider
  default, taller rows, bigger avatar, fewer permanent controls.
- One search that reaches everything the column lists.
- One create control for both kinds.

## Decisions

### D1 — Width default 280px, bounds unchanged

`DEFAULT_RAIL_WIDTH` 224 → 280. `MIN_RAIL_WIDTH` (176) and `MAX_RAIL_WIDTH`
(400) stay: existing persisted widths (any value in bounds) keep winning, so
this only moves users who never resized. No spec text pins the number — the
spec says the default gives two-line rows room; 280 is the implementation
value. The resize handle's aria bounds and keyboard steps are untouched.

### D2 — Row density rides existing primitives

The two-line row is `SideRow`'s description variant (`h-[30px]` today) with
a 24px `AgentAvatar`. Density change: raise the description-variant height
(~38px) and render the agent avatar at 28 (`size={28}`). `SideRow` keeps its
single-line consumers byte-identical (the chat-session-previews contract) —
only the description variant's metrics move, and the group rows' 18px icon
slot stays as the deliberate contrast the spec names ("larger than the group
rows' icon slot"). Row padding comes from the variant's own classes; no
per-row wrapper changes.

### D3 — Unified search is a client-side filter over both lists

Today `roster` filters `agents` only. Extend: the same `needle` filters the
group list on `Title || Name`. Sections collapse when their rows all fail
(the groups section header stays — it is structural; its rows hide). The
empty line becomes "No matching agents or groups" and renders when both
lists empty under the filter. The existing guarantees hold unchanged:
substring case-insensitive match, no store writes, active row keeps its
tint when it matches, clearing restores everything. The group busy dot rides
the row as before, filtered or not.

### D4 — One header create control via a small choice popover

The header `+` (beside the `SESSIONS` label, riding the `SectionLabel`
action slot the Groups header already uses) opens a small anchored choice:
**New agent** and **New group** rows. Both reuse shipped surfaces verbatim:

- New agent → `CreateAgentModal` (the three-step wizard; imported into the
  rail — it is a self-contained dialog component, no agent-menu plumbing
  required).
- New group → the existing `GroupSettingsPane create` mount the rail already
  hosts (its `creatingGroup` state moves behind the choice).

The Groups section header's `+` is removed (`btn-new-group` testid retires;
the choice carries a `data-testid="roster-create"`). The choice popover
closes on selection or outside-press; cancel/dismiss of either flow leaves
nothing behind (existing behavior of both flows).

### D5 — New-chat control removal; `/new` is the path

The per-row `+` (new chat) button and its padding reservation
(`[&>button:first-child]:pe-16` shrinks accordingly) are deleted.
`store.newChat(agentID)` itself stays — `/new` calls the same path, and the
`conversations` guards (busy refusal, pending-approval refusal, tidy-flush
note toasts) are `conversations` behavior, untouched. The roster row wrapper
drops to `relative` + standard padding; the trailing corner holds only the
presence dot. The details affordance (`end-8`, `roster-details-*` testids)
STAYS in this change — `refine-right-bar-agent-home` retires it when the
right bar becomes the details surface; removing it here would strand details
behind nothing.

### D6 — Test attribution

- Retire: new-chat control tests (`agent-new-chat-*`), `btn-new-group`.
- Extend: search suite (group filtering, no-match line, section collapse),
  create-control suite (choice opens each flow, group header bare).
- Keep: presence, preview, archived-quiet, resize, and details-affordance
  suites untouched.

## Risks / Trade-offs

- **Wizard import weight**: `CreateAgentModal` pulls the agents feature into
  the chat graph. It is a leaf dialog (no store cross-wiring); if the import
  graph drags unwanted modules, lazy-mount it behind the choice
  (`React.lazy`) — decided at implementation, bounded by task 2's lint/tsc
  gate.
- **Density vs. preview truncation**: taller rows change nothing about the
  200-rune snippet cut; the truncated second line just breathes more.
- **Users who resized to 224 or less**: they keep their width; only the
  default moves. Acceptable — the resize handle remains discoverable.

## Migration Plan

Not applicable — no persisted-format changes. The width preference key,
schema, bindings, and store are untouched.

## Open Questions

None — decisions locked in exploration (visualization walk-through with the
user, 2026-11-20).
