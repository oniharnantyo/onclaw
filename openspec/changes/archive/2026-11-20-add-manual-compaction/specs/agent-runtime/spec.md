# Spec Delta

## ADDED Requirements

### Requirement: Manual compaction

The user SHALL be able to invoke compaction of a session on demand, outside
any turn. The invocation SHALL resolve the session's effective model through
the runtime's existing selection path, take the log boundary at the last
complete turn edge, and produce the same persisted checkpoint as the
automatic gate — including the memory flush the summarizer performs. The
stored transcript MUST NOT be truncated, and the visible marker the UI
already renders SHALL appear as for an automatic compaction.

The invocation SHALL refuse while the session has a turn in flight (the
boundary would slice a live turn), announcing the reason, and SHALL report a
quiet no-op when the session has no compactable view rather than writing an
empty checkpoint. A summarizer failure SHALL surface as an error to the
invoker and MUST NOT mutate the session.

#### Scenario: User compacts a heavy thread

- **WHEN** the user invokes manual compaction on a session below the automatic threshold but with compactable history
- **THEN** a checkpoint is persisted with a summary covering the history up to the last turn edge, the durable facts ride to agent memory, and the transcript shows the compaction marker

#### Scenario: Refused while a turn is in flight

- **WHEN** the user invokes manual compaction while the session's turn is running or parked on an approval
- **THEN** the invocation is refused with a visible reason and neither the checkpoint nor the log changes

#### Scenario: Nothing to compact

- **WHEN** the user invokes manual compaction on a session whose log holds no compactable messages beyond any existing checkpoint
- **THEN** the invocation reports a quiet no-op and no new checkpoint is written

#### Scenario: Summarizer failure leaves no trace

- **WHEN** the summarizer model call fails during manual compaction
- **THEN** the invocation reports the error, no checkpoint is written, and the session's log and existing checkpoint are unchanged
