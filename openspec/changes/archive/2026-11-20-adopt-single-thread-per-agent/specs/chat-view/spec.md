# Spec Delta

## REMOVED Requirements

### Requirement: Sessions organized per agent

**Reason**: Sessions no longer organize per agent — each agent has one live
thread (`conversations`), so the accordion groups, per-agent session entries,
load-more expander, per-entry delete, and session switching grammar have no
subject. The chat column becomes a flat buddy roster.

**Migration**: Pre-existing sessions migrate to archived (all but each
agent's latest); their logs and workspace directories remain intact. Archived
threads have no chat-column path in this change; a history browser is a
deferred follow-up.

### Requirement: Session search filter

**Reason**: The filter operated on session entries, which no longer exist.
The column's search input now filters roster rows by agent name.

**Migration**: No data impact — a presentation-level replacement specified as
"Roster search" below.

## ADDED Requirements

### Requirement: Buddy roster in the chat column

The chat menu SHALL list every agent as a flat roster row in the session
layer, which renders as the content island's left column — separated from
the conversation by a hairline border, between the navigation rail and the
conversation — with the column header. The column SHALL be hidden below `md`
widths and while Settings is open, and SHALL remain drag-resizable by its
right edge with the width persisted across restarts within sane bounds.

Each roster row SHALL show the agent's avatar, the agent's name, and a
presence dot. A row whose agent has a turn in flight SHALL show the running
dot with a working word; a row whose agent has a turn paused on a pending
approval SHALL show the waiting state, so the roster reads who is working
and who is waiting at a glance. Activating a row SHALL move the whole
conversation context to that agent's live thread; there are no per-agent
session entries, no expand/collapse grammar, and no session switching —
one live thread per agent (see `conversations`).

Each roster row SHALL offer a new-chat control that archives the agent's
live thread and opens the agent's session-less empty state, subject to the
`conversations` guards: the control MUST refuse while that agent's thread
has a turn in flight or a pending approval, announcing the reason. The
control MUST NOT require the agent to be active first. The column SHALL
offer no per-session delete affordance in this change — archived threads
have no chat-column path.

Group rows SHALL continue to list beside the agent rows under their own
header, keeping the group grammar defined by agent-groups.

#### Scenario: Roster reads presence at a glance

- **WHEN** one agent's thread has a turn streaming, a second has a turn paused on an approval, and a third is idle
- **THEN** the roster shows the first row with a running dot and working word, the second with the waiting state, and the third quiet, with no session entries listed under any row

#### Scenario: Activating a row opens the live thread

- **WHEN** the user activates an idle agent's roster row
- **THEN** the conversation context switches to that agent and its live thread's transcript is displayed with the active tint on the row

#### Scenario: New-chat control archives and clears

- **WHEN** the user activates a row's new-chat control while that agent's thread has no running turn and no pending approval
- **THEN** the thread is archived, the view lands on the agent's session-less empty state, and the next send mints the fresh thread

#### Scenario: New-chat control refused mid-turn

- **WHEN** the user activates a row's new-chat control while that agent's thread has a turn in flight
- **THEN** the control announces the refusal and the thread's running turn continues untouched

#### Scenario: Group rows keep their place

- **WHEN** the chat view is open with at least one agent group defined
- **THEN** the group rows render under the group header beside the agent roster rows with their existing busy indicator

### Requirement: Roster search

The chat column SHALL provide a search input that filters the roster rows by
agent name as the user types; rows whose agent's name does not match SHALL
be hidden while the filter is active. Clearing the input SHALL restore the
full roster with the active agent's row highlighted. Filtering SHALL NOT
change which thread is active or reload history.

#### Scenario: Filter roster by agent name

- **WHEN** the user types search text matching two agents' names
- **THEN** only those two agents' roster rows remain visible, and the active agent's row keeps its highlight if it matches

#### Scenario: Clearing the filter

- **WHEN** the user clears the search input
- **THEN** the full roster is restored with the active agent's row still highlighted and the open thread unchanged
