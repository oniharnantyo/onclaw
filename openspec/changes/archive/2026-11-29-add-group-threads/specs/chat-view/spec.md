## MODIFIED Requirements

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
row's trailing corner beside the row's disclosure chevron (see "Per-agent
session expansion"). An agent with no live thread SHALL render no snippet.
A background agent's snippet SHALL follow its finished turn: when the
app-wide running set changes, the rail's session rows refresh their
previews. Activating a row's body SHALL move the whole conversation context
to that agent's live thread (see `conversations`); activating the row's
disclosure chevron SHALL expand or collapse the agent's session list in
place, without moving the conversation — one live thread per agent remains
the rule (see `conversations`).

The roster row SHALL carry exactly one inline control, its disclosure
chevron — no per-row new-chat control, no per-row create or details
affordances. The fresh-thread path is the composer's `/new` command, which
archives the active agent's live thread and opens the session-less empty
state under the same `conversations` guards as before. Per-session
affordances — delete, resume — live on the expanded session list, not the
agent row.

Group rows SHALL list beside the agent rows under their own header,
carrying the same disclosure chevron and expansion grammar as the agent
rows: the group's live thread pinned first, its archived threads
most-recent first (see `group-threads`). A group row's busy dot SHALL ride
the trailing corner beside the chevron, and the row SHALL carry no other
inline controls. Group rows stay single-line — the agent rows' preview
grammar does not apply to them.

#### Scenario: Roster reads presence at a glance

- **WHEN** one agent's thread has a turn streaming, a second has a turn paused on an approval, and a third is idle with a last message
- **THEN** the roster shows the first row with a trailing running dot and the working word in place of a snippet, the second with the trailing waiting dot and word, and the third quiet with the message snippet as its secondary line

#### Scenario: Activating a row opens the live thread

- **WHEN** the user activates an idle agent's roster row body
- **THEN** the conversation context switches to that agent and its live thread's transcript is displayed with the active tint on the row

#### Scenario: The chevron expands without moving the conversation

- **WHEN** the user activates a roster row's disclosure chevron while another conversation is open
- **THEN** that agent's session list expands in place, the open conversation is unchanged, and the row keeps no active tint

#### Scenario: Fresh thread via the composer command

- **WHEN** the user submits `/new` in the composer while the active agent's thread has no running turn and no pending approval
- **THEN** the thread is archived, the view lands on the agent's session-less empty state, and the next send mints the fresh thread

#### Scenario: Rows carry only the disclosure chevron

- **WHEN** the user hovers or focuses any roster row
- **THEN** the row presents no per-row action buttons besides its disclosure chevron; the trailing corner holds the presence dot when a presence exists, with the chevron beside it

#### Scenario: Group rows carry the chevron too

- **WHEN** the chat view is open with at least one agent group defined
- **THEN** the group rows render under the group header beside the agent roster rows as single-line rows with their busy indicator and the same disclosure chevron as the agent rows

#### Scenario: Rows preview the last message

- **WHEN** an idle agent's live thread ends with an assistant message (or a user message) carrying text
- **THEN** the agent's roster row shows that text's leading snippet as the secondary line under the agent's name, truncated to the row's width

#### Scenario: Preview follows a finished turn

- **WHEN** a background agent's turn completes while another conversation is open
- **THEN** the running set changes and the agent's roster row swaps its presence word for the finished turn's last-message snippet

#### Scenario: Rows without messages stay quiet

- **WHEN** an agent has no live thread, or its live thread carries no message text yet
- **THEN** the agent's roster row renders the name alone with no snippet line

## ADDED Requirements

### Requirement: Group thread expansion in the chat column

Activating a group row's disclosure chevron SHALL reveal the group's
thread list beneath the row — the live thread pinned first with an accent
dot (the running pulse while a group turn is in flight) and a `now`
marker, then archived threads most-recent first with truncated titles,
relative last-activity times, and the hover delete affordance — following
the agent rows' expansion grammar: the same windowing and load-more, the
same one-branch-at-a-time anchoring on context moves, the same
reduced-motion contract. Activating the group row's body SHALL open the
group conversation on its live thread; activating an archived child SHALL
open that thread's transcript read-only, the composer replaced by an
archived banner whose one action starts a new thread (see `group-threads`).
Submitting `/new` while a group conversation is open SHALL start a new
group thread under the same guards, refused visibly while a group turn or
task is in flight.

#### Scenario: Expanding a group lists its threads

- **WHEN** the user expands a group row after a chapter was started
- **THEN** the live thread is the first child with its accent dot, and the archived thread follows with its relative time

#### Scenario: New thread via the composer command

- **WHEN** the user submits `/new` while a group conversation is open and no group turn or task is in flight
- **THEN** the live thread archives, an untitled successor mints, and the conversation opens on the empty new thread

#### Scenario: New thread refused mid-turn

- **WHEN** the user submits `/new` while the group has a member turn or task in flight
- **THEN** the refusal is announced with the reason and neither thread changes

#### Scenario: Archived thread opens read-only

- **WHEN** the user activates an archived thread in a group's expanded list
- **THEN** the transcript displays read-only with the banner replacing the composer
