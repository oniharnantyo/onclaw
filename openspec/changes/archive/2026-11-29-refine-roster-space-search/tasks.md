# Tasks: refine-roster-space-search

## 1. Roster density and width

- [x] 1.1 Raise `DEFAULT_RAIL_WIDTH` to 280 in `SessionRail.tsx`; keep `MIN_RAIL_WIDTH`/`MAX_RAIL_WIDTH` and the resize handle's aria bounds unchanged.
- [x] 1.2 Raise the `SideRow` description-variant height to the taller two-line row (~38px) without touching the single-line variant's metrics; render agent avatars at `size={28}`.
- [x] 1.3 Verify group rows keep their 18px icon slot and single-line grammar (no visual drift from the variant change).

## 2. Unified search

- [x] 2.1 Filter the group list by the same needle on `Title || Name`; hide non-matching group rows; keep the Groups header visible.
- [x] 2.2 Change the no-match line to "No matching agents or groups", shown when both lists are empty under the filter.
- [x] 2.3 Tests: group-row filtering, mixed agent+group results, no-match line, section collapse under filter, clearing restores (extend `SessionRail.test.tsx` / `SessionRailGroups.test.tsx`).

## 3. Header create control

- [x] 3.1 Add the header `+` beside the `SESSIONS` label (SectionLabel action slot, `data-testid="roster-create"`) opening a small choice: New agent / New group.
- [x] 3.2 Wire New agent to `CreateAgentModal` (lazy-mount if the import graph pulls unwanted modules into the chat bundle — check with tsc/vite build); success/cancel semantics identical to the agents menu's flow.
- [x] 3.3 Wire New group to the existing `GroupSettingsPane create` mount (reuse `creatingGroup` state behind the choice).
- [x] 3.4 Remove the Groups section header's `+` (`btn-new-group` testid retires).
- [x] 3.5 Tests: choice renders and routes each path; completing group creation opens the conversation; cancel leaves nothing; group header renders bare.

## 4. Per-row new-chat removal

- [x] 4.1 Delete the per-row new-chat button and shrink the row's trailing padding reservation; presence dot remains the only trailing occupant.
- [x] 4.2 Keep `store.newChat` and the `/new` composer path untouched (guards live in `conversations`).
- [x] 4.3 Tests: retire `agent-new-chat-*` cases; add a rows-carry-no-inline-buttons case; confirm the details affordance still opens the buddy tab (unchanged).

## 5. Gates

- [x] 5.1 `cd frontend && npx tsc --noEmit` clean; `vp check src` adds zero new errors (tree has pre-existing lint debt).
- [x] 5.2 Affected suites green individually (multi-file vitest runs are unstable in this tree): `SessionRail`, `SessionRailGroups`, `SideRow`.
- [ ] 5.3 Live smoke on the dev app: default width, row breathing room in both themes, search reaching a group, create control opening both flows, `/new` still archives and lands on the empty state.
