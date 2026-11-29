## MODIFIED Requirements

### Requirement: Chat commands

An authorized sender SHALL be able to run `/new` (mint a fresh live
session for the effective agent and pin the chat to it, per `conversations`
"New chat starts a thread" — no existing session is archived and nothing
is refused), `/stop` (cancel the running turn), and `/status` (report the
agent, model, and busy state) as chat commands. A pending approval SHALL
be resolvable from the chat via inline buttons wired to the runtime's
decision path (see chat-approvals). Files the turn produced as artifacts
SHALL be delivered to the chat as documents with their names.

#### Scenario: New thread on command

- **WHEN** an authorized sender runs `/new`
- **THEN** a new untitled live session is minted for the effective agent, the chat is pinned to it and acknowledges the fresh start, and the sender's next message runs on that new thread — any previously live thread stays live and reachable from the desktop roster

#### Scenario: New chat while a turn streams

- **WHEN** an authorized sender runs `/new` while the agent's thread has a turn in flight
- **THEN** the new session is still minted and pinned, the chat acknowledges it, and the streaming turn is untouched and cancellable with `/stop`

#### Scenario: Approval from the chat

- **WHEN** a turn parks on a dangerous-command approval and the user taps Approve in the chat
- **THEN** the command executes and the turn continues as if approved in the desktop UI
