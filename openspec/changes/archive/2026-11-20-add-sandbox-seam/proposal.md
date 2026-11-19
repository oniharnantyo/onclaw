# Proposal: add-sandbox-seam

## Why

Today one OS, one display, and one cua-driver daemon are shared by every agent: group agents serialize on the single-dispatch mutex and answer with busy refusals, and computer use is unavailable on any host without a real display (a Linux VPS gateway cannot serve it at all). The fix is structural: a sandbox seam that decides *where* an agent's screen-bound execution happens, with a display-backed implementation that gives each agent its own virtual display and driver daemon — per-agent computers on the shared host (Tier A from the architecture exploration), and the seam that later implementations (machines) plug into without another refactor.

## What Changes

- New `internal/sandbox` package: a `Sandbox` interface resolving an agent's screen-bound execution targets (display, CUA driver endpoint, browser execution host) with a per-agent instance keyed by agent id.
- `HostSandbox` — today's behavior, unchanged semantics: the shared host display and the existing single driver daemon behind its dispatch lease (used by desktop macOS gateways).
- `DisplaySandbox` — per-agent Xvfb display plus a per-agent driver daemon: own socket in the agent's runtime dir, own dispatch lease, per-agent `DISPLAY` exported to agent processes. Selected automatically on hosts that advertise `sandbox-displays` (Linux server with Xvfb available); agents opt out per agent setting.
- Computer-use toolset registration consults the sandbox resolution instead of the build tag: the `computer-use` capability is advertised by hosts with *any* available sandbox that can back it.
- The single-dispatcher arbitration requirement is reworded per-sandbox: each sandbox instance owns its lease; contention within an instance answers busy, across instances never happens.
- Capability derivation gains `sandbox-displays` (wave-1 `add-host-capabilities` reads it).

## Capabilities

### New Capabilities
- `sandbox`: the seam — per-agent sandbox resolution, the host and display implementations, lifecycle, and capability advertisement.

### Modified Capabilities
- `computer-use`: toolset availability is decided by sandbox resolution rather than desktop build; arbitration becomes per-sandbox-instance; targeting on display sandboxes is screen-level.
- `app-shell`: server host may start virtual displays when the sandbox implementation requires them (process ownership and shutdown).

## Impact

- `internal/sandbox` (new), `internal/computeruse` (Manager becomes per-instance, registration site consults resolution), `internal/agents` (sandbox handle passed to tool assembly), `internal/cli` (server entrypoint owns Xvfb lifecycle), `internal/capabilities` (derivation input).
- Tests: resolution unit tests, per-agent lease tests (two agents no longer serialize), Xvfb lifecycle tests, registration-gate tests.
- Depends on `add-host-capabilities` (capability strings) landing first.
