# Proposal: add-server-switcher

## Why

With a gateway running on a VPS, the desktop app must reach remote gateways without giving up its own local-gateway role — but a single host is assumed everywhere: the transport is a module-level singleton and the client object is imported directly by 17 frontend modules. The chosen delivery (Option A: shell + navigation) gives multi-gateway support by having the shell render the remote's own UI bundle through webview navigation, so the entire 17-module client surface needs zero refactor. The local gateway keeps running under the tray no matter which workspace is on screen — switching view never switches execution.

## What Changes

- Server picker in the desktop shell: "Local" entry always present and never removable (embedded in-process view); remote gateway entries added through the connect form.
- Connect form riding device pairing: enter domain → one-time pairing code → enroll → store; the connection test renders the remote's `HostCapabilities`.
- Remote entry = webview navigates to the remote URL; the remote serves its own bundle and its own per-origin state (token/key storage, event sockets); switching back returns to the embedded local view.
- Remote entries gate their UI on the remote host's capability set (ride `host-capabilities`) — nothing is shown that the remote cannot serve.
- `buddies://connect` link intake: URL + name prefill in the connect form (secrets stay manual).
- Tray behavior unchanged: the local gateway keeps running with triggers firing regardless of which workspace is visible.

## Capabilities

### New Capabilities
- `server-switcher`: the picker, remote-gateway lifecycle (add/pair/store/navigate/remove), local-entry invariants, and capability-gated remote rendering.

### Modified Capabilities
- `app-shell`: the shell gains the picker entry point and the navigation contract between the embedded local workspace and remote workspaces.

## Impact

- `frontend/src/features/servers/` (new feature: picker, connect form, per-device registry store), `frontend/src/App.tsx` shell wiring, window/navigation handling for remote URLs.
- `internal/cli` / `internal/desktop` — `buddies://connect` deep-link intake (single-instance precedent exists).
- No transport or client.ts changes: remote workspaces run the remote's own bundle; the local Transport surface is untouched.
- Tests: picker store, connect-form flow, deep-link intake, navigation contract, tray-lifetime invariant.
