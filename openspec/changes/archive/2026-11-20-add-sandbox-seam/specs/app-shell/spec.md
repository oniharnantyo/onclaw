# Spec Delta

## Purpose

Let the server host own sandbox child processes (virtual displays and their driver daemons) with the same lifecycle discipline the desktop host applies to its children.

## ADDED Requirements

### Requirement: Sandbox child lifecycle on the server host

When a sandbox implementation spawns child processes (virtual display servers, driver daemons), the host process SHALL own their lifecycle: children are started lazily, are killed with the host on shutdown, and are force-killed after a crash by a parent-liveness watchdog. Child OOM scores SHALL be raised above the host's so the kernel kills a runaway child before the gateway. Child failure SHALL NOT stop the host: a crashed display or daemon is restarted with its agent's sandbox on the next use.

#### Scenario: Host shutdown kills sandbox children

- **WHEN** the server host shuts down while agent displays are running
- **THEN** every display and daemon child is terminated before the process exits

#### Scenario: Runaway child dies first

- **WHEN** a display-backed agent's child process exhausts memory
- **THEN** the kernel selects the child, the host keeps running, and the agent's sandbox restarts on its next use
