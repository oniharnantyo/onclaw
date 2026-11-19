/**
 * Machine-screen panel tests (add-machine-sandbox task 3.4): the view-only
 * default (RFB attached viewOnly with the view-only indicator), the gated
 * interactive switch (the approval flow invoked; before approval the
 * attachment stays view-only; approval re-attaches non-viewOnly and the
 * indicator flips; denial stays view-only with the honest receipt), the mode
 * indicator's states, the transport contract (pinned proxy path, the
 * BearerGate `?token=` attachment when a session token is held, the display
 * server's `binary` subprotocol, shared attach for simultaneous viewers),
 * and cleanup on close (disconnect rides the unmount).
 *
 * @novnc/novnc is mocked wholesale: no real WebSocket opens in tests — the
 * fake records constructor arguments (target, url, options) and replays the
 * connect/disconnect lifecycle events the view reacts to.
 */
import { act } from "react";
import { fireEvent, screen } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type { RFBOptions } from "@novnc/novnc";

import { clearSessionToken, setSessionToken } from "../../../lib/deviceSession";
import {
  DISPLAY_WS_PROTOCOL,
  MACHINE_SCREEN_KIND,
  machineDisplayPath,
  machineDisplayWSURL,
  machineScreenTab,
} from "../MachineScreen";
import { getPanelView } from "../registry";
import type { PanelTab } from "../types";
import { renderUI } from "./test-utils";

// The fake RFB: records every construction (the attach contract the tests
// assert through) and replays the lifecycle events the view listens for.
// Types ride the declared module contract (RFBOptions) and the disconnect
// event's documented detail shape — no unparsed unknowns.
const { MockRFB } = vi.hoisted(() => {
  class MockRFB {
    static instances: MockRFB[] = [];

    target: HTMLElement;

    url: string;

    options: RFBOptions | undefined;

    viewOnly = false;

    scaleViewport = false;

    resizeSession = false;

    disconnected = false;

    private listeners = new Map<string, Array<(ev: Event) => void>>();

    constructor(target: HTMLElement, url: string, options?: RFBOptions) {
      MockRFB.instances.push(this);
      this.target = target;
      this.url = url;
      this.options = options;
    }

    addEventListener(type: string, listener: (ev: Event) => void): void {
      const list = this.listeners.get(type) ?? [];

      list.push(listener);
      this.listeners.set(type, list);
    }

    removeEventListener(type: string, listener: (ev: Event) => void): void {
      const list = this.listeners.get(type) ?? [];
      const index = list.indexOf(listener);

      if (index >= 0) list.splice(index, 1);
    }

    disconnect(): void {
      this.disconnected = true;
    }

    /** Replays one lifecycle event (`disconnect` carries detail.clean). */
    emit(type: string, detail?: { clean?: boolean }): void {
      for (const listener of [...(this.listeners.get(type) ?? [])]) {
        listener(new CustomEvent(type, { detail }));
      }
    }
  }

  return { MockRFB };
});

vi.mock("@novnc/novnc", () => ({ default: MockRFB }));

// The hoisted return carries the class as a value; the instance type rides
// the constructor's typeof.
type MockRFBInstance = InstanceType<typeof MockRFB>;

// The test environment's origin rewritten to the WS scheme — the URL builder
// mirrors the page's host, so expectations derive from it instead of a
// hardcoded port.
const WS_ORIGIN = `ws://${window.location.host}`;

// The view mounts exactly the way the panel host does: through the registry
// lookup, never a private export (the registration ran at module init).
const ScreenView = getPanelView(MACHINE_SCREEN_KIND).component;

/** Renders the view through the same shape the registry hands renderers. */
async function renderScreen(agentID: string = "agent-1"): Promise<void> {
  const input = machineScreenTab(agentID);
  const tab: PanelTab = { ...input, id: "panel-machine-1", scope: "session" };

  await renderUI(<ScreenView tab={tab} />);
}

/** The most recently constructed fake RFB (one test, one active attach). */
function lastInstance(): MockRFBInstance {
  const instance = MockRFB.instances[MockRFB.instances.length - 1];

  if (instance === undefined) throw new Error("no RFB was constructed");

  return instance;
}

/** Clicks through the approval gate's decision button (the shared approval
 * card's slots are the takeover grammar's controls). */
async function decide(slot: string): Promise<void> {
  const card = screen.getByTestId("panel-machine-approval");
  const button = card.querySelector<HTMLElement>(`[data-slot="${slot}"]`);

  if (button === null) throw new Error(`missing approval slot ${slot}`);

  await act(async () => {
    fireEvent.click(button);
  });
}

/** The view-only attach, connected: the state the request button waits for. */
async function renderConnected(): Promise<MockRFBInstance> {
  await renderScreen();

  const instance = lastInstance();

  await act(async () => {
    instance.emit("connect");
  });

  return instance;
}

beforeEach(() => {
  MockRFB.instances.length = 0;
  clearSessionToken();
});

describe("machine screen — view-only default", () => {
  it("attaches RFB view-only to the pinned proxy route and shows the view-only indicator", async () => {
    await renderConnected();

    expect(MockRFB.instances).toHaveLength(1);

    const instance = lastInstance();

    // The attach contract: the pinned authenticated path, the display
    // server's subprotocol, and no input dispatch.
    expect(instance.url).toBe(`${WS_ORIGIN}${machineDisplayPath("agent-1")}`);
    expect(machineDisplayPath("agent-1")).toBe(
      "/v1/machines/agent-1/display/websockify"
    );
    expect(instance.options).toEqual({
      shared: true,
      wsProtocols: [DISPLAY_WS_PROTOCOL],
      background: "rgb(0, 0, 0)",
    });
    expect(instance.viewOnly).toBe(true);
    // The 1280x800 stream scales into the panel column; the guest screen
    // is never resized by the panel.
    expect(instance.scaleViewport).toBe(true);
    expect(instance.resizeSession).toBe(false);

    const mode = screen.getByTestId("panel-machine-mode");

    expect(mode.textContent).toBe("View-only");
    expect(mode.getAttribute("data-mode")).toBe("view-only");
    // The interactive affordance is the gated request, not live input.
    expect(screen.getByTestId("panel-machine-request-input")).toBeTruthy();
    expect(screen.queryByTestId("panel-machine-release-input")).toBeNull();
  });

  it("rides the device session token as the BearerGate query parameter when one is held", () => {
    setSessionToken("tok-123");

    expect(machineDisplayWSURL("agent-1")).toBe(
      `${WS_ORIGIN}/v1/machines/agent-1/display/websockify?token=tok-123`
    );
  });

  it("connects bare when no session token is held (the desktop webview path)", () => {
    expect(machineDisplayWSURL("agent-1")).toBe(
      `${WS_ORIGIN}/v1/machines/agent-1/display/websockify`
    );
  });

  it("encodes the agent id into the path", () => {
    expect(machineDisplayPath("a/b c")).toBe(
      "/v1/machines/a%2Fb%20c/display/websockify"
    );
  });

  it("requests the shared attach simultaneous viewers need and registers the kind for the panel host", async () => {
    await renderConnected();

    // Multi-viewer (spec: viewers watch simultaneously; input stays
    // exclusive to the approved interactive session): the shared attach is
    // the client's contribution — asserted on both attach shapes below.
    expect(lastInstance().options).toMatchObject({ shared: true });

    // Registration rides the same lookup the panel host mounts through —
    // this suite's renders ARE the component-exists proof.
    const def = getPanelView(MACHINE_SCREEN_KIND);

    expect(def.kind).toBe(MACHINE_SCREEN_KIND);
    expect(def.scope).toBe("session");
  });
});

describe("machine screen — interactive input is gated", () => {
  it("invokes the approval flow and keeps the attachment view-only until it approves", async () => {
    await renderConnected();

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-request-input"));
    });

    // The approval gate is up and nothing input-capable happened yet: still
    // one attachment, still view-only, indicator unchanged.
    expect(screen.getByTestId("panel-machine-approval")).toBeTruthy();
    expect(MockRFB.instances).toHaveLength(1);
    expect(lastInstance().viewOnly).toBe(true);

    const mode = screen.getByTestId("panel-machine-mode");

    expect(mode.textContent).toBe("View-only");
  });

  it("re-attaches non-viewOnly after approval and flips the indicator to interactive", async () => {
    await renderConnected();

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-request-input"));
    });
    await decide("approval-card-allow-once");

    // The pre-approval connection was disconnected; the approved attach is
    // a fresh non-viewOnly one — input dispatches only from it.
    expect(MockRFB.instances).toHaveLength(2);
    expect(MockRFB.instances[0]?.disconnected).toBe(true);
    expect(MockRFB.instances[0]?.viewOnly).toBe(true);

    const interactive = MockRFB.instances[1];

    expect(interactive).toBeDefined();
    expect(interactive?.viewOnly).toBe(false);
    expect(interactive?.options).toMatchObject({ shared: true });

    const mode = screen.getByTestId("panel-machine-mode");

    expect(mode.textContent).toBe("Interactive");
    expect(mode.getAttribute("data-mode")).toBe("interactive");
    // Control releases explicitly; the request affordance is gone.
    expect(screen.getByTestId("panel-machine-release-input")).toBeTruthy();
    expect(screen.queryByTestId("panel-machine-request-input")).toBeNull();
  });

  it("stays view-only with the honest receipt on denial, and the request stays available", async () => {
    await renderConnected();

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-request-input"));
    });
    await decide("approval-card-deny");

    // No re-attach, no input: the denial changed nothing about the stream.
    expect(MockRFB.instances).toHaveLength(1);
    expect(lastInstance().viewOnly).toBe(true);
    expect(lastInstance().disconnected).toBe(false);
    expect(screen.getByTestId("panel-machine-mode").textContent).toBe(
      "View-only"
    );
    expect(screen.getByTestId("panel-machine-approval").textContent).toContain(
      "Denied — input stays off"
    );
    // Honest feedback does not strand the user: the request is available.
    expect(screen.getByTestId("panel-machine-request-input")).toBeTruthy();
  });

  it("returns to view-only when interactive control is released", async () => {
    await renderConnected();

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-request-input"));
    });
    await decide("approval-card-allow-once");

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-release-input"));
    });

    expect(MockRFB.instances).toHaveLength(3);
    expect(MockRFB.instances[1]?.disconnected).toBe(true);
    expect(MockRFB.instances[2]?.viewOnly).toBe(true);
    expect(screen.getByTestId("panel-machine-mode").textContent).toBe(
      "View-only"
    );
  });
});

describe("machine screen — stream status", () => {
  it("reports a dropped stream honestly and reconnects into a fresh attach", async () => {
    const instance = await renderConnected();

    expect(screen.queryByTestId("panel-machine-error")).toBeNull();

    await act(async () => {
      instance.emit("disconnect", { clean: false });
    });

    expect(screen.getByTestId("panel-machine-error").textContent).toBe(
      "The display stream dropped."
    );

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-reconnect"));
    });

    expect(MockRFB.instances).toHaveLength(2);
    expect(MockRFB.instances[1]?.url).toBe(instance.url);
    // The re-attach keeps the mode's view-only default.
    expect(MockRFB.instances[1]?.viewOnly).toBe(true);
  });

  it("reads a clean disconnect neutrally without the dropped-stream wording", async () => {
    const instance = await renderConnected();

    await act(async () => {
      instance.emit("disconnect", { clean: true });
    });

    expect(screen.getByTestId("panel-machine-error").textContent).toBe(
      "The display stream is not connected."
    );
  });

  it("shows the connecting state before the stream connects", async () => {
    await renderScreen();

    expect(screen.getByTestId("panel-machine-loading").textContent).toBe(
      "Connecting to the machine display…"
    );
    expect(screen.queryByTestId("panel-machine-request-input")).toBeNull();
  });
});

describe("machine screen — cleanup on close", () => {
  it("disconnects RFB when the panel closes (the unmount)", async () => {
    const view = await renderUI(
      <ScreenView
        tab={{
          ...machineScreenTab("agent-1"),
          id: "panel-machine-1",
          scope: "session",
        }}
      />
    );

    const instance = lastInstance();

    expect(instance.disconnected).toBe(false);

    // The panel close IS the renderer unmount (the host keys by tab id).
    await view.unmount();

    expect(instance.disconnected).toBe(true);
  });

  it("disconnects the superseded attach on every mode flip, not only the close", async () => {
    await renderConnected();

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-request-input"));
    });
    await decide("approval-card-allow-once");
    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-machine-release-input"));
    });

    expect(
      MockRFB.instances.filter((i: MockRFBInstance) => i.disconnected)
    ).toHaveLength(2);
    expect(MockRFB.instances[2]?.disconnected).toBe(false);
  });
});

describe("machine screen — tab factory", () => {
  it("builds the pinned-identity tab input the panel store dedups on", () => {
    expect(machineScreenTab("agent-1")).toEqual({
      kind: MACHINE_SCREEN_KIND,
      identity: "machine-screen:agent-1",
      title: "Machine",
      data: { agentID: "agent-1" },
    });
  });
});
