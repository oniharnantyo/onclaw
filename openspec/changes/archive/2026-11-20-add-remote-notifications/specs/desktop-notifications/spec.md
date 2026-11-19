# Spec Delta

## Purpose

Extend the host-parity statement: the desktop native path is unchanged, the server no-op is unchanged, and remote clients now deliver their own notifications — parity across all three shapes.

## MODIFIED Requirements

### Requirement: Host parity for notifications

The desktop host SHALL deliver notifications through the operating system's native notification facility on every shipped platform (macOS, Windows, Linux), grouping notifications per conversation so bursts stack instead of flooding. The server host SHALL run the same services with notifications as a silent no-op: enabling, disabling, and reporting focus MUST work over the server API without error, and no notification surface is rendered. Remote clients (browser tab, phone browser) SHALL deliver their own notifications from the events and settings they already hold, honoring the same categories, suppression, and click-through semantics as the desktop — so a person working from any client shape receives the same signal class, decided at the client for remote shapes and at the host for the desktop shape.

#### Scenario: Server mode accepts settings calls

- **WHEN** the frontend served by the server host reads and saves notification settings and reports focus
- **THEN** the calls succeed and no error reaches the caller, and no desktop notification appears

#### Scenario: Bursts stack

- **WHEN** several turns on the same session complete in quick succession
- **THEN** the notifications group under that conversation rather than appearing as unrelated alerts

#### Scenario: Remote client parity

- **WHEN** the same trigger fires while the user works in a browser tab against the server host and in the desktop app
- **THEN** both shapes surface the signal — natively on the desktop, via browser notification on the remote client — with the same category and suppression rules applied
