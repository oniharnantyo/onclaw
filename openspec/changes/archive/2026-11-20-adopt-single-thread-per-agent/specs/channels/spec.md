# Spec Delta

## REMOVED Requirements

### Requirement: Control commands

**Reason**: `/new` no longer starts a fresh session for the chat — it
archives the effective agent's live thread subject to the `conversations`
guards. `/stop`, `/status`, approval resolution, and artifact delivery are
unchanged and re-specified below.

**Migration**: None — chat commands keep their invocation; only `/new`'s
effect changes per the conversations model.

## ADDED Requirements

### Requirement: Chat commands

An authorized sender SHALL be able to run `/new` (archive the effective
agent's live thread subject to the `conversations` guards, so the next
message starts a fresh thread), `/stop` (cancel the running turn), and
`/status` (report the agent, model, and busy state) as chat commands. A
pending approval SHALL be resolvable from the chat via inline buttons wired
to the runtime's decision path (see chat-approvals). Files the turn produced
as artifacts SHALL be delivered to the chat as documents with their names.

#### Scenario: New thread on command

- **WHEN** an authorized sender runs `/new` while the agent's thread has no turn in flight and no pending approval
- **THEN** the live thread is archived with the tidy-then-archive memory flush, the chat acknowledges the fresh start, and the sender's next message runs on the newly minted thread

#### Scenario: New refused mid-turn

- **WHEN** an authorized sender runs `/new` while the agent's thread has a turn in flight
- **THEN** the chat reports the refusal with its reason, and the running turn continues

#### Scenario: Approval from the chat

- **WHEN** a turn parks on a dangerous-command approval and the user taps Approve in the chat
- **THEN** the command executes and the turn continues as if approved in the desktop UI

## MODIFIED Requirements

### Requirement: Persistent chat sessions

Each allowlisted DM chat SHALL bind to its effective agent's live thread —
the chat's pinned agent when one is set, else the gateway's default agent —
so the chat and the desktop share one conversation per agent (see
`conversations`). The chat's messages all submit to that thread, so
conversation context carries across messages; where the previous model
minted one session per chat, the thread now predates or outlives any single
chat. Every turn a chat dispatches SHALL be stamped with the telegram origin
so prompts, hooks, and memory treat it as a channel turn. The thread is an
ordinary session: the desktop UI opens it, watches it live, and replies in
it, with reply delivery still governed by the initiator delivery rule.

#### Scenario: Context carries across phone messages

- **WHEN** an allowlisted user sends a second message in a chat whose agent already has a live thread
- **THEN** the turn runs on the same thread and the agent can refer to the earlier exchange

#### Scenario: Channel turn is origin-stamped

- **WHEN** a turn runs from a Telegram message
- **THEN** hooks and the turn's environment block report the telegram origin, not the user origin

#### Scenario: Desktop sees the chat turn

- **WHEN** a telegram message dispatches a turn on the agent's live thread
- **THEN** the turn and its transcript appear in the thread the desktop user can open, without pushing the reply to any other surface than the initiating chat
