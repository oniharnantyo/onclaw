# Design: refine-right-bar-agent-home

## Context

The right bar is the panel kit's host (`RightBar.tsx` → `PanelHost`): a home
element rendered at zero tabs and as the pinned home entry's view, with tab
previews replacing it in place and a scope key sweeping session-scoped tabs
on context moves. The buddy tab (add-buddy-panel) already built the per-agent
read surfaces — Details (`agents.get` + effective model/effort from the
agent's OWN session row), Library (`listWorkspaceSkills` + promote/delete),
Computer (`listWorkspace` browser + transcript-polled `computerScreenshot`
peek + the pending-takeover take-control door) — as error-isolated sections.
The Agents menu hosts `AgentConfigPane` (five tabs, own Delete modal) and
`CreateAgentModal`. All data seams this change needs exist as client
wrappers; zero backend work.

Stacks on `refine-roster-space-search` (roster header create control owns
agent creation before the menu retires).

## Goals

- One per-agent surface: the right bar's home shows everything about the
  active agent without a second affordance.
- Management demotes into that surface; the Agents menu and its card grid go.
- Carry the buddy panel's hard-won seams (error isolation, effective-config
  carrier, takeover door, registry-based file preview) forward unchanged.

## Decisions

### D1 — Home is one scrollable stack of independent sections

`home` keeps its single-element contract with `PanelHost` (island + pinned
entry share it). The element becomes: identity header (existing
`identityContent` plus the description line — the one DetailsSection field
the header never showed) then `<SchedulesSection/> <SkillsSection/>
<KnowledgeSection/> <FilesComputerSection/>` then the Configure door. Each
section keeps the buddy-panel design D4 isolation: own fetch, own
loading/empty/error state, quiet empty line when contentless. Group sessions
keep the existing group island branch untouched.

### D2 — Sections move, not rewrite

- **SkillsSection** = `LibrarySection` moved (promote/delete wrappers,
  inline action-error slot, inert-while-in-flight) unchanged.
- **FilesComputerSection** = `ComputerSection` moved: `WorkspaceBrowser` and
  `ComputerPeek` keep their seams — the registry-based `workspace-file`
  preview lookup (never a direct renderer import), the name-addressed capture
  read, and the takeover door via `openChat`. The peek's active-surface gate
  adapts: the home is the active surface when no tab (or the pinned entry) is
  active — the same `usePanelStore` derivation with the buddy-kind check
  dropped.
- **DetailsSection** dissolves: avatar/name/description → header; model ·
  effort line already in the header (same effective-carrier rule: the agent's
  OWN session row, never the active session's override fields); Configure →
  the door (D4). The `setMenu("agents")` hop dies with the menu.

### D3 — Schedules section reads and toggles only

`client.scheduler.list()` filtered client-side on `agentId` (single-user
scale; the scheduler spec's read shape already carries name, description,
enabled, nextFireAt). Row: clock icon, name, recurrence description (+ next
fire when set), a toggle calling `setEnabled(id, next)` then refreshing the
list; a refusal announces as a danger toast (the roster new-chat precedent)
and the row re-renders from the fresh read, never optimistic. Create, edit,
delete, run-now stay in the Schedules menu — no new seam is invented here.

### D4 — Configure renders AgentConfigPane inside the bar

No variant prop: after the menu retires the pane has exactly one host, so it
adapts in place — `onClose` becomes the door's Done (restores the home), the
width assumptions relax to the bar (the pane's `max-w-xl` sections go
full-width; the five-tab strip wraps or steps down to a compact select at
bar width — accepted risk, judged by live smoke), Save/Delete semantics and
testids unchanged. Delete keeps its confirmation modal and flows through the
existing deletion sweep (panel store `closeIdentities` + chat store `init()`
— still the only seam a deletion reaches); afterwards the home shows the
pane's not-found quiet state until the sweep re-scopes. The prompt-generation
status indicator + retry affordance (retired with the card grid) render in
the pane's Prompts tab area — the pane already owns the document editors and
regenerate control.

### D5 — Knowledge section lists scoped docs, keeps the browse

`knowledge.List()` filtered on the document's agent scoping (verify the exact
field — `KnowledgeDocument` scope/agentID — at implementation; `SetScope`
already carries `agentID`, so the field exists server-side). Each row opens
the existing `knowledgeDocTab` preview. The section header carries the
browse affordance (keeps the `knowledge-opener` testid) that swaps in the
existing `KnowledgePanel` in place via the existing `browsingKnowledge` state
— upload and description editing survive without redesign.

### D6 — Buddy tab retirement is a full kind removal

`buddyTab` factory (BuddyPanel.tsx), the `buddy` kind's renderer case, and
`DetailsSection` are deleted; `LibrarySection`/`ComputerSection` move under
the chat components' home area (import direction stays panel-kit-free per
the add-buddy-panel lesson: no takeover-chain imports in the rail graph —
moot once SessionRail stops importing `buddyTab` entirely, which also drops
the last takeover-chain edge from the roster's graph). `panel-buddy` and
`roster-details-*` testids retire; `panel-identity-tab` label grammar is
untouched.

### D7 — Agents menu removal

`Menu` union drops `"agents"`; `App.tsx` menus list, route, and strip-title
logic clean up (the below-lg top bar shares the same list, so it drops
Agents for free). `features/agents/index.tsx` and `AgentCard.tsx` retire;
`AgentConfigPane`, `CreateAgentModal`, `AvatarPicker`, `OnboardingLoader`,
`McpServerList`, `DeleteAgentModal` survive as wizard/pane innards. The
retired `AgentConfigModal` re-export shim goes too. No nav-store request seam
is added — the roster control and the Configure door are the only doors.

### D8 — Scope grammar is already the re-scope story

The home re-scopes by construction: the scope-key effect sweeps session-scoped
tabs and the home re-derives from `activeAgentID`. Sections take the agent id
as a prop and restart their fetch on change (the sections' existing
scope-adjustment pattern). No new state.

## Risks / Trade-offs

- **Config editor at bar width**: the five-tab editor in a ~320–400px column
  is the change's biggest layout risk. Mitigation: the bar is drag-resizable;
  the pane's sections go full-width; tabs wrap. Live smoke judges; a
  tabs-as-select fallback is the contingency.
- **KnowledgeDocument field name** for agent scoping must be verified before
  wiring the filter (server has it — `SetScope(scope, agentID)`).
- **Schedule toggle latency**: toggles are awaited against the binding, not
  optimistic; a slow toggle leaves the switch in its prior state with the
  row inert — matches the skills actions' grammar.
- **Deleting the active agent** from the in-bar editor: the sweep already
  clears tabs and the chat store re-inits; the home's not-found state bridges
  the gap. Existing behavior, re-tested.

## Migration Plan

No persisted-format changes. Order matters only for capture/archive:
`refine-roster-space-search` first (creation path exists before the menu
dies). No data migration; no preference-key changes.

## Open Questions

None — the management relocation, section set, stacked-grammar, and
new-chat/creation placements were locked in exploration (2026-11-20
visualization walk-through).
