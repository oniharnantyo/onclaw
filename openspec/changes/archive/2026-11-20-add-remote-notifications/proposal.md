# Proposal: add-remote-notifications

## Why

The desktop host delivers notifications natively; in server mode the notifier is a deliberate host-side no-op — so a person working from a browser tab or phone gets no signal that an agent needs attention or finished a turn, which undermines the whole "gateway keeps working, check from anywhere" story. The fix lives where the person is: the client's browser already receives every event over the gateway's WebSocket — it can raise its own notifications through the Web Notifications API, with the host's existing trigger categories and the client's existing foreground suppression determining what fires.

## What Changes

- Remote clients (browser tab, phone browser) raise browser notifications from the events they already receive: the same trigger categories as the desktop host (turn completion, channel/group activity per settings; session attention remains desktop-only in v1 — parks emit no gateway event), filtered by the notification settings already synced to clients.
- Foreground suppression extends to remote clients: a conversation visible in the tab suppresses its notifications (same rule as desktop; the tab reports viewed context the same way the desktop does).
- Notification click focuses the conversation (same target as the desktop click-through).
- Permission handling: the client requests browser notification permission on first enable; a denied or unsupported browser degrades to in-app indicators only, without surfacing errors.
- Host unchanged: the server's no-op notifier stays a no-op — the notification decision is client-side, made from settings and events the client already holds. No new events, no new host surface.
- Capability-independent (works on every host shape; browser support is the only gate), theme-consistent, and silent on browsers where the API or permission is absent.

## Capabilities

### New Capabilities
- `remote-notifications`: browser-notification delivery on remote clients — event selection, suppression, click-through, permission degradation.

### Modified Capabilities
- `desktop-notifications`: the host-parity requirement extends to remote clients (the desktop native path is unchanged; the parity statement now covers browser delivery).

## Impact

- `frontend/src/notificationOpen.ts` + a small notification client module (event subscription → permission check → Notification construction), settings surface (a client-side notification toggle alongside existing synced settings).
- No backend changes: zero new bindings, routes, or events.
- Tests: category filtering per settings, foreground suppression, click-through targeting, permission degradation, phone/browser rendering.
- Depends on nothing from wave 1 (works today's surface); settings sync semantics reused as-is.
