# Design: add-client-takeover

## Context

T4 from the exploration: takeover implies human presence by definition, so when a capable client is attached the headed window should open where the person is. The earlier HttpOnly dismissal fell only to page-JS harvesting; CDP's browser-level `Storage.getCookies` exports everything, which is what makes the harvest→inject round-trip real. The desktop app already contains and runs the whole `internal/browseruse` package locally (profiles, launcher, jar inject-before-first-use per design D7) — the bridge composes existing pieces. This change is the narrow v1 of the "client-execution family" (making C4 load-bearing); general client-side browsing and CUA relays stay rejected for the trust reasons recorded in the exploration.

## Decisions

### D1 — Bridge in the shell, enumeration as the boundary

The bridge lives in the shell's native side (where the browseruse package already runs), exposed to paired-gateway workspace pages as a fixed action set. Enumeration is the security model: a remote page can no more invoke arbitrary shell behavior than a web page can invoke arbitrary OS behavior. V1's single action keeps the boundary auditable; the set grows deliberately, never dynamically.

### D2 — Consent is per-action, per-gateway, above the workspace

The consent card is shell chrome, not workspace UI — the workspace cannot fake or suppress it. Naming both parties (which gateway, what action) is what makes "Use this computer" a decision the user actually makes. The per-gateway master switch (default off) is the standing revocation: turning it off must refuse even in-flight requests, because a pending consent is a live offer.

### D3 — Fork, not handoff

The gateway's held session stays the session; the harvest injects into its profile jar and the agent resumes server-side. The client's browser window is disposable. Rationale: handoff (moving the session to the client) would tangle the session lifecycle across machines; a fork's failure mode is simply "login didn't come back" — the takeover remains resolvable by any other path.

### D4 — Cookies at the boundary: redact, channel, discard-in-memory

The harvest payload registers every cookie value for redaction at the client boundary before it moves (the repo's existing redaction registry handles secret values at known boundaries); transport is the authenticated gateway channel only; the shell keeps no copy after send. The gateway injects with the existing jar contract (inject-before-first-use) so the held session picks the login up without page reload ordering hazards.

### D5 — Capability comes from the client, not the gateway

The gateway advertises nothing here — the *client* advertises `client-takeover` on connect (bridge present, switch on). The gateway relays the availability to its workspaces' takeover cards. Disconnect or switch-off withdraws it immediately; the card reverts to host-side resolution (streamed or headed per the host's own capability).

### D6 — What stays out and why (recorded for the record)

Client-side *general* browsing (home-IP agents) trades away always-on execution — parked-when-offline mitigations exist but the default case (scheduled work with no client) breaks; deferred until a real demand names itself. Client-side CUA relay is rejected outright for v1: an internet-exposed gateway gaining input control of the user's machine is the trust inversion OpenBot deliberately refuses, and continuity dies hardest for unattended computer use. If ever revisited: per-session consent, client kill-switch, dual audit — and never unattended triggers.

## Risks / Trade-offs

- **Bridge = attack-surface growth on the client**: mitigated by enumeration, pairing-only callers, default-off switch, per-action consent, and the shell (not the page) holding every execution site.
- **Cookie harvest completeness**: some flows store tokens outside cookies (localStorage sessions); v1 scope is cookies (the dominant SSO case). Known limitation, documented in the card's fine print rather than silently overpromised.
- **Local browser extensions interference**: the person's real browser may have blocking extensions that break a login flow; acceptable — that's the same browser the person would use by hand, and the streamed path remains the fallback.
