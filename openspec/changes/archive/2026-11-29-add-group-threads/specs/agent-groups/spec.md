## MODIFIED Requirements

### Requirement: Shared authored transcript

A group SHALL own one canonical transcript per live thread, ordered by a
per-group sequence continuous across threads, in which every message
carries its author: the user, a member agent, or a coordinator line
written by the system (such as an assignment note). Messages SHALL have
stable identifiers and a thread assignment, and each thread's transcript
SHALL be preserved across restarts — the live thread receives all appends
(see `group-threads`), archived threads keep theirs read-only. Coordinator
assignment lines SHALL be written when routing targets a specific task or
member; mention-routed and lead-default messages SHALL add no coordinator
line.

#### Scenario: Member reply is authored

- **WHEN** a member finishes a group turn with a text reply
- **THEN** the reply appears in the live thread's transcript attributed to that member, not to the user or to a generic assistant

#### Scenario: Assignment is visible

- **WHEN** routing sends a message as a follow-up to an existing task
- **THEN** a coordinator line naming the task's owner appears in the live thread's transcript ahead of the member's work

#### Scenario: Transcript survives restart

- **WHEN** the app restarts after a group exchange
- **THEN** the full live-thread transcript with its authorship is shown again, and previously archived threads remain browsable

### Requirement: Member threads and context packets

Each (group, member) pair SHALL execute member turns on a session bound to
that member agent, so the member's persona, tools, memory, skills, and
compaction behave as in any ordinary session. A member's group turn input
SHALL be a bounded packet — the group's title, instructions, the member's
responsibility line, the current request with its attachments, the live
thread's transcript messages the member has not yet read, results of the
tasks the request depends on, a bounded window of recent messages, and a
versioned summary of older history — rather than a replay of the group
transcript. The system SHALL record how far each member has read, and a
member whose session is new or was compacted SHALL receive the full packet
again rather than a delta. A thread start SHALL re-baseline every member's
read position and summary version so packets cover the new thread from its
beginning; member sessions themselves MUST NOT be affected by the chapter
boundary (see `group-threads`).

#### Scenario: Member turn receives its packet

- **WHEN** a member is dispatched a group request
- **THEN** its turn is built from the group packet, and the member can answer without ever having seen the group transcript as chat history

#### Scenario: Resumed member gets only unread messages

- **WHEN** the same member is dispatched again in a later turn and its session continues
- **THEN** its packet contains only live-thread transcript messages past its recorded read position

#### Scenario: Compacted member gets the full packet

- **WHEN** a member's session was compacted since its last dispatch
- **THEN** the next packet covers the transcript from the beginning of the unread range and the read position is rebuilt

#### Scenario: Thread start re-baselines the member

- **WHEN** a new group thread starts and a member with prior read position is dispatched on it
- **THEN** the member's packet covers the new thread from its beginning, as if the member had never read the group
