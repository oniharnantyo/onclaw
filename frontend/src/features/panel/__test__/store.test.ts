/**
 * Panel store tests (add-panel-host, task 1.3): the open-tab grammar —
 * dedup-raise by identity (never duplicate), scope stamped at open from the
 * registry (D4), open un-collapses the host (D5), close falls back to the
 * last remaining tab or home, and the scope-key sweep (D3): session tabs
 * sweep, global tabs survive, the active selection falls back to the most
 * recent survivor or home, and swept tabs never resurrect when the key
 * returns to a prior value.
 */
import { beforeEach, describe, expect, it } from "vite-plus/test";

import { registerPanelView } from "../registry";
import { usePanelStore } from "../store";
import type { PanelTab, PanelTabInput } from "../types";

function tab(
  kind: string,
  identity: string,
  title: string = identity
): PanelTabInput {
  return { kind, identity, title, data: { identity } };
}

/** The workspace-file tab shape the chat-side factory builds
 * (panelRenderers.tsx `workspaceFileTab`): the kit's tests keep kinds as
 * opaque strings, so this mirrors the factory's identity grammar — these
 * tests pin the per-agent identity semantics the deleted-agent sweep rides
 * (refine-right-bar-agent-home design D4), and the session lifetime the
 * kind stamps (registered chat-side, the unregistered fallback here — both
 * "session"). */
function wsFileTab(agentID: string, relPath: string): PanelTabInput {
  return {
    kind: "workspace-file",
    identity: `workspace-file:${agentID}:${relPath}`,
    title: relPath,
    data: { agentID, relPath, name: relPath },
  };
}

/** Kinds are unique per suite run: "note" stays unregistered (the session-
 * stamped fallback path) and "kept" registers global. */
const SESSION_KIND = "store-note";

const GLOBAL_KIND = "store-kept";

registerPanelView({
  kind: GLOBAL_KIND,
  component: () => null,
  scope: "global",
});

describe("panel store", () => {
  beforeEach(() => {
    // The store outlives a test: reset the slice between tests (the actions
    // are part of the state and survive the partial merge).
    usePanelStore.setState({
      tabs: [],
      activeID: null,
      collapsed: false,
      scopeKey: null,
    });
  });

  it("appends a new identity, activates it, and stamps the registry scope", () => {
    const store = usePanelStore.getState();

    store.open(tab(SESSION_KIND, "a"));
    store.open(tab(GLOBAL_KIND, "g"));

    const { tabs, activeID } = usePanelStore.getState();

    expect(tabs).toHaveLength(2);
    expect(tabs[0]?.scope).toBe("session");
    expect(tabs[1]?.scope).toBe("global");
    expect(tabs[0]?.id).not.toBe(tabs[1]?.id);
    // The last open is the active surface.
    expect(activeID).toBe(tabs[1]?.id ?? null);
    // The input's shape rides through untouched (title, opaque data).
    expect(tabs[1]?.title).toBe("g");
    expect(tabs[1]?.data).toEqual({ identity: "g" });
  });

  it("raises an already-open identity instead of duplicating it", () => {
    const store = usePanelStore.getState();

    store.open(tab(SESSION_KIND, "a"));
    store.open(tab(SESSION_KIND, "b"));

    const raised = usePanelStore.getState();
    const firstID = raised.tabs[0]?.id ?? null;

    expect(raised.activeID).toBe(raised.tabs[1]?.id ?? null);

    // Re-opening the first identity raises it — no third tab, the original
    // record stays (title/data are not rewritten by a raise).
    store.open(tab(SESSION_KIND, "a", "a rewritten"));

    const after = usePanelStore.getState();

    expect(after.tabs).toHaveLength(2);
    expect(after.activeID).toBe(firstID);
    expect(after.tabs[0]?.title).toBe("a");
  });

  it("un-collapses the host on open — append and raise alike (D5)", () => {
    const store = usePanelStore.getState();

    store.setCollapsed(true);
    store.open(tab(SESSION_KIND, "a"));

    expect(usePanelStore.getState().collapsed).toBe(false);

    // The raise path is an activation gesture too: it must not leave the
    // host folded with the raised tab invisible behind it.
    store.setCollapsed(true);
    store.open(tab(SESSION_KIND, "a"));

    expect(usePanelStore.getState().collapsed).toBe(false);
  });

  it("falls back to the last remaining tab when the active tab closes", () => {
    const store = usePanelStore.getState();

    store.open(tab(SESSION_KIND, "a"));
    store.open(tab(SESSION_KIND, "b"));

    const withTwo = usePanelStore.getState();
    const aID = withTwo.tabs[0]?.id ?? "";
    const bID = withTwo.tabs[1]?.id ?? "";

    store.close(bID);

    expect(usePanelStore.getState().activeID).toBe(aID);

    // Closing the last tab returns home.
    store.close(aID);

    expect(usePanelStore.getState().tabs).toHaveLength(0);
    expect(usePanelStore.getState().activeID).toBeNull();
  });

  it("keeps the surface when a background tab closes, and no-ops unknown ids", () => {
    const store = usePanelStore.getState();

    store.open(tab(SESSION_KIND, "a"));
    store.open(tab(SESSION_KIND, "b"));

    const withTwo = usePanelStore.getState();
    const aID = withTwo.tabs[0]?.id ?? "";

    store.activate(aID);
    store.close("panel-does-not-exist");

    const afterNoop = usePanelStore.getState();

    // Unknown id: nothing closed, the surface untouched.
    expect(afterNoop.tabs).toHaveLength(2);
    expect(afterNoop.activeID).toBe(aID);

    store.close(afterNoop.tabs[1]?.id ?? "");

    expect(usePanelStore.getState().activeID).toBe(aID);
  });

  it("sweeps session tabs on a scope change and keeps global tabs", () => {
    const store = usePanelStore.getState();

    store.setScopeKey("session-1");
    store.open(tab(SESSION_KIND, "a"));
    store.open(tab(GLOBAL_KIND, "g"));
    store.open(tab(SESSION_KIND, "c"));

    const before = usePanelStore.getState();
    const gID = before.tabs[1]?.id ?? "";

    // The active tab ("c") is session-scoped: the sweep sweeps it.
    store.setScopeKey("session-2");

    const after = usePanelStore.getState();

    expect(after.scopeKey).toBe("session-2");
    expect(after.tabs).toHaveLength(1);
    expect(after.tabs[0]?.id).toBe(gID);
    expect(after.tabs[0]?.scope).toBe("global");
    // The swept active tab fell back to the most recent survivor.
    expect(after.activeID).toBe(gID);
  });

  it("falls back to home when a sweep leaves no tab", () => {
    const store = usePanelStore.getState();

    store.setScopeKey("session-1");
    store.open(tab(SESSION_KIND, "a"));

    store.setScopeKey("session-2");

    const after = usePanelStore.getState();

    expect(after.tabs).toHaveLength(0);
    expect(after.activeID).toBeNull();
  });

  it("keeps home active when a sweep runs while home is the surface", () => {
    const store = usePanelStore.getState();

    store.setScopeKey("session-1");
    store.open(tab(GLOBAL_KIND, "g"));
    store.activate(null);

    store.setScopeKey("session-2");

    const after = usePanelStore.getState();

    // The global tab survived, but no active tab was swept: home stays.
    expect(after.tabs).toHaveLength(1);
    expect(after.activeID).toBeNull();
  });

  it("keeps the active tab when it survives the sweep", () => {
    const store = usePanelStore.getState();

    store.setScopeKey("session-1");
    store.open(tab(SESSION_KIND, "a"));
    store.open(tab(GLOBAL_KIND, "g"));

    const withTwo = usePanelStore.getState();
    const gID = withTwo.tabs[1]?.id ?? "";

    store.activate(gID);
    store.setScopeKey("session-2");

    expect(usePanelStore.getState().activeID).toBe(gID);
  });

  it("never resurrects swept tabs when the scope key returns (D3)", () => {
    const store = usePanelStore.getState();

    store.setScopeKey("session-1");
    store.open(tab(SESSION_KIND, "a"));
    store.open(tab(GLOBAL_KIND, "g"));

    store.setScopeKey("session-2");
    expect(usePanelStore.getState().tabs).toHaveLength(1);

    // Back to the swept key: the session tab is simply gone — nothing was
    // parked per key.
    store.setScopeKey("session-1");

    const after = usePanelStore.getState();

    expect(after.tabs).toHaveLength(1);
    expect(after.tabs[0]?.identity).toBe("g");
  });

  it("only sweeps when the key CHANGES — the same key is a no-op", () => {
    const store = usePanelStore.getState();

    store.setScopeKey("session-1");
    store.open(tab(SESSION_KIND, "a"));

    // A re-derived identical key (an effect re-run) must not sweep.
    store.setScopeKey("session-1");

    expect(usePanelStore.getState().tabs).toHaveLength(1);
    expect(usePanelStore.getState().activeID).not.toBeNull();
  });

  it("opens a workspace-file tab scoped by its agent id", () => {
    const store = usePanelStore.getState();

    store.open(wsFileTab("agent-a", "notes.md"));

    const { tabs, activeID } = usePanelStore.getState();

    expect(tabs).toHaveLength(1);
    // The identity pins the agent — re-activating the same agent's file
    // raises, another agent's stacks (asserted below).
    expect(tabs[0]?.identity).toBe("workspace-file:agent-a:notes.md");
    expect(tabs[0]?.data).toEqual({
      agentID: "agent-a",
      relPath: "notes.md",
      name: "notes.md",
    });
    // Session-scoped chat content: swept on a context move like the
    // knowledge tab (asserted below).
    expect(tabs[0]?.scope).toBe("session");
    expect(activeID).toBe(tabs[0]?.id ?? null);
  });

  it("opens another agent's workspace-file tab beside the first instead of re-scoping it", () => {
    const store = usePanelStore.getState();

    store.open(wsFileTab("agent-a", "notes.md"));
    store.open(wsFileTab("agent-b", "notes.md"));

    const { tabs, activeID } = usePanelStore.getState();

    // Per-subject tabs stack (the knowledge-doc grammar): two open tabs,
    // each pinned to its agent's identity, the second activation raised
    // the new one, the first kept its record untouched.
    expect(tabs).toHaveLength(2);
    expect(tabs[0]?.identity).toBe("workspace-file:agent-a:notes.md");
    expect(tabs[0]?.data).toEqual({
      agentID: "agent-a",
      relPath: "notes.md",
      name: "notes.md",
    });
    expect(tabs[1]?.identity).toBe("workspace-file:agent-b:notes.md");
    expect(activeID).toBe(tabs[1]?.id ?? null);

    // Re-activating the first agent's file raises its tab, never
    // duplicates.
    store.open(wsFileTab("agent-a", "notes.md"));

    const raised = usePanelStore.getState();

    expect(raised.tabs).toHaveLength(2);
    expect(raised.activeID).toBe(raised.tabs[0]?.id ?? null);
  });

  it("sweeps the workspace-file tab on a scope change like every session-scoped kind", () => {
    const store = usePanelStore.getState();

    store.setScopeKey("session-1");
    store.open(wsFileTab("agent-a", "notes.md"));
    store.open(tab(GLOBAL_KIND, "g"));

    const before = usePanelStore.getState();
    const gID = before.tabs[1]?.id ?? "";

    store.setScopeKey("session-2");

    const after = usePanelStore.getState();

    // The workspace-file tab is session-scoped chat content: the sweep
    // sweeps it and the active selection falls back to the global survivor.
    expect(after.tabs).toHaveLength(1);
    expect(after.tabs[0]?.id).toBe(gID);
    expect(after.activeID).toBe(gID);
  });

  it("closes a dropped agent's workspace-file identity and leaves every other tab intact", () => {
    const store = usePanelStore.getState();

    // The deleted-agent refresh scenario: workspace-file tabs for two
    // agents plus the chat kinds the sweep must not touch.
    store.open(wsFileTab("agent-a", "notes.md"));
    store.open(wsFileTab("agent-b", "notes.md"));
    store.open(tab(SESSION_KIND, "trajectory:a1:task-1"));
    store.open(tab(GLOBAL_KIND, "g"));

    const before = usePanelStore.getState();
    const bID = before.tabs[1]?.id ?? "";
    const otherID = before.tabs[2]?.id ?? "";
    const gID = before.tabs[3]?.id ?? "";

    // The refreshed agents list dropped agent-a: its workspace-file
    // identity closes.
    store.closeIdentities(["workspace-file:agent-a:notes.md"]);

    const after = usePanelStore.getState();

    // Only the dropped agent's tab is gone — the other agent's
    // workspace-file tab, the other-kind session tab, and the global tab
    // keep their order and their records, and the background close keeps
    // the surface.
    expect(after.tabs.map((t: PanelTab) => t.identity)).toEqual([
      "workspace-file:agent-b:notes.md",
      "trajectory:a1:task-1",
      "g",
    ]);
    expect(after.tabs[0]?.id).toBe(bID);
    expect(after.tabs[1]?.id).toBe(otherID);
    expect(after.tabs[2]?.id).toBe(gID);
    expect(after.activeID).toBe(gID);

    // An identity with no open tab closes nothing.
    store.closeIdentities(["workspace-file:never-opened"]);

    expect(usePanelStore.getState().tabs).toHaveLength(3);
    expect(usePanelStore.getState().activeID).toBe(gID);
  });

  it("falls back to the most recent survivor when a closed identity was active", () => {
    const store = usePanelStore.getState();

    store.open(wsFileTab("agent-a", "notes.md"));
    store.open(wsFileTab("agent-b", "notes.md"));

    const withTwo = usePanelStore.getState();
    const aID = withTwo.tabs[0]?.id ?? "";

    // The dropped agent's tab is the active surface (the last open): the
    // most recent survivor raises — the setScopeKey sweep's fallback.
    store.closeIdentities(["workspace-file:agent-b:notes.md"]);

    expect(usePanelStore.getState().activeID).toBe(aID);

    // Dropping the last remaining identity returns home.
    store.closeIdentities(["workspace-file:agent-a:notes.md"]);

    expect(usePanelStore.getState().tabs).toHaveLength(0);
    expect(usePanelStore.getState().activeID).toBeNull();
  });
});
