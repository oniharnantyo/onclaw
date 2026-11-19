# Spec Delta

## Purpose

Extend the settings surface with the paired-devices management pane so the owner can see and revoke the devices enrolled with this gateway.

## ADDED Requirements

### Requirement: Devices pane

Settings SHALL provide a Devices pane listing every device enrolled with this gateway: its name, enrollment date, and last-seen time. Each row SHALL offer a revoke action. Revoking SHALL remove the device and terminate its sessions without affecting other devices. The pane SHALL NOT display any device private key, session token, or pairing code plaintext.

#### Scenario: Owner reviews and revokes a device

- **WHEN** the owner opens the Devices pane and revokes a device
- **THEN** the row is removed, the device's sessions terminate on its next authenticated action at the latest, and other devices continue working

#### Scenario: No secrets in the pane

- **WHEN** the Devices pane renders
- **THEN** no private key material, session token, or pairing code plaintext appears anywhere in the pane
