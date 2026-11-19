# Design

## Context

The panel host already owns the tab shell: the panel store's `open(tab)` (session-scoped tabs, pinned home entry, `panel-tab-*` kit grammar) with precedents for per-surface tabs (knowledge doc tab, identity view, preview sources for workspace files). Every binding the tab needs ships today: `agentsservice.Get` / `ListWorkspaceSkills` / `PromoteWorkspaceSkill` / `DeleteWorkspaceSkill`; `chatservice.ListWorkspace` / `WorkspaceFile` / `WorkspaceFileBinary` / `ComputerScreenshot` / `BeginBrowserTakeover`. The roster rows this tab opens from land with `adopt-single-thread-per-agent` — this change depends on it. See proposal.md for motivation.

## Goals / Non-Goals

**Goals:** one tab where a buddy's identity, skills, and workspace/computer live; composition only.

**Non-Goals:** routines quick-toggles (needs a scheduler enable/disable seam — verify before ever capturing), agent editing (config modal stays authoritative), sessions/history listing, backend changes.

## Decisions

**D1 — One tab kind scoped by agent id, following the knowledge-tab precedent.** The panel store gains a buddy tab carrying the agent id; activating the affordance on a different agent's row re-scopes or stacks per the store's existing session-scoped grammar. Alternative considered: three separate tabs (Details/Library/Computer) — rejected, they share one subject and Grok's grammar keeps them as sections of one surface.

**D2 — Sections read, never write, except through existing skill actions.** Details is a projection of `Get` plus the effective-model resolution the session header already computes. Library's promote/delete call the same bindings the existing skills surface uses, so agent-skills' rules stay the single source of truth. Computer's preview reuses the panel's existing preview-source components rather than a new file renderer.

**D3 — Take control is a door, not a reimplementation.** The peek renders `ComputerScreenshot` and its affordance calls the existing `BeginBrowserTakeover` entry, handing off to the shipped takeover flow (interruptID keying, approval cards). No new control channel.

**D4 — Errors isolate per section.** Each section fetches independently and renders its own error/empty state; a failed Computer listing must not blank Details. Cheap insurance for a three-section surface over four services.

## Risks / Trade-offs

- [Workspace browsing duplicates the artifacts view's job] → The artifacts view stays turn-focused; the tab is agent-focused. Both read the same workspace; no spec overlap.
- [Live peek polls while the tab is hidden] → Reuse the existing screenshot polling seams (identity avatar precedent) and stop when the tab deactivates.
- [Dependency ordering] → Roster affordance lands only after `adopt-single-thread-per-agent`; until then the tab can exist behind the old rail or the change simply applies after it.

## Migration Plan

None — additive frontend surface.

## Open Questions

None.
