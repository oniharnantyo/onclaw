# Tasks

## 1. Rail grammar

- [x] 1.1 Retire the labeled rail variant in `stores/nav.ts` and its consumers: add `railHidden` (read/write `buddies.railHidden` "1"/"0" with try/catch + sync, mirroring the existing preference grammar), stop reading `buddies.railCollapsed` (storage key stays, documented inert), drop the consumers' labeled branches — `ServerPicker`, `NavItems`, `ThemeCycleButton`, `RailSettingsItem` render icon-only permanently; verify with nav-store and consumer tests (`cd frontend && npx vitest run src/features/servers/__test__/<suite> --isolate=false`, one suite per invocation)
- [x] 1.2 Wire the two rail states in `App.tsx`: the icon rail as the permanent grammar, the hide affordance on the rail, the fold to zero inline size while mounted (shared motion grammar), the island-corner restore button on every menu when hidden, and the title strip's traffic-light reserve on the desktop app while hidden; verify with shell tests for hide ⇄ restore, persistence across a remount, and the strip reserve (`cd frontend && npx vitest run src/__test__/App.test.tsx --isolate=false`)
- [x] 1.3 Move the chat view's rail-expand host to the hidden condition (`SessionRail.tsx`): the sessions rail hosts the restore control while the nav rail is hidden (its own roster collapse unaffected); verify with rail tests (`cd frontend && npx vitest run src/features/chat/__test__/SessionRail.test.tsx --isolate=false`)

## 2. Integration checks

- [x] 2.1 Full gate: `vp check src` in `frontend/`; fix fallout; retire now-dead labeled-variant tests from this change's own files
- [ ] 2.2 Live smoke in `task dev`: icon rail as the resting state (workspace, destinations, theme, settings by icon), hide folds the rail and the work area reclaims the width, restore from the island corner (non-chat) and from the sessions rail (chat), hidden state survives a reload, traffic lights clean in all three window states; both themes
