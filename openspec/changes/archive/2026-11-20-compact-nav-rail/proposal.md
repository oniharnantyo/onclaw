# Proposal

## Why

The user's plan for the window's left edge: the navigation rail reads as
icons only — the icon state is the rail's permanent grammar, not a collapsed
exception — and collapsing again hides the rail entirely so the work area
reclaims the width. Today the rail's default is a labeled 224px column and
its collapse stops at an 80px icon strip, so the plan's two states (icons,
hidden) are both unreachable as described: icons require a toggle, and
there is no way to hide the rail at all.

## What Changes

- **Icons is the rail's only visible state** — the rail renders exactly
  today's collapsed icon grammar (workspace picker, destinations, theme and
  settings, all by icon with accessible names) permanently; the labeled
  224px variant and its consumers' labeled branches retire. The stored
  `buddies.railCollapsed` preference goes inert (kept in storage, no longer
  read) like the roster column's width preference.
- **Collapse hides the rail** — a hide affordance on the icon rail folds it
  to zero inline size (staying mounted, on the shared motion grammar) and
  the work area takes the width. The hidden state persists across restarts
  under a new namespaced preference (`buddies.railHidden`) beside the
  retired one.
- **Restore rides the existing affordances** — the island-corner expand
  button (today shown on non-chat menus when the rail is collapsed) shows
  on every menu when the rail is hidden; the chat view's sessions-rail
  expand host keeps that role with its condition moved to the hidden state.
- **Traffic lights keep a home** — with the rail hidden at desktop widths,
  the window's title strip reserves the macOS traffic-lights zone on the
  desktop app (the same reserve the below-desktop header already carries),
  so nothing renders beneath the system-drawn controls.
- **Out of scope**: the sessions rail column (compacted by
  `compact-chat-roster`), the below-desktop top-bar navigation (unchanged),
  the right panel, hover/flyout label surfaces, and any backend work.

## Capabilities

### New Capabilities

<!-- none -->

### Modified Capabilities

- `app-shell`: "Collapsible navigation rail" — the two-state grammar becomes
  icons ⇄ hidden with the hidden state persisted; "Frontend navigation
  menu" — the island's row grammar is icon-only permanently (labels retire),
  active state still carried by the tinted pill.

## Impact

- **Frontend only**: `stores/nav.ts` (hidden-state preference, retired
  collapse flag), `App.tsx` (fold, hide affordance, restore conditions,
  strip reserve), the rail consumers' labeled branches (`ServerPicker`,
  `NavItems`, `ThemeCycleButton`, `RailSettingsItem`), the chat view's
  sessions-rail expand host, and the colocated shell/rail tests.
- **No backend, bindings, or wire changes.**
- **Stacking**: amends requirements in the archived `app-shell` spec — no
  delta-order dependency; `compact-chat-roster` and this change touch
  adjacent but distinct surfaces.
