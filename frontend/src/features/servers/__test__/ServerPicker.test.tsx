/**
 * ServerPicker tests (add-server-switcher tasks 1.2–1.4, 2.1/2.4, 3.2;
 * client-actions switch add-client-takeover task 3.3): the desktop-gated
 * rail picker renders Local first with no remove affordance for it, removal
 * exists only for stored gateways, activation navigates through
 * servers.open without touching any other client surface, the connect form
 * refuses an unreachable address pre-save (probe not alive → error, no add
 * call, list unchanged) and on success adds and navigates to the saved
 * entry, the deep link's pending prefill opens the form prefilled with NO
 * code field anywhere (design D4), the servers:connect event prefills or
 * opens blank, the per-gateway client-actions switch renders on gateway
 * rows only and flips through client.servers.setClientActions with a
 * re-list, and browsers render nothing at all. The client seam is mocked
 * wholesale (the DevicesPane precedent); the store resets between cases.
 */
import { act } from "react";
import { fireEvent, screen } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import type {
  ConnectLink,
  ConnectLinkEvent,
  GatewayEntry,
  ProbeResult,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import { ServerPicker } from "../ServerPicker";
import { LOCAL_ID, useServersStore } from "../store";
import { renderUI, setInput } from "./test-utils";
import { usePlatformStore } from "../../../stores/platform";

/** The current registry the mocked client serves; add/remove mutate it. */
let entries: GatewayEntry[];

/** The canned probe answer. */
let probeResult: ProbeResult;

/** The canned pending deep-link prefill. */
let pending: ConnectLink | null;

/** The servers:connect handlers the mocked subscription captured. */
const connectHandlers: ((event: ConnectLinkEvent) => void)[] = [];

vi.mock("../../../lib/client", () => ({
  client: {
    servers: {
      list: vi.fn(async (): Promise<GatewayEntry[]> => entries),
      add: vi.fn(async (name: string, url: string): Promise<GatewayEntry> => {
        const saved: GatewayEntry = {
          id: "gw-new",
          name,
          url,
          addedAt: "",
        };

        entries = [...entries, saved];

        return saved;
      }),
      remove: vi.fn(async (id: string): Promise<void> => {
        entries = entries.filter((entry: GatewayEntry): boolean => {
          return entry.id !== id;
        });
      }),
      probe: vi.fn(async (): Promise<ProbeResult> => probeResult),
      open: vi.fn(async (): Promise<void> => undefined),
      takePendingConnect: vi.fn(
        async (): Promise<ConnectLink | null> => pending
      ),
      setClientActions: vi.fn(
        async (id: string, on: boolean): Promise<void> => {
          // Mirror the backend: the flip persists onto the stored row.
          entries = entries.map((entry: GatewayEntry): GatewayEntry => {
            return entry.id === id ? { ...entry, clientActions: on } : entry;
          });
        }
      ),
    },
    events: {
      onServersConnect: vi.fn(
        (handler: (event: ConnectLinkEvent) => void): (() => void) => {
          connectHandlers.push(handler);

          return (): void => undefined;
        }
      ),
    },
  },
}));

import { client } from "../../../lib/client";

/** Local first, then one stored gateway. */
function makeEntries(): GatewayEntry[] {
  return [
    { id: LOCAL_ID, name: "Local", url: "", addedAt: "" },
    {
      id: "gw-1",
      name: "VPS",
      url: "https://gw.example.com",
      addedAt: "2026-01-01T00:00:00Z",
    },
  ];
}

/**
 * Waits for a test id while interleaving the two act windows React 18 (the
 * @testing-library/react-less setup) needs — the store's init chain only
 * progresses while NO act window is pending, and the state updates those
 * chains queue flush inside the following short act window (the
 * ConnectGate suite's pattern).
 */
async function waitForTestId(testId: string): Promise<HTMLElement> {
  const deadline = Date.now() + 5000;

  for (;;) {
    const found = document.querySelector(`[data-testid="${testId}"]`);

    if (found !== null) {
      // SAFETY: the selector matched a data-testid carrier, which every
      // picker element renders as an HTMLElement.
      return found as HTMLElement;
    }

    if (Date.now() > deadline) {
      throw new Error(`waitForTestId: "${testId}" never appeared`);
    }

    // Yield OUTSIDE act so the pending store chains progress, then flush
    // the React updates they queued inside a short act window.
    await new Promise((resolve: (value: void) => void): void => {
      setTimeout(resolve, 10);
    });
    await act(async (): Promise<void> => {
      await new Promise((resolve: (value: void) => void): void => {
        setTimeout(resolve, 0);
      });
    });
  }
}

/** Waits until the store's init chain has served the mocked list. */
async function waitForEntries(): Promise<void> {
  const deadline = Date.now() + 5000;

  for (;;) {
    if (useServersStore.getState().entries.length > 0) {
      return;
    }

    if (Date.now() > deadline) {
      throw new Error("waitForEntries: the registry was never served");
    }

    await new Promise((resolve: (value: void) => void): void => {
      setTimeout(resolve, 10);
    });
    await act(async (): Promise<void> => {
      await new Promise((resolve: (value: void) => void): void => {
        setTimeout(resolve, 0);
      });
    });
  }
}

/** Opens the picker panel against a loaded registry. */
async function openPanel(): Promise<void> {
  await waitForEntries();
  await act(async (): Promise<void> => {
    fireEvent.click(screen.getByTestId("server-picker"));
  });
}

/** Opens the panel, then the connect form through the add row. */
async function openForm(): Promise<void> {
  await openPanel();
  await act(async (): Promise<void> => {
    fireEvent.click(screen.getByTestId("server-picker-add"));
  });
}

/** Reads one input's current value by its test id. */
function inputValue(testId: string): string {
  // SAFETY: every queried id here names an input element.
  return (screen.getByTestId(testId) as HTMLInputElement).value;
}

/** Every root mounted by the running test; afterEach unmounts them all. */
const views: { unmount: () => Promise<void> }[] = [];

/** Mounts the picker, tracking the root for afterEach cleanup. */
async function mountPicker(): Promise<Awaited<ReturnType<typeof renderUI>>> {
  const view = await renderUI(<ServerPicker />);

  views.push(view);

  return view;
}

beforeEach((): void => {
  // Every test's mount is tracked here and unmounted below: the picker's
  // testids are static, so a leaked mount would shadow the next test's
  // queries (the App suite's explicit-unmount discipline).
  views.length = 0;
  entries = makeEntries();
  probeResult = { alive: true, status: 200 };
  pending = null;
  connectHandlers.length = 0;
  vi.clearAllMocks();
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
  usePlatformStore.setState({ isDesktopApp: true, isMac: false });
});

afterEach(async (): Promise<void> => {
  while (views.length > 0) {
    // SAFETY: every tracked entry came from renderUI, whose unmount
    // resolves after the root is gone.
    await views.pop()!.unmount();
  }
});

describe("ServerPicker", () => {
  it("renders nothing in a browser (the registry is desktop-only)", async () => {
    usePlatformStore.setState({ isDesktopApp: false, isMac: false });

    const { container } = await mountPicker();

    expect(container.childElementCount).toBe(0);
    expect(screen.queryByTestId("server-picker")).toBeNull();
    // The registry was never touched: init is desktop-gated.
    expect(vi.mocked(client.servers.list)).not.toHaveBeenCalled();
  });

  it("renders Local first with no remove affordance, and removal only for gateways", async () => {
    const { container } = await mountPicker();
    await openPanel();

    await waitForTestId("server-picker-entry-local");

    const rows = container.querySelectorAll(
      '[data-testid^="server-picker-entry-"]'
    );

    expect(rows).toHaveLength(2);
    // Local is the backend-synthesized first row, always.
    expect(rows[0]?.getAttribute("data-testid")).toBe(
      "server-picker-entry-local"
    );
    expect(rows[1]?.getAttribute("data-testid")).toBe(
      "server-picker-entry-gw-1"
    );

    // Spec: "Local entry cannot be removed" — no affordance for it, one
    // for the gateway row.
    expect(screen.queryByTestId("server-entry-remove-local")).toBeNull();
    expect(screen.getByTestId("server-entry-remove-gw-1")).toBeTruthy();
  });

  it("removes a gateway row through the client and re-lists", async () => {
    await mountPicker();
    await openPanel();
    await waitForTestId("server-entry-remove-gw-1");

    await act(async (): Promise<void> => {
      fireEvent.click(screen.getByTestId("server-entry-remove-gw-1"));
    });

    await waitForTestId("server-picker-entry-local");
    expect(vi.mocked(client.servers.remove)).toHaveBeenCalledWith("gw-1");
    // Removal re-listed: the gateway row is gone, Local stays.
    expect(screen.queryByTestId("server-picker-entry-gw-1")).toBeNull();
  });

  it("renders the client-actions switch on gateway rows only, default off", async () => {
    await mountPicker();
    await openPanel();
    await waitForTestId("server-entry-client-actions-gw-1");

    // Local is never a bridge caller: no switch for it.
    expect(
      screen.queryByTestId("server-entry-client-actions-local")
    ).toBeNull();

    const toggle = screen.getByTestId("server-entry-client-actions-gw-1");

    expect(toggle.getAttribute("aria-checked")).toBe("false");
  });

  it("toggles a gateway's client-actions switch through the client and reflects the flip", async () => {
    await mountPicker();
    await openPanel();
    await waitForTestId("server-entry-client-actions-gw-1");

    await act(async (): Promise<void> => {
      fireEvent.click(screen.getByTestId("server-entry-client-actions-gw-1"));
    });

    expect(vi.mocked(client.servers.setClientActions)).toHaveBeenCalledWith(
      "gw-1",
      true
    );

    // The re-list reflects the persisted flip.
    await waitForTestId("server-entry-client-actions-gw-1");
    expect(
      screen
        .getByTestId("server-entry-client-actions-gw-1")
        .getAttribute("aria-checked")
    ).toBe("true");
  });

  it("surfaces a refused client-actions flip inline and keeps the row's state", async () => {
    vi.mocked(client.servers.setClientActions).mockRejectedValueOnce(
      new Error("gateway gw-1 not found")
    );

    await mountPicker();
    await openPanel();
    await waitForTestId("server-entry-client-actions-gw-1");

    await act(async (): Promise<void> => {
      fireEvent.click(screen.getByTestId("server-entry-client-actions-gw-1"));
    });

    await waitForTestId("server-row-error");
    expect(screen.getByTestId("server-row-error").textContent).toBe(
      "gateway gw-1 not found"
    );
    // The flip was refused: the switch stays off.
    expect(
      screen
        .getByTestId("server-entry-client-actions-gw-1")
        .getAttribute("aria-checked")
    ).toBe("false");
  });

  it("activates a gateway by calling open with its id and no other mutation", async () => {
    await mountPicker();
    await openPanel();
    const row = await waitForTestId("server-picker-entry-gw-1");

    await act(async (): Promise<void> => {
      fireEvent.click(row);
    });

    const deadline = Date.now() + 5000;

    while (vi.mocked(client.servers.open).mock.calls.length === 0) {
      if (Date.now() > deadline) {
        throw new Error("open was never called");
      }

      await new Promise((resolve: (value: void) => void): void => {
        setTimeout(resolve, 10);
      });
      await act(async (): Promise<void> => {
        await new Promise((resolve: (value: void) => void): void => {
          setTimeout(resolve, 0);
        });
      });
    }

    expect(vi.mocked(client.servers.open)).toHaveBeenCalledWith("gw-1");
    // Activation is pure navigation — no registry mutation fires. (The
    // init-time list/takePendingConnect reads are the only other calls.)
    expect(vi.mocked(client.servers.add)).not.toHaveBeenCalled();
    expect(vi.mocked(client.servers.remove)).not.toHaveBeenCalled();
    expect(vi.mocked(client.servers.probe)).not.toHaveBeenCalled();
  });

  it("activates Local by calling open with the local id", async () => {
    await mountPicker();
    await openPanel();
    const row = await waitForTestId("server-picker-entry-local");

    await act(async (): Promise<void> => {
      fireEvent.click(row);
    });

    const deadline = Date.now() + 5000;

    while (vi.mocked(client.servers.open).mock.calls.length === 0) {
      if (Date.now() > deadline) {
        throw new Error("open was never called");
      }

      await new Promise((resolve: (value: void) => void): void => {
        setTimeout(resolve, 10);
      });
      await act(async (): Promise<void> => {
        await new Promise((resolve: (value: void) => void): void => {
          setTimeout(resolve, 0);
        });
      });
    }

    expect(vi.mocked(client.servers.open)).toHaveBeenCalledWith(LOCAL_ID);
  });

  it("refuses an unreachable address pre-save: probe error, no add call, list unchanged", async () => {
    probeResult = { alive: false, status: 0 };
    await mountPicker();
    await openForm();

    await setInput(
      await waitForTestId("connect-gateway-url"),
      "https://dead.example.com"
    );

    await act(async (): Promise<void> => {
      fireEvent.click(screen.getByTestId("connect-gateway-submit"));
    });

    await waitForTestId("connect-probe-error");

    expect(screen.getByTestId("connect-probe-error").textContent).toBe(
      "Could not reach a buddies gateway at that address."
    );
    // The unreachable entry is NOT saved (task 2.2) and the registry view
    // is unchanged.
    expect(vi.mocked(client.servers.add)).not.toHaveBeenCalled();
    expect(vi.mocked(client.servers.open)).not.toHaveBeenCalled();
    expect(
      document.querySelectorAll('[data-testid^="server-picker-entry-"]')
    ).toHaveLength(2);
  });

  it("adds a reachable gateway and navigates to the saved entry", async () => {
    await mountPicker();
    await openForm();

    await setInput(
      await waitForTestId("connect-gateway-url"),
      "https://gw.example.com"
    );
    await setInput(screen.getByTestId("connect-gateway-name"), "VPS");

    await act(async (): Promise<void> => {
      fireEvent.click(screen.getByTestId("connect-gateway-submit"));
    });

    const deadline = Date.now() + 5000;

    while (vi.mocked(client.servers.open).mock.calls.length === 0) {
      if (Date.now() > deadline) {
        throw new Error("open was never called after add");
      }

      await new Promise((resolve: (value: void) => void): void => {
        setTimeout(resolve, 10);
      });
      await act(async (): Promise<void> => {
        await new Promise((resolve: (value: void) => void): void => {
          setTimeout(resolve, 0);
        });
      });
    }

    expect(vi.mocked(client.servers.add)).toHaveBeenCalledWith(
      "VPS",
      "https://gw.example.com"
    );
    expect(vi.mocked(client.servers.open)).toHaveBeenCalledWith("gw-new");
    // Success closed the form (and the picker panel with it).
    expect(screen.queryByTestId("connect-gateway-url")).toBeNull();
    expect(screen.queryByTestId("server-picker-panel")).toBeNull();
  });

  it("opens the connect form prefilled from the pending deep link with no code field anywhere", async () => {
    pending = { url: "https://gw.example.com", name: "VPS" };

    await mountPicker();

    await waitForTestId("connect-gateway-url");
    expect(inputValue("connect-gateway-url")).toBe("https://gw.example.com");
    expect(inputValue("connect-gateway-name")).toBe("VPS");

    // Design D4: a connect link can only carry {url, name} — there is no
    // pairing-code field to prefill anywhere in the picker surface.
    expect(screen.queryByTestId("connect-code")).toBeNull();
    expect(
      document.querySelector('input[autocomplete="one-time-code"]')
    ).toBeNull();

    const testIds = Array.from(document.querySelectorAll("[data-testid]")).map(
      (element: Element): string => element.getAttribute("data-testid") ?? ""
    );

    expect(
      testIds.some((id: string): boolean => id.toLowerCase().includes("code"))
    ).toBe(false);
  });

  it("prefills on the servers:connect event and opens blank on the empty-url menu signal", async () => {
    await mountPicker();
    await waitForEntries();

    expect(connectHandlers).toHaveLength(1);

    // A deep link: the form opens prefilled.
    await act(async (): Promise<void> => {
      connectHandlers[0]({ url: "https://gw.example.com", name: "VPS" });
    });
    await waitForTestId("connect-gateway-url");
    expect(inputValue("connect-gateway-url")).toBe("https://gw.example.com");
    expect(inputValue("connect-gateway-name")).toBe("VPS");

    // The native menu's Add Gateway… item: empty url — a blank form.
    await act(async (): Promise<void> => {
      connectHandlers[0]({ url: "", name: "" });
    });
    await waitForTestId("connect-gateway-url");
    expect(inputValue("connect-gateway-url")).toBe("");
    expect(inputValue("connect-gateway-name")).toBe("");
  });
});
