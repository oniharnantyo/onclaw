# conversations Specification

## Purpose

Give every agent one live conversation thread shared by all entry surfaces — desktop, telegram, scheduled fires, and webhook deliveries — so a buddy's chat reads as one continuous story, with new chat archiving the thread and flushing durable facts to memory rather than spawning siblings.

## Requirements

### Requirement: One live thread per agent

Each agent SHALL have at most one live (non-archived) session. Every entry
surface — the desktop send path, a telegram DM chat, a scheduled fire, and
an agent-targeted webhook delivery — SHALL resolve its inbound turn to that
live thread: the agent's latest non-archived session when one exists, minting
a new session only when none exists. Group member sessions are run-scoped and
MUST NOT participate in this rule. A turn submitted by one surface SHALL be
visible in the thread opened from any other surface, subject to the existing
initiator delivery rules for remote push.

#### Scenario: Desktop send continues the live thread

- **WHEN** the user sends a message from the desktop composer while the agent's live thread is not the currently selected conversation
- **THEN** the turn runs on the agent's live thread, and opening the agent's roster row shows the sent message in its transcript

#### Scenario: Scheduled fire lands in the live thread

- **WHEN** a schedule fires for an agent whose live thread already has history
- **THEN** the schedule's prompt is submitted as a turn in that same thread rather than minting a new session

#### Scenario: First inbound turn after archive mints fresh

- **WHEN** an inbound turn arrives for an agent with no non-archived session
- **THEN** a new session is minted for the agent and the turn runs on it as the live thread

### Requirement: New chat archives the thread

The new-chat action (the composer's `/new` or a roster row's new-chat
control) SHALL mark the agent's live thread archived rather than deleting
or replacing it. Archiving SHALL record an archive marker on the session;
the archived session SHALL retain its full event log, compaction checkpoint,
title, and workspace directories, and MUST NOT be reachable from the chat
column in this change. After archiving, the conversation context SHALL move
to the agent's session-less empty state, and the next inbound turn mints the
fresh live thread.

#### Scenario: Archive preserves everything

- **WHEN** the user triggers new chat on an agent with a long live thread
- **THEN** the thread is marked archived with its log, checkpoint, and workspace directories intact, and the view lands on the agent's session-less empty state

### Requirement: New-chat guards

The new-chat action SHALL refuse while the live thread has a turn in flight,
announcing the refusal, and SHALL refuse while the thread has a pending
approval, since archiving would orphan the approval card. The refusals MUST
NOT mutate the thread.

#### Scenario: Refuse while a turn is in flight

- **WHEN** the user triggers new chat while the agent's live thread has a running turn
- **THEN** the action is refused with a visible reason and the thread and its running turn are unchanged

#### Scenario: Refuse while an approval is pending

- **WHEN** the user triggers new chat while the live thread has a parked approval
- **THEN** the action is refused with a visible reason naming the pending approval, and the approval remains resolvable

### Requirement: Tidy-then-archive memory flush

Before archiving, the new-chat action SHALL run the existing compaction
summarizer over the live thread so its durable facts are flushed to agent
memory. The flush SHALL be best-effort: a summarizer failure (provider
unavailable, empty view) MUST NOT block the archive and SHALL be surfaced as
a note; the thread still archives and the fresh thread starts without the
flushed facts.

#### Scenario: New chat flushes memory

- **WHEN** the user triggers new chat on a thread with substantial history
- **THEN** a summarizer call records the conversation's durable facts to agent memory before the archive marker is written

#### Scenario: Flush failure still archives

- **WHEN** the summarizer call fails during new chat
- **THEN** the archive proceeds, the failure is surfaced as a note, and no partial memory write is left behind

### Requirement: Migration of pre-existing sessions

The store migration SHALL, for each agent with more than one session, mark
every session except the most recently active one as archived, leaving the
latest as the agent's live thread. The migration MUST NOT delete any
session, log, checkpoint, or workspace directory, and MUST be idempotent.

#### Scenario: Migration picks the latest and archives the rest

- **WHEN** the migration runs for an agent whose five existing sessions include one with the most recent activity
- **THEN** that session remains live, the other four are marked archived, and all five keep their logs and workspace directories
