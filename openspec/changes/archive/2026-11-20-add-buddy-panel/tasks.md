# Tasks

## 1. Tab shell

- [x] 1.1 Add the buddy tab kind to the panel store and wire the roster-row details affordance to open it scoped by agent id; verify with a store test for open/re-scope and a component test for the affordance (`cd frontend && npx vitest run src/features/chat/__test__/ --isolate=false`)
- [x] 1.2 Build the three-section tab scaffold (Details / Library / Computer) with per-section loading, empty, and error states; verify with a component test asserting section isolation when one section errors (same target)

## 2. Sections

- [x] 2.1 Details: render avatar, name, description, and the effective model and effort, with a path into the existing agent config editor; verify with a component test covering override vs configured values (same target)
- [x] 2.2 Library: list workspace skills with promote/delete through the existing skills actions; verify with a component test mocking the bindings and asserting the same call shapes the skills surface uses (same target)
- [x] 2.3 Computer: workspace directory navigation with file preview through the existing preview sources, plus the live peek rendering `ComputerScreenshot` with a take-control affordance into the existing takeover flow; verify with component tests for navigation and peek states, and confirm polling stops when the tab deactivates (same target)

## 3. Integration checks

- [x] 3.1 Full gate: `vp check src` in `frontend/`; fix fallout
- [ ] 3.2 Live smoke in `task dev` (after `adopt-single-thread-per-agent`): open the buddy tab from a roster row, browse the workspace, peek the computer, take control, promote a skill; both themes
