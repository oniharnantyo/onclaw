## MODIFIED Requirements

### Requirement: Frontend navigation menu

The shell's persistent navigation island (desktop rail) SHALL present the
app's destinations — chat, schedules, knowledge, and settings — as a single
flat menu of icon controls: each destination renders as one compact icon
control with an accessible name matching its destination, with no group
headings and no text labels at any rail state. The active destination SHALL
be marked by a tinted selection pill on its icon control. The island SHALL
render as a flat column on the window canvas — with no bordered card,
surface background, or rounded chrome of its own — so the menu reads as part
of the window edge, while the content island remains the carded surface.
The island's bottom cluster (theme control, settings) SHALL use the same
compact icon geometry so the island reads as one menu. The
below-desktop-breakpoint horizontal top-bar navigation follows the same
destination list — an agent-configuration destination SHALL NOT appear in
the shell's navigation: agent creation lives in the chat column's roster
create control and per-agent configuration in the chat right bar's agent
home (see `agent-management`, `chat-view`).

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

#### Scenario: No agents destination

- **WHEN** the user looks at the shell's navigation at any breakpoint
- **THEN** no agents destination is offered — chat, schedules, knowledge,
  and settings are the only destinations, and the configuration surfaces
  they retired are reachable from the chat column and the agent home
