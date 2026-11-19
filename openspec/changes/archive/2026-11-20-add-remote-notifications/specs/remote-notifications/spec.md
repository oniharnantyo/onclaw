# Spec Delta

## Purpose

Let a person working in a remote client (browser tab, phone browser) receive notifications about their gateway — decided client-side from the events and settings the client already holds, with the same categories, suppression, and click-through semantics as the desktop.

## ADDED Requirements

### Requirement: Client-side browser notifications

A remote client MAY raise browser notifications from the gateway events it already receives, selecting events by the notification categories the user has configured. The deliverable selects from the events the client already holds — turn completion, channel and group activity per settings. Session attention is DESKTOP-ONLY in v1: parks emit no gateway event (the host fires no transition on park — `internal/agents/manager_impl.go` — so the client cannot subscribe to what the host never emits). A future `notifications:parked` host event would close this gap; it is deliberately deferred to keep this change zero-backend. Notification construction SHALL be client-side only: the host's notifier behavior is unchanged (the server-mode no-op stays), and no new event or route is introduced for this feature.

#### Scenario: Attention category stays desktop-only (v1 limitation)

- **WHEN** an agent parks for attention on a gateway (approval, takeover)
- **THEN** the desktop host notifies natively per its existing path and a remote client stays silent — no event exists to subscribe to, while in-app indicators still render in the tab

- Note: closing this gap requires a host-side parked event (`notifications:parked`), explicitly out of scope per the proposal's zero-backend constraint.

#### Scenario: Category disabled stays silent

- **WHEN** a category is disabled in the notification settings
- **THEN** events of that category raise no browser notification on any remote client

### Requirement: Foreground suppression on remote clients

A conversation visible in the client's view SHALL suppress its notifications, matching the desktop rule: the tab reports viewed context the same way the desktop does, and suppressed conversations raise no notification while visible.

#### Scenario: Visible conversation stays quiet

- **WHEN** an event fires for a conversation currently visible in the tab
- **THEN** no browser notification is raised for it

### Requirement: Click-through focus

Activating a client notification SHALL focus the conversation it names — opening or raising it in the tab, the same navigation target as the desktop's click-through.

#### Scenario: Notification opens the conversation

- **WHEN** the user activates a browser notification
- **THEN** the tab focuses and opens that conversation

### Requirement: Permission degradation

On first enabling client notifications, the client SHALL request browser notification permission. When permission is denied, unsupported, or the API is unavailable (some in-app browsers), the client SHALL degrade to in-app indicators only — no errors surfaced to the user, and all other functionality unaffected.

#### Scenario: Denied permission degrades silently

- **WHEN** the browser denies notification permission
- **THEN** the client stops attempting notifications, in-app indicators continue working, and no error is shown for notification attempts

#### Scenario: Unsupported browser

- **WHEN** the browser does not implement the notification API
- **THEN** the client behaves as if notifications were denied, with no error and no repeated permission requests
