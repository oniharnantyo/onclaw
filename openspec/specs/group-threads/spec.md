# group-threads Specification

## Purpose

TBD — the `add-group-threads` delta declares ADDED requirements only and carries no Purpose section for this capability.

## Requirements

### Requirement: One live thread per group

Each group SHALL have at most one live (non-archived) thread, enforced by a
schema-level partial unique index. Every append path into a group — a user
send from the chat column, a coordinator assignment line, a webhook-targeted
delivery, and task-work transcripts — SHALL resolve its write to the group's
live thread, minting an untitled thread when none exists; a mint that loses
an insert race SHALL re-resolve the winner that took the slot. Messages keep
their per-group sequence and authorship unchanged; the thread is an
assignment on each message, not a reshaping of the log.

#### Scenario: Appends land in the live thread

- **WHEN** the user sends a message to a group that already has a live thread
- **THEN** the message and any coordinator lines and member results it spawns are appended to that live thread's transcript

#### Scenario: First append mints the live thread

- **WHEN** an append arrives for a group with no live thread
- **THEN** an untitled live thread is minted and the append lands in it

#### Scenario: A lost mint race re-resolves the winner

- **WHEN** two surfaces race to mint a live thread for a group that has none
- **THEN** exactly one thread results, and the losing append lands in the winning thread rather than failing

### Requirement: Starting a thread archives the live one

The start-thread action SHALL mark the group's live thread archived —
retaining every message with its sequence, authorship, and summary — and
mint an untitled successor that subsequent appends resolve to. The action
SHALL refuse while any group turn or task is in flight, announcing the
reason, and MUST NOT mutate either thread on refusal. When a thread starts,
each member's read position and summary version SHALL re-baseline so the
next packet covers the new thread from its beginning; members' personal
sessions MUST NOT be created, archived, or otherwise affected by the
chapter boundary.

#### Scenario: Starting a thread begins a clean chapter

- **WHEN** the user starts a thread on a group with a quiet live thread
- **THEN** the live thread archives with its transcript intact, an untitled live thread mints, and the group conversation opens on the empty new thread

#### Scenario: Start refused mid-turn

- **WHEN** the user starts a thread while the group has a member turn or task in flight
- **THEN** the action is refused with a visible reason and neither thread changes

#### Scenario: Members re-baseline at the chapter boundary

- **WHEN** a new thread starts and a member is dispatched on it
- **THEN** the member's packet covers the new thread from its beginning, and the member's own session and history are untouched

### Requirement: Threads auto-title from their first user message

A minted thread SHALL carry no title until its first user message lands,
then SHALL take a truncated leading form of that message as its title — the
same titling grammar the sessions use. The genesis threads the migration
mints SHALL title from their first historical user message so no existing
group reads untitled after the upgrade.

#### Scenario: The first send titles the thread

- **WHEN** the user sends the first message into an untitled group thread
- **THEN** the thread takes that message's leading text as its title and the rail shows it

#### Scenario: Genesis threads title from history

- **WHEN** the migration mints a live genesis thread from a group's existing messages
- **THEN** the thread is titled from the group's first historical user message

### Requirement: Archived group threads are read-only

An archived group thread SHALL page its transcript read-only from the chat
column and SHALL accept no new appends — the live-thread resolution is the
only append target, so an archived thread cannot receive a turn by
construction. The surface SHALL offer no resume for archived group threads
in this change; archived threads SHALL be deletable from the surface,
confirmation-guarded, removing the thread and its messages permanently.

#### Scenario: Browsing an archived thread is read-only

- **WHEN** the user activates an archived thread in a group's expanded list
- **THEN** that thread's transcript is displayed read-only with an archived treatment and no message input

#### Scenario: Deleting an archived thread

- **WHEN** the user confirms deletion of an archived group thread
- **THEN** the thread and its messages are removed permanently and the group's live thread is untouched

### Requirement: Per-thread transcript reads

Transcript reads SHALL be scoped to one thread: the group conversation
pages the live thread's messages, and browsing an archived thread pages
that thread's messages. A read of one thread MUST NOT surface another
thread's messages, and the per-group sequence continuity across threads
MUST NOT reorder or interleave them in a view.

#### Scenario: Archived browse shows only its own messages

- **WHEN** the user browses an archived group thread
- **THEN** only that thread's messages are displayed, in their original order
