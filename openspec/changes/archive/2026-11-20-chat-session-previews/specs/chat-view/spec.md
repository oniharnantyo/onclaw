# chat-view Delta

## MODIFIED Requirements

### Requirement: Buddy roster in the chat column

The chat menu SHALL list every agent as a flat roster row in the session
layer, which renders as the content island's left column — separated from
the conversation by a hairline border, between the navigation rail and the
conversation — with the column header. The column SHALL be hidden below `md`
widths and while Settings is open, and SHALL remain drag-resizable by its
right edge with the width persisted across restarts within sane bounds.

Each roster row SHALL be a two-line row: the agent's avatar, the agent's
name as the title, and — when the agent has a live thread whose last
user or assistant message carries text — a preview snippet of that message
as the secondary line, single-line and truncated. A row whose agent has a
turn in flight SHALL show the running dot and a working word in place of
the snippet; a row whose agent has a turn paused on a pending approval
SHALL show the waiting state in place of the snippet, so the roster reads
who is working and who is waiting at a glance. The presence dot SHALL ride
the row's trailing corner. An agent with no live thread SHALL render no
snippet. A background agent's snippet SHALL follow its finished turn: when
the app-wide running set changes, the rail's session rows refresh their
previews. Activating a row SHALL move the whole conversation context to
that agent's live thread; there are no per-agent session entries, no
expand/collapse grammar, and no session switching — one live thread per
agent (see `conversations`).

Each roster row SHALL offer a new-chat control that archives the agent's
live thread and opens the agent's session-less empty state, subject to the
`conversations` guards: the control MUST refuse while that agent's thread
has a turn in flight or a pending approval, announcing the reason. The
control MUST NOT require the agent to be active first. The column SHALL
offer no per-session delete affordance in this change — archived threads
have no chat-column path.

Group rows SHALL continue to list beside the agent rows under their own
header, keeping the group grammar defined by agent-groups — single-line
quiet rows, untouched by the roster's preview grammar.

#### Scenario: Roster reads presence at a glance

- **WHEN** one agent's thread has a turn streaming, a second has a turn paused on an approval, and a third is idle with a last message
- **THEN** the roster shows the first row with a trailing running dot and the working word in place of a snippet, the second with the trailing waiting dot and word, and the third quiet with the message snippet as its secondary line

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
