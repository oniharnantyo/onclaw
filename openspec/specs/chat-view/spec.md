# chat-view Specification

## Purpose

Provide the chat menu: per-agent session lists plus the chat view with its right sidebar, porting onclaw-v2's chat affordances (context ring, composer menus, tool-call cards, reasoning bubbles, compaction markers) so single-user chat matches the predecessor's capabilities.

## Requirements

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

### Requirement: Speaking header

The chat view SHALL present a header above the transcript that carries the
conversation's identity and a live status word. The identity SHALL show the
agent's avatar and the conversation's title — the active session's title,
falling back to the agent's name before any session exists. The status word
SHALL derive from the backend-truth turn phase: `working…` while a turn is
in flight, `waiting for you` while the turn is parked on a pending approval,
and no word when idle; the word MUST agree with the roster's presence state,
which derives from the same phase. The header SHALL carry no configuration
affordances — model and effort live in the composer's pill — and its right
SHALL continue to host the right sidebar's toggle. The header SHALL render
in both themes, honor reduced motion for any status animation, and MUST NOT
intercept clicks outside its actual controls.

#### Scenario: Title follows the session selection

- **WHEN** the user selects a differently titled session's thread
- **THEN** the header's title updates to that session's title while the agent identity remains the roster-selected agent's

#### Scenario: Untitled session names itself

- **WHEN** the active session has no title yet and its first turn completes far enough to name it
- **THEN** the header's title updates to the minted name without a reload

#### Scenario: Agent name before a session exists

- **WHEN** the conversation context sits on an agent with no live thread
- **THEN** the header shows the agent's name as the title with the avatar beside it

#### Scenario: Working word while a turn runs

- **WHEN** the active thread's turn is streaming
- **THEN** the header shows `working…` beside the identity, retiring the word at the terminal outcome

#### Scenario: Waiting word while parked on an approval

- **WHEN** the active thread's turn parks on a pending approval
- **THEN** the header shows `waiting for you` until the approval resolves

### Requirement: Composer controls

The message composer SHALL support sending with Enter, newline insertion,
slash commands, a skill picker, and an @-mention menu, matching onclaw-v2's
composer behavior. Queued messages sent while the agent is busy MUST be
delivered in order.

The composer SHALL present ONE mode pill — a single control reading the
model family name (the final `/`-delimited segment of the model id) and the
effective effort, separated by a dot. When neither model nor effort is
overridden the pill SHALL carry a quiet default marker indicating inheritance
from the agent's configuration. Activating the pill SHALL open one popover
with a MODEL section listing the session's provider's models, an EFFORT
section listing only the selected model's supported reasoning-effort options
(hidden when the model supports none), and a reset row returning both to the
agent's defaults. An unset model or effort follows the agent's configured
defaults; a chosen model or effort SHALL persist on the session, survive
reloads, and become the starting default for that agent's newly created
sessions. At narrow widths the pill SHALL ellipsize the model segment first.
The composer MUST NOT present an agent picker; switching agents happens on
the roster.

While a turn is in flight the send control SHALL become a stop control;
activating it cancels the turn, the partial transcript output remains, and
the composer returns to its send state. If cancellation leaves queued
messages, the next queued message SHALL dispatch without further user
action.

#### Scenario: Slash command menu

- **WHEN** the user types "/" in the composer
- **THEN** a menu of available slash commands opens and filters as the user types

#### Scenario: Message queued while busy

- **WHEN** the user sends a message while the agent is still responding
- **THEN** the message is queued and delivered after the current turn completes, in send order

#### Scenario: Model choice persists on the session

- **WHEN** the user picks a different model in the pill's MODEL section and the page is reloaded
- **THEN** the session still uses the chosen model for its next turn without changing the agent's configured default model

#### Scenario: Effort offers only supported options

- **WHEN** the user opens the pill's EFFORT section for the selected model
- **THEN** only that model's supported reasoning-effort options are listed, and the section is absent when the model supports none

#### Scenario: Pill reset returns to agent defaults

- **WHEN** the user activates the pill's reset row after overriding model and effort
- **THEN** both clear back to inheritance, the default marker returns, and the session's overrides are cleared

#### Scenario: Pill squeeze drops the model first

- **WHEN** the conversation narrows so the pill cannot fit its full label
- **THEN** the model segment ellipsizes before the effort segment, and the full values remain available in the popover and tooltip

#### Scenario: Stop control cancels the turn

- **WHEN** the user activates the stop control while a turn is running
- **THEN** the turn cancels, the partial output remains in the transcript, and the composer returns to its send state

### Requirement: User message authoring cue

User messages SHALL render in the transcript's shared column measure — the
same left edge and width discipline as the assistant's flat surface — with a
compact author cue naming the author and the message time. A user message
MUST NOT render as a contrast bubble that breaks the column measure, and the
cue MUST make authorship unambiguous when scanning a multi-turn thread.

#### Scenario: User row keeps the measure

- **WHEN** a user message renders between assistant turns
- **THEN** it aligns to the shared column edge with its author cue, distinct from the assistant's rows without a bordered or filled bubble of its own

### Requirement: Preset task chips on the empty state

The empty-transcript greeting SHALL render 2–3 preset task chips beneath the
identity block, drawn from the agent's own material — its description lines
and its most-used skills. Activating a chip SHALL fill the composer with the
chip's prompt for editing; it MUST NOT send. The chips SHALL ride the theme
tokens for both themes, stagger with the greeting's entrance, and flatten
under reduced motion; an agent with no usable material SHALL render no chips
rather than placeholders.

#### Scenario: Chips fill, never send

- **WHEN** the user activates a preset chip on an empty thread
- **THEN** the composer fills with the chip's prompt and focus lands there, and no message is sent

### Requirement: Chat transcript rendering

The chat view SHALL render user messages, assistant messages, reasoning bubbles, tool-call cards (whose anatomy, states, bodies, and folding are specified by `chat-tool-cards`), and compaction markers in chronological order. Streaming output MUST be appended live during a turn.

Assistant message text SHALL render as GitHub-flavored markdown: pipe tables render as tables, task-list items render with their checked state, strikethrough and autolinked addresses render as such, and ordered lists render with their numbers. Raw markdown syntax MUST NOT be shown for any of these constructs once the message has completed.

While a turn is in flight the transcript SHALL show a turn-activity indicator at the tail of the running assistant message: a typing indicator before the first token arrives, and once a tool is running, a live status line naming the running tool and its elapsed time. The indicator SHALL disappear when the turn reaches a terminal outcome and MUST honor reduced motion by rendering as static text.

The transcript SHALL present the agent's activity and its answer as one flat reading surface rather than as nested cards. Reasoning SHALL render as a single quiet disclosure line — a brain glyph, the word "Reasoning", the elapsed time when the group carries one, and a disclosure control — that opens into an indented aside with a bounded scroll region; a reasoning group MUST NOT be enclosed in a bordered or filled surface of its own. A run of fewer than four consecutive tool calls SHALL render each call as its own line in the transcript flow, in message order, and MUST NOT be collapsed behind a group disclosure. Every assistant turn SHALL be separated from the one before it by a horizontal rule, and the assistant's answer and the rows above it SHALL share one left edge and one column measure.

The transcript SHALL follow its live tail: while the reader is at the bottom, newly appended entries and streaming text keep the transcript pinned to the bottom. A reader's own scroll away from the bottom SHALL pause following; following SHALL resume when the reader scrolls back to the bottom or activates a jump-to-latest control, which SHALL be visible only while following is paused. Programmatic scrolling MUST NOT change whether the reader is following. Sending a message SHALL bring the transcript to the bottom so the reply starts in view. Expanding or collapsing a card or bubble inside the transcript MUST NOT move the reader's viewport.

#### Scenario: Tool call visible in transcript

- **WHEN** an agent turn includes tool activity
- **THEN** the transcript shows a tool-call card in message order whose header names the tool and whose body carries its result

#### Scenario: Live streaming in transcript

- **WHEN** an agent is responding
- **THEN** partial text appears in the transcript as it streams

#### Scenario: Table renders as a table

- **WHEN** a completed assistant message contains a pipe-delimited markdown table
- **THEN** the transcript shows a table with header and body rows, not the raw pipe text

#### Scenario: Ordered list keeps its numbers

- **WHEN** a completed assistant message contains an ordered list
- **THEN** each item renders with its number in sequence

#### Scenario: Task list shows checked state

- **WHEN** a completed assistant message contains task-list items, some checked
- **THEN** each item renders with a checkbox reflecting its checked state

#### Scenario: Typing indicator before the first token

- **WHEN** the user has sent a message and the agent has not yet produced any output
- **THEN** the transcript shows a typing indicator where the reply will appear

#### Scenario: Status line names the running tool

- **WHEN** a tool call is running during a turn
- **THEN** the transcript shows a status line naming that tool with a live elapsed time, which disappears when the turn ends

#### Scenario: Reasoning renders as a disclosure line

- **WHEN** a turn contains reasoning
- **THEN** the transcript shows the reasoning as one muted line carrying a brain glyph, the word "Reasoning", and a disclosure control, with no bordered surface around it, and activating the control reveals the reasoning indented beneath the line

#### Scenario: Short tool run renders inline

- **WHEN** a turn contains fewer than four consecutive tool calls
- **THEN** each call appears in the transcript flow as its own line, in message order, with no group disclosure standing in for them

#### Scenario: Turns are separated by a rule

- **WHEN** the transcript renders more than one assistant turn
- **THEN** a horizontal rule separates each assistant turn from the one before it, and the answer and the rows above it share one left edge and one column measure

#### Scenario: Transcript follows a streaming reply

- **WHEN** the reader is at the bottom and the agent streams a reply longer than the viewport
- **THEN** the transcript stays pinned to the bottom as the text grows

#### Scenario: Scrolling up pauses following

- **WHEN** the reader scrolls up during a streaming reply
- **THEN** the viewport stays where the reader left it while the reply continues, and the jump-to-latest control appears

#### Scenario: Jump to latest resumes following

- **WHEN** the reader activates the jump-to-latest control
- **THEN** the transcript scrolls to the bottom, the control hides, and following resumes

#### Scenario: Own send returns to the bottom

- **WHEN** the reader sends a message while scrolled up in the transcript
- **THEN** the transcript moves to the bottom and follows the reply

#### Scenario: Expanding a card holds the viewport

- **WHEN** the reader expands a tool card above the fold during a streaming reply
- **THEN** the card opens in place without the viewport jumping to the bottom

### Requirement: Transcript windowing

The transcript SHALL load its most recent window of history first and offer a "load earlier" affordance at the top that prepends older events in chronological order until the session's beginning is reached. Prepending MUST preserve the reader's scroll position, live streaming MUST NOT disturb a reader who has scrolled away from the bottom, and a page boundary falling inside a turn SHALL present that turn as one continuous entry.

#### Scenario: Load earlier keeps reading position

- **WHEN** the user activates "load earlier" in a scrolled transcript
- **THEN** older entries appear above and the visible message under the cursor stays in place

#### Scenario: Window boundary inside a turn

- **WHEN** an earlier page would end in the middle of a turn's messages
- **THEN** the turn renders as a single unbroken entry after loading

### Requirement: Day dividers

The transcript SHALL insert a day divider between consecutive dated messages of different calendar days, labeled Today, Yesterday, or the date, with the full timestamp available on the divider. No divider SHALL appear before the first dated message. Each dated message SHALL reveal its own time of day on hover or focus, without the time occupying space when the message is not hovered.

#### Scenario: Divider between days

- **WHEN** the transcript contains messages from yesterday and today
- **THEN** a labeled divider separates them at the day boundary

#### Scenario: No leading divider

- **WHEN** the transcript is viewed from its first message on a single day
- **THEN** no day divider appears above the first message

#### Scenario: Hover reveals a message time

- **WHEN** the user hovers a dated message in the transcript
- **THEN** that message's time of day is revealed beside it and hides again when the pointer leaves

### Requirement: Conversation minimap

The chat view SHALL render a conversation map beside the transcript on wide widths: one tick per turn in the rendered window, with the tick for the turn being read marked, ticks for turns currently on screen deepened, a hover preview naming the turn, and clicking a tick scrolling to its turn. The map SHALL hide when fewer than two turns are rendered and at narrow widths, and MUST NOT appear in Settings.

#### Scenario: Tick navigates to a message

- **WHEN** the user clicks a tick in the conversation map
- **THEN** the transcript scrolls to the corresponding turn's first message

#### Scenario: Map tracks the reading position

- **WHEN** the user scrolls the transcript so a different turn fills the viewport
- **THEN** that turn's tick becomes the marked one and the ticks of on-screen turns are deepened

#### Scenario: Hover previews the turn

- **WHEN** the user hovers a tick
- **THEN** a preview naming the turn appears beside the tick

#### Scenario: Minimap hides when sparse

- **WHEN** the session has fewer than two rendered turns
- **THEN** no conversation map is shown

### Requirement: Regenerate and branch variants

From any assistant message the user SHALL be able to regenerate the answer: a new alternative is produced for that message and the message gains a `n / total` branch picker to move between alternatives, with the newest alternative shown by default. Alternatives SHALL persist with the session so a reloaded transcript still offers the same picker with the same content. Regeneration MUST reach the backend as a real turn — it consumes model capacity and streams live — and changing variants locally SHALL NOT trigger any request. A turn's answer that fails while regenerating SHALL leave the previous alternative selected.

#### Scenario: Regenerate produces an alternative

- **WHEN** the user regenerates an assistant message
- **THEN** the message shows a second variant selected after the new turn streams, with the picker reading 2 of 2, and the transcript retains the original text behind variant 1

#### Scenario: Variants survive reload

- **WHEN** the user reloads the session after regenerating
- **THEN** the message still offers both variants with a working picker

#### Scenario: Switching variants is offline

- **WHEN** the user moves between variants with the picker
- **THEN** the displayed content switches immediately with no loading or network activity

#### Scenario: Failed regeneration keeps the old answer

- **WHEN** a regeneration fails mid-stream
- **THEN** the picker returns to the previous variant, which remains intact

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

### Requirement: Theme parity

The chat menu SHALL render correctly in both the light and dark app themes, including transcripts, sidebar, composer menus, and tool cards.

#### Scenario: Theme switch

- **WHEN** the user toggles between light and dark themes while viewing a chat
- **THEN** every chat view element renders legibly in the selected theme

### Requirement: Background task progress

The chat view SHALL render background task activity as it happens: a task card while a task is running, its completion or cancellation, and access to the task's output once finished.

#### Scenario: Task lifecycle is visible

- **WHEN** a background task starts, runs, and finishes during a session
- **THEN** the transcript shows the running card and then the completion, and the finished task's output can be viewed

### Requirement: Message copy action

Each assistant message SHALL offer a copy action, revealed on hover or focus
alongside its other message actions, that copies the message's source text to
the clipboard and shows a transient confirmation. A copy that the platform
refuses MUST be announced to the user rather than failing silently.

#### Scenario: Copy an assistant message

- **WHEN** the user activates the copy action on an assistant message
- **THEN** the message's source text is placed on the clipboard and the
  action shows a confirmation that fades after a moment

#### Scenario: Copy refused

- **WHEN** the platform refuses clipboard access
- **THEN** the user is told the copy failed

### Requirement: Code block presentation

Code blocks in assistant messages and in tool-card previews SHALL present a
header with the language label when known, a copy control, and a wrap
toggle. Code SHALL be syntax highlighted once its message has finished
streaming and SHALL render as plain monospace text while streaming. Both the
plain and highlighted forms SHALL be legible in the light and dark themes.

A fenced block whose language is `mermaid` SHALL render as a diagram once its message has finished streaming and SHALL show its source as plain text while streaming. When the diagram source does not parse, the block SHALL show the source with a quiet failure note rather than an empty or broken area. A rendered diagram SHALL re-render to match the active theme when the theme changes. Diagram rendering MUST NOT load its rendering code until the first diagram is shown.

#### Scenario: Completed message highlights its code

- **WHEN** an assistant message containing a fenced code block finishes
  streaming
- **THEN** the block renders with syntax highlighting, its language label, and
  its copy control

#### Scenario: Streaming code stays plain

- **WHEN** a fenced code block is still arriving
- **THEN** it renders as plain monospace text without highlighting

#### Scenario: Mermaid block renders as a diagram

- **WHEN** an assistant message containing a fenced `mermaid` block finishes streaming
- **THEN** the block renders the diagram in place of the source

#### Scenario: Mermaid source while streaming

- **WHEN** a fenced `mermaid` block is still arriving
- **THEN** the block shows the source as plain text and no diagram is attempted

#### Scenario: Unparseable diagram falls back

- **WHEN** a completed `mermaid` block's source does not parse
- **THEN** the block shows the source text with a quiet failure note and the rest of the message renders normally

#### Scenario: Diagram follows the theme

- **WHEN** the user switches theme while a rendered diagram is visible
- **THEN** the diagram re-renders in the new theme's colors

### Requirement: Streaming-safe markdown

Partial markdown rendered mid-stream MUST NOT produce transient artifacts
that misrepresent the text: an unclosed code fence MUST NOT swallow the
following text as code, and an unclosed emphasis marker MUST NOT style the
remainder of the message. The completed message SHALL render identically
to the same text rendered without streaming. Per-delta rendering work
SHALL stay bounded so streaming paint latency does not grow with session
or message length: text-delta store updates SHALL be coalesced to at most
one store commit per frame window before they reach the render path,
message-to-view conversion SHALL reuse each entry's converted result so a
delta does not re-map messages that did not change, and the per-token
markdown stabilization SHALL NOT rescan the whole rendered message for
every delta. These bounds MUST NOT change the completed-render invariant
above.

#### Scenario: Unclosed fence mid-stream

- **WHEN** a streaming message has opened a code fence that has not yet
  closed
- **THEN** only the fenced text so far renders as code and the message does
  not flash a block that later disappears

#### Scenario: Final render matches a static render

- **WHEN** a streamed message completes
- **THEN** its rendering is identical to rendering the same complete text in
  one pass

#### Scenario: Long-session streaming stays flat

- **WHEN** text deltas arrive for a turn in a session containing hundreds
  of messages
- **THEN** the per-delta work does not re-map the whole transcript, and
  paint latency per chunk stays bounded as the session grows

#### Scenario: Long answer keeps painting

- **WHEN** a single streamed answer grows to thousands of characters of
  markdown
- **THEN** continued deltas keep painting without per-token cost that
  compounds with the message length

### Requirement: Session re-entry keeps a running turn visible

When the user opens a session whose turn is in flight — including one paused
on a pending approval — the chat view SHALL reflect the in-flight turn: the
send control SHALL be the stop control, the session's turn-activity state
SHALL match the backend's, and the turn's terminal outcome SHALL settle the
view (stop returns to send, the rail's running indicator retires, and any
queued messages proceed). Reconstructing this state MUST consult the
backend's turn state, not only the frontend's own dispatch lifecycle, so a
turn that started before the session was opened is tracked exactly like one
the user dispatched. The view SHALL attach the session's live event feed
before the backend registration completes, so every event the backend
emits for the new subscription — the subscribe-time reconstruction
included — reaches the view rather than being dispatched before any
listener exists.

Re-entering a session mid-turn SHALL reconstruct the turn's in-flight state
in the transcript: partial output streamed before re-entry appears and
continues streaming, the in-flight call's reasoning appears as the
reasoning streamed so far, a tool call that is running appears as a running
row that the tool's terminal record later finalizes, and a delegated task
that is running appears as a running row that the task's terminal record
later finalizes. Reconstructed in-flight state MUST NOT duplicate or
displace the durable transcript: a reloaded transcript shows only the
durable events, and a message that completes after re-entry appears exactly
once.

Switching to a session MUST leave that session's live event feed working:
events emitted after the switch continue to update its transcript, its
running indicator, and its turn lifecycle without requiring another switch.

While the open session is busy, the view SHALL watch the stream's liveness
beacon: when a beacon reports more deltas emitted than the view has
received, or no beacon has arrived within the staleness window, or the
window regains focus while the turn is still in flight after a possible
interruption, the view SHALL request the backend resync and reconcile the
delivered in-flight state by replacing the reconstructed streaming entries
— the streamed text and reasoning — rather than appending to them, so the
stream continues exactly from the producer's position with nothing missing
and nothing doubled. Resync-triggered reconstruction obeys the same
exactly-once durable rules as re-entry reconstruction.

#### Scenario: Stop control after switching back

- **WHEN** the user switches to a session whose turn is in flight
- **THEN** the composer shows the stop control, activating it cancels the
  running turn, and the view settles on the turn's cancelled outcome

#### Scenario: Sends are not refused after switching back

- **WHEN** the user switches to a session whose turn is in flight and the
  turn reaches a terminal outcome
- **THEN** the composer returns to its send state and a new message sends
  without a turn-in-progress refusal

#### Scenario: Partial output reconstructed on re-entry

- **WHEN** the user opens a session while a model call is streaming
- **THEN** the text streamed so far is visible, continues streaming to
  completion, and the completed message appears once

#### Scenario: Subscribe-time reconstruction reaches the view

- **WHEN** the user opens a session while a model call is streaming and the
  backend emits the reconstruction for the new subscription
- **THEN** the streamed-so-far text is visible even though the backend
  emitted it as part of the subscription call, without requiring any
  further live delta to arrive first

#### Scenario: Reasoning reconstructed on re-entry

- **WHEN** the user opens a session while the model call is mid-reasoning
- **THEN** the reasoning streamed so far is visible and continues streaming
  to completion

#### Scenario: Running task reconstructed on re-entry

- **WHEN** the user opens a session while a delegated task is running
- **THEN** the transcript shows the task as running, and its terminal
  record finalizes that row when the task ends

#### Scenario: Running tool reconstructed on re-entry

- **WHEN** the user opens a session while a tool call is executing
- **THEN** the transcript shows the call as running, and its terminal
  record finalizes that row when the tool ends

#### Scenario: Live feed survives the switch

- **WHEN** the user switches to a session they had open before and events
  are emitted afterwards
- **THEN** the transcript continues to update live without the user
  switching away and back

#### Scenario: Resync heals a detected gap

- **WHEN** the open session is busy, a beacon reports more deltas emitted
  than the view has received, and the resync delivers the in-flight state
- **THEN** the streaming text is replaced with the producer's current
  partial — nothing missing, nothing doubled — and subsequent deltas
  continue from there

#### Scenario: Focus resyncs a busy session

- **WHEN** the window regains focus while the open session's turn is in
  flight
- **THEN** the view requests the resync and the reconstructed state matches
  the producer's current position

#### Scenario: Resync does not displace durable records

- **WHEN** a resync delivery lands in a transcript whose turn later completes
- **THEN** the completed message appears exactly once and no resync row
  survives the reload

### Requirement: Turn attribution

Each assistant turn in an ordinary session's transcript SHALL open with the
session agent's identity: the agent's avatar rendered small and static beside
the agent's name, so the conversation always shows who is speaking. In a
group conversation, each entry SHALL instead be attributed to its own
author: a member agent's entry opens with that member's avatar and name, and
a coordinator entry renders as a system assignment line without agent
attribution. Attribution MUST
NOT mount a second live animated avatar instance: the right bar's identity
face SHALL remain the transcript's only live avatar, and the attribution
stub renders statically under every motion setting. Compaction markers and
user messages MUST NOT carry attribution. Subagent work inside a turn
remains attributed to the session agent: a subagent's identity lives in its
tool card, never in the turn attribution.

#### Scenario: Assistant turn names its agent

- **WHEN** the transcript renders an assistant turn in an ordinary session
- **THEN** the turn opens with the session agent's avatar and name above
  its content

#### Scenario: Group entry names its author

- **WHEN** the transcript renders a member's reply in a group conversation
- **THEN** the entry opens with that member's avatar and name, not the
  lead's and not a session agent's

#### Scenario: Coordinator line renders as a system row

- **WHEN** the transcript renders an assignment note in a group conversation
- **THEN** it renders as a system row naming the assignee without agent
  attribution

#### Scenario: Attribution stays static

- **WHEN** a turn renders while the agent is working, and again under
  reduced motion
- **THEN** the attribution avatar is static in both cases, and the live
  animated face appears only in the right bar

#### Scenario: Subagent work stays attributed to the session agent

- **WHEN** a turn includes a subagent task tool card
- **THEN** the turn's attribution still names the session agent, and the
  subagent is identified inside its tool card

### Requirement: Error presentation

When a turn fails, the transcript SHALL render the failure as a
human-readable card instead of the raw error text: a plain-language
headline naming what failed and, where the failure class is recognized, its
recovery path; the full raw error preserved behind a collapsed
technical-details disclosure; and a Retry action that regenerates the turn
under the existing branch-variant rules. The raw error string MUST NOT be
the card's primary content, and the card MUST announce itself with alert
semantics.

#### Scenario: Provider unreachable

- **WHEN** a turn fails because the model endpoint refused the connection
- **THEN** the card's headline says the agent couldn't reach the model
  provider in plain language, with no internal error codes in the headline

#### Scenario: Raw error stays available

- **WHEN** the error card renders
- **THEN** the complete raw error text is available behind the collapsed
  technical-details disclosure

#### Scenario: Retry regenerates as a branch

- **WHEN** the user activates Retry on a failed turn
- **THEN** a real regeneration starts as a new variant, and the failed
  attempt remains selectable behind the message's branch picker

#### Scenario: Unrecognized failure stays honest

- **WHEN** the failure class is not recognized
- **THEN** the headline is a generic plain-language statement that the turn
  failed, with the raw error still available in the details disclosure

### Requirement: Composer rail economy

The composer rail SHALL keep its resting chrome at the width of the
conversation it serves. The model trigger's label SHALL show the model's
family name — the final `/`-delimited segment of the model id — while the
full id stays in the model picker's menu and on the trigger's tooltip. The
`/` `@` `$` hint row SHALL render only while the composer draft is empty —
no text and no attachments or chips — and SHALL return the moment the draft
empties again. Hiding the hint row MUST NOT disable the triggers behind it:
their popovers open as before. The right bar's model line SHALL name the
provider and the same family label of the session's effective model,
truncating rather than wrapping at ordinary conversation widths, with the
full id exposed on hover. The "default" override and inherit markers on the
trigger and the model line SHALL remain.

#### Scenario: Trigger shows the family name

- **WHEN** the session's model is `openrouter/deepseek/deepseek-chat`
- **THEN** the model trigger reads `deepseek-chat` with the full id on its
  tooltip, and the picker menu still lists each model's full id

#### Scenario: Hint row yields to a typed draft

- **WHEN** the user types into an empty composer so the draft has text
- **THEN** the `/` `@` `$` hint row is not rendered while the text stands

#### Scenario: Hint row yields to attachments alone

- **WHEN** the draft carries an attachment or chip but no text
- **THEN** the hint row stays hidden until the draft empties again

#### Scenario: Hint row returns when the draft empties

- **WHEN** the user removes all text, attachments, and chips from the draft
- **THEN** the hint row renders again and the trigger popovers open
  unchanged

#### Scenario: Right bar's model line truncates

- **WHEN** the right bar shows the session's effective model at an ordinary
  conversation width that does not fit the whole label
- **THEN** the provider name and family label truncate with an ellipsis
  rather than wrapping mid-token, and hovering the line shows the full
  model id

### Requirement: Transcript live announcements

The transcript viewport SHALL be exposed to assistive technology as a live
log region so streamed assistant text and running tool/turn activity are
announced without requiring focus. While a session's messages are loading,
the transcript SHALL expose a busy state that assistive technology
announces, instead of carrying the state on a label attached to a generic
element.

#### Scenario: Streamed text reaches screen readers

- **WHEN** an assistant turn streams text into the transcript
- **THEN** the transcript's live log region exposes the growing message
  text so screen-reader users receive the streamed content without
  navigating

#### Scenario: Loading a session announces itself

- **WHEN** the user opens a session and its messages are still loading
- **THEN** the transcript exposes a busy state that assistive technology
  announces, and the state clears when the messages arrive

### Requirement: Empty transcript greeting

An empty agent transcript SHALL render a centered identity greeting in place of the placeholder hint line: the agent's avatar above an animated greeting line ("How can I help you today?") above an identity line carrying the agent's name and the first line of its description when one exists. The identity SHALL resolve from the chat view's active agent — the same identity the chat header shows before a session exists — so a brand-new chat and a fresh session of the same agent render the same greeting. The entrance animation (avatar, greeting, identity in a short stagger) SHALL be suppressed under reduced motion, and all greeting surfaces SHALL ride the ported theme tokens so both themes render the block. When no agent identity applies — a group transcript, whose identity the chat header already carries, or an agent that cannot be resolved — the block SHALL render the greeting without the avatar and identity line rather than an identity mismatch.

#### Scenario: Fresh chat shows the agent's identity greeting

- **WHEN** a new chat is opened for an agent whose description is non-empty
- **THEN** the empty transcript shows the agent's avatar centered above the greeting line, above an identity line carrying the agent's name and the first line of its description

#### Scenario: Empty description degrades to the name alone

- **WHEN** the active agent has an empty description and its transcript is empty
- **THEN** the identity line carries the agent's name without a description segment, and the block renders no empty gap in its place

#### Scenario: Group transcript falls back to the generic greeting

- **WHEN** a group transcript with no messages is open
- **THEN** the greeting renders centered without an avatar or identity line, and the group's identity stays in the chat header

#### Scenario: Reduced motion stills the entrance

- **WHEN** reduced motion is enabled and an empty agent transcript renders the greeting
- **THEN** the avatar, greeting, and identity line render fully visible without entrance animation

#### Scenario: Loading history never flashes the greeting

- **WHEN** the chat view switches to a session whose transcript history is still loading
- **THEN** the transcript shows the loading skeleton, and the identity greeting MUST NOT render before the history lands

### Requirement: Compact composer command

The composer's slash command catalogue SHALL include `/compact` alongside
`/new`, matched with the same start-of-text rule and inserted literally on
selection. Submitting `/compact` SHALL invoke the runtime's manual
compaction for the current session instead of sending a message; refusals
and the quiet no-op SHALL surface as inline composer notices, and a success
SHALL clear the composer. The command MUST NOT appear in a group send
context, where there is no single session to compact.

#### Scenario: Submitting the command

- **WHEN** the user types `/compact` at the start of the composer and submits
- **THEN** the current session compacts, the transcript's compaction marker appears, and the composer clears

#### Scenario: Refusal surfaces inline

- **WHEN** the user submits `/compact` while the session's turn is in flight
- **THEN** an inline notice states the refusal reason and the composer keeps its text

### Requirement: Compaction marker summary affordance

The compaction marker rendered in the transcript SHALL offer a control that
reveals the checkpoint's summary text — what the marker stands for — without
leaving the thread. Revealing the summary MUST NOT affect the model's
working context or the stored log.

#### Scenario: Reading the summary from the thread

- **WHEN** the user activates the compaction marker's summary control
- **THEN** the summary text the checkpoint holds is displayed in place, and the thread and session state are unchanged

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

