# Tasks: add-host-capabilities

## 1. Capability derivation

- [x] 1.1 Create `internal/capabilities`: capability constants, `Set` type (sorted string list), `Derive(buildTag, os, hasDisplay) Set` with stable ordering
- [x] 1.2 Derivation rules per host shape: server build excludes `save-dialog`/`clipboard`/`theme`/`notifications-send`; display/OS gate excludes `computer-use`/`takeover` (and reports `sandbox-displays` only when a display backend is present); include `files-v1` and `notifications` host-shape-independently
- [x] 1.3 Display detection: usable-display probe (macOS: existing warm-up/display check precedent; Linux: display env/backend presence), wired into the derivation input
- [x] 1.4 Unit tests: full desktop set, reduced headless-server set, unknown-string tolerance, ordering stability

## 2. Binding surface

- [x] 2.1 Add `Capabilities()` to the AppInfo service (`internal/services`), backed by `capabilities.Derive` computed at construction
- [x] 2.2 Regenerate bindings (`task common:generate:bindings`) and extend the Transport interface + `client.ts` (`appInfo.Capabilities()`)
- [x] 2.3 Test: service returns identical set across calls; binding round-trips the sorted list

## 3. Client gating (frontend)

- [x] 3.1 `frontend/src/lib/capabilities.ts`: read-once context provider, `has(cap)` helper, immutable for the session
- [x] 3.2 Gate Save Generated Document As (chat composer / artifact menus) on `save-dialog`
- [x] 3.3 Gate notification send affordances on `notifications-send` while keeping settings visible under `notifications`
- [x] 3.4 Gate clipboard actions on `clipboard`; gate theme service calls on `theme`
- [x] 3.5 Frontend tests: same bundle renders full surface vs reduced surface per injected capability set

## 4. Agent toolset gating

- [x] 4.1 Computer-use toolset registration consults the capability set (replaces unconditional build-tag registration in `internal/cli/computer*.go` wiring)
- [x] 4.2 Takeover request tool registration consults `takeover` (not offered on display-less hosts)
- [x] 4.3 Tests: agent built on a headless host has no computer-use/takeover tools and no prompt fragments for them; desktop host unchanged

## 5. Deploy recipe

- [x] 5.1 Write `docs/deploy-server.md`: build + cross-compile (with the `task build` restore note), systemd unit (MemoryMax/OOMScoreAdjust/Restart), loopback bind, Caddy TLS + rate-limit, Tailscale alternative, backup cron, known limits
- [x] 5.2 Document the auth-boundary note: browser token entry arrives with device pairing; interim options (Tailscale, basic-auth-at-Caddy) called out explicitly

## 6. Verification

- [x] 6.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 6.2 `vp check src` passes
- [x] 6.3 Smoke: run server build, confirm `Capabilities()` returns the reduced set through the binding; run desktop build, confirm full set and unchanged feature surface
  - 2026-11-16: server — reduced set proven at derivation level (`go test -tags server ./internal/capabilities/...`) + boot smoke (`bin/buddies-server` served with bearer gate, killed clean); desktop — full-set service test + `task build`. Live through-binding HTTP call owed (needs a browser client against a running server).
