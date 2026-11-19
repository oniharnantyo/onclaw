# Spec Delta

## ADDED Requirements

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
