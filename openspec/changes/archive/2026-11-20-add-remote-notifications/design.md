# Design: add-remote-notifications

## Context

The server notifier is a deliberate no-op (`add-desktop-notifications` design D5 — sends are the host's no-op notifier; settings/focus round-trips work in server mode per the host-parity spec). The architecture exploration classified notifications as B3 — client-bound by nature: the signal belongs where the person is. Everything the client needs already arrives over the gateway WebSocket (the same events the desktop consumes) and the notification settings already sync to clients; only the *delivery site* was missing.

## Decisions

### D1 — Client-side delivery, host untouched

The browser raises the notification; the host's notifier stays whatever it is (native on desktop, no-op on server). Zero backend surface: no binding, route, or event. Rationale: the host telling the *client's browser* to notify would just recreate the no-op problem one hop away; the client already holds everything needed to decide.

### D2 — Reuse the settings + suppression machinery

Category filtering reads the same synced settings the desktop honors (`internal/store` NotificationSettings), and foreground suppression extends the existing focus-report pattern: the tab mirrors viewed context, visible conversations stay quiet. Rationale: one semantic model of "what deserves a signal" across host shapes; no parallel remote-only settings surface to drift.

### D3 — Permission degradation is a first-class path

Web Notifications permission is a browser dialog the user can deny, and some in-app browsers lack the API entirely. Denied/unsupported degrades to in-app indicators (which already exist) silently — no error toasts, no re-prompt loops. The enable toggle states what was granted so the user is never confused about why nothing pops.

### D4 — Click-through is navigation, not new plumbing

Notification activation navigates the tab to the conversation — the same target the desktop resolves. On a background tab, activation focuses the tab first (browser-standard behavior) then routes.

### D5 — What this does not solve (deliberate)

No push notifications (browser tabs must be open to receive events — push would need a service worker + a push service, a different trust/deployment story; the Telegram channel already covers true away-from-browser reach). No iOS-installed-PWA-grade integration in v1. The phone story stays "add to home screen" until usage shows the need.

### D6 — Attention (parks) stays desktop-only in v1 (amendment)

Discovery during implementation: parks emit no transition — the turn stays busy throughout (`internal/agents/manager_impl.go`), so the only parked signal is the Go-internal `WithSessionParked` callback (`internal/cli/app.go`); no gateway event reaches the client. The original spec delta's "Attention notification in a browser tab" scenario was therefore unsatisfiable under the no-new-events constraint and contradicted the proposal's own pitch — "Browser notifications from events the tab already holds — zero backend changes". Resolution: honest scoping. Remote clients cover turn completion and channel/group activity; attention rides the desktop path only. Follow-up: a host-side `notifications:parked` event would close the gap, deliberately deferred to keep this change zero-backend.

## Risks / Trade-offs

- **Tab must stay open**: events reach only connected clients. Accepted for v1 (Telegram covers true away-reach); push is the follow-up if usage demands it.
- **Settings sync timing**: a client that hasn't re-read settings since a change may fire one stale notification; acceptable (next settings read corrects it), and the desktop has the same window.
- **Notification API variance across browsers**: construction sticks to the common subset (title, body, tag for grouping, no actions/buttons) so behavior is uniform; tag-per-conversation gives desktop-style burst stacking for free.
