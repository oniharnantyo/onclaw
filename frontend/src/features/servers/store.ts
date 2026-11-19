/**
 * Server picker store (add-server-switcher tasks 1.2/2.1, design D7): the
 * desktop workspace switcher's registry view and connect-form state over
 * the client's `servers` group. The registry itself lives in Go (design
 * D7.1) — this store only mirrors what `servers.list()` served.
 *
 * Navigation reloads the page (design D7.4), so the store re-initializes on
 * every workspace switch: `load()` computes the active entry at init time —
 * the entry whose origin equals the window's origin, else Local — and no
 * live origin tracking exists. `open()` simply hands the id to the
 * navigator; the reload rebuilds everything on the other side.
 *
 * The connect-form state deliberately carries NO credential/code field
 * (design D4, D7.2): a connect link can only carry {url, name}, and the
 * one-time pairing code is typed in-page on the remote origin's own
 * ConnectGate after navigation — it never reaches, rides, or persists in
 * this store.
 */
import { create, type StoreApi } from "zustand";

import type { GatewayEntry } from "../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import { client } from "../../lib/client";
import type { ConnectLinkEvent } from "../../lib/events";
import { usePlatformStore } from "../../stores/platform";

/** The synthesized Local entry's id (the backend always serves it first). */
export const LOCAL_ID = "local";

/**
 * The probe-refusal message (task 2.2): an unreachable address is not
 * saved, and the failure surfaces inline in the connect form.
 */
export const PROBE_ERROR_MESSAGE =
  "Could not reach a buddies gateway at that address.";

type ServersSetState = StoreApi<ServersState>["setState"];

type ServersGetState = StoreApi<ServersState>["getState"];

interface ServersState {
  /** Every picker entry, Local first as the backend serves it. */
  entries: GatewayEntry[];
  /** The entry matching the window's origin; Local when none does. */
  activeId: string;
  /** Whether the desktop connect form is on screen. */
  formOpen: boolean;
  /** The connect form's prefilled URL (empty = blank form). */
  formUrl: string;
  /** The connect form's prefilled name (empty = blank field). */
  formName: string;
  /** True while the probe/add/open chain runs on a submit. */
  formBusy: boolean;
  /** The inline submit failure (probe refusal or add error); null when clean. */
  formError: string | null;
  /**
   * The inline failure of the last client-actions toggle (add-client-takeover
   * task 3.3); null when clean. Cleared on the next toggle attempt.
   */
  rowError: string | null;
  /** Re-lists the registry and recomputes the active workspace. */
  load(): Promise<void>;
  /**
   * The connect form's submit chain (task 2.1/2.2): probe first — an
   * unreachable address refuses with PROBE_ERROR_MESSAGE and nothing is
   * saved — then add, reload, close the form, and open the saved entry.
   * Resolves true only when the entry was saved.
   */
  addGateway(name: string, url: string): Promise<boolean>;
  /** Removes one stored entry and re-lists (design D5: local-only). */
  removeGateway(id: string): Promise<void>;
  /**
   * Flips one gateway's client-actions master switch (add-client-takeover
   * task 3.3) and re-lists, so the row reflects the persisted state — the
   * same refresh path Add/Remove use. A refused flip lands in rowError.
   */
  setClientActions(id: string, on: boolean): Promise<void>;
  /** Switches the visible workspace; the webview reloads (design D7.4). */
  openGateway(id: string): Promise<void>;
  /** Opens the connect form prefilled (empty url opens it blank). */
  connect(url: string, name: string): void;
  /** Closes the connect form and clears its draft and failure. */
  closeConnect(): void;
  /**
   * Desktop-gated boot (task 1.2): list + pending-connect prefill + the
   * servers:connect subscription. Browsers never reach the registry — it
   * is a desktop-shell feature (the picker does not even render there).
   */
  init(): Promise<void>;
}

export const useServersStore = create<ServersState>()(
  (set: ServersSetState, get: ServersGetState) => ({
    entries: [],
    activeId: LOCAL_ID,
    formOpen: false,
    formUrl: "",
    formName: "",
    formBusy: false,
    formError: null,
    rowError: null,

    load: async (): Promise<void> => {
      const entries = await client.servers.list();

      // Active-workspace detection runs at init only (navigation reloads the
      // page on every switch, so no live origin tracking exists): the entry
      // whose origin equals the window's is on screen; Local otherwise.
      const active = entries.find(
        (entry: GatewayEntry): boolean =>
          entry.url !== "" && entry.url === window.location.origin
      );

      set({ entries, activeId: active?.id ?? LOCAL_ID });
    },

    addGateway: async (name: string, url: string): Promise<boolean> => {
      if (get().formBusy) {
        return false;
      }

      set({ formBusy: true, formError: null });

      // Probe first (design D7.3): an address with no live buddies pairing
      // surface refuses pre-save — the entry is NOT saved (task 2.2).
      let probe;

      try {
        probe = await client.servers.probe(url);
      } catch (error) {
        // The binding call rejected; its message is all the form can render
        // (the BrowserUsePane precedent's inline narrowing).
        set({
          formBusy: false,
          formError: error instanceof Error ? error.message : String(error),
        });

        return false;
      }

      if (!probe.alive) {
        set({ formBusy: false, formError: PROBE_ERROR_MESSAGE });

        return false;
      }

      let saved: GatewayEntry;

      try {
        saved = await client.servers.add(name, url);
      } catch (error) {
        // The backend refused the save (duplicate origin, blank name); its
        // message surfaces inline the same way.
        set({
          formBusy: false,
          formError: error instanceof Error ? error.message : String(error),
        });

        return false;
      }

      await get().load();
      set({
        formBusy: false,
        formOpen: false,
        formUrl: "",
        formName: "",
        formError: null,
      });
      await get().openGateway(saved.id);

      return true;
    },

    removeGateway: async (id: string): Promise<void> => {
      await client.servers.remove(id);
      await get().load();
    },

    setClientActions: async (id: string, on: boolean): Promise<void> => {
      set({ rowError: null });

      try {
        await client.servers.setClientActions(id, on);
      } catch (error) {
        // The backend refused the flip (Local id, unknown id); its message
        // surfaces inline beside the rows, the form's error pattern.
        set({
          rowError: error instanceof Error ? error.message : String(error),
        });

        return;
      }

      await get().load();
    },

    // No state churn here: the open call navigates the webview and the page
    // reload rebuilds this store on the destination workspace (design D7.4).
    openGateway: async (id: string): Promise<void> => {
      await client.servers.open(id);
    },

    connect: (url: string, name: string): void =>
      set({ formOpen: true, formUrl: url, formName: name, formError: null }),

    closeConnect: (): void =>
      set({
        formOpen: false,
        formUrl: "",
        formName: "",
        formError: null,
      }),

    init: async (): Promise<void> => {
      if (!usePlatformStore.getState().isDesktopApp) {
        return;
      }

      await get().load();

      // Deep-link prefill (task 3.2, design D4): the pending slot carries
      // only {url, name} — fetch-and-clear, so a later init finds it empty.
      const pending = await client.servers.takePendingConnect();

      if (pending !== null) {
        get().connect(pending.url, pending.name);
      }

      // The native menu's Add Gateway… item sends an empty url (blank form);
      // a fresh deep link sends its parsed {url, name} — latest link wins.
      client.events.onServersConnect((event: ConnectLinkEvent): void => {
        get().connect(event.url, event.name);
      });
    },
  })
);

export type { ServersState };
