# Spec Delta

## Purpose

Extend the User takeover requirement with the streamed alternative for display-less hosts, selected by host capability rather than failing or silently doing nothing.

## MODIFIED Requirements

### Requirement: User takeover

The system server SHALL expose `request_takeover` (reason `sign-in-blocked`) which parks the calling turn on an attention card with Approve and Cancel. The host SHALL resolve the approval path by its own capabilities: on hosts with a usable display, approving SHALL relaunch the profile's browser headed and focused, invalidate references and snapshots, and hold the session as today; on display-less hosts advertising `takeover-remote`, approving SHALL stream the held session to the approving client's takeover card and dispatch the person's input to it remotely. On either path the held state is identical: every tool on the session SHALL return a fixed refusal until the user presses Done (resolving the request `completed` with "take a fresh snapshot") or Cancel (`cancelled`). The held state SHALL end only at resolution or tab close, with no timeout. A takeover card SHALL be shown only after the handover has taken effect. A host with neither capability SHALL leave the takeover request tool unregistered (two-gate rule).

#### Scenario: Agent blocked while the user signs in

- **WHEN** the user approves a takeover and signs in by hand (in the headed window, or through the streamed card on a display-less host)
- **THEN** every agent tool on that session returns the fixed refusal until Done is pressed

#### Scenario: Resolution hands the page back

- **WHEN** the user presses Done after signing in
- **THEN** the held state ends, the parked tool returns `{"status":"completed","next":"take a fresh snapshot"}`, and the agent re-inspects the page before acting

#### Scenario: Streamed path on a display-less host

- **WHEN** an agent on a server advertising `takeover-remote` parks a takeover and the person approves
- **THEN** the takeover card renders the held session live and the person completes the sign-in remotely while the session stays held

#### Scenario: Headed path on a display host

- **WHEN** an agent on a desktop gateway parks a takeover and the person approves
- **THEN** the headed relaunch opens on the host's screen exactly as before, with no stream
