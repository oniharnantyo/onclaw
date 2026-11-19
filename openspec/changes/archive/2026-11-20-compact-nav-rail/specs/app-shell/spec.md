# Spec Delta

## MODIFIED Requirements

### Requirement: Collapsible navigation rail

The navigation rail's permanent grammar SHALL be the icon rail: every rail
action — the workspace picker, the menu destinations, the theme control, and
settings — SHALL render as an icon with an accessible name, with no labeled
expanded variant. The rail SHALL offer a hide affordance that folds it to
zero inline size while it stays mounted — nothing it holds paints or
receives pointers — and the work area SHALL take the freed width; a restore
affordance — the content island's corner expand control, which on chat
DEFERS to the sessions rail's own expand host while the roster strip is
visible there, taking over when the roster is hidden too (the strip renders
null) and on every non-chat menu, so exactly one control renders at any
time — SHALL bring the icon rail back. The hidden state SHALL persist across reloads of the web frontend
under its own namespaced preference key beside the rail's other shell
preferences; the retired labeled-state preference SHALL NOT be read. While
hidden at desktop widths on the desktop app, the window's title strip SHALL
reserve the system traffic lights' zone so nothing renders beneath them.
Both states SHALL render legibly in both themes.

#### Scenario: Collapse to icons

- **WHEN** the user activates the rail's collapse affordance
- **THEN** the rail — whose resting grammar is already icon-only — folds
  away entirely and the work area widens to take its place

#### Scenario: Collapse state survives reload

- **WHEN** the user reloads the app after collapsing the rail
- **THEN** the rail reopens in the hidden state and the restore affordance
  brings it back

#### Scenario: Icon rail stays operable

- **WHEN** the rail shows in its icons state
- **THEN** every rail action is reachable by icon with an accessible name
  matching its destination, in both themes

#### Scenario: Restore returns the icon rail

- **WHEN** the user activates the restore affordance while the rail is
  hidden
- **THEN** the icon rail unfolds in place with the same state it had

### Requirement: Frontend navigation menu

The shell's persistent navigation island (desktop rail) SHALL present the
app's destinations — chat, agents, schedules, knowledge, and settings — as a
single flat menu of icon controls: each destination renders as one compact
icon control with an accessible name matching its destination, with no group
headings and no text labels at any rail state. The active destination SHALL
be marked by a tinted selection pill on its icon control. The island SHALL
render as a flat column on the window canvas — with no bordered card,
surface background, or rounded chrome of its own — so the menu reads as part
of the window edge, while the content island remains the carded surface.
The island's bottom cluster (theme control, settings) SHALL use the same
compact icon geometry so the island reads as one menu. The
below-desktop-breakpoint horizontal top-bar navigation is unaffected by this
requirement.

#### Scenario: Flat icon rows in the expanded island

- **WHEN** the navigation island is shown at the desktop breakpoint
- **THEN** each destination renders as one compact icon control with an
  accessible name matching its destination, no group heading text appears
  between rows, and no text label appears in the island

#### Scenario: Selection pill marks the active destination

- **WHEN** a destination is the active menu
- **THEN** its icon control is highlighted with the accent-tint pill while
  inactive controls show a tint only on hover

#### Scenario: Bottom cluster shares the menu geometry

- **WHEN** the theme control and the settings destination are shown in the
  island's bottom cluster
- **THEN** they render at the same compact icon geometry as the menu rows,
  and activating the settings control displays the settings menu

#### Scenario: Collapsed rail stays operable

- **WHEN** the rail shows at the desktop breakpoint
- **THEN** every destination and control remains operable by icon with an
  accessible name matching its label

#### Scenario: Island is a flat canvas column

- **WHEN** the desktop navigation island is shown at the desktop breakpoint
- **THEN** it renders without its own bordered card or surface background
  while its selection pill and bottom cluster keep the flat-menu grammar,
  and the content island remains the carded surface

#### Scenario: Narrow layout unaffected

- **WHEN** the window is below the desktop breakpoint
- **THEN** the horizontal top-bar navigation renders as before, without the
  island's flat-menu row grammar
