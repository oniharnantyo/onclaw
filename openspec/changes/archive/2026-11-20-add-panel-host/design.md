# Design: add-panel-host

## Context

Today the right bar is one 628-line component (`features/chat/components/RightBar.tsx`)
that swaps four states in place (identity island, group island, knowledge
browse, tab strip + renderer), backed by a closed `PanelTab` union in
`features/chat/types.ts`, a static `PANEL_RENDERERS` map, and tab state
embedded in the chat store (`panelTabs`, `activePanelTabID`, three actions,
six reset sites). Two parallel document-preview implementations already
diverged (bar `PdfEmbed` data-URL vs knowledge manager blob-URL), and opening
a preview into a collapsed bar silently updates invisible state
(`sidebarCollapsed` is written only by the header toggle). See proposal.md — Why.

Constraints: pure frontend; no binding regeneration; the `chat-panels` and
`chat-view` specs pin observable behavior (testids, overlay/dock, pinned
identity tab, width persistence); tests must survive the migration.

## Goals / Non-Goals

**Goals**

- A feature-agnostic `features/panel/` kit: shell, open view registry,
  panel store — the seam any feature can plug content into.
- Behavior-preserving migration of chat's bar onto the kit, with exactly one
  behavioral addition: opening a view restores a collapsed host.
- Panel tab state leaves the chat store; the six reset sites collapse into
  one scope-key derivation.

**Non-Goals**

- Browse-as-tab migration (knowledge browse and group settings stay as they
  are); wiring the orphaned `promptDocTab`/`workspaceDirTab` factories.
- The shared `DocumentViewer` (Seam C) and the blob-URL PDF fix.
- Strip liveness/badges (`setTabMeta`), global-scope tenants, parked tabs.
- Split view, tab reordering, tab persistence across restarts.

## Decisions

### D1 — Kit home: `features/panel/`, one-way dependency rule

`features/panel/` (not `components/panel/`): it is a stateful subsystem
(store + registry + host), matching `features/*` organization. Hard rule:
`features/panel` imports only `components/`, `components/ui`, and `lib/` —
never another feature. Everything imports panel; panel imports nothing back
(the same one-way shape as `tools/aui`'s `toolRenderers`). No frontend
arch-lint exists, so the rule is convention + review; the module graph keeps
it checkable.

### D2 — Open tab model: kind + identity + opaque data

`PanelTab` becomes `{ id, kind: string, identity, title, data: unknown }`.
Type safety moves to the factory boundary: each feature keeps typed factories
(`workspaceFileTab(agentID, relPath)` still narrows its own args) returning
`PanelTabInput`; the registered renderer narrows `data` on its side. The
closed union buys nothing across a registry boundary — `toolRenderers` is the
in-repo precedent for exactly this trust model.

Unknown kinds render a not-registered fallback view (title + explanation),
mirroring how hallucinated tool names degrade to an error card instead of
crashing. Registration: `Map<kind, def>` where `set` replaces (idempotent
under HMR re-imports); lookup is synchronous — registration happens at module
init, before first render, so no reactivity machinery is needed for the map
itself.

### D3 — Panel store leaves the chat store; reset sites become one scope key

Tab state (`tabs`, `activeID`, `open/activate/close`) moves to a zustand
store in `features/panel`. The chat store's six `panelTabs: []` reset sites
(session switch, clear, agent switch, group transitions) are replaced by one
effect deriving the scope key — `${agentID}:${sessionID}:${groupID}` — and
calling `setScopeKey`; a change sweeps session-scoped tabs, keeps
global-scoped tabs, and falls the active selection back to the most recent
survivor (or home). Alternative rejected: keeping the state as a chat-store
slice — that preserves the coupling this change exists to remove. A
per-host-instance store factory was considered for future multi-host support
and deliberately deferred: the public API (`setScopeKey`) already models
"which surface am I", so a second host later is a second key, not a redesign.

### D4 — Scope stamped at open, not stored on the def lookup

`open()` stamps `scope` onto the tab from the registry entry. The sweep reads
the tab, not the registry, so swept-tab semantics stay correct even if a
registration changes after opening. Parked-tabs-per-scope (stash and recall
instead of sweep) is the API-stable follow-up: identical
`open/activate/close/setScopeKey` surface, store-internal change only.

### D5 — Home slot contract; group island keeps its swallow, for now

Host props: `home: ReactElement`, `homeTab: { label, ariaLabel }`,
`tabsEnabled?: boolean`, `widthKey?: string` (defaults to today's
`buddies.chatSidebarWidth`). The same home element renders in both places it
appears today — the zero-tab island and the pinned-tab shell — preserving the
shared-element rule (merge-right-bar-previews D3 / add-pinned-identity-tab
D3) that prevents identity drift. The group island maps to
`home={groupIsland}` + `tabsEnabled={false}`, reproducing today's behavior
where a group session suppresses the tab surface entirely; making the group
island tab-compatible is the browse-as-tab follow-up, not this change.

Collapse moves from the chat store into host view state (not persisted
across restarts — same as today). The header toggle imports the panel store.
`open()` un-collapses: activation is always a user gesture from the
transcript side, so auto-restore cannot fight a deliberate collapse.

### D6 — Renderers stay in chat; only the shell and state move

Preview components keep living in `features/chat/components/panelRenderers.tsx`
(they read chat bindings and the workspace jail); `registerChatPanelViews()`
registers the five kinds and is invoked from chat's module init. The chat
factories keep their call sites (`FileChip`, `ChatAssistantMessage`,
`RunSurfaces`, `KnowledgePanel`) and only their return type changes.
Openers swap the chat-store action import for the panel-store action —
mechanical, ~10 files.

### D7 — Tests survive on preserved testids

Every testid carries over verbatim (`chat-right-bar`, `panel-tabs`,
`panel-tab-*`, `panel-tab-close-*`, `panel-identity-tab`, `panel-content`,
`panel-surface`, `sidebar-resize`, `knowledge-opener`, `sidebar-agent-name`,
`sidebar-model`, group island ids). `RightBar.test.tsx`,
`RightBarGroups.test.tsx`, and `panelRenderers.test.tsx` keep their scenarios;
new tests cover the registry (dedup, unknown-kind fallback, idempotent
re-registration), the scope sweep, and collapsed-bar activation.

## Risks / Trade-offs

- [Import cycle chat ↔ panel] → one-way rule (D1); panel's imports are
  auditable in one directory; any cycle fails at module init.
- [HMR double registration] → `Map.set` replaces by kind (D2); dev mode
  (`task dev`) is the primary loop, so this is exercised constantly.
- [Missed chat-store reader during the state move] → TypeScript: the fields
  vanish from `ChatStore`, so every stale reader fails `vp check src` at
  compile time; no silent stragglers.
- [MODIFIED delta drift at archive] → the `chat-panels` delta copies the full
  requirement block with all nine existing scenarios verbatim plus the one
  new scenario; strict validate rejects renamed scenarios and was run green.
- [Global tabs swept by accident] → scope is stamped at open (D4) and only
  session-scope tabs sweep; no global-scope views exist yet, so the sweep is
  exercised by tests before any real tenant depends on it.

## Migration Plan

Single change, pure frontend, no data migration (the width preference key is
unchanged). Implementation order: (1) build `features/panel/` — store,
registry, host (port of the current shell logic); (2) flip `RightBar.tsx` to
compose home content + `<PanelHost/>`; (3) move tab state out of the chat
store, delete the six reset sites, add the scope-key effect; (4) switch the
opener imports; (5) collapse auto-restore + new tests; (6) `gofmt`/`go vet`/
`go test ./...` (no Go changes expected green), `vp check src`, vitest.
Rollback is a single revert.

## Follow-on decisions already explored (inherited by later changes)

Recorded here so the next change does not re-derive them:

- **Browse-as-tab** reverses add-knowledge-corpus's "browsing state does not
  survive opening a document" decision; the reversal is justified by the
  tenant count (four browse surfaces incoming) and must be recorded as a
  reversal in that change's design doc, with the `chat-panels` grammar
  scenarios flipped deliberately.
- **Group island** becomes the home variant for group sessions with
  `tabsEnabled` lifted — group members' trajectories and workspace files
  become openable in-panel.
- **DocumentViewer (Seam C)**: one blob-URL-based viewer (WKWebView refuses
  large `data:` URLs; the corpus admits 20 MiB PDFs and the workspace binary
  read has no cap) shared by the bar and the knowledge manager, killing the
  duplicated toggle/helpers that already diverged.
- **`setTabMeta`** for strip liveness/badges, fed by per-feature sync hooks
  (chat mirrors task entries; trajectory's running state is derivable from
  the store — no polling in the strip). Overflow chevron menu lands with it.
- **Parked tabs** per scope key as the API-stable store-internal upgrade.
- **Proof tenants**: `features/knowledge` owning its browse tab (subtractive
  proof — deletes chat's KnowledgePanel) and/or webhook deliveries
  (global-scope proof — non-chat feature, zero chat imports).

## Open Questions

None blocking. The orphan factories (`promptDocTab`, `workspaceDirTab`)
stay unwired this change by design; their fate is the browse-as-tab
follow-up's decision.
