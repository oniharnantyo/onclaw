# sandbox Specification

## Purpose

Decouple screen-bound agent execution (computer use, takeover-adjacent display work) from "whatever machine the process runs on": a per-agent sandbox resolution picks the execution environment — the shared host display or a private virtual display — so agents no longer fight over one screen and display-capable servers can serve computer use.

## Requirements

### Requirement: Sandbox resolution

The system SHALL resolve every agent to a sandbox instance that owns the agent's screen-bound execution targets: its display, its computer-use driver endpoint, and its dispatch lease. Resolution SHALL be stable for the agent's process lifetime, keyed by agent id, and SHALL prefer the agent's configured choice (default: the host's default implementation) among the implementations the host supports.

#### Scenario: Two agents resolve to independent sandboxes

- **WHEN** two agents run concurrently on a host whose default implementation provides per-agent displays
- **THEN** each holds its own sandbox instance with its own driver endpoint and dispatch lease, and neither's action ever answers busy because of the other's in-flight action

#### Scenario: Resolution is stable

- **WHEN** the same agent performs computer-use actions across multiple turns
- **THEN** the actions execute in the same sandbox instance with the same display

### Requirement: Host implementation

The host implementation SHALL preserve today's semantics for hosts that use it: one shared display, one driver daemon, one dispatch lease across all agents resolved to it. Contention within the host implementation SHALL answer the existing fixed busy refusal; nothing queues and nothing interleaves.

#### Scenario: Desktop gateway keeps shared semantics

- **WHEN** two agents on a macOS desktop gateway use computer use concurrently
- **THEN** the second answers the existing fixed busy refusal exactly as before this change

### Requirement: Display implementation

A display-backed implementation SHALL provide each agent resolved to it a private virtual display with its own driver daemon: a private control socket in the agent's runtime directory, a private dispatch lease, and the display exported to the agent's processes. Displays SHALL be created lazily on first use, SHALL be sized from a bounded default, and SHALL be torn down when the agent is deleted or the host shuts down. The implementation SHALL be available only where the host can create virtual displays, and its availability SHALL be advertised through the capability set.

#### Scenario: VPS agent gets a private screen

- **WHEN** an agent on a display-capable Linux server first performs a computer-use action
- **THEN** a virtual display and a per-agent driver daemon start for that agent, the action executes there, and the agent's processes see that display

#### Scenario: Agent deletion tears down its display

- **WHEN** an agent with a running private display is deleted
- **THEN** its driver daemon and display are stopped and its runtime-dir socket is removed

### Requirement: Sandbox-aware toolset availability

Computer-use toolset registration SHALL consult the sandbox resolution: the toolset is registered when any supported implementation can back the agent's resolution, and unregistered — with no prompt trace — when none can. Availability SHALL be advertised via the capability set (`computer-use` when any implementation exists; `sandbox-displays` when per-agent displays exist), keeping the two-gate rule: the model never sees tools the resolution cannot back.

#### Scenario: Headless host without displays has no computer-use toolset

- **WHEN** an agent is created on a server that supports no sandbox implementation with a display
- **THEN** the agent's toolset contains no computer-use tools and the model receives no prompt fragment for them

#### Scenario: Display-capable server advertises both strings

- **WHEN** the capability set is read on a Linux server with virtual-display support
- **THEN** it includes both `computer-use` and `sandbox-displays`
