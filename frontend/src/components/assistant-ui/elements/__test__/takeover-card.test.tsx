/**
 * TakeoverCard tests (add-browser-login-handover task 4.2, spec
 * chat-approvals "Takeover card states"; client path add-client-takeover
 * task 3.2): pending renders the host Approve only where the gateway's
 * capability set advertises `takeover` and the client "Use this computer"
 * only while the availability store's dual gate holds; Approve reaches
 * `client.chat.beginBrowserTakeover` and flips the live-only local state to
 * active (Done/Cancel); the client button hands the launch to the shell's
 * bridge, begins via `beginBrowserTakeoverViaClient` on the shell's ok, and
 * surfaces the mapped refusal line otherwise; Done in client mode posts
 * `takeover-done` and never calls resolveTakeover (the gateway resolves
 * itself); Cancel in client mode posts `takeover-cancel` before resolving
 * "cancelled"; either gate flipping false while pending withdraws the
 * offer and reverts an in-flight launch wait; a resolved receipt renders
 * its wording with no controls.
 *
 * Canvas mode (add-remote-takeover-viewer tasks 3.1–3.4): the streamed
 * takeover mounts only when the host advertises `takeover-remote` AND the
 * begin result carries a stream session id; the lane is the pinned
 * `/v1/takeover/<id>/stream` route with the token fallback; the view state
 * machine runs connecting → live → protected (one reconnect per 1000
 * teardown) → live or ended; pointer/key input is suppressed outside live
 * and echoes the sid with fractions of the last frame's device bounds
 * (pinned wire contract).
 */
import { act } from "react";
import { createElement } from "react";
import { renderUI } from "../../../__test__/test-utils";
import { mockedSurface } from "../../../../features/chat/__test__/test-utils";
import { fireEvent, screen } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";
import { pointerFractions } from "../../../../lib/takeoverStream";

// The Wails runtime seam is mocked wholesale: vi.mock hoists above the
// imports, so the factory keeps its listener registry on itself for the
// tests to drive the shell's client-bridge events through (the
// bridgeClient suite's pattern).
vi.mock("@wailsio/runtime", () => {
  const listeners = new Map<string, Set<(ev: { data: unknown }) => void>>();
  return {
    Events: {
      On: (name: string, handler: (ev: { data: unknown }) => void) => {
        let set = listeners.get(name);
        if (!set) {
          set = new Set();
          listeners.set(name, set);
        }
        set.add(handler);
        return (): void => {
          set.delete(handler);
        };
      },
    },
    __listeners: listeners,
  };
});

import type { Client } from "../../../../lib/client";
import type { InputApproval } from "../../../../features/chat/runtime/mapping";
import { useChatStore } from "../../../../features/chat/store";
import { CapabilitiesProvider } from "../../../../lib/capabilities";
import { setSessionToken, clearSessionToken } from "../../../../lib/deviceSession";
import { useClientTakeoverStore } from "../../../../stores/clientTakeover";

type MockFn = ReturnType<typeof vi.fn>;

// The hoisted state the mocked client reads: the page's gateway capability
// set (mutable per case) — the CapabilitiesProvider mounts against it.
const host = vi.hoisted(() => ({ capabilities: [] as string[] }));

/** The mocked client shape: the three takeover calls, the capability probe
 * the provider reads, and the presence subscription the availability store
 * registers at module init. */
type MockedClient = Client & {
  chat: {
    beginBrowserTakeover: MockFn;
    beginBrowserTakeoverViaClient: MockFn;
    resolveTakeover: MockFn;
  };
  appInfo: { capabilities: MockFn };
  events: { onClientPresence: MockFn };
};

function makeClient(): MockedClient {
  // SAFETY: the literal covers the surface this suite drives; the
  // Client-typed intersection defeats the structural check, so the
  // conversion funnels through the shared mockedSurface bridge.
  return mockedSurface<MockedClient, object>({
    chat: {
      // The real transport shape (add-remote-takeover-viewer): the backend
      // resolves the begin struct on every begin; the headed/client paths
      // carry the empty stream session id.
      beginBrowserTakeover: vi.fn(
        async (): Promise<{ streamSessionID: string }> => ({
          streamSessionID: "",
        })
      ),
      beginBrowserTakeoverViaClient: vi.fn(
        async (): Promise<void> => undefined
      ),
      resolveTakeover: vi.fn(async (): Promise<void> => undefined),
    },
    appInfo: {
      capabilities: vi.fn(async (): Promise<string[]> => host.capabilities),
    },
    events: {
      onClientPresence: vi.fn((): (() => void) => () => undefined),
    },
  });
}

vi.mock("../../../../lib/client", () => ({ client: makeClient() }));

import { client } from "../../../../lib/client";
import { TakeoverCard } from "../takeover-card";

// SAFETY: the client module is mocked with makeClient(), so its runtime
// shape is exactly this mock object.
const mockedClient = client as MockedClient;
const mockedBegin = mockedClient.chat.beginBrowserTakeover;
const mockedBeginViaClient = mockedClient.chat.beginBrowserTakeoverViaClient;
const mockedResolveTakeover = mockedClient.chat.resolveTakeover;

// SAFETY: the runtime module carries the listener registry beside Events.
type RuntimeWithListeners = typeof import("@wailsio/runtime") & {
  __listeners: Map<string, Set<(ev: { data: unknown }) => void>>;
};
const runtime = (await import("@wailsio/runtime")) as RuntimeWithListeners;

/** The desktop host's full capability set — the takeover gate passes. */
const DESKTOP_CAPABILITIES = [
  "clipboard",
  "notifications",
  "takeover",
  "theme",
];

/** A host shape without the takeover capability (a VPS gateway). */
const REDUCED_CAPABILITIES = ["notifications"];

function takeoverApproval(extra: Partial<InputApproval> = {}): InputApproval {
  return {
    id: "int-2",
    prompt: "Sign-in is blocked — take over?",
    display: "decision",
    attention: "takeover",
    ...extra,
  };
}

/** Flushes pending microtasks/timers inside an act window so the
 * provider's capability read and store-driven re-renders land. */
async function flush(): Promise<void> {
  await act(async (): Promise<void> => {
    await new Promise((resolve: (value: void) => void): void => {
      setTimeout(resolve, 0);
    });
  });
}

async function click(testId: string): Promise<void> {
  await act(async () => {
    fireEvent.click(screen.getByTestId(testId));
  });
}

/** Delivers one client-bridge result through the mocked runtime channel. */
function deliverResult(result: {
  requestId: string;
  ok: boolean;
  reasonCode?: string;
}): void {
  for (const handler of runtime.__listeners.get("client-bridge:result") ?? []) {
    handler({ data: result });
  }
}

/** The envelopes the shell's postMessage seam received, decoded. */
function sentEnvelopes(): Record<string, unknown>[] {
  const w = window as unknown as {
    webkit?: {
      messageHandlers?: { external?: { postMessage?: MockFn } };
    };
  };

  const calls = w.webkit?.messageHandlers?.external?.postMessage?.mock.calls ?? [];

  // SAFETY: every entry is a JSON string the sender serialized.
  return calls.map(
    (call: unknown[]): Record<string, unknown> =>
      JSON.parse(call[0] as string) as Record<string, unknown>
  );
}

/** Installs the WebKit send seam with a recording spy and the session
 * token the shell requires on every envelope. */
function stubBridge(): void {
  setSessionToken("tok-1");
  (window as unknown as Record<string, unknown>).webkit = {
    messageHandlers: {
      external: { postMessage: vi.fn() },
    },
  };
}

/** Every root mounted by the running test; afterEach unmounts them all. */
const views: { unmount: () => Promise<void> }[] = [];

/** Mounts the card under the capability provider (the app shell's
 * arrangement), tracking the root for afterEach cleanup. */
async function renderCard(
  approval: InputApproval
): Promise<Awaited<ReturnType<typeof renderUI>>> {
  const view = await renderUI(
    createElement(CapabilitiesProvider, null, createElement(TakeoverCard, { approval }))
  );

  views.push(view);
  await flush();

  return view;
}

/** Unmounts a tracked view early (multi-card cases) so the next mount's
 * static testids stay unique; afterEach will not re-unmount it. */
async function unmountCard(
  view: Awaited<ReturnType<typeof renderUI>>
): Promise<void> {
  const idx = views.indexOf(view);

  if (idx >= 0) views.splice(idx, 1);

  await view.unmount();
}

beforeEach(async () => {
  vi.clearAllMocks();
  host.capabilities = [...DESKTOP_CAPABILITIES];
  stubBridge();

  await act(async () => {
    useChatStore.setState({
      activeAgentID: "a1",
      activeSessionID: "s1",
      entries: [],
      busy: true,
    });
    useClientTakeoverStore.setState({
      clientBridgeActions: false,
      gatewayClientTakeover: false,
    });
  });
});

afterEach(async (): Promise<void> => {
  while (views.length > 0) {
    // SAFETY: every tracked entry came from renderUI, whose unmount
    // resolves after the root is gone.
    await views.pop()!.unmount();
  }

  clearSessionToken();
  delete (window as unknown as Record<string, unknown>).webkit;
});

describe("the takeover card (task 4.2)", () => {
  it("renders Approve/Cancel while pending", async () => {
    await renderCard(takeoverApproval());

    const card = screen.getByTestId("takeover-card");

    expect(card.getAttribute("data-takeover-state")).toBe("pending");
    expect(screen.getByTestId("takeover-approve")).toBeTruthy();
    expect(screen.getByTestId("takeover-cancel")).toBeTruthy();
    expect(screen.queryByTestId("takeover-done")).toBeNull();
    // The client path is dual-gated: gates off, no offer.
    expect(screen.queryByTestId("takeover-card-use-client")).toBeNull();
  });

  it("Approve calls beginBrowserTakeover and flips the card to active", async () => {
    await renderCard(takeoverApproval());

    await click("takeover-approve");

    expect(mockedBegin).toHaveBeenCalledTimes(1);
    expect(mockedBegin).toHaveBeenCalledWith("s1", "int-2");

    const card = screen.getByTestId("takeover-card");

    expect(card.getAttribute("data-takeover-state")).toBe("active");
    expect(screen.getByTestId("takeover-done")).toBeTruthy();
    expect(screen.queryByTestId("takeover-approve")).toBeNull();

    await flush();
  });

  it("Done from active resolves the takeover as completed", async () => {
    await renderCard(takeoverApproval());

    await click("takeover-approve");
    await click("takeover-done");

    expect(mockedResolveTakeover).toHaveBeenCalledTimes(1);
    expect(mockedResolveTakeover).toHaveBeenCalledWith(
      "s1",
      "int-2",
      "completed"
    );

    await flush();
  });

  it("Cancel from pending resolves the takeover as cancelled", async () => {
    await renderCard(takeoverApproval());

    await click("takeover-cancel");

    expect(mockedResolveTakeover).toHaveBeenCalledWith("s1", "int-2", "cancelled");

    await flush();
  });

  it("Cancel from active also resolves the takeover as cancelled", async () => {
    await renderCard(takeoverApproval());

    await click("takeover-approve");
    await click("takeover-cancel");

    expect(mockedResolveTakeover).toHaveBeenCalledWith("s1", "int-2", "cancelled");

    await flush();
  });

  it("renders the completed receipt with no controls", async () => {
    await renderCard(
      takeoverApproval({ receipt: { outcome: "completed" } })
    );

    const card = screen.getByTestId("takeover-card");

    expect(card.getAttribute("data-takeover-state")).toBe("resolved");
    expect(screen.getByTestId("takeover-receipt").textContent).toBe(
      "Handed over — take a fresh snapshot"
    );
    expect(screen.queryByTestId("takeover-approve")).toBeNull();
    expect(screen.queryByTestId("takeover-done")).toBeNull();
    expect(screen.queryByTestId("takeover-cancel")).toBeNull();
  });

  it("renders the cancelled and expired receipts with their own wording", async () => {
    const cancelled = await renderCard(
      takeoverApproval({ receipt: { outcome: "cancelled" } })
    );

    expect(screen.getByTestId("takeover-receipt").textContent).toBe("Cancelled");

    await unmountCard(cancelled);

    const expired = await renderCard(
      takeoverApproval({ receipt: { outcome: "expired" } })
    );

    expect(screen.getByTestId("takeover-receipt").textContent).toBe(
      "Expired — the agent can re-request"
    );

    await unmountCard(expired);
  });

  it("surfaces a failed begin as an error and stays pending", async () => {
    mockedBegin.mockRejectedValueOnce(new Error("Takeover refused"));

    await renderCard(takeoverApproval());

    await click("takeover-approve");

    expect(screen.getByTestId("takeover-error").textContent).toBe(
      "Takeover refused"
    );
    expect(
      screen.getByTestId("takeover-card").getAttribute("data-takeover-state")
    ).toBe("pending");

    await flush();
  });
});

describe("the takeover card's capability gate (add-client-takeover task 3.2)", () => {
  it("hides Approve on a host without the takeover capability", async () => {
    host.capabilities = [...REDUCED_CAPABILITIES];

    await renderCard(takeoverApproval());

    // A VPS relaunch would fail server-side: no Approve — the card falls
    // back to its non-actionable pending presentation (Cancel remains).
    expect(screen.queryByTestId("takeover-approve")).toBeNull();
    expect(screen.queryByTestId("takeover-card-use-client")).toBeNull();
    expect(screen.getByTestId("takeover-cancel")).toBeTruthy();
    expect(
      screen.getByTestId("takeover-card").getAttribute("data-takeover-state")
    ).toBe("pending");
  });

  it("offers Use this computer only while the dual gate holds", async () => {
    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({
        clientBridgeActions: true,
        gatewayClientTakeover: true,
      });
    });

    await renderCard(takeoverApproval());

    expect(screen.getByTestId("takeover-card-use-client")).toBeTruthy();
    expect(screen.getByTestId("takeover-approve")).toBeTruthy();

    await flush();
  });

  it("offers the client path alone on a capability-less host with the dual gate on", async () => {
    host.capabilities = [...REDUCED_CAPABILITIES];

    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({
        clientBridgeActions: true,
        gatewayClientTakeover: true,
      });
    });

    await renderCard(takeoverApproval());

    expect(screen.getByTestId("takeover-card-use-client")).toBeTruthy();
    expect(screen.queryByTestId("takeover-approve")).toBeNull();
  });

  it("withdraws the offer the moment either gate flips false", async () => {
    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({
        clientBridgeActions: true,
        gatewayClientTakeover: true,
      });
    });

    await renderCard(takeoverApproval());
    expect(screen.getByTestId("takeover-card-use-client")).toBeTruthy();

    // The gateway's goodbye.
    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({ gatewayClientTakeover: false });
    });
    await flush();
    expect(screen.queryByTestId("takeover-card-use-client")).toBeNull();

    // The bridge's re-announce restores it...
    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({ gatewayClientTakeover: true });
    });
    await flush();
    expect(screen.getByTestId("takeover-card-use-client")).toBeTruthy();

    // ...and the shell's withdrawal hides it again.
    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({ clientBridgeActions: false });
    });
    await flush();
    expect(screen.queryByTestId("takeover-card-use-client")).toBeNull();
  });

  it("shows the cookies-only fine print only while the client path is in play", async () => {
    await renderCard(takeoverApproval());

    // Host path only: no fine print.
    expect(screen.queryByText(/Sign-in cookies return to the gateway/)).toBeNull();

    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({
        clientBridgeActions: true,
        gatewayClientTakeover: true,
      });
    });
    await flush();

    expect(screen.queryByText(/Sign-in cookies return to the gateway/)).not.toBeNull();
  });
});

describe("the takeover card's client flow (add-client-takeover task 3.2)", () => {
  function gateOn(): Promise<void> {
    return act(async (): Promise<void> => {
      useClientTakeoverStore.setState({
        clientBridgeActions: true,
        gatewayClientTakeover: true,
      });
    });
  }

  /** Gates on, mounts, and clicks Use this computer on an approval that
   * carries the sign-in origin. Returns the mounted view. */
  async function launchFromCard(origin?: string): Promise<Awaited<
    ReturnType<typeof renderUI>
  >> {
    await gateOn();

    const approval = takeoverApproval(
      origin === undefined ? {} : { origin }
    );

    const view = await renderCard(approval);
    await click("takeover-card-use-client");

    return view;
  }

  it("sends the takeover-launch envelope with the interrupt id and the origin, and waits", async () => {
    await launchFromCard("https://gw.example.com/signin");

    const envelopes = sentEnvelopes();

    expect(envelopes).toHaveLength(1);
    expect(envelopes[0]?.type).toBe("takeover-launch");
    expect(envelopes[0]?.requestId).toBe("int-2");
    expect(envelopes[0]?.url).toBe("https://gw.example.com/signin");

    // Optimistic wait: the button disables into its waiting state.
    const button = screen.getByTestId("takeover-card-use-client");

    expect((button as HTMLButtonElement).disabled).toBe(true);
    expect(button.textContent).toContain("Waiting for this computer");
    // No session held yet: the begin call only fires on the shell's ok.
    expect(mockedBeginViaClient).not.toHaveBeenCalled();
  });

  it("omits the url field when the card has no origin", async () => {
    await launchFromCard();

    const envelopes = sentEnvelopes();

    expect(envelopes).toHaveLength(1);
    expect("url" in envelopes[0]).toBe(false);
  });

  it("begins via the client on the shell's ok and flips active", async () => {
    await launchFromCard();

    deliverResult({ requestId: "int-2", ok: true });
    await flush();

    expect(mockedBeginViaClient).toHaveBeenCalledTimes(1);
    expect(mockedBeginViaClient).toHaveBeenCalledWith("s1", "int-2");
    expect(
      screen.getByTestId("takeover-card").getAttribute("data-takeover-state")
    ).toBe("active");
    expect(screen.getByTestId("takeover-done")).toBeTruthy();
  });

  it("reverts with the mapped refusal on the shell's no", async () => {
    await launchFromCard();

    deliverResult({
      requestId: "int-2",
      ok: false,
      reasonCode: "consent-declined",
    });
    await flush();

    expect(mockedBeginViaClient).not.toHaveBeenCalled();
    expect(screen.getByTestId("takeover-error").textContent).toBe(
      "Declined on this computer"
    );

    const button = screen.getByTestId("takeover-card-use-client");

    expect((button as HTMLButtonElement).disabled).toBe(false);
    expect(button.textContent).toContain("Use this computer");
  });

  it("maps the remaining refusal codes without printing raw codes", async () => {
    // One launch per code: a reverted card ignores later results, so each
    // refusal rides its own fresh wait.
    const cases = [
      { code: "busy", want: "Another client action is in progress" },
      {
        code: "launch-failed",
        want: "This computer could not complete the handover",
      },
      {
        code: "mystery",
        want: "This computer could not complete the handover",
      },
    ];

    for (const tc of cases) {
      const view = await launchFromCard();

      deliverResult({ requestId: "int-2", ok: false, reasonCode: tc.code });
      await flush();

      const line = screen.getByTestId("takeover-error").textContent;

      expect(line).toBe(tc.want);
      expect(line).not.toContain(tc.code);

      await unmountCard(view);
    }
  });

  it("reverts an in-flight launch wait when the gate withdraws mid-flight", async () => {
    await launchFromCard();

    // The shell withdraws while the person has not answered consent.
    await act(async (): Promise<void> => {
      useClientTakeoverStore.setState({ clientBridgeActions: false });
    });
    await flush();

    expect(screen.queryByTestId("takeover-card-use-client")).toBeNull();

    // The stale ok must not hold the session.
    deliverResult({ requestId: "int-2", ok: true });
    await flush();

    expect(mockedBeginViaClient).not.toHaveBeenCalled();
    expect(
      screen.getByTestId("takeover-card").getAttribute("data-takeover-state")
    ).toBe("pending");
  });

  it("ignores results addressed to another card's request", async () => {
    await launchFromCard();

    deliverResult({ requestId: "other-int", ok: true });
    await flush();

    expect(mockedBeginViaClient).not.toHaveBeenCalled();
    expect(
      (screen.getByTestId("takeover-card-use-client") as HTMLButtonElement)
        .disabled
    ).toBe(true);
  });

  it("sends takeover-done in client mode and waits for the gateway's own resolution", async () => {
    await launchFromCard();

    deliverResult({ requestId: "int-2", ok: true });
    await flush();
    await click("takeover-done");

    const envelopes = sentEnvelopes();

    expect(envelopes.some((e: Record<string, unknown>) => e.type === "takeover-done")).toBe(true);
    // The contract: a successful client-mode delivery is resolved by the
    // GATEWAY — the card never calls resolveTakeover for it.
    expect(mockedResolveTakeover).not.toHaveBeenCalled();

    // The gateway accepted the delivery (the shell's ok): the card parks in
    // its waiting-for-receipt state while the normal session event flow
    // brings the resolution.
    deliverResult({ requestId: "int-2", ok: true });
    await flush();

    expect(screen.getByTestId("takeover-waiting")).toBeTruthy();
    expect(screen.queryByTestId("takeover-done")).toBeNull();
    expect(screen.queryByTestId("takeover-cancel")).toBeNull();
  });

  it("re-enables Done and Cancel when the delivery is refused", async () => {
    await launchFromCard();

    deliverResult({ requestId: "int-2", ok: true });
    await flush();
    await click("takeover-done");

    deliverResult({
      requestId: "int-2",
      ok: false,
      reasonCode: "client-actions-disabled",
    });
    await flush();

    expect(screen.getByTestId("takeover-error").textContent).toBe(
      "Client actions are off"
    );
    // Retry is possible; the session is still held.
    expect((screen.getByTestId("takeover-done") as HTMLButtonElement).disabled).toBe(false);
    expect((screen.getByTestId("takeover-cancel") as HTMLButtonElement).disabled).toBe(false);

    // The ordinary Cancel still releases the session.
    await click("takeover-cancel");

    expect(mockedResolveTakeover).toHaveBeenCalledWith("s1", "int-2", "cancelled");
  });

  it("cancels through the bridge first, then resolves cancelled", async () => {
    await launchFromCard();

    deliverResult({ requestId: "int-2", ok: true });
    await flush();

    const order: string[] = [];

    // Tag the bridge send and the resolve with a shared ordering log,
    // attached only now so the launch envelope stays out of the assertion.
    (
      (window as unknown as Record<string, unknown>).webkit as unknown as {
        messageHandlers: { external: { postMessage: MockFn } };
      }
    ).messageHandlers.external.postMessage.mockImplementation(
      (envelope: string): void => {
        order.push(`bridge:${JSON.parse(envelope).type as string}`);
      }
    );
    mockedResolveTakeover.mockImplementation(async (): Promise<void> => {
      order.push("resolve:cancelled");

      return;
    });

    await click("takeover-cancel");

    expect(order).toEqual(["bridge:takeover-cancel", "resolve:cancelled"]);
    expect(mockedResolveTakeover).toHaveBeenCalledWith("s1", "int-2", "cancelled");
  });
});

describe("the canvas coordinate mapping (add-remote-takeover-viewer task 3.4)", () => {
  it("maps canvas pixels to last-frame fractions across aspect, letterbox, and device-pixel cases", () => {
    // Each case: the last frame's device bounds, the canvas display box,
    // the canvas pixel probed, and the expected xf/yf fractions.
    const cases = [
      // True-aspect fit: a 16:9 frame in a 16:9 box fills it exactly.
      {
        meta: { deviceWidth: 1280, deviceHeight: 720 },
        box: [320, 180],
        at: [0, 0],
        want: [0, 0],
      },
      {
        meta: { deviceWidth: 1280, deviceHeight: 720 },
        box: [320, 180],
        at: [160, 90],
        want: [0.5, 0.5],
      },
      {
        meta: { deviceWidth: 1280, deviceHeight: 720 },
        box: [320, 180],
        at: [320, 180],
        want: [1, 1],
      },
      // Device-pixel: a 2x-resolution frame in the same box maps by
      // fraction identically — the bounds cancel through the drawn rect.
      {
        meta: { deviceWidth: 2560, deviceHeight: 1440 },
        box: [320, 180],
        at: [160, 90],
        want: [0.5, 0.5],
      },
      // Letterboxed wide: a 16:9 frame in a 16:10 box centers vertically
      // (10px bars top and bottom).
      {
        meta: { deviceWidth: 1920, deviceHeight: 1080 },
        box: [320, 200],
        at: [160, 100],
        want: [0.5, 0.5],
      },
      {
        meta: { deviceWidth: 1920, deviceHeight: 1080 },
        box: [320, 200],
        at: [0, 10],
        want: [0, 0],
      },
      {
        meta: { deviceWidth: 1920, deviceHeight: 1080 },
        box: [320, 200],
        at: [160, 190],
        want: [0.5, 1],
      },
      // Letterboxed tall: a portrait frame in a 16:9 box centers
      // horizontally (drawn width 101.25, 109.375 side bars).
      {
        meta: { deviceWidth: 720, deviceHeight: 1280 },
        box: [320, 180],
        at: [160, 90],
        want: [0.5, 0.5],
      },
      {
        meta: { deviceWidth: 720, deviceHeight: 1280 },
        box: [320, 180],
        at: [109.375, 90],
        want: [0, 0.5],
      },
      // Out-of-frame positions clamp to the frame edge.
      {
        meta: { deviceWidth: 1280, deviceHeight: 720 },
        box: [320, 180],
        at: [-40, 90],
        want: [0, 0.5],
      },
      {
        meta: { deviceWidth: 1280, deviceHeight: 720 },
        box: [320, 180],
        at: [400, 300],
        want: [1, 1],
      },
    ];

    for (const tc of cases) {
      const got = pointerFractions(
        tc.at[0] as number,
        tc.at[1] as number,
        tc.meta,
        tc.box[0] as number,
        tc.box[1] as number
      );

      expect(got.xf).toBeCloseTo(tc.want[0] as number, 10);
      expect(got.yf).toBeCloseTo(tc.want[1] as number, 10);
    }
  });

  it("refuses to map against a zero-dimension frame or a zero display box", () => {
    expect(
      pointerFractions(10, 10, { deviceWidth: 0, deviceHeight: 0 }, 320, 180)
    ).toEqual({ xf: 0, yf: 0 });
    expect(
      pointerFractions(
        10,
        10,
        { deviceWidth: 1280, deviceHeight: 720 },
        0,
        0
      )
    ).toEqual({ xf: 0, yf: 0 });
  });
});

describe("the takeover card's canvas mode (add-remote-takeover-viewer tasks 3.1-3.4)", () => {
  /** The desktop set plus the streamed-takeover capability (design D5). */
  const STREAM_CAPABILITIES = [...DESKTOP_CAPABILITIES, "takeover-remote"];

  /** One wire frame: [0x01][u32 BE width][u32 BE height][JPEG bytes]. */
  function frameBytes(width: number, height: number): ArrayBuffer {
    const buffer = new ArrayBuffer(16);
    const view = new DataView(buffer);

    view.setUint8(0, 0x01);
    view.setUint32(1, width, false);
    view.setUint32(5, height, false);

    return buffer;
  }

  /** The seam the card's `new WebSocket` resolves against: instances are
   * recorded for the tests to drive open/message/close by hand. */
  class MockWebSocket {
    static instances: MockWebSocket[] = [];
    static readonly CONNECTING = 0;
    static readonly OPEN = 1;
    static readonly CLOSED = 3;

    readonly url: string;
    binaryType = "blob";
    readyState = MockWebSocket.CONNECTING;
    sent: string[] = [];
    onopen: (() => void) | null = null;
    onmessage: ((ev: { data: unknown }) => void) | null = null;
    onclose: ((ev: { code: number }) => void) | null = null;
    onerror: (() => void) | null = null;

    constructor(url: string) {
      this.url = url;
      MockWebSocket.instances.push(this);
    }

    send(data: string): void {
      this.sent.push(data);
    }

    close(): void {
      this.readyState = MockWebSocket.CLOSED;
    }

    open(): void {
      this.readyState = MockWebSocket.OPEN;
      this.onopen?.();
    }

    message(data: unknown): void {
      this.onmessage?.({ data });
    }

    closeFromServer(code: number): void {
      this.readyState = MockWebSocket.CLOSED;
      this.onclose?.({ code });
    }

    /** A failed handshake (the lane's 404): error, then close, never open. */
    failHandshake(): void {
      this.readyState = MockWebSocket.CLOSED;
      this.onerror?.();
      this.onclose?.({ code: 1006 });
    }
  }

  function chipState(): string | null {
    return screen
      .getByTestId("takeover-stream-state")
      .getAttribute("data-stream-state");
  }

  /** jsdom reports zero rects; the card needs a real display box for the
   * coordinate mapping (a 320x180 canvas over a 16:9 frame). */
  function stubCanvasRect(width = 320, height = 180): void {
    const canvas = screen.getByTestId(
      "takeover-canvas"
    ) as unknown as HTMLCanvasElement;

    canvas.getBoundingClientRect = (): DOMRect =>
      ({
        left: 0,
        top: 0,
        width,
        height,
        x: 0,
        y: 0,
        right: width,
        bottom: height,
        toJSON: (): DOMRectInit => ({ x: 0, y: 0, width, height }),
      }) as DOMRect;
  }

  /** Every state-changing socket drive rides act so React's updates flush
   * without warnings, mirroring the harness's flush(). */
  async function wsOpen(ws: MockWebSocket): Promise<void> {
    await act(async (): Promise<void> => {
      ws.open();
    });
  }

  async function wsMessage(
    ws: MockWebSocket,
    width: number,
    height: number
  ): Promise<void> {
    await act(async (): Promise<void> => {
      ws.message(frameBytes(width, height));
    });
  }

  async function wsClose(ws: MockWebSocket, code: number): Promise<void> {
    await act(async (): Promise<void> => {
      ws.closeFromServer(code);
    });
  }

  async function wsFail(ws: MockWebSocket): Promise<void> {
    await act(async (): Promise<void> => {
      ws.failHandshake();
    });
  }

  /** Approves on a streaming-capable host whose begin issues the stream
   * session, leaving the card in canvas mode's connecting state. */
  async function beginCanvasMode(): Promise<{
    ws: MockWebSocket;
    view: Awaited<ReturnType<typeof renderUI>>;
  }> {
    host.capabilities = [...STREAM_CAPABILITIES];
    mockedBegin.mockResolvedValueOnce({ streamSessionID: "ts-1" });

    const view = await renderCard(takeoverApproval());
    await click("takeover-approve");
    await flush();

    expect(MockWebSocket.instances).toHaveLength(1);

    return { ws: MockWebSocket.instances[0] as MockWebSocket, view };
  }

  /** beginCanvasMode plus a live frame: socket open, first frame in. */
  async function beginToLive(): Promise<{
    ws: MockWebSocket;
    view: Awaited<ReturnType<typeof renderUI>>;
  }> {
    const begun = await beginCanvasMode();

    stubCanvasRect();
    await wsOpen(begun.ws);
    await wsMessage(begun.ws, 1280, 720);
    await flush();

    expect(chipState()).toBe("live");

    return begun;
  }

  beforeEach((): void => {
    MockWebSocket.instances = [];
    vi.stubGlobal("WebSocket", MockWebSocket as unknown as typeof WebSocket);
  });

  afterEach((): void => {
    vi.unstubAllGlobals();
  });

  it("mounts the canvas mode only when the capability is advertised AND begin issued a stream session", async () => {
    const { ws } = await beginCanvasMode();

    expect(
      screen.getByTestId("takeover-card").getAttribute("data-takeover-state")
    ).toBe("active");
    expect(screen.getByTestId("takeover-stream")).toBeTruthy();
    expect(screen.getByTestId("takeover-canvas")).toBeTruthy();
    expect(chipState()).toBe("connecting");
    // The resolution controls remain: the person finishes from the canvas.
    expect(screen.getByTestId("takeover-done")).toBeTruthy();
    expect(screen.getByTestId("takeover-cancel")).toBeTruthy();
    // The pinned lane URL: same-origin ws, encoded session, token fallback.
    expect(ws.url).toBe(
      `ws://${window.location.host}/v1/takeover/ts-1/stream?token=tok-1`
    );
  });

  it("keeps the headed presentation byte-identical when the capability is absent", async () => {
    // beforeEach's DESKTOP_CAPABILITIES carry `takeover` but not
    // `takeover-remote`; the begin result still carries the stream id.
    mockedBegin.mockResolvedValueOnce({ streamSessionID: "ts-1" });

    await renderCard(takeoverApproval());
    await click("takeover-approve");
    await flush();

    expect(screen.queryByTestId("takeover-stream")).toBeNull();
    expect(screen.queryByTestId("takeover-canvas")).toBeNull();
    expect(document.querySelector("canvas")).toBeNull();
    expect(screen.getByTestId("takeover-done")).toBeTruthy();
  });

  it("keeps the headed presentation when begin resolves without a stream session", async () => {
    host.capabilities = [...STREAM_CAPABILITIES];

    await renderCard(takeoverApproval());
    await click("takeover-approve");
    await flush();

    // The default begin mock resolves { streamSessionID: "" } — the headed
    // backend's real shape (the struct resolves on every begin; the empty
    // id means no stream). An absent field behaves the same.
    expect(mockedBegin.mock.results[0]?.value).toBeDefined();
    expect(screen.queryByTestId("takeover-stream")).toBeNull();
    expect(screen.queryByTestId("takeover-canvas")).toBeNull();
    expect(screen.getByTestId("takeover-done")).toBeTruthy();
  });

  it("connects bare when no device session token is held", async () => {
    clearSessionToken();

    const { ws } = await beginCanvasMode();

    expect(ws.url).toBe(
      `ws://${window.location.host}/v1/takeover/ts-1/stream`
    );
  });

  it("encodes the stream session id in the lane path", async () => {
    host.capabilities = [...STREAM_CAPABILITIES];
    mockedBegin.mockResolvedValueOnce({ streamSessionID: "ts/1 id" });

    await renderCard(takeoverApproval());
    await click("takeover-approve");
    await flush();

    expect(MockWebSocket.instances).toHaveLength(1);
    expect(new URL(MockWebSocket.instances[0]!.url).pathname).toBe(
      "/v1/takeover/ts%2F1%20id/stream"
    );
  });

  it("goes live on the first frame, not on the socket opening alone", async () => {
    const { ws } = await beginCanvasMode();

    await wsOpen(ws);
    await flush();
    expect(chipState()).toBe("connecting");

    await wsMessage(ws, 1280, 720);
    await flush();
    expect(chipState()).toBe("live");
  });

  it("tears down to protected on a 1000 close and one reconnect lands back in live", async () => {
    const { ws } = await beginToLive();

    await wsClose(ws, 1000);
    await flush();

    expect(chipState()).toBe("protected");
    expect(MockWebSocket.instances).toHaveLength(2);

    const reconnected = MockWebSocket.instances[1] as MockWebSocket;

    expect(reconnected.url).toBe(ws.url);

    await wsOpen(reconnected);
    await wsMessage(reconnected, 1280, 720);
    await flush();

    expect(chipState()).toBe("live");
  });

  it("shows the ended state when the reconnect finds the session gone", async () => {
    const { ws } = await beginToLive();

    await wsClose(ws, 1000);
    await flush();

    const reconnected = MockWebSocket.instances[1] as MockWebSocket;
    await wsFail(reconnected);
    await flush();

    expect(chipState()).toBe("ended");
    // One reconnect attempt, then ended — no second try.
    expect(MockWebSocket.instances).toHaveLength(2);
  });

  it("ends the stream without reconnecting on a non-1000 close", async () => {
    const { ws } = await beginToLive();

    await wsClose(ws, 1006);
    await flush();

    expect(chipState()).toBe("ended");
    expect(MockWebSocket.instances).toHaveLength(1);
  });

  it("ends the stream when the first handshake 404s", async () => {
    const { ws } = await beginCanvasMode();

    await wsFail(ws);
    await flush();

    expect(chipState()).toBe("ended");
    expect(MockWebSocket.instances).toHaveLength(1);
  });

  it("closes the lane when the card unmounts", async () => {
    const { ws, view } = await beginToLive();

    await unmountCard(view);

    expect(ws.readyState).toBe(MockWebSocket.CLOSED);
  });

  it("suppresses pointer and key input while connecting", async () => {
    const { ws } = await beginCanvasMode();

    stubCanvasRect();

    const canvas = screen.getByTestId("takeover-canvas");

    fireEvent.mouseMove(canvas, { clientX: 160, clientY: 90, buttons: 0 });
    fireEvent.mouseDown(canvas, { clientX: 160, clientY: 90, buttons: 1 });
    fireEvent.mouseUp(canvas, { clientX: 160, clientY: 90, buttons: 0 });
    fireEvent.keyDown(canvas, { key: "a" });
    fireEvent.keyUp(canvas, { key: "a" });

    expect(ws.sent).toEqual([]);
  });

  it("suppresses input again while protected and after the stream ended", async () => {
    const { ws, view } = await beginToLive();

    await wsClose(ws, 1000);
    await flush();

    const canvas = screen.getByTestId("takeover-canvas");

    fireEvent.mouseMove(canvas, { clientX: 10, clientY: 10, buttons: 0 });
    fireEvent.keyDown(canvas, { key: "a" });
    expect(ws.sent).toEqual([]);

    // The reconnect lands back in live: input flows again, on the NEW lane.
    const reconnected = MockWebSocket.instances[1] as MockWebSocket;

    await wsOpen(reconnected);
    await wsMessage(reconnected, 1280, 720);
    await flush();

    fireEvent.mouseMove(canvas, { clientX: 160, clientY: 90, buttons: 0 });
    expect(JSON.parse(reconnected.sent[0] as string)).toEqual({
      sid: "ts-1",
      type: "pointer",
      action: "move",
      xf: 0.5,
      yf: 0.5,
      buttons: 0,
    });

    // The stream ends: input is refused for good.
    await wsFail(reconnected);
    await flush();

    fireEvent.keyDown(canvas, { key: "a" });
    fireEvent.mouseDown(canvas, { clientX: 5, clientY: 5, buttons: 1 });
    expect(reconnected.sent).toHaveLength(1);

    await unmountCard(view);
  });

  it("sends pointer messages mapped to the last frame's bounds with the sid echoed", async () => {
    const { ws, view } = await beginToLive();

    const canvas = screen.getByTestId("takeover-canvas");

    fireEvent.mouseMove(canvas, { clientX: 160, clientY: 90, buttons: 0 });
    fireEvent.mouseDown(canvas, { clientX: 160, clientY: 90, buttons: 1 });
    fireEvent.mouseUp(canvas, { clientX: 160, clientY: 90, buttons: 0 });

    expect(ws.sent).toHaveLength(3);
    expect(JSON.parse(ws.sent[0] as string)).toEqual({
      sid: "ts-1",
      type: "pointer",
      action: "move",
      xf: 0.5,
      yf: 0.5,
      buttons: 0,
    });
    expect(JSON.parse(ws.sent[1] as string)).toEqual({
      sid: "ts-1",
      type: "pointer",
      action: "down",
      xf: 0.5,
      yf: 0.5,
      buttons: 1,
    });
    expect(JSON.parse(ws.sent[2] as string)).toEqual({
      sid: "ts-1",
      type: "pointer",
      action: "up",
      xf: 0.5,
      yf: 0.5,
      buttons: 0,
    });

    await unmountCard(view);
  });

  it("sends key messages with CDP key names, text, and the modifier bitmask", async () => {
    const { ws, view } = await beginToLive();

    const canvas = screen.getByTestId("takeover-canvas");

    fireEvent.keyDown(canvas, { key: "A", shiftKey: true });
    fireEvent.keyDown(canvas, { key: "Enter" });
    fireEvent.keyDown(canvas, { key: "ArrowDown", ctrlKey: true });
    fireEvent.keyUp(canvas, { key: "A", shiftKey: true });

    expect(ws.sent).toHaveLength(4);
    expect(JSON.parse(ws.sent[0] as string)).toEqual({
      sid: "ts-1",
      type: "key",
      action: "down",
      key: "A",
      text: "A",
      modifiers: 8,
    });
    expect(JSON.parse(ws.sent[1] as string)).toEqual({
      sid: "ts-1",
      type: "key",
      action: "down",
      key: "Enter",
      text: "\r",
      modifiers: 0,
    });
    // No text for the non-printing key.
    expect(JSON.parse(ws.sent[2] as string)).toEqual({
      sid: "ts-1",
      type: "key",
      action: "down",
      key: "ArrowDown",
      modifiers: 2,
    });
    expect(JSON.parse(ws.sent[3] as string)).toEqual({
      sid: "ts-1",
      type: "key",
      action: "up",
      key: "A",
      text: "A",
      modifiers: 8,
    });

    await unmountCard(view);
  });
});
