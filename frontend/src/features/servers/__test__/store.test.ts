/**
 * Store tests (add-server-switcher tasks 1.2/1.3; client-actions switch
 * add-client-takeover task 3.3): the active-workspace detection computed at
 * load — the entry whose origin equals the window's is active (navigation
 * reloads the page on every switch, so this runs once per load), Local is
 * active when no entry matches, and the client-actions toggle flips through
 * the client with a re-list, landing a refusal in rowError. The client seam
 * is mocked wholesale (the DevicesPane precedent).
 */
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type { GatewayEntry } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import { client } from "../../../lib/client";
import { LOCAL_ID, useServersStore } from "../store";

/** The current listing the mocked client serves. */
let entries: GatewayEntry[];

/** The canned answer of the client-actions flip; rejected when set. */
let flipError: Error | null = null;

vi.mock("../../../lib/client", () => ({
  client: {
    servers: {
      // jsdom's test origin is http://localhost:3000.
      list: vi.fn(async (): Promise<GatewayEntry[]> => entries),
      setClientActions: vi.fn(
        async (id: string, on: boolean): Promise<void> => {
          if (flipError !== null) {
            throw flipError;
          }

          entries = entries.map((entry: GatewayEntry): GatewayEntry => {
            return entry.id === id ? { ...entry, clientActions: on } : entry;
          });
        }
      ),
    },
  },
}));

/** The backend's synthesized Local row plus two stored gateways, one of
 * which lives on this very origin. */
function makeEntries(): GatewayEntry[] {
  return [
    { id: LOCAL_ID, name: "Local", url: "", addedAt: "" },
    {
      id: "gw-remote",
      name: "VPS",
      url: "https://gw.example.com",
      addedAt: "2026-01-01T00:00:00Z",
    },
    {
      id: "gw-home",
      name: "Home",
      url: "http://localhost:3000",
      addedAt: "2026-01-02T00:00:00Z",
    },
  ];
}

beforeEach((): void => {
  entries = makeEntries();
  flipError = null;
  useServersStore.setState({
    entries: [],
    activeId: LOCAL_ID,
    formOpen: false,
    formUrl: "",
    formName: "",
    formBusy: false,
    formError: null,
    rowError: null,
  });
});

describe("servers store load", () => {
  it("marks the entry whose origin matches the window active", async () => {
    await useServersStore.getState().load();

    const state = useServersStore.getState();

    expect(state.entries).toEqual(entries);
    expect(state.activeId).toBe("gw-home");
  });

  it("falls back to Local when no entry matches the window origin", async () => {
    entries = [
      { id: LOCAL_ID, name: "Local", url: "", addedAt: "" },
      {
        id: "gw-remote",
        name: "VPS",
        url: "https://gw.example.com",
        addedAt: "2026-01-01T00:00:00Z",
      },
    ];

    await useServersStore.getState().load();

    expect(useServersStore.getState().activeId).toBe(LOCAL_ID);
  });

  it("never reads the empty-string Local url as an origin match", async () => {
    // window.location.origin is never "", but the guard also keeps a
    // hypothetical origin="" window from matching Local's synthesized row.
    entries = [{ id: LOCAL_ID, name: "Local", url: "", addedAt: "" }];

    await useServersStore.getState().load();

    expect(useServersStore.getState().activeId).toBe(LOCAL_ID);
  });
});

describe("servers store setClientActions", () => {
  it("flips through the client and re-lists so the row reflects the persisted state", async () => {
    await useServersStore.getState().setClientActions("gw-remote", true);

    expect(vi.mocked(client.servers.setClientActions)).toHaveBeenCalledWith(
      "gw-remote",
      true
    );

    const state = useServersStore.getState();

    expect(state.rowError).toBeNull();
    expect(
      state.entries.find((entry: GatewayEntry) => entry.id === "gw-remote")
        ?.clientActions
    ).toBe(true);
  });

  it("lands a refused flip in rowError and leaves the registry view unchanged", async () => {
    flipError = new Error("gateway gw-remote not found");

    await useServersStore.getState().setClientActions("gw-remote", true);

    expect(useServersStore.getState().rowError).toBe(
      "gateway gw-remote not found"
    );
    expect(
      useServersStore
        .getState()
        .entries.find((entry: GatewayEntry) => entry.id === "gw-remote")
        ?.clientActions
    ).toBeUndefined();
  });

  it("clears a stale rowError when the next flip is attempted", async () => {
    useServersStore.setState({ rowError: "stale" });

    await useServersStore.getState().setClientActions("gw-remote", true);

    expect(useServersStore.getState().rowError).toBeNull();
  });
});
