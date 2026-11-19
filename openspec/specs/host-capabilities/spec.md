# host-capabilities Specification

## Purpose

Let the host advertise what it can do — a versioned, sorted capability set computed at boot — so that clients hide what the host cannot serve and the agent runtime does not register toolsets the host cannot back. One source of truth, two gates.

## Requirements

### Requirement: Capability discovery method

The AppInfo service SHALL expose a `Capabilities()` method returning the host's capability set as a sorted list of versioned capability strings. The set SHALL be computed once at startup from the build tag, operating system, and usable-display presence, and SHALL be stable for the life of the process. Once a capability string ships, its name and meaning SHALL be frozen: the surface is additive-only — new strings may appear, existing strings MUST NOT be renamed or re-meaned.

#### Scenario: Desktop host reports full set

- **WHEN** the desktop build runs on macOS with a usable display
- **THEN** `Capabilities()` includes `save-dialog`, `notifications`, `clipboard`, `theme`, `computer-use`, and `takeover`

#### Scenario: Server host reports reduced set

- **WHEN** the server build runs on Linux without a usable display
- **THEN** `Capabilities()` excludes `save-dialog`, `clipboard`, `theme`, `computer-use`, and `takeover`, and still includes host-shape-independent strings such as `files-v1` and `notifications`

#### Scenario: Stability across calls

- **WHEN** `Capabilities()` is called repeatedly within one process lifetime
- **THEN** every call returns the identical list in the same order

### Requirement: Client gating rule

The frontend SHALL treat the capability set as authoritative for feature availability: an action the host does not advertise SHALL be hidden or disabled before the user can invoke it, never shown and then failed at runtime. Gating decisions SHALL read the capability context, not build-time assumptions, so the same bundle serves both host shapes.

#### Scenario: Save As hidden on server host

- **WHEN** the frontend renders the artifact Save-As action against a host whose capabilities exclude `save-dialog`
- **THEN** the action is not offered (or is offered only as a non-dialog alternative), and no call reaches the host's native dialog binding

#### Scenario: Same bundle on both hosts

- **WHEN** the identical frontend bundle runs against a desktop host and a server host
- **THEN** the desktop host shows the full feature surface and the server host hides exactly the capability-absent actions, with no bundle difference

### Requirement: Agent toolset gating rule

The agent runtime SHALL NOT register a toolset whose execution the host cannot back. Registration SHALL consult the same capability derivation the client sees — display-bound toolsets (computer use, browser takeover request) are absent when no usable display exists, and OS-bound toolsets are absent when the OS cannot serve them. A toolset that is unregistered for capability reasons SHALL leave no prompt-facing trace.

#### Scenario: No computer-use toolset on headless server

- **WHEN** an agent is created on a server host whose capabilities exclude `computer-use`
- **THEN** the agent's toolset contains no computer-use tools, and the model receives no prompt fragment describing them

#### Scenario: Takeover request absent without a display

- **WHEN** a session runs on a host whose capabilities exclude `takeover`
- **THEN** the takeover request tool is not registered, and sign-in flows that would request a takeover surface their standard non-takeover error paths instead

### Requirement: Unknown capabilities are ignored

A client or runtime reading a capability set containing strings it does not recognize SHALL ignore them without error, so older clients keep working against newer hosts.

#### Scenario: Older client, newer host

- **WHEN** a frontend built before a capability string existed connects to a host that advertises it
- **THEN** the client renders normally and neither logs an error nor gates any feature on the unknown string
