# Proposal: add-client-takeover

## Why

When a capable client is attached, takeover should happen where the person is: launch the headed browser on the *client's* machine, let them log in on their own screen — then bring the login back to the gateway's profile jar so the server-side agent continues authenticated. This is the best takeover path whenever a native client is online (no streaming latency, real local browser with the user's extensions and password manager) and it unlocks the broader client-execution family. The desktop app already ships and runs the entire browser-use package locally — the missing piece is a narrow, consent-gated bridge by which a remote gateway's workspace can request local client actions and receive results.

## What Changes

- Desktop shell gains a **client action bridge**: a small, enumerated set of actions a connected gateway's workspace can request from the shell (v1: takeover launch + cookie harvest), surfaced only for paired gateways and only after per-action user consent.
- Takeover flow through the bridge: the gateway parks a takeover as today; the client's takeover card offers "Use this computer" → consent card → the shell launches the gateway-named URL in a headed local browser window (the existing local browseruse launcher) → on completion, the shell exports the browser's full cookie jar via CDP `Storage.getCookies` (browser-level, includes HttpOnly — not page-accessible) → the jar travels the authenticated channel back → the gateway injects into the session's profile (inject-before-first-use is already the jar contract).
- Injection creates a fork of the session state, not a handoff: the gateway's held session continues server-side with the harvested cookies; the client's browser window closes at the person's leisure.
- Consent and safety: per-action consent card naming the gateway and the action; a shell-level master switch (client actions on/off per gateway); cookies from the harvest are registered for redaction and never logged; the bridge enumerates actions — remote pages cannot invoke arbitrary shell behavior.
- Capability advertisement: paired-gateway workspaces see `client-takeover` only when a capable client is connected; the gateway's agent toolset/request path is unchanged (takeover is still parked; only the resolution differs).
- Scope guard: v1 is takeover only. General client-side browsing execution (home-IP agents) and computer-use relays remain out of scope — the trust inversion for unattended input control stays rejected.

## Capabilities

### New Capabilities
- `client-takeover`: the client action bridge, the takeover-through-client flow, consent and redaction rules, and the capability advertisement.

### Modified Capabilities
- `app-shell`: the shell hosts the client action bridge surface (enumerated actions, per-gateway switches, consent presentation).

## Impact

- `internal/desktop` / shell-side bridge handler (enumerate + consent + launch + harvest via the existing local browseruse package), remote-page binding surface for the bridge (narrow, capability-gated).
- `internal/browseruse` (jar export/inject helpers: export from a live headed session, inject into the held session's profile).
- Frontend takeover card: "Use this computer" path when the connected client advertises `client-takeover`.
- Tests: bridge enumeration/consent tests, harvest→inject round-trip (cookie parity incl. HttpOnly), redaction, per-gateway switch, capability advertisement.
- Depends on `add-device-pairing` (paired gateways are the only callers) and the server-switcher shell (the remote workspace context).
