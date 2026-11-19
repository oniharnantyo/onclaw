# server-switcher Specification

## Purpose

Let the desktop shell host multiple gateways: the local gateway as an always-present embedded workspace, and remote gateways added once and reached by navigation — without any second execution mode, and with the local gateway's lifecycle independent of what is on screen.

## Requirements

### Requirement: Local entry is always present

The server picker SHALL always contain a "Local" entry rendering the embedded in-process workspace, and the local entry SHALL NOT be removable or hideable. The local entry is the default workspace on launch.

#### Scenario: Fresh install shows only Local

- **WHEN** the app launches with no remote gateways configured
- **THEN** the picker shows exactly the Local entry and the embedded workspace renders

#### Scenario: Local entry cannot be removed

- **WHEN** the user interacts with the picker
- **THEN** no affordance exists to remove or hide the Local entry

### Requirement: Adding a remote gateway

The picker SHALL offer an add-gateway flow: enter the gateway domain, complete device pairing (one-time code), and store the gateway locally per device. The flow SHALL test the connection by reading the remote's capability set and present it before the entry is saved. A gateway whose pairing or capability read fails SHALL NOT be saved.

#### Scenario: Pair and save a gateway

- **WHEN** the user enters a domain and completes pairing for a reachable gateway
- **THEN** the flow shows the gateway's capability set and saves the entry; the picker now lists it alongside Local

#### Scenario: Unreachable gateway is not saved

- **WHEN** pairing or the capability read fails for the entered domain
- **THEN** the entry is not saved and the failure is surfaced in the form

### Requirement: Switching is navigation

Selecting a remote gateway SHALL navigate the webview to that gateway's URL; the remote serves its own frontend bundle, state, and connections. Selecting the Local entry SHALL return to the embedded in-process view. Switching MUST NOT start, stop, or reconfigure the local gateway or its services.

#### Scenario: Navigate to a remote workspace

- **WHEN** the user selects a remote gateway
- **THEN** the webview loads the remote's UI, authenticated with that device's stored credential, and the local gateway keeps running in the background

#### Scenario: Return to Local

- **WHEN** the user selects the Local entry while a remote workspace is displayed
- **THEN** the embedded local workspace renders with its prior state and no local backend restart occurred

### Requirement: Remote rendering is capability-gated

A remote workspace SHALL render against that gateway's capability set: actions the remote does not advertise are hidden. The desktop shell contributes only the window, tray, picker, and navigation chrome — no local execution ever backs a remote workspace action.

#### Scenario: Reduced remote surface

- **WHEN** a remote gateway advertises a reduced capability set
- **THEN** the remote workspace hides capability-absent actions exactly as a browser tab against the same gateway would

### Requirement: Gateway removal

The picker SHALL allow removing a remote gateway entry. Removal SHALL delete the locally stored enrollment for that gateway only; the remote server itself and its other devices are unaffected.

#### Scenario: Remove a gateway

- **WHEN** the user removes a remote gateway from the picker
- **THEN** the entry and its locally stored credential are deleted, the Local entry remains, and the gateway keeps running and serving its other clients

### Requirement: Connect link intake

The shell SHALL accept `buddies://connect` links carrying a gateway URL and name, prefilling the connect form. The link SHALL NOT carry pairing codes or credentials; those are entered manually by the user.

#### Scenario: Open a connect link

- **WHEN** the user activates a `buddies://connect` link containing a URL and name
- **THEN** the connect form opens prefilled with the URL and name, and no code or credential is prefilled

### Requirement: Tray lifetime is independent of the visible workspace

The local gateway and its services SHALL keep running — and its scheduled and channel triggers SHALL keep firing — while any remote workspace is displayed, and while the window is closed per the existing tray lifecycle. Closing or navigating the window MUST NOT stop the local gateway.

#### Scenario: Triggers fire while a remote workspace is shown

- **WHEN** a scheduled or channel trigger fires while the user views a remote gateway's workspace
- **THEN** the local gateway executes the trigger normally

#### Scenario: Window close changes nothing

- **WHEN** the user closes the window while a remote workspace is displayed
- **THEN** the app hides per the existing tray lifecycle and the local gateway keeps running
