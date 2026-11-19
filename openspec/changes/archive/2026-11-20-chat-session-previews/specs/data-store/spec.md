# data-store Delta

## ADDED Requirements

### Requirement: Session rows carry a message preview

Every session row returned by the session listing SHALL carry a `Preview`
string computed at query time from the session event log: the text of the
session's latest `user_message` or `assistant_message` event (whichever
has the higher sequence), with line breaks collapsed to single spaces and
leading/trailing whitespace trimmed. The preview SHALL be truncated to a
fixed rune-safe bound by the store so listings stay light regardless of
message length. A session whose log holds no such event SHALL carry an
empty preview. The field is additive and derived — the sessions table
gains no column and the preview is never persisted; deleting the session's
events removes the preview on the next read.

#### Scenario: Preview reflects the latest message

- **WHEN** a session's log ends with a user message followed by an assistant reply
- **THEN** the session row's preview is the assistant reply's text, collapsed and truncated to the store's bound

#### Scenario: Empty log yields an empty preview

- **WHEN** a session exists whose event log holds no user or assistant message text
- **THEN** the session row's preview is empty

#### Scenario: Preview is derived, not stored

- **WHEN** the session's events are deleted and the listing is read again
- **THEN** the session row's preview is empty — no migration or persisted column exists to retain it
