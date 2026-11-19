# device-pairing Specification

## Purpose

Let a client enroll with a gateway through a one-time pairing code and then authenticate with its own revocable device key — domain-only UX after enrollment, per-device revocation on the server, and no long-lived shared secret on any client.

## Requirements

### Requirement: Pairing code lifecycle

The server SHALL mint a pairing code at first boot and SHALL provide a `buddies pair` CLI command that mints a fresh code on demand. A pairing code SHALL be single-use, SHALL expire after 15 minutes, and SHALL be stored hash-only — the plaintext code is never persisted, never returned by any route, and never logged. Codes are consumed by enrollment only.

#### Scenario: First boot mints a code

- **WHEN** the server starts with no devices enrolled and no unconsumed code
- **THEN** a code is minted and its plaintext is written to the service journal, while only its hash is stored

#### Scenario: Code is single-use

- **WHEN** two enrollments present the same code
- **THEN** the first succeeds and the second is rejected with the same response as an unknown code

#### Scenario: Expired code is inert

- **WHEN** an enrollment presents a code older than its TTL
- **THEN** the enrollment is rejected and the stored record is treated as absent

### Requirement: Device enrollment route

The public surface SHALL expose a pairing route that accepts the pairing code, a device name, and the client's public key over a TLS-terminated connection. The route SHALL consume the code, register the device public key and name, and return the server identity fingerprint plus a credential for the newly enrolled device. A failed enrollment SHALL NOT create or modify any device record.

#### Scenario: Successful enrollment

- **WHEN** a client presents a valid unconsumed code with a fresh public key and name
- **THEN** the device is registered, the code is consumed, and the response carries the server identity fingerprint and a working device credential

#### Scenario: Wrong code changes nothing

- **WHEN** the route receives an unknown, expired, or already-consumed code
- **THEN** no device record is created and the response does not distinguish which of the three failures occurred

### Requirement: Device authentication

After enrollment, the client SHALL authenticate by answering a server challenge with its device key, in exchange for a short-lived session token used on subsequent calls, including the WebSocket endpoints. Session tokens SHALL expire and be re-mintable by an authenticated device without re-pairing. A revoked device SHALL fail challenge-response immediately.

#### Scenario: Session mint and use

- **WHEN** an enrolled device answers the challenge correctly
- **THEN** it receives a session token that authorizes binding calls and event WebSocket connections until it expires

#### Scenario: Revoked device loses access at once

- **WHEN** a device is revoked and then attempts a challenge-response
- **THEN** the challenge fails and its existing sessions are already terminated

### Requirement: Server identity pinning

The enrollment response SHALL carry the server identity fingerprint, and the client SHALL store it alongside the device credential. Subsequent connections SHALL verify the server fingerprint and SHALL refuse to authenticate against a server presenting a different identity until the user explicitly re-pairs.

#### Scenario: Fingerprint mismatch refused

- **WHEN** a stored enrollment connects to a domain whose server identity fingerprint differs from the pinned one
- **THEN** the client refuses to authenticate and surfaces the mismatch to the user before sending any device credential

### Requirement: Per-device revocation

Server settings SHALL list paired devices with their names and last-seen times, and SHALL allow revoking a device. Revocation SHALL delete the device record and terminate all of its active sessions; other devices are unaffected.

#### Scenario: Revoke one device

- **WHEN** the owner revokes a device in Server settings → Devices
- **THEN** that device's record is removed, its sessions terminate, and every other device keeps working without re-pairing

### Requirement: Static token fallback retained

The optional static bearer token (existing `Optional server bearer token` behavior) SHALL continue to gate non-browser and scripting access, but SHALL no longer be the client-facing auth: paired devices authenticate with device credentials, and the token's role is an administrator/scripting fallback.

#### Scenario: Scripting client uses the static token

- **WHEN** a script presents the static bearer token to the public surface
- **THEN** the request is authorized as before, independently of any enrolled device
