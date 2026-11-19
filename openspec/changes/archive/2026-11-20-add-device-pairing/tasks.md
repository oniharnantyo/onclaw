# Tasks: add-device-pairing

## 1. Store

- [x] 1.1 Migration: `devices` table (id, name, public key, created, last-seen) and `pairing_codes` table (hash, created, expires, consumed) with pinned schema-version test updates
- [x] 1.2 Store operations: register device, list devices, touch last-seen, revoke device (delete + kill sessions), consume code (single-use compare, TTL check, hash-only)
- [x] 1.3 Store tests: code single-use/expiry/hash-only invariants, revoke isolation, schema version pins

## 2. Pairing + auth routes

- [x] 2.1 Pairing code minting: first-boot mint to journal; `buddies pair` CLI command (server build) printing a fresh code
- [x] 2.2 `POST /v1/pair` route on the public surface behind BearerGate: validate code (constant-time hash compare), register device, return server identity fingerprint + device credential; identical failure response for unknown/expired/consumed
- [x] 2.3 Challenge-response: nonce issue + signature verify (ed25519/ECDSA P-256), session token mint/expiry/re-mint
- [x] 2.4 BearerGate learns the session credential type (header + WS query fallback, stripped downstream); static token path unchanged
- [x] 2.5 Route tests: enroll happy path, three failure indistinguishability, challenge happy/wrong-signature, revoked device immediate failure, WS auth via query param

## 3. Devices management

- [x] 3.1 Devices service binding (list with name/created/last-seen, revoke) + bindings regeneration
- [x] 3.2 Devices pane in settings (list, revoke action, no secret material rendered), both themes
- [x] 3.3 Frontend tests for the pane (render, revoke, empty state)

## 4. Client enrollment

- [x] 4.1 Device keypair generation (WebCrypto; ed25519 with P-256 fallback per server advertisement), secure storage of `{domain, private key, pinned fingerprint}` per device
- [x] 4.2 Connect flow: domain + code form → enroll → pin fingerprint → credential stored; fingerprint-mismatch refusal surface
- [x] 4.3 Session attach: challenge-response at connect, session token used on transport calls and WS; re-mint on expiry without re-pairing
- [x] 4.4 Frontend tests: enrollment happy path, mismatch refusal, session re-mint

## 5. Verification

- [x] 5.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 5.2 `vp check src` passes
- [x] 5.3 Smoke: deploy recipe on a local loopback server — mint code, enroll a browser client, revoke from the pane, confirm immediate lockout and that other clients are unaffected
