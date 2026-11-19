# Spec Delta

## Purpose

Re-word computer-use availability and arbitration so they are decided by sandbox resolution (per-sandbox instances, possibly several) instead of the desktop build and a single process-wide lease.

## MODIFIED Requirements

### Requirement: Single-dispatcher arbitration

Each sandbox instance SHALL enforce its own arbitration: every tool call to a sandbox instance's driver acquires that instance's lease for the full duration of the call — mutating and read-only alike — so observation never races an in-flight action's settle window. A second concurrent caller on the SAME instance SHALL receive the fixed, non-retryable busy refusal naming that the desktop is controlled by another agent; it MUST NOT queue silently and MUST NOT interleave with the in-flight action. Callers on DIFFERENT sandbox instances SHALL never contend: leases are per-instance, and one instance's in-flight action MUST NOT cause another instance's call to refuse. The lease is in-process only: an adapter crash drops it, and the instance's respawn clears it.

#### Scenario: Concurrent group member is refused

- **WHEN** two agent-group members hold computer-use tools resolved to the SAME sandbox instance and the second acts while the first is mid-action
- **THEN** the second receives the fixed busy refusal and its turn continues

#### Scenario: Concurrent agents on different sandboxes do not contend

- **WHEN** two agents hold different sandbox instances and both perform computer-use actions simultaneously
- **THEN** both actions execute without any busy refusal

#### Scenario: Same-sandbox contention still refuses busy

- **WHEN** two calls target the same sandbox instance concurrently
- **THEN** the second receives the existing fixed busy refusal

### Requirement: Desktop-only availability

Computer-use toolset availability SHALL be decided by sandbox resolution rather than build tag: the toolset is registered on any host where the agent's sandbox resolution can be backed by an implementation with a display and a supported driver — desktop gateways via the host implementation, display-capable servers via the display implementation — and unregistered, with no prompt trace, where none can. macOS permission gating (warm-up, grants) continues to apply on hosts where the platform requires it. A host that supports no display-backed implementation (including today's GUI-less server mode) SHALL keep the capability unavailable: no daemon, no adapter, no tools, and the settings pane SHALL present the capability as unavailable rather than offering toggles that cannot work.

#### Scenario: Server mode hides the lane

- **WHEN** the app runs in server mode with no display-backed sandbox implementation
- **THEN** no computer-use processes run and no agent is offered computer-use tools

#### Scenario: VPS agent uses computer use

- **WHEN** an agent on a display-capable Linux server performs a computer-use action
- **THEN** the toolset is registered and the action executes in the agent's display sandbox

#### Scenario: Headless host without displays still refuses registration

- **WHEN** the host supports no display-backed sandbox implementation
- **THEN** the computer-use toolset is unregistered for every agent, exactly as on today's server build
