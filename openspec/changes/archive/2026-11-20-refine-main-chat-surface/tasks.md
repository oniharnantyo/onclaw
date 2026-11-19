# Tasks

## 1. Turn-phase selector and speaking header

- [x] 1.1 Add the store turn-phase selector (`idle | working | waiting-approval`) derived from turn state plus pending-approval keys, and verify the roster's presence words consume the same selector (`cd frontend && npx vitest run src/features/chat/__test__/ --isolate=false`)
- [x] 1.2 Rebuild `ChatHeader.tsx`: agent identity (avatar + title with session-title fallbacks) and the live status word, keeping the sidebar toggle and no configuration affordances; verify with header tests covering the three phase words, title fallbacks, and reduced motion (`cd frontend && npx vitest run src/features/chat/__test__/ChatHeader.test.tsx --isolate=false`)

## 2. Fused mode pill

- [x] 2.1 Fuse the three composer pickers into one pill: `model family · effort` label with the inherited-defaults marker, MODEL/EFFORT popover sections plus reset row, model-first squeeze; verify pick routing and session persistence calls are unchanged by store-level tests (`cd frontend && npx vitest run src/features/chat/__test__/store.test.tsx --isolate=false`)
- [x] 2.2 Remove the agent picker from the composer (roster owns switching) and update the hint row so the pill reads correctly in both resting and draft states; verify with composer component tests (same target)

## 3. Thread surface moves

- [x] 3.1 Restyle `ChatUserMessage.tsx` to the flat measure with the compact author cue; verify with a component test for alignment and cue, and a manual ten-turn-thread read in both themes (`cd frontend && npx vitest run src/features/chat/__test__/ --isolate=false`)
- [x] 3.2 Add the leading status glyph and right micro-stat (latency, else derived counts) to the tool-card header in `tool-timeline.tsx` + `tools/toolDisplay.ts`, keeping folding and quiet-line anatomy; verify with tool-card tests for the four glyph states and both micro-stat sources (`cd frontend && npx vitest run src/features/chat/__test__/ --isolate=false`) — note: implemented on `tools/aui/ToolCallFrame.tsx` (the per-call card header the spec anatomy describes); `tool-timeline.tsx` is the fold-summary element and was left untouched
- [x] 3.3 Bind paused steps to their approval cards: indent the card under the paused step on a shared guide line keyed by interrupt identity, reload-stable, retiring on resolution; verify with a component test for the bound, reloaded, and resolved states (same target)
- [x] 3.4 Add preset task chips to `ThreadEmptyState.tsx` (2–3 chips from description lines and most-used skills, fill-not-send, staggered entrance flattened under reduced motion, none when no material); verify with a component test for fill behavior and the no-material case (same target) — note: no usage metric exists anywhere, so "most-used" is the documented deterministic tier-order proxy (agent-tier workspace skills first)

## 4. Integration checks

- [x] 4.1 Full gate: `vp check src` in `frontend/`; fix fallout
- [ ] 4.2 Live smoke in `task dev`: header word tracks a running turn and a parked approval; pill picks persist and reset; user rows and tool glyphs read cleanly in a ten-turn thread; chips fill without sending — dark and light
