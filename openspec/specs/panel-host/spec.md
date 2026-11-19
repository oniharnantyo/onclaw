# panel-host Specification

## Purpose

Provide the feature-agnostic panel host: a collapsible, resizable panel
surface with an open view registry that any feature can plug content into,
with per-scope tab lifetimes and a consumer-provided home slot — so panel
content is no longer owned by the chat feature.

## Requirements

### Requirement: Panel host shell

The app SHALL provide a generic panel host that renders registered panel
views as tabs in a single collapsible aside. The host SHALL dock as a column
beside adjacent content at wide widths and SHALL present its open panel as a
full-height overlay sheet above the adjacent content at narrow widths. The
docked host SHALL be drag-resizable by its leading edge through pointer and
keyboard affordances, and its width SHALL persist across restarts under a
namespaced preference key. Collapsing the host SHALL fold it to zero inline
size while it stays mounted — nothing it holds paints or receives pointers —
and restoring SHALL replay from the same content; collapsing, resizing,
opening, raising, or closing MUST NOT affect any state the host does not own.
Opening a view into a collapsed host SHALL restore the host. Every open tab
SHALL carry its own close affordance, and the active tab's content SHALL be
labelled by its tab per the shared tablist keyboard grammar.

#### Scenario: Collapsed fold stays mounted

- **WHEN** the user collapses the host
- **THEN** it folds to zero inline size, nothing inside it paints or receives
  pointers, and restoring returns the same content at the same width

#### Scenario: Opening into a collapsed host restores it

- **WHEN** the host is collapsed and a consumer opens a view
- **THEN** the host restores and shows the newly opened tab

#### Scenario: Narrow overlay

- **WHEN** the viewport is narrower than the dock breakpoint and a view is
  open
- **THEN** the host presents the open panel as a full-height overlay sheet
  above the adjacent content

#### Scenario: Resize persists

- **WHEN** the user drags the host's leading edge or resizes it by keyboard
- **THEN** the width clamps to the host's bounds and the chosen width
  persists across restarts

### Requirement: Panel view registry

Panel views SHALL be registered under a kind key, each registration
supplying the view's renderer, an optional icon, and the view's tab scope.
Consumers SHALL open views with a tab descriptor carrying the kind, a dedup
identity, a title, and opaque view data. Opening a tab whose identity is
already open SHALL raise the existing tab instead of duplicating it; opening
a new identity SHALL append it to the strip and make it active; raising,
activating, closing, and resizing MUST NOT disturb host-external state. A
tab whose kind has no current registration SHALL render a not-registered
fallback view rather than failing, and re-registering a kind SHALL replace
its registration without duplicating open tabs.

#### Scenario: Identity dedup raises the open tab

- **WHEN** a consumer opens a tab whose dedup identity matches a tab already
  in the strip
- **THEN** the existing tab is raised and no duplicate is added

#### Scenario: Unknown kind renders a fallback

- **WHEN** an open tab's kind has no registered view
- **THEN** the tab renders a not-registered fallback view and the host stays
  interactive

#### Scenario: Re-registration is idempotent

- **WHEN** a kind is registered again while its views are open
- **THEN** the registration replaces the prior entry and no duplicate tabs
  appear

### Requirement: Panel scope grammar

Each registered view SHALL declare a scope — session or global — and a tab's
scope SHALL be stamped from its view definition when it is opened. When the
host's scope key changes, session-scoped tabs SHALL be swept while
global-scoped tabs SHALL remain open; when the swept tab was active, the
active selection SHALL fall back to the most recent remaining tab, or to the
home surface when none remain. Tabs swept by a scope change SHALL NOT
reappear when the scope key later returns to the swept value.

#### Scenario: Scope change sweeps session tabs, keeps global

- **WHEN** the host's scope key changes while session-scoped and
  global-scoped tabs are open
- **THEN** the session-scoped tabs close and the global-scoped tabs stay
  listed

#### Scenario: Swept active tab falls back

- **WHEN** the scope key change sweeps the active tab
- **THEN** the most recent remaining tab becomes active, or the home surface
  when no tab remains

#### Scenario: No resurrection of swept tabs

- **WHEN** the scope key later returns to a value whose tabs were swept
- **THEN** the swept tabs do not reappear

### Requirement: Home slot

The host SHALL accept a home element from its consumer, rendering it as the
host's content when no tab is open and, while tabs are open, as a pinned
first strip entry that MUST NOT carry a close affordance and MUST NOT be
removed or reordered; activating it SHALL show the home element while every
open tab stays listed. With no home provided and no tabs open the host SHALL
render nothing. Opening a view from the home surface SHALL activate that
view, and closing the last open tab SHALL return the host to the home
element.

#### Scenario: Home shows at zero tabs and as the pinned entry

- **WHEN** no tab is open the home element shows as the host's content; when
  tabs are open and the pinned entry is activated, the home element shows
  while every open tab stays listed

#### Scenario: Home cannot be closed or reordered

- **WHEN** one or more tabs are open
- **THEN** the strip's first entry is the home element's pinned entry, it
  offers no close control, and it never changes position

#### Scenario: No home and no tabs renders nothing

- **WHEN** the consumer provides no home element and no tab is open
- **THEN** the host renders nothing

#### Scenario: Closing the last tab returns home

- **WHEN** the user closes the only open tab
- **THEN** the home element is the host's content again
