## MODIFIED Requirements

### Requirement: Chat right sidebar

The chat view SHALL provide a single right bar whose home — shown whenever
the bar holds no preview — is the active agent's home. The home SHALL present
the agent's identity header — the avatar as the session's live face, the
agent's name, its description when one exists, and the session's effective
model: its override when set, otherwise the agent's configured model, with
its effort when set — followed by the agent's stacked sections:

- **Schedules** — the agent's scheduled runs, each as a row carrying the
  schedule's name, its human-readable recurrence, and a toggle that enables
  or disables it through the scheduler's existing enable action. A toggle
  failure MUST be announced and leave the row's state truthful. Schedule
  creation, editing, deletion, and run-now remain the Schedules menu's
  grammar — this section reads and toggles only.
- **Skills** — the agent's workspace skills with name and description, whose
  promote and delete actions ride the existing skills actions and their
  rules unchanged.
- **Knowledge** — the documents scoped to the agent, each opening the
  existing knowledge-doc preview tab; the section SHALL afford the existing
  knowledge browsing surface (upload, description editing) in place.
- **Files/Computer** — the agent's workspace browser (directory navigation
  with file preview through the panel's existing preview sources) and a live
  computer peek rendering the agent's computer screenshot; the peek SHALL
  afford entry into the existing takeover flow to control the computer.

A section whose data cannot load SHALL show its error state without blanking
the other sections. A section with no content SHALL collapse to a quiet
empty line rather than placeholder rows. The home SHALL afford a Configure
entry that renders the agent's configuration editor in place — the editor's
panel presentation inside the bar, no modal dialog — with the editor's save
and delete semantics unchanged (see `agent-management`).

Opening a preview SHALL replace the home view in place: the home and the
preview MUST NOT render as separate columns, and closing the last preview
SHALL restore the home. Activating another agent on the roster SHALL re-scope
the home to that agent. The context-window usage indicator SHALL live on the
composer's rail, not in the bar. Collapsing the bar MUST NOT interrupt an
in-flight turn, and the docked bar SHALL be drag-resizable by its left edge
with one width persisted across restarts. The home's avatar SHALL remain the
transcript's only live avatar instance (see the turn-attribution
requirement).

Activating the context indicator SHALL open a breakdown popover above the
composer showing: the used total against the limit, a stacked bar and legend
of the used context's composition — instructions, tools and skills, files,
conversation, and the remainder attributable to server-side context — the
headroom to the limit, and the last turn's input and output tokens. Rows
whose values are client estimates SHALL be labeled as estimates and MUST NOT
be scaled to match the reported total; the total SHALL always be the
reported used value. The popover SHALL render in both themes, its opening
animation MUST be disabled under reduced motion, and it SHALL NOT open when
no usage has been reported.

#### Scenario: Agent home renders the identity and sections

- **WHEN** the user opens an agent session with schedules, skills, knowledge, and workspace files defined
- **THEN** the bar's home shows the identity header followed by the Schedules, Skills, Knowledge, and Files/Computer sections stacked below it

#### Scenario: Schedules toggle flips the schedule

- **WHEN** the user activates a schedule row's toggle in the agent home
- **THEN** the schedule is enabled or disabled through the scheduler's existing enable action and the row reflects the new state; a refusal announces itself and the row keeps its prior state

#### Scenario: Skills ride the existing actions

- **WHEN** the user promotes or deletes a workspace skill from the Skills section
- **THEN** the behavior and outcome reporting match the existing skills surface, including the collision rejection

#### Scenario: Knowledge opens the doc preview

- **WHEN** the user activates a document in the Knowledge section
- **THEN** the existing knowledge-doc preview tab opens in the bar and closing it restores the home

#### Scenario: Files browse and the peek opens the takeover door

- **WHEN** the user navigates the Files/Computer section into a directory while the agent's computer has captured a screenshot
- **THEN** files preview through the existing preview sources and the peek renders the live screenshot with the take-control affordance into the existing takeover flow

#### Scenario: Configure renders the editor in place

- **WHEN** the user activates the home's Configure entry
- **THEN** the agent's configuration editor renders inside the bar without a modal dialog, and leaving it restores the home

#### Scenario: Switching agents re-scopes the home

- **WHEN** the user activates another agent's roster row while an agent home is open
- **THEN** the home re-scopes to the newly active agent — identity header and sections — and any session-scoped open tabs are swept per the panel's scope grammar

#### Scenario: Section error isolation

- **WHEN** the Schedules listing fails to load
- **THEN** the Schedules section shows its error state while the identity header, Skills, Knowledge, and Files/Computer sections keep rendering

#### Scenario: Context indicator

- **WHEN** the user views a session with accumulated turns
- **THEN** the composer's rail shows context usage relative to the model's limit

#### Scenario: Sidebar reflects the session override

- **WHEN** the user picks a session-level model different from the agent's default
- **THEN** the bar shows the session's effective model in the identity header, and the context indicator uses that model's context limit

#### Scenario: Context breakdown popover

- **WHEN** the user activates the context indicator on a session with accumulated turns
- **THEN** a popover opens showing the used total against the limit, the stacked composition bar with its legend, the headroom, and the last turn's input and output tokens

#### Scenario: Estimates are labeled

- **WHEN** the popover shows a composition row derived from a client estimate
- **THEN** the row carries an "estimated" caption and the rows together never exceed or get stretched to the reported used total

#### Scenario: No popover before the first turn

- **WHEN** the session has no reported usage yet
- **THEN** no context indicator is shown and no popover can open
