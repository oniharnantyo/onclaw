## REMOVED Requirements

### Requirement: One live thread per agent

**Reason**: Replaced by "Live threads" (2026-11-21 revision): an agent may
hold several live sessions at once. The one-shared-thread part of the old
rule survives — every surface still routes through one seam — but the
routing key is the most recently active live session, not "the only one".

**Migration**: Schema v27 drops the `idx_sessions_agent_live` partial
unique index. The v25 archive backfill and its `archived_at` column stay:
existing archived rows keep browsing, resuming, and refusing turns exactly
as before.

### Requirement: New chat archives the thread

**Reason**: Replaced by "New chat starts a thread" (2026-11-21 revision):
new chat mints a fresh live session and archives nothing. Under multi-live,
archiving would be indistinguishable from abandoning a thread that stays
reachable anyway.

**Migration**: The desktop `/new` and telegram `/new` call the new mint
seam (StartSession) instead of ArchiveSession. No data migration.

### Requirement: New-chat guards

**Reason**: The guards existed because archiving would orphan a running
turn or strand a parked approval on an unreachable thread. New chat mints a
different session and touches no existing thread, so there is nothing to
guard — `/new` mid-turn is now simply allowed.

**Migration**: None — the refusal paths and their sentinels disappear.

### Requirement: Tidy-then-archive memory flush

**Reason**: Nothing archives anymore, so there is no archive-time flush.
The compaction machinery keeps its own paths — the automatic 80% gate and
the manual `/compact` — which are unchanged.

**Migration**: None — ArchiveSession and its tidy flush are removed.

## ADDED Requirements

### Requirement: Live threads

An agent MAY hold any number of live (non-archived) sessions at once, each
with its own transcript, compaction checkpoint, title, and workspace
directories, each independently turn-capable. Every entry surface — the
desktop send path with no explicit session, a telegram DM chat, a
scheduled fire, and an agent-targeted webhook delivery — SHALL resolve its
inbound turn to the agent's most recently active live session, minting a
new live session only when the agent has none. Group member sessions are
run-scoped and MUST NOT participate in this rule. A turn submitted by one
surface SHALL be visible in the thread opened from any other surface,
subject to the existing initiator delivery rules for remote push.
Archived sessions (the v25 backfill's rows; nothing new archives) remain
browsable, resumable, and turn-proof.

#### Scenario: Ambient inbound lands in the most recent live thread

- **WHEN** a webhook delivery arrives for an agent holding several live sessions
- **THEN** the delivery appends to and dispatches on the agent's most recently active live session

#### Scenario: Scheduled fire lands in the most recent live thread

- **WHEN** a schedule fires for an agent whose most recently active live session already has history
- **THEN** the schedule's prompt is submitted as a turn in that same thread rather than minting a new session

#### Scenario: First inbound turn for a session-less agent mints fresh

- **WHEN** an inbound turn arrives for an agent with no live session
- **THEN** a new session is minted for the agent and the turn runs on it as a live thread

#### Scenario: Several live threads coexist

- **WHEN** an agent holds multiple live sessions
- **THEN** each keeps its own log, checkpoint, title, and workspace directories, and turns may run on them independently

### Requirement: New chat starts a thread

The new-chat action (the composer's `/new` command, a telegram `/new`,
and any surface's fresh-thread path) SHALL mint a new untitled live
session for the agent immediately and move that surface's conversation to
it. No existing session SHALL be archived, mutated, or refused: a thread
with a turn in flight or a parked approval keeps running untouched. The
minted session participates in the live-thread routing as the agent's most
recently created live session, so ambient inbound lands in it. The runtime
SHALL title the session from its first message.

#### Scenario: New chat spawns a parallel live thread

- **WHEN** the user triggers new chat on an agent whose live thread has long history
- **THEN** a new untitled live session is minted, the conversation moves to it, and the previous thread stays live and listed

#### Scenario: New chat while a turn streams

- **WHEN** the user triggers new chat while one of the agent's live threads has a turn in flight
- **THEN** the new session is still minted and the streaming turn is untouched

### Requirement: Archived threads accept no turns

A turn submitted against an archived session SHALL be refused at the send
path regardless of the calling surface, with a visible reason naming the
archive. The refusal MUST NOT mutate the archived session or any of the
agent's live threads. This guard holds even though no shipped surface
offers a send into an archived session — it makes the turn-proofness an
invariant rather than an accident of the frontend's missing entry point.

#### Scenario: Direct send to an archived session is refused

- **WHEN** a send or regenerate call names an archived session
- **THEN** the call is refused with a reason naming the archive, and neither the archived session nor any live thread changes

### Requirement: Resume unarchives a thread

The resume action on an archived session SHALL clear that session's
archive marker, making it live again alongside the agent's other live
sessions — no other session is archived or mutated, and the resumed
transcript continues where it left off. The resume SHALL be refused for a
session that is already live (there is nothing to resume) and for a
session that does not belong to the agent.

#### Scenario: Resume joins the live set

- **WHEN** the user resumes an archived session on an agent that already holds a live thread
- **THEN** the resumed session is live again with its history intact, the previous live thread is untouched, and both are listed as live

#### Scenario: Resume refused on a live target

- **WHEN** the resume action names a session that is already live
- **THEN** the call is refused and nothing changes
