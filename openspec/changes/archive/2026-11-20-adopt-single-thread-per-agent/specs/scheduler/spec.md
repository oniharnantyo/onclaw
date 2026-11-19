# Spec Delta

## REMOVED Requirements

### Requirement: One session per run

**Reason**: Fires no longer mint sessions. Under the one-live-thread-per-agent
model (`conversations`), a scheduled fire submits its prompt as a turn in the
agent's live thread, so per-run sessions and their parallel isolation are
replaced by turns serialized on the shared thread.

**Migration**: Sessions produced by earlier fires remain in the store with
their full transcripts; the migration marks all but each agent's latest as
archived, and archived run history stays intact on disk.

## ADDED Requirements

### Requirement: Fires run in the agent's thread

Each fire SHALL submit the schedule's prompt as a user turn in the
schedule's agent's live thread (see `conversations`), so the turn runs to
completion unattended and its complete transcript — tool calls, approvals,
and outcome — appears in the ordinary chat surface for that agent. The turn
SHALL be stamped with the schedule origin, and the fire SHALL record the
thread session on the schedule's last-run record as before. Fires whose
agent's thread has a turn in flight SHALL queue per the session's busy
rules in arrival order; queueing MUST NOT lose a fire's prompt.

#### Scenario: Fire appears as a turn in the thread

- **WHEN** a schedule titled `Standup digest` fires at 09:00 for an agent with an existing live thread
- **THEN** the thread records a user turn carrying the schedule's prompt with the schedule origin, and the thread's transcript shows the completed run including its tool calls

#### Scenario: Overlapping fires queue instead of minting

- **WHEN** a schedule fires while the agent's thread is still running an earlier fire's turn
- **THEN** the new fire's prompt queues and submits when the running turn finishes, rather than a second session being created

#### Scenario: Last run opens the thread

- **WHEN** the user activates a schedule's last-run record with outcome `ran`
- **THEN** the agent's live thread containing that run's transcript opens
