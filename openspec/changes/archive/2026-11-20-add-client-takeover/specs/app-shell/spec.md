# Spec Delta

## Purpose

Place the client action bridge in the shell: the enumerated action set, per-gateway switches, and consent presentation live in the shell, not in any workspace page.

## ADDED Requirements

### Requirement: Client actions switch in the shell

The shell SHALL provide, per paired gateway, a client-actions switch (default off) controlling whether that gateway's workspace may invoke enumerated client actions. The switch SHALL be presented in the shell's server/gateway context and SHALL apply immediately: turning it off refuses in-flight and subsequent requests. Consent cards for client actions SHALL be presented by the shell above any workspace content, naming the gateway and the specific action, and SHALL require explicit acceptance per action.

#### Scenario: Switch applies immediately

- **WHEN** the user turns off client actions for a gateway while that gateway holds a takeover awaiting client resolution
- **THEN** the pending client path is refused at once and the takeover card stops offering it

#### Scenario: Consent names both parties

- **WHEN** a client action consent card is shown
- **THEN** it names the gateway making the request and the exact action, and requires explicit acceptance before any local effect
