# Tasks: add-server-switcher

Task wording aligned with design D7 (registry in Go, pairing in-page on the remote origin, Go
reachability probe, native Servers menu).

## 1. Picker foundation

- [x] 1.1 Go registry: `internal/services/servers.go` — bound `Servers` service over the app layout's
  `gateways.json` (0600): list/add/remove, `Local` synthesized first and never stored, URL
  normalization to origin, navigator seam (`Open` navigates via the injected `SetURL`; fails in
  server mode), pending-connect slot, change Subscribe; `ServiceSet` + Assemble wiring; bindings regen
- [x] 1.2 Picker UI in the shell chrome (Local first, remote entries, add/remove affordances),
  desktop-gated (`isDesktopApp`), both themes
- [x] 1.3 Navigation contract: selecting a remote calls `Open` (webview `SetURL` to its origin);
  selecting Local navigates home (`/`); local services untouched (gateway state asserted in tests)
- [x] 1.4 Tests: Go registry CRUD + Local invariants + probe; frontend registry render, Local
  not-removable, navigation contract

## 2. Connect flow

- [x] 2.1 Desktop connect form: name + domain fields, busy/failure states, no credential in any link
  or log; the one-time pairing code is entered in-page on the remote origin's own ConnectGate
- [x] 2.2 Enrollment integration: Go probe (`POST /v1/challenge`, well-formed random key — any HTTP
  answer proves the pairing surface, transport failure is unreachable) runs pre-save; on success the
  entry is saved and the webview navigates; pairing completes on the remote's ConnectGate with
  fingerprint pinning per origin
- [x] 2.3 Capability readout: after in-page pairing succeeds, the shared ConnectGate reads remote
  `HostCapabilities` and renders the set before continuing; a failed read renders "unknown" and does
  not block; unreachable domains are refused pre-save (entry not saved)
- [x] 2.4 Tests: probe alive/unreachable (httptest), form refusal path, capability display paths

## 3. Deep link intake

- [x] 3.1 `buddies://connect` handling: `CFBundleURLTypes` registration (darwin; Windows/Linux scheme
  artifacts), `OnSecondInstanceLaunch` arg scan (Wails 3.1.0 delivers the URL in
  `SecondInstanceData.Args`), parser reads only `{url, name}` and drops every other param, pending
  slot + window reveal + navigate-home-first + event
- [x] 3.2 Test: parser happy/malformed/secret-param-dropped paths; frontend prefill renders the form
  prefilled with `{url, name}` and no code field exists to prefill

## 4. Invariants

- [x] 4.1 Tray/gateway lifetime: registry/navigation code never touches gateway lifecycle (unit-level
  assertion via gateway state); live check rides 5.3
- [x] 4.2 Capability-gated remote rendering: the remote's own bundle gates on its host's set —
  covered by the ConnectGate readout (2.3) and existing capabilities tests; picker renders entries
  without asserting local caps

## 5. Verification

- [x] 5.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 5.2 `vp check src` passes
- [ ] 5.3 Smoke: desktop app with a loopback server as a fake "remote" — add via connect form, pair
  in-page, switch to it, switch back to Local via the menu, close window, confirm local triggers
  still fire

Implementation note (2026-11-16, $team run): `ServersService` is bound in BOTH tag sets (server_host.go host-parity, Devices precedent) — the shared frontend statically imports the generated binding surface, which the generator emits per tag set; binding-only is inert (no navigator in server mode, picker desktop-gated). `main_server.go` mirrors the desktop `RegisterEvent` for ConnectLinkEvent. 5.3 live smoke remains owed (desktop app + loopback fake remote).
