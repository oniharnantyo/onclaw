# Design: add-sandbox-seam

## Context

Verified seams: `internal/computeruse` has one `Manager` wrapping one `cua-driver serve` daemon (single socket path, `SocketFileName = "cua-driver.sock"`) and one process-wide dispatch mutex (`dispatch.go` — plain mutex-guarded flag, TryAcquire refusal-side); toolset registration is decided per build tag in `internal/cli` wiring. The architecture exploration (OpenBot's agent-display pattern: `OPENBOT_AGENT_DISPLAY` exported to the driver, Sunshine, and every agent process) validated that the same driver works against a virtual display on Linux with no permission gating. This change makes that pattern a first-class seam rather than a server special-case.

## Decisions

### D1 — The seam is resolution, not execution

`Sandbox` is a small interface: resolve (per agent) → {display, driver endpoint, lease}. It does NOT abstract the driver protocol or the tools — `internal/computeruse` keeps owning those; what changes is that its `Manager` becomes per-instance (constructed with a socket path and display env) instead of a process singleton. Rationale: tool semantics are stable; only *where they execute* varies. A wider abstraction (exec/filesystem too — the full Tier B sandbox) is deliberately not built here; machines plug into the same resolution later without breaking this shape.

### D2 — Two implementations, host stays default

`HostSandbox` (shared display + singleton driver + global lease) is the default everywhere it works today — desktop macOS gateways keep byte-identical semantics, including busy refusals across agents. `DisplaySandbox` (per-agent Xvfb + per-agent daemon + per-agent lease) activates on hosts that can create virtual displays and advertise `sandbox-displays`. Selection: the host's default implementation is chosen at boot; an agent setting may pin an implementation; unknown names fall back to the default.

### D3 — Per-agent Xvfb, lazy

Displays start on first screen-bound use, not at agent creation — an idle agent costs nothing beyond registry rows. Teardown on agent deletion and host shutdown; a bounded default size (1280×800, matching the exploration's OpenBot default). Xvfb child ownership follows the repo's existing child-hygiene patterns (process groups, parent-liveness watchdog — `browseruse` launch.go precedent) plus the OOM-score inversion from OpenBot's unit (children die before the host).

### D4 — Manager becomes a constructor, not a singleton

`computeruse.NewManager` gains (socketPath, displayEnv) parameters; `internal/cli` wiring constructs one per sandbox instance. The existing `SocketFileName` moves to per-instance paths in each agent's runtime directory (the daemon already binds exclusively — "the driver binds exclusively" per driver.go — so per-agent sockets are a path change, not a protocol change). The `capability` negotiation with the daemon is unchanged; tool schemas are unchanged.

### D5 — Capability strings from resolution, not the build tag

`internal/capabilities` gains a display-capability input: `computer-use` is advertised when any implementation can back *some* resolution; `sandbox-displays` when the display implementation is available. The wave-1 two-gate rule then holds automatically: toolset registration consults resolution (agent gate), the frontend consults capability strings (client gate — e.g. the Computer Use settings pane renders per what the host advertises).

### D6 — Targeting degrades honestly on display sandboxes

macOS targeting (window list, bundle/app targeting, capture-id coordinates from Electron captures) is desktop-host territory; display sandboxes on Linux offer screen-level observe/act (full-screen observe with coordinate addressing). The toolset registered for a display-sandbox agent is the screen-level surface; window-level tools are not registered there rather than registered-and-failing. This is the two-gate rule applied inside the toolset: the model sees exactly what its sandbox can do.

## Risks / Trade-offs

- **Xvfb sprawl**: many agents × ~30–60 MB/display is fine on servers but the registry needs an idle-reaper if agents proliferate (deferred: displays are lazy and torn down on delete; an idle timeout is a follow-up if usage shows a need).
- **Driver daemon per agent**: N daemons cost memory; acceptable at personal-gateway scale (a handful of agents), and the seam keeps the shared-host implementation available as the cheap default.
- **macOS virtual displays deliberately out of scope**: no Hypervisor/display-injection story on the desktop gateway; HostSandbox remains its answer.
