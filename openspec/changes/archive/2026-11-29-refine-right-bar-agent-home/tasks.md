# Tasks: refine-right-bar-agent-home

## 1. Agent home shell

- [x] 1.1 Rebuild `RightBar`'s agent-branch home: identity header (avatar with live props, name, description, model · effort line) + section stack + Configure door; keep the single-element `PanelHost` contract, the scope-key effect, and the group island branch untouched.
- [x] 1.2 Move the effective-model carrier rule into the header read (the agent's OWN session row; never the active session's override fields) — the header already does this; assert it in tests.
- [x] 1.3 Tests: home renders identity + four sections; empty sections collapse to a quiet line; section fetch failure isolates (one section's error never blanks the others).

## 2. Schedules section

- [x] 2.1 Build the section: `client.scheduler.list()` filtered on `agentId`; rows carry name, recurrence description (+ next fire), toggle.
- [x] 2.2 Wire the toggle to `setEnabled(id, next)` with a refresh-on-settle read; failure announces as a danger toast and the row re-renders from the fresh read (no optimistic flip).
- [x] 2.3 Tests: agent-filtered listing, toggle success flips and refreshes, failure keeps state and announces, error state isolated.

## 3. Skills section

- [x] 3.1 Move `LibrarySection` into the home stack unchanged (promote/delete wrappers, inline action-error slot, inert-while-in-flight).
- [x] 3.2 Tests carry over; add the empty-line collapse case.

## 4. Knowledge section

- [x] 4.1 Build the section: `knowledge.List()` filtered on the document's agent scoping (verify the `KnowledgeDocument` field at implementation); rows open `knowledgeDocTab`.
- [x] 4.2 Keep the browse affordance (`knowledge-opener` testid) swapping `KnowledgePanel` in place via the existing `browsingKnowledge` state; returning from a preview never restores the browsing state (existing rule).
- [x] 4.3 Tests: scoped listing, doc activation opens the preview tab, browse affordance swaps in place, error/empty states.

## 5. Files/Computer section

- [x] 5.1 Move `ComputerSection` (workspace browser + peek) into the home stack; the file preview rides the panel registry's `workspace-file` view (no direct renderer import).
- [x] 5.2 Adapt the peek's active-surface gate to the home (active when no tab or the pinned entry is active); keep the poll's stop-on-deactivation and URL hygiene.
- [x] 5.3 Keep the take-control door: renders only on a live pending takeover, deep-links via `openChat`.
- [x] 5.4 Tests: browser navigation + preview, peek states (loading/live/empty/error), gate deactivation stops polling, door renders only when pending.

## 6. Configure door

- [x] 6.1 Render `AgentConfigPane` in the bar in place: `onClose` becomes Done (restores the home); sections go full-width; the tab strip wraps or steps down at bar width; Save/Delete testids unchanged.
- [x] 6.2 Surface the prompt-generation status + retry affordance in the pane (retired with the card grid).
- [x] 6.3 Verify deletion from the in-bar editor flows through the existing sweep and leaves the home in its not-found quiet state.
- [x] 6.4 Tests: open/close round-trip, save reflects in the header's model · effort line, delete confirms and sweeps.

## 7. Buddy tab retirement

- [x] 7.1 Delete `buddyTab` factory, the `buddy` kind's renderer registration, and `DetailsSection`; move `LibrarySection`/`ComputerSection` per tasks 3/5.
- [x] 7.2 Remove the roster row's details affordance (`roster-details-*`, the `Info` import, the `buddyTab` import) from `SessionRail`.
- [x] 7.3 Clean testids: `panel-buddy`, `roster-details-*` retire; keep `panel-identity-tab`, `panel-tab-*`, `sidebar-agent-name`, `sidebar-model`, `knowledge-opener`.
- [x] 7.4 Tests: retire the buddy-tab suites; assert no per-row details button renders.

## 8. Agents menu removal

- [x] 8.1 Drop `"agents"` from the `Menu` union, the `App.tsx` menus list + route + strip-title logic; the below-lg top bar follows the same list.
- [x] 8.2 Retire `features/agents/index.tsx`, `AgentCard.tsx`, and the `AgentConfigModal` re-export shim; keep `AgentConfigPane`, `CreateAgentModal`, `AvatarPicker`, `OnboardingLoader`, `McpServerList`, `DeleteAgentModal`.
- [x] 8.3 Verify the roster header create control (refine-roster-space-search) is the wizard's only door and the created agent lands in the roster.
- [x] 8.4 Tests: rail renders chat/schedules/knowledge/settings only; wizard opens from the roster control; settings deep links (⌘,) unaffected.

## 9. Gates

- [x] 9.1 `cd frontend && npx tsc --noEmit` clean; `vp check src` adds zero new errors (tree has pre-existing lint debt).
- [x] 9.2 Affected suites green individually (multi-file vitest runs are unstable in this tree): RightBar/panel store/chat graph suites, SessionRail, agents-pane suites, App shell suite.
- [x] 9.3 `task build` finishes with embedded frontend (the build:server strips-bindings gotcha — close the wave with the desktop build).
- [ ] 9.4 Live smoke, both themes: home sections render for an agent with schedules/skills/docs/files; toggle flips a schedule; promote/delete a skill; doc preview opens and restores; browser + peek + take-control door; Configure round-trip incl. save and delete sweep; roster create control → wizard → roster landing; rail without Agents.
