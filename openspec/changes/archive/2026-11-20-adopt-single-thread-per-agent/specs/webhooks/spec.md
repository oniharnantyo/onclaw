# Spec Delta

## REMOVED Requirements

### Requirement: Endpoints target an agent or a group

**Reason**: The agent-target side changed action — a delivery now submits a
webhook-origin turn into the target agent's live thread (`conversations`)
instead of minting a fresh titled session per delivery. Target resolution,
group routing, and failure semantics are unchanged and re-specified below.

**Migration**: Sessions produced by earlier deliveries persist and migrate to
archived status with their logs intact; delivery-log entries keep the session
id they produced, which now resolves to the agent's thread going forward.

## ADDED Requirements

### Requirement: Deliveries route to their target's thread

A webhook endpoint SHALL carry a unique name, a target resolving to either
an existing agent or an existing group, a required prompt template, an
enabled flag, and at least one credential. An agent-targeted delivery SHALL
submit the prompt template with the payload appended as its payload block as
a turn in the target agent's live thread, stamped with the webhook origin so
hooks and prompt context treat it as an autonomous run; the delivery MUST
NOT mint a fresh session per delivery. A group-targeted delivery SHALL
append the rendered text as an ordinary user message into the group's shared
transcript through the group's normal send path — mentions route to named
members, untargeted messages route to the lead and task machinery, and every
member turn spawned reads as a user turn. A delivery whose target no longer
resolves SHALL answer 4xx (misconfiguration, per sender-retry semantics) and
be recorded as failed.

#### Scenario: Agent target fires a turn in the live thread

- **WHEN** an authenticated delivery targets an agent whose live thread has history
- **THEN** the rendered prompt is submitted as a webhook-origin turn in that thread, the response is 202 once the turn is accepted, and no new session is created

#### Scenario: Group target speaks as the user

- **WHEN** a delivery arrives for an enabled endpoint targeting a group, with a template containing an `@Name` mention
- **THEN** one user-authored transcript row appears with the rendered text, the mentioned member's turn runs, and no transcript artifact marks the message as machine-authored

#### Scenario: Target deleted

- **WHEN** a delivery arrives for an endpoint whose target agent or group has been deleted
- **THEN** the receiver answers 4xx, records the delivery as failed with the reason, and starts nothing

## MODIFIED Requirements

### Requirement: Retry dedupe on sender delivery ids

When a sender provides a stable delivery id (the Standard Webhooks
`webhook-id` family, stable across that sender's retries), a repeat delivery
with the same id for the same endpoint within the log's retention SHALL
answer 200 with a duplicate marker and SHALL NOT fire a second turn into the
target's thread. The duplicate delivery SHALL be recorded. Senders that
provide no id (bare scripts) SHALL NOT be deduplicated.

#### Scenario: GitLab retries after a dropped response

- **WHEN** GitLab re-sends a webhook with the same `webhook-id` after the first delivery already fired its turn
- **THEN** the repeat answers 200 duplicate without submitting a second turn, and both deliveries appear in the log
