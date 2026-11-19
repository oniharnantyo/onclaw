# Proposal: add-machine-sandbox

## Why

The sandbox seam (Tier A) gives agents private displays on the shared host, but shares the OS, filesystem, and network — right for trusted agents, not for containment or for agents that need their own environment. Smolmachines (smolvm) provides branchable microVMs as an embeddable Go library: browser inside over CDP, a real virtual display served as VNC-over-WebSocket, guest networking off by default — "each agent gets a computer" (the Grok Bot property) while every machine still runs *on* the computer that runs buddies. This change adds the third sandbox implementation, spike-gated: the spike (KVM availability, WS framing compatibility, RAM budget) runs first and its findings gate the implementation tasks.

## What Changes

- Spike (first task, findings recorded in the change before implementation proceeds): `/dev/kvm` presence on target VPS, smolvm display WS framing vs noVNC compatibility, guest boot + chromedp attach through an authenticated proxy, RAM measurement, warm-branch behavior.
- `MachineSandbox` implementing the sandbox seam via the smolvm Go SDK (`target: "local"` only — machines run on the gateway host; the hosted cloud target is out of scope): per-agent machine from an image, workspace directory bind-mounted read-only-or-rw per policy, guest networking off unless the agent's egress policy enables it.
- Agent screen-bound tools resolve through the machine: browser-use sessions run against the guest Chromium's CDP endpoint (loopback between host process and machine), computer-use runs a driver inside the guest against the machine's own display.
- Machine display panel: a new RightBar panel kind rendering the machine's display via noVNC behind the gateway's authenticated proxy route (view-only by default; interactive takeover gated by the existing approval flow). The display proxy route rides BearerGate like every public path.
- Capability strings: `machine-sandbox` (machines available), display advertisement unchanged (`sandbox-displays` covers machine displays for computer-use availability).
- Machine lifecycle: created on first use, persisted across host restarts (logins persist in machine disk), idle stop after a bounded period with restart-on-demand, per-machine memory cap.

## Capabilities

### New Capabilities
- `machine-sandbox`: the machine-backed sandbox implementation, its isolation properties, lifecycle, proxy-gated display panel, and capability advertisement.

### Modified Capabilities
- *(none — sandbox resolution semantics are defined by `add-sandbox-seam`; this is a new implementation behind the same seam)*

## Impact

- `internal/sandbox` (new `machine.go` implementation), `internal/httpapi` (display proxy route registry: agent → machine → port, behind the gate), `frontend/src/features/panel` (machine-screen panel kind + noVNC client), `internal/agents` (egress policy wiring for guest networking).
- New dependency: smolvm Go SDK (Apache-2.0); runtime downloaded on first use (offline refusal flag honored).
- Deployment prerequisite documented: `/dev/kvm` on the gateway host (KVM-virt VPSes; not LXC/OpenVZ).
- Tests: resolution-to-machine tests, CDP-over-loopback tests, proxy route auth tests, panel tests (view-only/interactive gating).
- Depends on `add-sandbox-seam` (the seam) and rides wave-1 capabilities.
