/**
 * Registry tests (add-panel-host, task 1.2): registration under a kind key,
 * replacement on re-register (HMR idempotence — `Map.set` never duplicates),
 * and the not-registered fallback lookup (scope "session", a component that
 * renders a notice instead of crashing). The rendered fallback output is
 * covered by PanelHost.test.tsx; this suite owns the map contract.
 */
import { createElement } from "react";
import { describe, expect, it } from "vite-plus/test";

import {
  lookupPanelView,
  NOT_REGISTERED_TESTID,
  registerPanelView,
  getPanelView,
} from "../registry";
import type { PanelTab, PanelViewDef } from "../types";

/** A minimal def for one test's kind; kinds are unique per test so the
 * module-level map never leaks state between tests. Built with
 * `createElement` — this suite is a plain `.ts` file (no JSX). */
function noteDef(
  kind: string,
  scope: "session" | "global" = "session"
): PanelViewDef {
  return {
    kind,
    component: ({ tab }: { tab: PanelTab }) =>
      createElement("div", null, tab.title),
    scope,
  };
}

describe("panel view registry", () => {
  it("returns the registered def for its kind", () => {
    const def = noteDef("registry-note-a");

    registerPanelView(def);

    expect(lookupPanelView("registry-note-a")).toBe(def);
    expect(getPanelView("registry-note-a")).toBe(def);
  });

  it("replaces the registration when a kind is registered again", () => {
    const first = noteDef("registry-note-b");
    const second = { ...first, scope: "global" as const };

    registerPanelView(first);
    registerPanelView(second);

    // Map.set replaced the entry — one def per kind, the latest one wins.
    const looked = lookupPanelView("registry-note-b");

    expect(looked).toBe(second);
    expect(looked).not.toBe(first);
  });

  it("returns a not-registered fallback def for an unknown kind", () => {
    const fallback = getPanelView("registry-never-registered");

    // The fallback is a real def the host can render: session scope (the
    // conservative lifetime) and the shared not-registered component.
    expect(fallback.kind).toBe("registry-never-registered");
    expect(fallback.scope).toBe("session");

    // The component is the one stable fallback function — every unknown
    // kind degrades through the same notice view.
    expect(getPanelView("registry-never-registered").component).toBe(
      fallback.component
    );

    // The store stamps unregistered kinds with the same conservative scope
    // through lookupPanelView's null.
    expect(lookupPanelView("registry-never-registered")).toBeNull();

    // The fallback renders the shared notice testid (the rendered output
    // itself is asserted by PanelHost.test.tsx).
    expect(NOT_REGISTERED_TESTID).toBe("panel-view-unregistered");
  });

  it("stamps a global-scope def's scope through the lookup (D4)", () => {
    const def = noteDef("registry-note-c", "global");

    registerPanelView(def);

    expect(lookupPanelView("registry-note-c")?.scope).toBe("global");
  });
});
