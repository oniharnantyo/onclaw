/**
 * Panel view registry (add-panel-host, design D2): the open-view seam any
 * feature plugs content into. Views register under a kind key at module
 * init — BEFORE first render — so the lookup stays synchronous and the
 * registry needs no reactivity machinery of its own (the `toolRenderers`
 * trust model: the map is the boundary, the renderer narrows its own data).
 *
 * Registration is `Map.set` by kind: re-registering replaces the prior
 * entry, which keeps dev-mode HMR re-imports idempotent and satisfies the
 * spec's "re-registration is idempotent" scenario without deduping open
 * tabs (tabs reference kinds, never def instances). A tab whose kind has no
 * registration degrades to the not-registered fallback view — title plus an
 * explanation — mirroring how a hallucinated tool name renders an error
 * card instead of crashing the host.
 */
import { createElement } from "react";
import type { ReactElement } from "react";

import type { PanelTab, PanelViewDef } from "./types";

/** The module-level kind → def map. `set` replaces: registration is
 * idempotent under HMR re-imports (design D2). */
const views = new Map<string, PanelViewDef>();

/** The fallback view's testid — the not-registered notice the host renders
 * for a kind with no current registration. */
export const NOT_REGISTERED_TESTID = "panel-view-unregistered";

/**
 * The not-registered view (design D2): renders the tab's title and an
 * explanation instead of failing. The host stays interactive — closing the
 * tab is the way out. Built with `createElement` (no JSX) so this module
 * stays a plain `.ts` file.
 */
function NotRegisteredView({ tab }: { tab: PanelTab }): ReactElement {
  return createElement(
    "div",
    {
      className: "flex flex-col items-center gap-1.5 py-10 text-center",
      "data-testid": NOT_REGISTERED_TESTID,
    },
    createElement(
      "p",
      { className: "text-sm font-medium text-fg2" },
      tab.title
    ),
    createElement(
      "p",
      { className: "max-w-full text-xs text-muted" },
      `No view is registered for "${tab.kind}".`
    )
  );
}

/** Registers (or replaces) the view for the def's kind. Call at module init
 * — before first render — so lookups stay synchronous (design D2). */
export function registerPanelView(def: PanelViewDef): void {
  views.set(def.kind, def);
}

/** The plain (non-hook) lookup the panel store's `open()` uses to stamp a
 * tab's scope at open time (design D4); null when the kind is unregistered.
 */
export function lookupPanelView(kind: string): PanelViewDef | null {
  return views.get(kind) ?? null;
}

/**
 * The render-side lookup: the registered def for `kind`, or the
 * not-registered fallback def (scope "session" — an unregistered tab sweeps
 * with its session, the conservative lifetime). The fallback component
 * renders a notice and never crashes (design D2, spec "Unknown kind renders
 * a fallback").
 */
export function getPanelView(kind: string): PanelViewDef {
  const def = views.get(kind);

  if (def !== undefined) return def;

  return {
    kind,
    component: NotRegisteredView,
    scope: "session",
  };
}
