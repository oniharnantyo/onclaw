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
to that agent's most recently active live thread (see `conversations`);
activating the row's disclosure chevron SHALL expand or collapse the
agent's session list in place, without moving the conversation — several
live threads may coexist (see `conversations`).

The roster row SHALL carry exactly one inline control, its disclosure
chevron — no per-row new-chat control, no per-row create or details
affordances. The fresh-thread path is the composer's `/new` command, which
mints a fresh live session for the active agent and moves the conversation
to it (see `conversations`). Per-session affordances — delete, resume —
live on the expanded session list, not the agent row.

Group rows SHALL continue to list beside the agent rows under their own
header, keeping the group grammar defined by agent-groups — single-line
quiet rows, untouched by the roster's preview grammar and by the agent
rows' expansion grammar.

#### Scenario: Roster reads presence at a glance

- **WHEN** one agent's thread has a turn streaming, a second has a turn paused on an approval, and a third is idle with a last message
- **THEN** the roster shows the first row with a trailing running dot and the working word in place of a snippet, the second with the trailing waiting dot and word, and the third quiet with the message snippet as its secondary line

#### Scenario: Activating a row opens the live thread

- **WHEN** the user activates an idle agent's roster row body
- **THEN** the conversation context switches to that agent and its most recently active live thread's transcript is displayed with the active tint on the row

#### Scenario: The chevron expands without moving the conversation

- **WHEN** the user activates a roster row's disclosure chevron while another conversation is open
- **THEN** that agent's session list expands in place, the open conversation is unchanged, and the row keeps no active tint

#### Scenario: Fresh thread via the composer command

- **WHEN** the user submits `/new` in the composer while an agent conversation is open — even with a turn streaming
- **THEN** a new untitled live session is minted and opened in the conversation column, and the previous live thread stays live and listed

#### Scenario: Rows carry only the disclosure chevron

- **WHEN** the user hovers or focuses any roster row
- **THEN** the row presents no per-row action buttons besides its disclosure chevron; the trailing corner holds the presence dot when a presence exists, with the chevron beside it

#### Scenario: Group rows keep their place

- **WHEN** the chat view is open with at least one agent group defined
- **THEN** the group rows render under the group header beside the agent roster rows as single-line rows with their existing busy indicator

#### Scenario: Rows preview the last message

- **WHEN** an idle agent's most recent live thread ends with an assistant message (or a user message) carrying text
- **THEN** the agent's roster row shows that text's leading snippet as the secondary line under the agent's name, truncated to the row's width

#### Scenario: Preview follows a finished turn

- **WHEN** a background agent's turn completes while another conversation is open
- **THEN** the running set changes and the agent's roster row swaps its presence word for the finished turn's last-message snippet

#### Scenario: Rows without messages stay quiet

- **WHEN** an agent has no live thread, or none of its live threads carries message text yet
- **THEN** the agent's roster row renders the name alone with no snippet line

## ADDED Requirements

### Requirement: Per-agent session expansion

Activating a roster row's disclosure chevron SHALL reveal that agent's
session list as an in-place expansion beneath the row — the agent's live
sessions first, most-recent first, each marked with an accent dot (the
running pulse while that session's own turn streams), the newest carrying
a `now` last-activity marker and the rest relative last-activity times;
then the agent's archived sessions most-recent first, each a compact
indented row with its truncated title and a right-aligned relative
last-activity time. Every live child SHALL be listed — the live children
are never windowed — while the archived children start behind a window of
the four most recent, and a load-more control SHALL append further batches
of eight until the agent's archived sessions are exhausted. Exactly one
branch SHALL be expanded at a time, and every conversation-context move
SHALL expand the moved-to agent's branch and collapse the others;
expansion SHALL be rail-local view state that never touches the store.
Roster search SHALL filter rows by name exactly as today and MUST NOT
toggle any branch's expansion. The reveal SHALL follow the shared motion
grammar (a grid-rows height reveal with the chevron's rotation riding the
same tokens), static under reduced motion. Each child — live or archived —
SHALL offer a hover delete affordance, trading places with its time marker
and guarded by the app's confirmation dialog, removing the thread
permanently; deleting a live child whose turn is in flight refuses with
the visible reason and changes nothing.

#### Scenario: Expansion lists the live threads over history

- **WHEN** the user expands an agent holding two live sessions and older archived history
- **THEN** both live sessions are the first children, most-recent first with accent dots and the newest reading `now`, and the archived sessions follow most-recent first with relative times

#### Scenario: A live child streams its own turn

- **WHEN** one of the agent's live sessions has a turn in flight while its branch is expanded
- **THEN** that live child's accent dot pulses and the row's other live children stay still

#### Scenario: Load more extends the window

- **WHEN** the user activates load-more on an agent with more archived sessions than the window shows
- **THEN** the next batch of archived sessions appends in place, and the control retires once every archived session is listed

#### Scenario: Expansion anchors to context moves

- **WHEN** the conversation context moves to another agent while a branch is expanded
- **THEN** the moved-to agent's branch expands and the previously expanded branch collapses

#### Scenario: Delete confirms before removing

- **WHEN** the user activates a child's delete affordance and confirms the dialog
- **THEN** the thread is removed permanently, and cancelling leaves everything unchanged

#### Scenario: Delete refuses on a streaming live child

- **WHEN** the user confirms deleting a live child whose turn is in flight
- **THEN** the refusal is announced with its reason and the child is unchanged

### Requirement: Archived session browsing

Activating an archived child SHALL open that session's transcript in the
conversation column read-only: the transcript renders with the existing
windowing grammar, the speaking header names the archived session under an
Archived chip with no presence word, and the composer area SHALL be
replaced by an archived banner that offers no message input — only the
resume affordance (see `conversations`) — so a send can never target the
archived thread from the surface. Activating the agent's row body SHALL
return the conversation to its most recently active live session, and
activating any live child SHALL open that live session. Deleting the
archived session currently being viewed SHALL land the view on the agent's
most recently active live session.

#### Scenario: Opening an archived session is read-only

- **WHEN** the user activates an archived child in an agent's expanded list
- **THEN** that session's transcript is displayed with an Archived chip in the header and the composer replaced by the banner, with no message input offered

#### Scenario: Returning to the live thread

- **WHEN** the user activates the agent's row body while an archived session is being viewed
- **THEN** the conversation context returns to the agent's most recently active live session and the normal composer returns

#### Scenario: Switching between live children

- **WHEN** the user activates one of the agent's live children while another of its live sessions is open
- **THEN** the conversation moves to that child's session with the full transcript and composer, and nothing is archived or minted

#### Scenario: Deleting the viewed archived session

- **WHEN** the user confirms deletion of the archived session currently open
- **THEN** the session is removed and the view lands on the agent's most recently active live session

### Requirement: Resume from the archived banner

The archived banner SHALL offer a resume affordance. Activating it SHALL
unarchive the viewed session (see `conversations`) — the agent's other
live threads are neither archived nor refused — and land the conversation
on the resumed session with the active row treatment, both sessions now
listed as live.

#### Scenario: Resume lands the resumed thread

- **WHEN** the user activates resume on an archived session while the agent holds another live thread
- **THEN** the resumed session goes live with its history intact, the conversation opens it with the active row treatment, and the previous live thread stays live and listed
