# Proposal: refine-right-bar-agent-home

## Why

The agent's details live behind a per-row `ⓘ` affordance that opens a stacked
buddy tab, while the right bar's home shows only a thin identity island — the
user opens details to reach schedules-like information that has no per-agent
surface at all (schedules are only visible in the global Schedules menu).
Meanwhile the Agents menu (card grid + master-detail editor) is the only home
of agent management, duplicating a browsing role the chat roster already
performs. The Grok-bot alignment wants the right bar to be the agent's home —
identity, schedules, skills, knowledge, files — and management to demote into
that surface instead of a dedicated menu.

## What Changes

- The right bar's home for agent sessions becomes the **agent home**: the
  identity header (live avatar, name, description, effective model · effort)
  followed by stacked sections — **Schedules** (the agent's scheduled runs as
  rows with working enable/disable toggles), **Skills** (workspace skills with
  the existing promote/delete actions), **Knowledge** (the agent's scoped
  documents, opening the existing doc preview tabs), and **Files/Computer**
  (the workspace browser and live computer peek with the take-control door) —
  plus a **Configure** door rendering the full agent configuration editor in
  place. Sections fetch and fail independently; empty sections collapse to a
  quiet line.
- The buddy tab kind is retired: its Details/Library/Computer sections are
  absorbed by the agent home (Library → Skills, Computer → Files/Computer,
  Details → the identity header + Configure), and the roster row's details
  affordance is removed. The panel kit's other tab kinds (knowledge docs,
  workspace files, trajectory, previews) are untouched.
- **BREAKING**: the Agents navigation destination is removed. The card-grid
  master-detail view retires; agent creation already moved to the roster
  header create control (`refine-roster-space-search`, landed first);
  configuration is reached per-agent from the agent home's Configure door
  (`AgentConfigPane` gains a panel variant rendered in the right bar, no
  modal); agent deletion stays in the editor's footer with confirmation.
  Schedules and Knowledge menus remain (global cross-agent surfaces).
- Group sessions' right-bar island is unchanged.

Stacks on `refine-roster-space-search` (the roster header create control must
exist before the Agents menu — and with it the wizard's old host — retires).

## Capabilities

### New Capabilities

(none)

### Modified Capabilities

- `chat-view`: "Chat right sidebar" — the home becomes the agent home with
  its sections and Configure door (preview replacement, context indicator,
  and resize behavior unchanged).
- `chat-panels`: the "Buddy tab" requirement is removed — the per-agent
  surface moves from the tab grammar to the bar's home.
- `app-shell`: "Frontend navigation menu" — the destinations list drops
  `agents`.
- `agent-management`: "Create agent" re-hosts the wizard behind the roster's
  create control with the roster as the post-creation landing; "Theme parity"
  follows the surviving surfaces; the "Agent list layout" (card grid
  master-detail) requirement is removed.

## Impact

- `frontend/src/features/chat/components/RightBar.tsx` — home rebuilt as the
  agent home; `buddy/` sections (Details/Library/Computer) restructure into
  home sections; new Schedules section (client.scheduler list/setEnabled,
  filtered by agent).
- `frontend/src/features/panel/` — `buddy` tab kind, `buddyTab` factory, and
  its renderer registration retire; panel store grammar unchanged.
- `frontend/src/features/agents/` — `AgentConfigPane` gains a `panel` variant
  (the `GroupSettingsPane` precedent); `index.tsx`/`AgentCard` retire;
  `CreateAgentModal`, `AvatarPicker`, `OnboardingLoader`, `McpServerList`,
  `DeleteAgentModal` survive as the wizard/pane innards.
- `frontend/src/App.tsx` + `stores/nav.ts` — `Menu` union drops `agents`;
  routes and the below-lg top bar follow; strip title logic cleans up.
- `SessionRail.tsx` — the details affordance (`roster-details-*`) and its
  `buddyTab` import are removed.
- No backend, bindings, or schema changes: schedules toggles ride the
  existing `SetEnabled` binding; skills/knowledge/workspace surfaces ride
  existing client wrappers.
