# Tasks: add-client-takeover

## 1. Bridge surface (shell)

- [x] 1.1 Enumerated bridge in the shell native side: action registry (v1: `takeover-client`), pairing-scoped callers only, per-gateway switch (default off) with immediate refusal on off
- [x] 1.2 Consent presentation: shell-level card naming gateway + action, per-action acceptance, in-flight refusal on switch-off
- [x] 1.3 Remote-page binding: narrow, capability-gated surface for paired workspaces; refusal outside enumeration
- [x] 1.4 Bridge tests: enumeration boundary, switch immediacy, consent gating, unpaired caller refusal

## 2. Harvest + inject round-trip

- [x] 2.1 Cookie export via browser-level CDP API from the local headed session (HttpOnly included); redaction registration at the client boundary before transport
- [x] 2.2 Authenticated-channel transport to the gateway; no local retention after send
- [x] 2.3 Gateway injection into the held session's profile jar (inject-before-first-use contract); held agent resumes authenticated
- [x] 2.4 Cancel path: window closed pre-completion → nothing exported, takeover returns unresolved
- [x] 2.5 Tests: cookie parity round-trip (incl. HttpOnly), redaction coverage in logs/diagnostics at both ends, cancel-cleanliness

## 3. Takeover card integration

- [x] 3.1 "Use this computer" path when the connected client advertises `client-takeover`; immediate withdrawal on disconnect/switch-off
- [x] 3.2 Gateway relay of client capability to workspaces; host resolution unchanged as fallback
- [x] 3.3 Frontend tests: path visibility rules, withdrawal races, fallback rendering

## 4. Capability + settings

- [x] 4.1 Client advertisement plumbing (bridge present + switch on → `client-takeover` for that gateway)
- [x] 4.2 Per-gateway client-actions switch in the shell's gateway context UI

## 5. Verification

- [x] 5.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 5.2 `vp check src` passes
- [x] 5.3 Smoke: paired loopback gateway — agent parks takeover on an SSO test page, "Use this computer" → local window → login → gateway agent resumes authenticated; switch off mid-pending → refusal; disconnect → path gone
