## REMOVED Requirements

### Requirement: Buddy roster in the chat column

**Rationale**: superseded by "Agent roster in the chat column" (ADDED below)
— the same flat one-live-thread-per-agent roster grammar with the per-row
new-chat control retired (the composer's `/new` command, already shipped and
guarded by `conversations`, becomes the fresh-thread path) and roomier row
density. The two new-chat-control scenarios retire with the control.

## ADDED Requirements

### Requirement: Agent roster in the chat column

The chat menu SHALL list every agent as a flat roster row in the session
layer, which renders as the content island's left column — separated from
the conversation by a hairline border, between the navigation rail and the
conversation — with the column header. The column SHALL be hidden below `md`
widths and while Settings is open, and SHALL remain drag-resizable by its
right edge with the width persisted across restarts within sane bounds. The
column's default width SHALL give the two-line rows room to breathe (280px),
wider than the plain conversation text needs, within the same resize bounds.

Each roster row SHALL be a two-line row with generous vertical spacing: the
agent's avatar rendered larger than the group rows' icon slot, the agent's
name as the title, and — when the agent has a live thread whose last user or
assistant message carries text — a preview snippet of that message as the
secondary line, single-line and truncated. A row whose agent has a turn in
flight SHALL show the running dot and a working word in place of the
snippet; a row whose agent has a turn paused on a pending approval SHALL
show the waiting state in place of the snippet, so the roster reads who is
working and who is waiting at a glance. The presence dot SHALL ride the
row's trailing corner. An agent with no live thread SHALL render no snippet.
A background agent's snippet SHALL follow its finished turn: when the
app-wide running set changes, the rail's session rows refresh their
previews. Activating a row SHALL move the whole conversation context to that
agent's live thread; there are no per-agent session entries, no
expand/collapse grammar, and no session switching — one live thread per
agent (see `conversations`).

The roster row SHALL carry no inline controls: no per-row new-chat control,
no per-row create or delete affordances. The fresh-thread path is the
composer's `/new` command, which archives the active agent's live thread and
opens the session-less empty state under the same `conversations` guards as
before. The column SHALL offer no per-session delete affordance — archived
threads have no chat-column path.

Group rows SHALL continue to list beside the agent rows under their own
header, keeping the group grammar defined by agent-groups — single-line
quiet rows, untouched by the roster's preview grammar.

#### Scenario: Roster reads presence at a glance

- **WHEN** one agent's thread has a turn streaming, a second has a turn paused on an approval, and a third is idle with a last message
- **THEN** the roster shows the first row with a trailing running dot and the working word in place of a snippet, the second with the trailing waiting dot and word, and the third quiet with the message snippet as its secondary line

#### Scenario: Activating a row opens the live thread

- **WHEN** the user activates an idle agent's roster row
- **THEN** the conversation context switches to that agent and its live thread's transcript is displayed with the active tint on the row

#### Scenario: Fresh thread via the composer command

- **WHEN** the user submits `/new` in the composer while the active agent's thread has no running turn and no pending approval
- **THEN** the thread is archived, the view lands on the agent's session-less empty state, and the next send mints the fresh thread

#### Scenario: Rows carry no inline buttons

- **WHEN** the user hovers or focuses any roster row
- **THEN** the row presents no per-row action buttons; the trailing corner holds only the presence dot when a presence exists

#### Scenario: Group rows keep their place

- **WHEN** the chat view is open with at least one agent group defined
- **THEN** the group rows render under the group header beside the agent roster rows as single-line rows with their existing busy indicator

#### Scenario: Rows preview the last message

- **WHEN** an idle agent's live thread ends with an assistant message (or a user message) carrying text
- **THEN** the agent's roster row shows that text's leading snippet as the secondary line under the agent's name, truncated to the row's width

#### Scenario: Preview follows a finished turn

- **WHEN** a background agent's turn completes while another conversation is open
- **THEN** the running set changes and the agent's roster row swaps its presence word for the finished turn's last-message snippet

#### Scenario: Rows without messages stay quiet

- **WHEN** an agent has no live thread, or its live thread carries no message text yet
- **THEN** the agent's roster row renders the name alone with no snippet line

### Requirement: Roster header create control

The chat column header SHALL offer one create control — a single `+`
affordance beside the column's label — that opens a choice between creating
an agent and creating a group. Choosing the agent path SHALL open the
existing three-step agent creation wizard; choosing the group path SHALL
open the existing group creation pane, and completing either flow SHALL
behave exactly as its existing creation surface behaves today (validation,
success opening the created conversation, cancel leaving nothing behind).
The Groups section header SHALL carry no create control of its own;
creation for both kinds lives in the header control. The control MUST be
reachable without hover-only discovery and render in both themes.

#### Scenario: One control creates both kinds

- **WHEN** the user activates the roster header's create control
- **THEN** a choice between New agent and New group is offered, and activating either opens that kind's existing creation flow

#### Scenario: Completing creation lands in the new conversation

- **WHEN** the user completes the group creation flow from the roster header control
- **THEN** the created group conversation opens exactly as it does from the existing group creation surface, and the dialog leaves nothing behind

#### Scenario: Group header keeps its place without a control

- **WHEN** the user looks at the Groups section header with the roster visible
- **THEN** the header renders its label only — no per-section create button competes with the header's single create control

## MODIFIED Requirements

### Requirement: Roster search

The chat column SHALL provide a search input that filters the column's rows
as the user types: agent roster rows match on the agent's name, and group
rows match on the group's title-or-name; rows that do not match SHALL be
hidden while the filter is active, and a section whose rows all fail the
filter SHALL collapse to its header. Clearing the input SHALL restore the
full roster with the active agent's row highlighted. When the filter matches
nothing, the column SHALL say so in one line naming both kinds. Filtering
SHALL NOT change which thread is active or reload history.

#### Scenario: Filter roster by agent name

- **WHEN** the user types search text matching two agents' names
- **THEN** only those two agents' roster rows remain visible, and the active agent's row keeps its highlight if it matches

#### Scenario: Filter reaches group rows

- **WHEN** the user types search text matching a group's title but no agent's name
- **THEN** the agent rows hide and the matching group's row stays visible under the group header

#### Scenario: Filter with no matches

- **WHEN** the user types search text that matches neither any agent's name nor any group's title-or-name
- **THEN** the column shows a single quiet line saying no agents or groups match, with both sections' rows hidden

#### Scenario: Clearing the filter

- **WHEN** the user clears the search input
- **THEN** the full roster is restored with the active agent's row still highlighted and the open thread unchanged
