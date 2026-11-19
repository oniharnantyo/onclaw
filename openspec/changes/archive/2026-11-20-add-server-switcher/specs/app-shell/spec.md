# Spec Delta

## Purpose

Extend the shell with the server picker entry point and the navigation contract between the embedded local workspace and remote gateway workspaces.

## ADDED Requirements

### Requirement: Server picker in the shell

The shell SHALL provide a server picker affordance that lists the Local workspace first (always present) followed by configured remote gateways, and that opens the add-gateway flow. The picker SHALL be reachable from the shell chrome without leaving the current workspace context.

#### Scenario: Picker reachable during remote work

- **WHEN** the user is viewing a remote gateway's workspace
- **THEN** the picker remains reachable from the shell chrome and switching does not require closing or reloading the app shell itself
