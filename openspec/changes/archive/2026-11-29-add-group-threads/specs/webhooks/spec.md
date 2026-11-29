## MODIFIED Requirements

### Requirement: Deliveries route to their target's thread

A webhook endpoint SHALL carry a unique name, a target resolving to either
an existing agent or an existing group, a required prompt template, an
enabled flag, and at least one credential. An agent-targeted delivery SHALL
submit the prompt template with the payload appended as its payload block as
a turn in the target agent's live thread, stamped with the webhook origin so
hooks and prompt context treat it as an autonomous run; the delivery MUST
NOT mint a fresh session per delivery. A group-targeted delivery SHALL
append the rendered text as an ordinary user message into the group's live
thread through the group's normal send path — resolving or minting the
group's live thread (see `group-threads`), never appending into an archived
thread — mentions route to named members, untargeted messages route to the
lead and task machinery, and every member turn spawned reads as a user
turn. A delivery whose target no longer resolves SHALL answer 4xx
(misconfiguration, per sender-retry semantics) and be recorded as failed.

#### Scenario: Agent target fires a turn in the live thread

- **WHEN** an authenticated delivery targets an agent whose live thread has history
- **THEN** the rendered prompt is submitted as a webhook-origin turn in that thread, the response is 202 once the turn is accepted, and no new session is created

#### Scenario: Group target speaks as the user

- **WHEN** a delivery arrives for an enabled endpoint targeting a group, with a template containing an `@Name` mention
- **THEN** one user-authored transcript row appears with the rendered text in the group's live thread, the mentioned member's turn runs, and no transcript artifact marks the message as machine-authored

#### Scenario: Group delivery lands in the current chapter

- **WHEN** a delivery arrives for a group shortly after a new thread was started
- **THEN** the rendered message lands in the new live thread, not the archived one

#### Scenario: Target deleted

- **WHEN** a delivery arrives for an endpoint whose target agent or group has been deleted
- **THEN** the receiver answers 4xx, records the delivery as failed with the reason, and starts nothing
