# client-takeover Specification

## Purpose

Let a paired gateway resolve a takeover through the connected client's own machine: the person signs in locally, the login returns to the gateway's profile jar — the agent continues authenticated server-side, with consent and redaction at every boundary.

## Requirements

### Requirement: Enumerated client action bridge

The desktop shell SHALL expose a bridge through which a paired gateway's workspace can request a fixed, enumerated set of client actions. V1 contains exactly one action: takeover launch with cookie harvest. Remote pages SHALL NOT be able to invoke shell behavior outside the enumeration, and the bridge SHALL be available only for gateways the user has paired and enabled.

#### Scenario: Unenumerated request refused

- **WHEN** a remote workspace requests an action outside the enumeration
- **THEN** the bridge refuses it and no shell behavior occurs

#### Scenario: Disabled gateway cannot invoke

- **WHEN** the user turns off client actions for a gateway and its workspace requests the takeover action
- **THEN** the request is refused and the card does not offer the client path

### Requirement: Takeover through the client

When the client advertises the takeover action and the person chooses it from the takeover card, the flow SHALL be: consent card naming the gateway and the action → the shell launches the gateway-specified URL in a headed local browser → the person completes the sign-in on their own machine → the shell exports the session's full cookie jar through the browser-level CDP cookie API (including HttpOnly cookies) → the jar returns over the authenticated channel → the gateway injects it into the held session's profile and the held agent continues authenticated. The gateway-side hold and resolution semantics SHALL be unchanged; only the resolution site differs.

#### Scenario: Login happens on the client

- **WHEN** the person approves "Use this computer" and completes an SSO login in the local window
- **THEN** the gateway's profile jar contains the login (HttpOnly cookies included) and the held agent resumes authenticated without any server-side headed window

#### Scenario: Consent precedes every launch

- **WHEN** a takeover action is about to launch a local browser
- **THEN** a consent card naming the gateway and the action was shown and accepted first

### Requirement: Secret hygiene

Harvested cookies SHALL be registered for log redaction at the boundary, SHALL travel only on the authenticated gateway channel, and SHALL never appear in logs, diagnostics, or analytics at either end. The client browser window SHALL be closable by the person at any time; closing before completion cancels the flow and sends nothing.

#### Scenario: Cookies never leak to logs

- **WHEN** a cookie harvest completes and any log or diagnostic is written at either end
- **THEN** no cookie value, name-to-value mapping, or harvest payload appears in it

#### Scenario: Abandoned harvest sends nothing

- **WHEN** the person closes the local browser window before completing the login
- **THEN** the flow cancels, nothing is exported or sent, and the takeover returns to its normal unresolved state

### Requirement: Capability advertisement

A gateway workspace SHALL see the client takeover path only while a capable client is connected and enabled for that gateway; the capability SHALL disappear when the client disconnects or the gateway's client-action switch is turned off, and the takeover card SHALL stop offering the path immediately.

#### Scenario: Disconnect removes the path

- **WHEN** the capable client disconnects while a takeover card is open
- **THEN** the client path disappears from the card and only the host's own resolution remains
