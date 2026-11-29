/**
 * Panel store (add-panel-host, design D3): the open tabs, the active
 * surface, and the host's collapsed flag — the tab state that used to live
 * in the chat store, now feature-agnostic so any feature can open into the
 * panel host.
 *
 * Panel state is pure view state: opening, raising, closing, sweeping, or
 * collapsing touches nothing the host's consumers own (for chat: the turn
 * lifecycle), so using the panel mid-turn can never interrupt a streaming
 * turn. Tabs live in memory only — they do not persist across restarts
 * (design D5, same as today).
 *
 * Scope grammar (design D3/D4, spec "Panel scope grammar"): the host's
 * consumer derives ONE scope key (for chat: `${agentID}:${sessionID}:$
 * {groupID}`) and calls `setScopeKey` when it changes — a change sweeps
 * session-scoped tabs while global-scoped tabs survive, and the active
 * selection falls back to the most recent survivor, or home when none
 * remain. Swept tabs are simply gone: nothing is parked per key, so they
 * never resurrect when the key returns to a prior value (the API-stable
 * parked-tabs follow-up stays store-internal).
 */
import { create, type StoreApi } from "zustand";

import { lookupPanelView } from "./registry";
import type { PanelTab, PanelTabInput } from "./types";

type PanelSetState = StoreApi<PanelStoreState>["setState"];

type PanelGetState = StoreApi<PanelStoreState>["getState"];

export interface PanelStoreState {
  /** The open tabs in strip order (append order — the pinned home entry
   * always leads the strip, never a tab). */
  tabs: PanelTab[];
  /** The active surface's tab id; null = the consumer's home element. */
  activeID: string | null;
  /** The host's collapsed fold — view state, not persisted (design D5). */
  collapsed: boolean;
  /** The current scope key (design D3); null until the consumer derives it. */
  scopeKey: string | null;

  /**
   * Opens a view (design D2/D4/D5): dedups by identity — an already-open
   * identity is RAISED (set active), never duplicated — else appends with a
   * fresh id and the scope stamped from the kind's registry entry
   * (unregistered kinds degrade to "session"). Opening always un-collapses
   * the host: activation is a user gesture from the transcript side, so the
   * raise cannot fight a deliberate collapse (design D5).
   */
  open: (tab: PanelTabInput) => void;

  /** Activates a tab; null activates the home surface. */
  activate: (id: string | null) => void;

  /** Closes a tab. Closing the active tab raises the last remaining one
   * (home when none remain); closing a background tab keeps the surface. */
  close: (id: string) => void;

  /**
   * Closes every tab whose identity is in `identities` — the kit side of
   * the chat store's deleted-agent sweep (introduced by add-buddy-panel,
   * generalized by refine-right-bar-agent-home design D4): the chat store's
   * init() re-reads the all-agents list — the one seam a deletion reaches —
   * and reads the open tabs' kind + payload there to decide which
   * agent-scoped tabs are stale: their subject agent is missing from the
   * fresh list, so the agent, and every row the tab would read, is gone
   * (the spec's "the tab SHALL close or re-scope when its agent is
   * deleted"). The kit stays feature-agnostic: the caller derives the
   * identities from the open tabs in its own grammar and hands them over;
   * an identity with no open tab closes nothing (the close action's
   * unknown-id grammar). One atomic write, and the active selection falls
   * back per the setScopeKey sweep — a closed active tab raises the most
   * recent survivor (the last append), or home when none remain.
   */
  closeIdentities: (identities: string[]) => void;

  /**
   * Sets the host's scope key (design D3). A CHANGED key sweeps
   * session-scoped tabs (global-scoped survive); if the active tab was
   * swept, the most recent survivor activates, or home when none remain.
   * Home stays home when it was already the surface. Swept tabs never
   * resurrect when the key later returns to a prior value.
   */
  setScopeKey: (key: string | null) => void;

  /** Folds/unfolds the host (view state, design D5). */
  setCollapsed: (collapsed: boolean) => void;
}

/** The tab-id mint (the chat store's `panel-${n}` grammar): a module-level
 * counter keeps ids unique per app run; tests address tabs by position. */
let nextPanelTabID = 0;

function freshTabID(): string {
  nextPanelTabID += 1;

  return `panel-${nextPanelTabID}`;
}

export const usePanelStore = create<PanelStoreState>(
  (set: PanelSetState, get: PanelGetState) => ({
    tabs: [],
    activeID: null,
    collapsed: false,
    scopeKey: null,

    open: (tab: PanelTabInput): void => {
      const existing = get().tabs.find(
        (t: PanelTab) => t.identity === tab.identity
      );

      // Re-activating content whose tab is already open must raise it, not
      // just no-op: the opener click is the activation gesture (the
      // user-reported run-card regression behind the chat store's identical
      // raise).
      if (existing !== undefined) {
        set({ activeID: existing.id, collapsed: false });

        return;
      }

      // D4: scope is stamped at open from the registry entry — the sweep
      // reads the tab, not the registry, so swept-tab semantics stay
      // correct even if a registration changes after opening. An
      // unregistered kind degrades to session scope (the conservative
      // lifetime).
      const scope = lookupPanelView(tab.kind)?.scope ?? "session";

      const opened: PanelTab = { ...tab, id: freshTabID(), scope };

      set((prev: PanelStoreState) => ({
        tabs: [...prev.tabs, opened],
        activeID: opened.id,
        // D5: opening restores a collapsed host instead of silently
        // updating invisible state behind the fold.
        collapsed: false,
      }));
    },

    activate: (id: string | null): void => {
      set({ activeID: id });
    },

    close: (id: string): void => {
      set((prev: PanelStoreState) => {
        const tabs = prev.tabs.filter((t: PanelTab) => t.id !== id);

        // Unknown id: nothing to close, keep the state untouched.
        if (tabs.length === prev.tabs.length) return {};

        return {
          tabs,
          // Closing the active tab raises the last remaining one; closing a
          // background tab (or with home active) keeps the surface.
          activeID:
            prev.activeID === id
              ? (tabs[tabs.length - 1]?.id ?? null)
              : prev.activeID,
        };
      });
    },

    closeIdentities: (identities: string[]): void => {
      set((prev: PanelStoreState) => {
        const kept = prev.tabs.filter(
          (t: PanelTab) => !identities.includes(t.identity)
        );

        // No open identity matched: nothing to close, keep the state
        // untouched (the close action's unknown-id grammar).
        if (kept.length === prev.tabs.length) return {};

        return {
          tabs: kept,
          // The setScopeKey sweep's fallback: a closed active tab raises the
          // most recent survivor — the last append — or home when none
          // remain; home stays home when it was already the surface.
          activeID:
            prev.activeID === null ||
            kept.some((t: PanelTab) => t.id === prev.activeID)
              ? prev.activeID
              : (kept[kept.length - 1]?.id ?? null),
        };
      });
    },

    setScopeKey: (key: string | null): void => {
      // Only a CHANGED key sweeps: re-deriving the same key (a re-render's
      // effect re-run) must not disturb open tabs.
      if (get().scopeKey === key) return;

      set((prev: PanelStoreState) => {
        // Session-scoped tabs sweep; global-scoped tabs survive (design
        // D4: the sweep reads each tab's stamped scope).
        const kept = prev.tabs.filter((t: PanelTab) => t.scope === "global");

        return {
          scopeKey: key,
          tabs: kept,
          // Home stays home; a surviving active tab stays active; a swept
          // active tab falls back to the most recent survivor — the last
          // append — or home when none remain.
          activeID:
            prev.activeID === null ||
            kept.some((t: PanelTab) => t.id === prev.activeID)
              ? prev.activeID
              : (kept[kept.length - 1]?.id ?? null),
        };
      });
    },

    setCollapsed: (collapsed: boolean): void => {
      set({ collapsed });
    },
  })
);
