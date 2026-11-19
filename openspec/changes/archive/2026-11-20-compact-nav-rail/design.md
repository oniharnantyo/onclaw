# Design

## Context

The desktop nav rail (`App.tsx` aside) has two states today — a labeled
w-56 column and an icon-only w-20 strip (collapsed) — toggled by
`railCollapsed` in the nav store (`stores/nav.ts`, persisted under
`buddies.railCollapsed`). The icon state is fully functional: every rail
consumer already renders an icon variant for it (`ServerPicker`,
`NavItems`, `ThemeCycleButton`, `RailSettingsItem`). The user's plan makes
that icon state the rail's only visible state and adds a hide state beneath
it. The restore affordances already exist in both shapes: the island-corner
expand button (`App.tsx:389`, non-chat menus, shown when `railCollapsed`)
and the chat view's sessions-rail expand host
(`SessionRail.tsx:339-349`). See proposal.md.

## Goals / Non-Goals

**Goals:** the rail reads as icons permanently; collapse hides it and the
work area reclaims the width; the hidden state persists; the traffic lights
keep a clean home in every state.

**Non-Goals:** the sessions rail column, the below-desktop top bar, the
right panel, hover label surfaces, the workspace picker's own popup
behavior.

## Decisions

**D1 — Icons is the grammar; the labeled variant retires.** The rail's
visible state IS today's collapsed strip (the user's screenshot). The
consumers' labeled branches become dead code and are removed rather than
kept behind a flag that can never be false; `buddies.railCollapsed` goes
inert — kept in storage, never read — exactly the treatment
`compact-chat-roster` D1 gave the roster's width preference. Alternative:
keeping the labeled state as a third state or a hover flyout — rejected,
the plan's wording has no labeled surface, and a flyout is a new
reduced-motion-sensitive surface for text the tooltips and accessible names
already carry.

**D2 — Fold while mounted; persistence beside the retired key.** Hidden
folds the aside to zero inline size (width 0, overflow hidden, nothing
paints or intercepts) on the rail's existing width-transition grammar — the
same fold the panel kit's collapse uses, so restore replays from the same
nodes. The new `buddies.railHidden` preference ("1"/"0", try/catch, sync
action) mirrors the nav store's existing preference grammar. Alternative:
unmounting the aside — rejected, the fold-while-mounted fold keeps the
shared motion contract and the panel fold already proved the pattern.

**D3 — Restore rides the affordances that exist, one at a time.** On chat
the sessions strip hosts the expand control at its top (stacked above the
search trigger); the shell's island-corner button DEFERS there and takes
over when the roster is hidden too — the strip renders null and the host
with it — and on every non-chat menu. Exactly one control renders in any
state. The hide affordance is a small icon control on the rail itself (top,
under the traffic lights — the labeled header's collapse button position,
now icon-sized). No floating edge chevrons: two existing affordance shapes
re-home, one new control.

**D4 — The traffic lights' home when hidden.** With the rail folded at
desktop widths, the system-drawn traffic lights would overlay the content
island's top-left corner. The window's title strip (the pointer-events-none
desk-copy band) reserves the lights' zone on the desktop app while the rail
is hidden — the same `ps-20` reserve the below-desktop header already
carries — so nothing renders beneath the controls and the invisible-titlebar
drag band stays clean.

## Risks / Trade-offs

- [Retiring the labeled rail removes destination text] → accessible names
  and tooltips carry every destination; the below-desktop top bar keeps
  labels, so the web and small-window surfaces are unaffected.
- [Two rail preferences in storage, one inert] → the inert key is
  documented in the store comment as retired; a future surface may revive
  it (the roster's width key set the precedent).
- [Fold + traffic-light reserve interplay] → the reserve renders only while
  hidden, so the labeled-free icon state keeps the rail-hosted lights
  exactly as today.

## Migration Plan

None — frontend presentation and one new preference key; the inert key
stays in storage untouched.

## Open Questions

None.
