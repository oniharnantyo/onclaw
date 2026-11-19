# Design: add-machine-sandbox

## Context

The smolmachines evaluation (2026-11-15, recorded in the exploration memory): Apache-2.0 Rust runtime (~7.1k stars, 2.3k commits), libkrun VMM (KVM on Linux — hard requirement; Hypervisor.framework on Apple Silicon), Go SDK running the engine in-process (`Machine.create()`, no daemon, ~50 MB runtime downloaded on first use), machines from container images, browser in-guest over CDP on host loopback, `SMOLVM_DISPLAY` serving the display as VNC/RFB 3.8 or WebSocket on ONE port with NO built-in authentication, guest networking off by default, branchable warm machines, no production-readiness claim. The user's invariant ("agents run on the computer that runs buddies") holds because machines use the local target only; the cloud target is out of scope by design.

## Decisions

### D1 — Spike first, honestly stoppable

Task 1 is the spike on a real gateway-class host, and the change explicitly stops if it fails: no `/dev/kvm` on the target VPS class, or display framing unusable from a standard RFB client. This is the only wave-2 change whose feasibility is externally gated, and pretending otherwise would be the costlier path. Findings land in the change record before implementation tasks proceed.

### D2 — Machines resolve through the seam, tools stay semantic

`MachineSandbox` implements the same resolution interface as `HostSandbox`/`DisplaySandbox`: the seam decides *where*, never *what*. Browser tools keep their semantics — the chromedp engine simply attaches to the guest's CDP endpoint on host loopback instead of a host-side Chromium. The per-profile model carries over: each machine-backed agent keeps its own profile state inside its machine's disk, so takeover-free logins persist without the profile-ship path.

### D3 — The display's lack of auth is treated as a hard rule

The display port has no authentication; it never faces the network except through buddies' BearerGate. The proxy registry (agent → machine → port) lives in `internal/httpapi` next to the file routes, and the route forwards only after the gate. Same discipline as OpenBot's viewer-proxy: session-scoped paths, fixed 404s for everything else, no direct port exposure even on loopback-binding mistakes.

### D4 — noVNC in a panel, view-only default

`@novnc/novnc` (MPL-2.0) renders the stream inside a RightBar panel (the panel-host kind registry from add-panel-host). View-only default; interactive input after the standard approval flow — takeover semantics reuse, not reinvention. Secrets do NOT flow through VNC: the existing attention-card secret delivery (`__deliver_secret`) remains the path for credentials, which is stronger than any VNC paste bridge.

### D5 — Lifecycle mirrors the sandbox children contract

Machines stop after a bounded idle period (default minutes, matching the exploration's OpenBot 15-minute precedent), restart on demand, and carry a per-machine memory cap. Creation bounds: a small running-machine limit and host memory check. Guest networking follows the agent's egress policy — off by default, enabled per agent, never host-wide.

### D6 — Desktop gateways may use machines too, but do not have to

Hypervisor.framework is supported, so a Mac gateway could run machines — but the desktop keeps HostSandbox default (real-display computer use is its strength). The implementation is available where the capability is advertised; nothing desktop-side changes by default.

## Risks / Trade-offs

- **Trust-core dependency**: smolvm becomes the isolation layer itself. Mitigations: microVM is the strongest tier in the plan, the SDK is in-process (no daemon trust boundary), the spike gates adoption on measured reality, and the seam keeps host/display implementations as the default so machines are opt-in per agent.
- **RAM budget**: ~1–2 GB per running machine vs ~50 MB per Xvfb display — machines are the premium tier; the running-machine bound and idle-stop keep a small VPS viable.
- **Immutability of images**: machine images pin tool versions; the change pins one image name per release and documents the upgrade path (stop machine → recreate from new image; disk state persists across image swaps only if the image family supports it — spike item).
- **Framing mismatch**: if smolvm's WS carries a custom framing rather than raw RFB, a thin shim in the proxy layer is the fallback (spike decides; the panel API stays noVNC-shaped either way).
