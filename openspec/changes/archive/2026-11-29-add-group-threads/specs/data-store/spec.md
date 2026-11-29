## MODIFIED Requirements

### Requirement: Agent group persistence

Agent groups SHALL be persisted in the SQLite database: each group's name,
title, instructions, lead, archived flag, and revision; its membership
rows; its threads — one live thread per group enforced by a partial unique
index, archived threads retained with their archive stamps — and its
shared transcripts as ordered, authored message logs with stable
identifiers, a per-group sequence continuous across threads, and a thread
assignment on every message; each member's read position and summary
version for packet delivery; its tasks with owner, chain, state, and
revision; and a versioned transcript summary per thread. Group state
changes SHALL be applied atomically and durably, and a task's state SHALL
be persisted before it is dispatched so a crash never double-dispatches
it.

#### Scenario: Group survives restart

- **WHEN** the user creates a group, exchanges messages in it, starts a new thread, and restarts the app
- **THEN** the group, its members, its live and archived threads with their transcripts and authorship, and its task states are all restored

#### Scenario: Crash between persist and dispatch

- **WHEN** the app crashes after a task was persisted as queued but before its member turn started
- **THEN** the task is not running twice after restart, and the queued dispatch drains once

#### Scenario: Migration mints genesis threads

- **WHEN** the schema migrates a database holding groups with existing messages
- **THEN** each group gains one live genesis thread titled from its first historical user message, holding all of its messages with sequence and authorship preserved
