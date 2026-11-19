# Proposal

## Why

Everything that describes a buddy — its identity, its skills, and the work sitting in its workspace — lives in three different surfaces (config modal, skills flows, artifact previews). Grok Bot keeps bot details one click from the chat: Details / Library / Computer. buddies has every binding needed (`Get`, `ListWorkspaceSkills` + promote/delete, `ListWorkspace` + file preview, `ComputerScreenshot`, `BeginBrowserTakeover`) and a tabbed right panel to host it — the gap is composition, not plumbing.

## What Changes

- **Buddy tab in the right panel** — a per-agent tab opened from a buddy's roster row, with three sections:
  - **Details** — read view of the agent: avatar, name, description, effective model and effort. Editing stays in the existing agent config modal, reachable from the tab.
  - **Library** — the agent's workspace skills (agent tier plus seeds), listed read-mostly; promote/delete ride the existing skills actions and rules.
  - **Computer** — the agent's workspace browser (directory listing, file preview through the existing preview sources) plus a live computer peek and a take-control affordance that enters the existing takeover flow.
- **Zero backend work** — all data and actions resolve through existing bindings; the panel rides the existing panel-host tab shell and kit grammar.
- **Out of scope**: routines quick-toggles (needs a scheduler enable/disable seam — deferred), agent editing in the tab, archived-thread history, notification or webhook sections.

## Capabilities

### New Capabilities

<!-- none -->

### Modified Capabilities

- `chat-panels`: adds the buddy tab — a per-agent right-panel surface with Details, Library, and Computer sections, opened from the chat roster.

## Impact

- **Frontend only**: `features/chat/components/RightBar.tsx` + panel store (new tab kind), a buddy panel component set under `features/chat/`, roster-row open affordance (lands after `adopt-single-thread-per-agent`'s roster — this change depends on it).
- **Bindings**: consumed as-is (`agentsservice.Get`, `ListWorkspaceSkills`, `PromoteWorkspaceSkill`, `DeleteWorkspaceSkill`; `chatservice.ListWorkspace`, `WorkspaceFile`, `WorkspaceFileBinary`, `ComputerScreenshot`, `BeginBrowserTakeover`) — no regeneration needed.
- **Tests**: panel component tests (sections render, browser navigation, peek states), roster affordance test.
