# Spec Delta

## REMOVED Requirements

### Requirement: Chat header

**Reason**: The mute title bar ("no avatar, status, or configuration
affordances") is replaced by a header that speaks: the agent's identity and
a live status word, matching the Grok grammar where the header reads who is
working and who is waiting.

**Migration**: The title semantics survive in the replacement requirement;
turn lifecycle, which previously surfaced only on the rail and transcript,
gains the header word.

### Requirement: Composer affordances

**Reason**: The three separate session controls (agent, model, effort
pickers) fuse into one mode pill; agent switching moves out of the composer
to the roster entirely under `adopt-single-thread-per-agent`. Sending,
slash commands, skill and mention menus, queueing, and the stop control are
unchanged and re-specified below.

**Migration**: Model and effort choices keep their session persistence
semantics; the agent picker's context-switching role is the roster row's
activation.

## ADDED Requirements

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
