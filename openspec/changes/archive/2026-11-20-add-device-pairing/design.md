# Design: add-device-pairing

## Context

The single bearer token (`internal/cli/server_gate.go`, constant-time compare) is the only auth on the public surface today. The user's expected flow — server runs, client installed, enter domain, securely connected — requires a first-contact secret that is *not* a permanent shared token. OpenBot's precedent (Mobile Connect codes: one-time, TTL, host-bound; device sessions listed and revoked server-side; SHA-256 key pinning at redemption) validates the model without needing any cloud component: everything here is local to the gateway's SQLite.

## Decisions

### D1 — Pairing code is a server-local claim

The code plays the role OpenBot's claim service plays, minus the cloud: single-use, 15-minute TTL, stored hash-only (the claim's rules adopted verbatim). Minted at first boot into the journal; `buddies pair` re-mints for additional devices. There is deliberately no route that lists or returns codes — plaintext exists only in the journal at mint time and in the operator's terminal.

### D2 — Device keys, not client-generated tokens

The client generates an ed25519 keypair (WebCrypto in browsers, the same curve natively) and enrolls the public key. Authentication is challenge-response: the server issues a nonce, the device signs it, the server mints a short-lived session token. Rationale over a paired static token per device: no long-lived secret in client storage at all, revocation is a row deletion, and the private key never leaves the device.

### D3 — Sessions bridge the existing auth paths

Session tokens are opaque random values stored server-side with expiry, accepted wherever the bearer token is accepted today (binding calls and both WebSocket endpoints). This reuses BearerGate's placement unchanged — one middleware continues to front everything; the gate learns a second credential type rather than growing a parallel path. WebSocket auth keeps the query-parameter fallback (browsers cannot set WS headers), with the token stripped downstream as today.

### D4 — Fingerprint pinning at enrollment

The enrollment response carries the server identity fingerprint; the client pins it and refuses to authenticate against a mismatch until the user re-pairs. This is OpenBot's host-binding rule (codes verify against the pinned host) applied locally. It prevents a DNS hijack from silently harvesting a device credential.

### D5 — Static token demoted, not removed

`BUDDIES_TOKEN` stays exactly as it works today (scripting, curl, non-browser API use) — removing it would break the operator workflows the deploy recipe already documents. The change is that clients no longer need it: pairing is the client-facing auth.

### D6 — Enrollment UX is per-device, once

The client stores `{domain, device private key, pinned fingerprint}`. Lost device = revoke from the Devices pane; remaining devices untouched. Re-pairing after a revoke or fingerprint mismatch is the same one-code flow. Phone/browser enrollment uses the identical WebCrypto path — one auth model for every client shape.

## Risks / Trade-offs

- **Code exposure in the terminal**: the operator reads the code from the journal/CLI output; it is single-use and short-lived so exposure is a 15-minute enrollment window, not a standing credential.
- **Session storage growth**: server-side session rows need cleanup — expiry sweep piggybacks on existing periodic work; revoked-device sessions terminate immediately.
- **WebCrypto availability**: every target (Wails webview, mobile browsers, desktop browsers) ships WebCrypto with ed25519 or falls back to ECDSA P-256; the client picks the curve the server accepts (advertised at enrollment) so no shape is locked out.
