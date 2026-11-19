# Tasks: add-remote-notifications

## 1. Notification client module

- [x] 1.1 Notification client in `frontend/src` (extends the notificationOpen.ts seam): subscribe to existing events, filter by synced settings categories, construct Web Notifications (title/body/tag-per-conversation)
- [x] 1.2 Foreground suppression: tab mirrors viewed context (existing focus-report pattern), visible conversations stay quiet
- [x] 1.3 Click-through: activation navigates to the named conversation (background-tab focus first)
- [x] 1.4 Module tests: category filtering, suppression, click-through targeting, burst stacking via tag

## 2. Permission lifecycle

- [x] 2.1 Enable toggle in the client notification settings: requests browser permission on first enable; granted/denied/unsupported state shown in the toggle
- [x] 2.2 Degradation: denied/unsupported → in-app indicators only, silent (no error toasts, no re-prompt loops)
- [x] 2.3 Tests: permission states, degradation silence, toggle state rendering

## 3. Parity checks

- [x] 3.1 Desktop path regression: native delivery unchanged (existing desktop-notifications tests pass untouched)
- [x] 3.2 Server-mode parity test: same trigger fires via browser notification on a remote tab against the server build, honoring categories + suppression

## 4. Verification

- [x] 4.1 `vp check src` passes; frontend test suite passes
- [x] 4.2 Smoke: server build — turn completes while the tab is backgrounded → notification appears; click focuses the conversation; deny permission → silent degradation with in-app indicators intact
