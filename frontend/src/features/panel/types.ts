import type { ComponentType } from "react";
import type { LucideIcon } from "lucide-react";

/**
 * Panel kit types (add-panel-host, design D1/D2): the open tab model any
 * feature plugs into the panel host. `features/panel` is the kit home — the
 * one-way dependency rule (D1) lets everything import panel while panel
 * imports only `components/`, `components/ui`, and `lib/`, never another
 * feature.
 *
 * D2 — open tab model: `PanelTab` is a WIDE record (`data: unknown`) because
 * the closed per-kind union buys nothing across a registry boundary (the
 * `toolRenderers` trust model). Type safety moves to the factory boundary:
 * each feature keeps typed factories returning `PanelTabInput`, and the
 * registered renderer narrows `data` on its side.
 */

/**
 * The descriptor a consumer hands to the store's `open()`: which registered
 * view (`kind`), what makes a re-open a raise instead of a duplicate
 * (`identity` — the factory pins it, e.g. `workspace-file:<agentID>:<path>`),
 * the strip's label (`title`), and the opaque view data the registered
 * renderer narrows.
 */
export interface PanelTabInput {
  /** The registered view's kind key (registry.ts). */
  kind: string;
  /** Dedup identity: opening a tab with an already-open identity raises it. */
  identity: string;
  /** The tab strip's label. */
  title: string;
  /** Opaque view data — the registered renderer narrows it. */
  data: unknown;
}

/**
 * One open panel tab: the input plus the store-minted `id` and the scope
 * stamped at open time (design D4) from the kind's registry entry — the
 * scope sweep reads the tab, not the registry, so swept-tab semantics stay
 * correct even if a registration changes after opening.
 */
export interface PanelTab extends PanelTabInput {
  /** Fresh unique id minted by the store's `open()`. */
  id: string;
  /** Tab lifetime: swept when the host's scope key changes ("session") or
   * kept across scope changes ("global"). */
  scope: "session" | "global";
}

/**
 * A registered panel view (add-panel-host, design D2/D6): the renderer a
 * kind's tabs render through, an optional strip icon, and the scope new tabs
 * of this kind are stamped with. Consumers register via
 * `registerPanelView(def)` at module init — registration happens before
 * first render, so the lookup stays synchronous.
 */
export interface PanelViewDef {
  /** The kind key this registration covers (re-registering replaces). */
  kind: string;
  /** Renders one tab's content; narrows `tab.data` on its side (D2). */
  component: ComponentType<{ tab: PanelTab }>;
  /** Optional strip glyph (unused by the host shell today; reserved for
   * strip liveness/badges). */
  icon?: LucideIcon;
  /** The scope tabs of this kind are stamped with at open (design D4). */
  scope: "session" | "global";
}
