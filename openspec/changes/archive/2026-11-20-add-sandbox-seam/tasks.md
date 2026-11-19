# Tasks: add-sandbox-seam

## 1. Seam package

- [x] 1.1 `internal/sandbox`: `Sandbox` interface (resolution: display, driver endpoint, lease handle), per-agent registry keyed by agent id, stable-resolution rule
- [x] 1.2 `HostSandbox`: wraps the existing singleton Manager + global lease, byte-identical semantics (busy refusal within, shared display)
- [x] 1.3 Resolution selection: host default implementation at boot, per-agent pin setting, unknown-name fallback
- [x] 1.4 Unit tests: registry stability, default selection, fallback

## 2. Display implementation

- [x] 2.1 Xvfb lifecycle: lazy per-agent display start (default 1280x800), teardown on agent delete + host shutdown, process-group + parent-liveness watchdog, OOM-score inversion
- [x] 2.2 Per-agent driver daemon: `NewManager(socketPath, displayEnv)` constructor; per-agent socket in the agent's runtime dir; per-agent dispatch lease instance
- [x] 2.3 `DISPLAY` propagation into agent process environments (screen-bound tools and agent-launched programs)
- [x] 2.4 Availability probe: virtual-display capability detection feeding `sandbox-displays` derivation
- [x] 2.5 Tests: lazy start, teardown on delete/shutdown, per-agent lease isolation (two agents never contend), child-crash restart on next use

## 3. Computer-use integration

- [x] 3.1 Toolset registration consults resolution (screen-level surface on display sandboxes; window-level tools only on host sandboxes that support them); no prompt trace when absent
- [x] 3.2 Per-instance dispatch lease in `internal/computeruse` (lease moves from package-global to Manager instance)
- [x] 3.3 Tests: same-instance contention refuses busy; cross-instance never; headless host registers nothing

## 4. Capabilities + wiring

- [x] 4.1 `internal/capabilities` derivation gains display-capability input (`computer-use`, `sandbox-displays`)
- [x] 4.2 Server entrypoint owns Xvfb/daemon child lifecycle; desktop entrypoint keeps HostSandbox default
- [x] 4.3 Computer Use settings pane renders per advertised capabilities (client gate check)

## 5. Verification

- [x] 5.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 5.2 `vp check src` passes
- [ ] 5.3 Smoke: Linux server build with Xvfb — two agents act concurrently on separate displays with zero busy refusals; desktop macOS build unchanged (shared lease busy refusal preserved)
