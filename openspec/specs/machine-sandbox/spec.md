# machine-sandbox Specification

## Purpose

Give agents a whole machine of their own — an isolated microVM on the gateway host with its own filesystem, network namespace, browser, and display — reachable for observation and takeover from any client through the gateway's authenticated surface.

## Requirements

### Requirement: Machine-backed resolution

An agent MAY resolve to a machine-backed sandbox: a microVM created on the gateway host from a configured image, running with the agent's workspace directory bind-mounted and guest networking disabled unless the agent's egress policy enables it. The machine SHALL be reachable only from the host process (its control and browser endpoints bind to host loopback) and SHALL persist across host restarts so installed logins and machine state survive.

#### Scenario: Agent state survives gateway restart

- **WHEN** the gateway host restarts and an agent whose sandbox is machine-backed resumes work
- **THEN** the machine restarts with its prior disk state and the agent's logins and files are intact

#### Scenario: No network unless enabled

- **WHEN** an agent's machine starts with its egress policy disabled
- **THEN** the guest has no network access; enabling the policy grants it for that agent's machine only

### Requirement: Browser and tools inside the machine

The agent's browser-use sessions SHALL run against the machine's own Chromium over its CDP endpoint, and its computer-use actions SHALL execute against the machine's own display via a driver inside the guest. Tool semantics SHALL be the same surface as host-side execution; only the execution site differs. Hosts whose resolution cannot back a tool (e.g. no driver support in the image) SHALL leave that tool unregistered per the two-gate rule.

#### Scenario: Browser session runs in the guest

- **WHEN** a machine-backed agent performs a browser action
- **THEN** the page loads in the machine's Chromium and the tool result reflects the guest page state

#### Scenario: Tool without guest support is unregistered

- **WHEN** the machine image lacks a component a tool requires
- **THEN** that tool is absent from the agent's toolset with no prompt trace

### Requirement: Machine display panel

The frontend SHALL offer a machine-screen panel rendering the machine's display stream through the gateway's authenticated proxy — never exposing the display's raw port. The panel SHALL open view-only by default; interactive input SHALL require the same approval flow as takeover, and the panel SHALL indicate which mode is active. Multiple viewers MAY watch simultaneously; input remains exclusive to the approved interactive session.

#### Scenario: View-only by default

- **WHEN** the user opens an agent's machine-screen panel
- **THEN** the display streams without input being accepted and the panel shows view-only mode

#### Scenario: Interactive input gated

- **WHEN** the user requests input control of the display
- **THEN** the existing approval flow gates the switch, after which input events dispatch to the machine's display exclusively

#### Scenario: Display port never exposed unauthenticated

- **WHEN** a request reaches the gateway for a machine display stream without valid authentication
- **THEN** the proxy refuses it as it refuses every other gated path

### Requirement: Machine lifecycle bounds

Machines SHALL stop after a bounded idle period and restart on demand; a per-machine memory cap SHALL bound a running machine's use; and machine creation SHALL be refused when host resources (running machines or memory) are exhausted, with a fixed user-facing reason. Deleting an agent SHALL offer machine deletion as part of agent deletion.

#### Scenario: Idle machine stops

- **WHEN** a machine has had no agent activity for the idle bound
- **THEN** it stops, releasing its memory, and restarts transparently on the agent's next use

#### Scenario: Resource exhaustion refuses creation

- **WHEN** a new machine is requested beyond the host's running-machine bound
- **THEN** creation is refused with a fixed reason and running machines are unaffected

### Requirement: Spike gate

Implementation tasks beyond the SDK dependency SHALL NOT begin until the recorded spike establishes on a real gateway-class host: virtualization availability, display WebSocket framing compatibility with a standard web RFB client, guest browser attach through an authenticated proxy, and the memory budget per running machine. The spike's findings SHALL be recorded in this change, and a failed spike (no virtualization, or unusable framing) SHALL stop the change at the spike with the findings documented.

#### Scenario: Spike findings recorded before implementation

- **WHEN** the spike completes
- **THEN** its findings (or its stop decision) are recorded in this change and referenced by the implementation tasks
