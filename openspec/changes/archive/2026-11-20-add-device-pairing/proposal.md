# Proposal: add-device-pairing

## Why

Remote clients need to connect to a VPS gateway with a domain-only experience after a single enrollment step, and the current single bearer token cannot support per-device revocation: the same long-lived secret sits on every device, and a lost device forces a global rotation. Device pairing replaces the shared-secret model with per-device keypairs enrolled through a one-time code — the user's expected flow is exactly: server runs → client installed → enter domain → securely connected, with the code entered once per device and never again.

## What Changes

- New `devices` store (SQLite migration): per-device public key, name, created/last-seen; pairing codes stored hash-only with single-use consumption and a 15-minute TTL.
- Pairing code lifecycle: minted at first boot (written to the journal) and re-mintable via a `buddies pair` CLI command on the server; never listed through the public surface.
- `POST /v1/pair` on the public surface (behind BearerGate): validates the code one-time, registers the device public key, returns the server identity fingerprint and a device credential.
- Device authentication: challenge-response with the device key mints short-lived session tokens; WebSocket endpoints accept the session token; the static `BUDDIES_TOKEN` remains as an admin/scripting fallback and is no longer the client-facing auth.
- Server settings → Devices pane: list paired devices with last-seen, revoke a device (ends its sessions immediately).
- Client connect flow (frontend): enter domain + one-time code → generate an ed25519 device keypair via WebCrypto → enroll → pin the server identity fingerprint → store `{domain, private key}` per device; subsequent launches connect with domain-only UX.
- All client shapes (desktop webview, browser tab, phone) use the same enrollment and auth model.

## Capabilities

### New Capabilities
- `device-pairing`: one-time pairing codes, per-device key enrollment, challenge-response sessions, per-device revocation, and the retained static-token fallback.

### Modified Capabilities
- `settings`: adds the Devices pane (list, last-seen, revoke) to the settings surface.

## Impact

- `internal/store/sqlite` (migration + devices/pairing-codes store + tests), `internal/cli` (pair/session routes on the public surface, `buddies pair` command, journal mint at first boot), `internal/services` (devices management binding for the settings pane).
- `frontend/src/lib` (device keypair storage, challenge signing, session attach), `frontend/src/features/servers` (connect form; lands fully with the server-switcher change but the enrollment pieces belong here).
- Generated bindings regenerate.
- Tests: store tests (code hash-only/single-use/TTL), route tests (enroll, challenge, revoke kills sessions), frontend enrollment tests.
