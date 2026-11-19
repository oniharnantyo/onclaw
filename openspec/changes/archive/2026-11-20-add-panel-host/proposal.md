# Proposal: add-panel-host

## Why

The right bar is the app's densest surface — identity island, group island,
knowledge browse, and five preview tab kinds all live as bespoke branches
inside a 628-line chat-private component (`features/chat/components/RightBar.tsx`)
backed by a closed `PanelTab` union and a static renderer map. Adding any new
content type or tenant means editing chat feature internals, so non-chat
features (knowledge, browser-use, and the gateway roadmap's webhook/scheduler/
telegram surfaces) have no way in. Two defects found during exploration make
the seam work urgent rather than cosmetic: opening a preview into a collapsed
bar succeeds silently into a zero-width aside (nothing appears to happen), and
the bar's PDF embed uses a `data:` URL while the knowledge manager's parallel
preview implementation uses a blob URL — a divergence that breaks large PDFs
in the bar (the corpus gate admits PDFs up to 20 MiB, and the workspace binary
read has no cap at all).

## What Changes

- Extract a feature-agnostic panel kit at `frontend/src/features/panel/`:
  a `PanelHost` aside shell (dock/overlay, drag-resize, collapse, width
  persistence), an open **view registry** (`registerPanelView`/`usePanelView`),
  and a panel store (`open`/`activate`/`close`/`setScopeKey`).
- **Open the tab model**: the closed `PanelTab` union becomes a generic
  `{ kind, identity, title, data }` shape; chat's tab factories keep typed
  arguments and return `PanelTabInput`. View kinds render through registry
  entries; an unknown kind renders a fallback view instead of crashing;
  registration is idempotent (HMR-safe).
- **Panel state leaves the chat store**: six scattered `panelTabs` reset sites
  collapse into one declarative `setScopeKey` derivation; tabs carry a
  `scope` (`session` | `global`) stamped from their view definition, and a
  scope-key change sweeps only session-scoped tabs.
- **Home slot contract**: the identity island and group island become
  chat-provided home content rendered by the host in both places it appears
  today (zero-tab island and pinned home tab). The pinned home tab stays
  non-closable and first; group sessions keep their island exactly as
  today (tabs suppressed while a group is open).
- **Collapsed-bar activation** (bug fix): opening a preview restores a
  collapsed bar instead of silently updating invisible state.
- Behavior otherwise preserved: every testid, the below-xl overlay sheet,
  the keyboard/ARIA tablist grammar, and the "never interrupts a streaming
  turn" guarantee carry over unchanged.

Follow-on roadmap captured here but **not** in this change: browse-as-tab
migration (knowledge browse and group settings become registered tenants,
deleting the bespoke branches and wiring the orphaned `promptDocTab`/
`workspaceDirTab` factories); one shared `DocumentViewer` across the bar and
the knowledge manager (fixes the large-PDF `data:`-URL divergence);
`setTabMeta` strip liveness/badges; a global-scope proof tenant (webhook
deliveries); parked tabs per scope (API-stable store-internal upgrade).

## Capabilities

### New Capabilities

- `panel-host`: the generic right-panel host kit — shell grammar (docked
  resizable column / narrow overlay sheet, collapse, width persistence),
  the open view registry and open tab model, the tab scope grammar, and the
  home slot contract.

### Modified Capabilities

- `chat-panels`: the "Right panel shell" requirement gains collapsed-bar
  activation — opening a preview restores a collapsed bar (new scenario);
  all other shell behavior is preserved through the migration to the
  generic host.

## Impact

- **New code**: `frontend/src/features/panel/` (PanelHost, store, registry,
  types) — imports only `components/ui` + `lib/`, never a feature.
- **Chat migration**: `features/chat/components/RightBar.tsx` becomes a thin
  wrapper (home content + host mount); `panelRenderers.tsx` keeps its
  renderer components and gains a `registerChatPanelViews()` call; the
  `PanelTab` union in `features/chat/types.ts` is replaced by
  `PanelTabInput`; `features/chat/store.ts` loses `panelTabs`/
  `activePanelTabID` and its three actions plus six reset sites; openers
  switch imports: `tools/primitives/FileChip.tsx`,
  `thread/ChatAssistantMessage.tsx`, `run/RunSurfaces.tsx`.
- **Tests**: `__test__/RightBar.test.tsx`, `__test__/RightBarGroups.test.tsx`,
  `components/__test__/panelRenderers.test.tsx` survive on preserved testids
  (`chat-right-bar`, `panel-tabs`, `panel-tab-*`, `panel-content`,
  `panel-surface`, `sidebar-resize`, `panel-identity-tab`, …).
- **No backend changes**, no binding regeneration — pure frontend work.
- **Specs**: `openspec/specs/panel-host/` (new), `openspec/specs/chat-panels/`
  (one modified requirement).
