/**
 * ConnectGate boot tests (add-device-pairing tasks 4.2/4.3): a 401 boot
 * probe with no stored device opens the enrollment form whose success
 * continues the boot; a stored device re-mints (challenge + sessions, no
 * second pairing) and continues; a rotated server identity renders the
 * refusal surface that never sent the credential and re-pairs only on the
 * explicit button; a wrong code shows the contract's indistinguishable
 * failure; an unclassifiable probe (desktop native bridge, dev server)
 * fails open and the desktop path never sees the gate at all.
 *
 * add-server-switcher tasks 2.3: a successful enrollment now pauses on the
 * "paired" capability readout — the sorted HostCapabilities set, or the
 * non-blocking "unknown" line after a failed read — and only Continue
 * advances to the shell; the re-mint path never shows that surface.
 *
 * The gateway is the crypto-real fake (lib/__test__/fakeGateway), the boot
 * probe is the component's injection seam, and storage is the jsdom
 * localStorage at the default test origin. The client module is mocked so
 * the readout's HostCapabilities read is driven per scenario.
 */
import { act } from "react";
import { fireEvent, screen } from "@testing-library/dom";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";
import type { ReactNode } from "react";

import {
  ConnectGate,
  type BootProbe,
  type BootProbeOutcome,
} from "../ConnectGate";
import {
  clearSessionToken,
  enroll,
  getSessionToken,
  loadDeviceRecord,
  type SessionDeps,
} from "../../../lib/deviceSession";
import {
  createFakeGateway,
  type FakeGateway,
  type FakeRequest,
} from "../../../lib/__test__/fakeGateway";
import { renderUI, setInput } from "./test-utils";

const ORIGIN = "http://localhost:3000";

const CODE = "PAIR-CODE-1";

/** The operator's re-minted code for the re-pair-after-refusal scenario. */
const REPAIRED_CODE = "PAIR-CODE-2";

/**
 * The capability set the mocked client answers; tests steer individual
 * reads with mockResolvedValueOnce/mockRejectedValueOnce. The default
 * resolves so every pairing that succeeds lands on the paired surface.
 */
const capabilitiesAnswer: Promise<string[]> = Promise.resolve([
  "takeover",
  "clipboard",
]);

vi.mock("../../../lib/client", () => ({
  client: {
    appInfo: {
      capabilities: vi.fn((): Promise<string[]> => capabilitiesAnswer),
    },
  },
}));

import { client, type Client } from "../../../lib/client";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  appInfo: { capabilities: MockFn };
};

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

interface Harness {
  gateway: FakeGateway;
  deps: SessionDeps;
  probe: BootProbe;
  /** true = the runtime surface 401s (the gateway gate is active). */
  runtimeGateActive(): boolean;
  armRuntimeGate(): void;
}

/**
 * Builds the scenario harness: the fake gateway, deps wired to jsdom's
 * localStorage at the test origin, and a fake boot probe that reports 401
 * exactly while the fake runtime gate is armed. A successful credential
 * mint (enroll or re-mint) is what lifts the fake gate, mirroring the
 * server accepting the session token.
 */
function harness(): Harness {
  const gateway = createFakeGateway([CODE, REPAIRED_CODE]);
  let runtimeGate = true;

  const fetchImpl = async (
    input: RequestInfo | URL,
    init?: RequestInit
  ): Promise<Response> => {
    const response = await gateway.fetch(input, init);
    const path = new URL(String(input), ORIGIN).pathname;

    if (response.ok && (path === "/v1/pair" || path === "/v1/sessions")) {
      runtimeGate = false;
    }

    return response;
  };

  return {
    gateway,
    deps: {
      crypto,
      fetchImpl,
      storage: window.localStorage,
      origin: ORIGIN,
    },
    probe: {
      run: async (): Promise<BootProbeOutcome> =>
        runtimeGate ? "unauthorized" : "ok",
    },
    runtimeGateActive: (): boolean => runtimeGate,
    armRuntimeGate: (): void => {
      runtimeGate = true;
    },
  };
}

function child(): ReactNode {
  return <div data-testid="boot-child">app-shell</div>;
}

async function fillAndSubmit(code: string): Promise<void> {
  await setInput(screen.getByTestId("connect-code"), code);
  fireEvent.click(screen.getByTestId("connect-submit"));
}

/**
 * Waits for a test id while interleaving the two act windows React 18 (the
 * @testing-library/react-less setup) needs: an act window stays open only
 * briefly, because the gate's promise chains (WebCrypto, the fake gateway)
 * only progress while NO act window is pending, and the React updates those
 * chains queue flush inside the following short act window.
 */
async function waitForTestId(testId: string): Promise<HTMLElement> {
  const deadline = Date.now() + 5000;

  for (;;) {
    const found = document.querySelector(`[data-testid="${testId}"]`);

    if (found !== null) {
      // SAFETY: the selector matched a data-testid carrier, which every
      // gate phase renders as an HTMLElement.
      return found as HTMLElement;
    }

    if (Date.now() > deadline) {
      throw new Error(`waitForTestId: "${testId}" never appeared`);
    }

    // Yield OUTSIDE act so the pending crypto/fetch chains progress, then
    // flush the React updates they queued inside a short act window.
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

beforeEach((): void => {
  window.localStorage.clear();
  clearSessionToken();
  mockedClient.appInfo.capabilities.mockClear();
});

describe("ConnectGate: desktop and unclassifiable paths", () => {
  it("never opens the gate when the boot probe succeeds (desktop)", async () => {
    const view = await renderUI(
      <ConnectGate
        probe={{ run: async (): Promise<BootProbeOutcome> => "ok" }}
        deps={harness().deps}
      >
        {child()}
      </ConnectGate>
    );

    await waitForTestId("boot-child");

    expect(screen.queryByTestId("connect-gate")).toBeNull();
    expect(screen.queryByTestId("connect-gate-splash")).toBeNull();
    expect(screen.queryByTestId("connect-refused")).toBeNull();
    expect(window.localStorage.getItem("buddies.device.v1")).toBeNull();
    await view.unmount();
  });

  it("fails open on an unclassifiable probe (dev server, network down)", async () => {
    const view = await renderUI(
      <ConnectGate
        probe={{ run: async (): Promise<BootProbeOutcome> => "unreachable" }}
        deps={harness().deps}
      >
        {child()}
      </ConnectGate>
    );

    await waitForTestId("boot-child");

    expect(screen.queryByTestId("connect-gate")).toBeNull();
    await view.unmount();
  });
});

describe("ConnectGate: enrollment", () => {
  it("401 probe with no device → enroll → boot proceeds", async () => {
    const { probe, deps, gateway } = harness();

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    await waitForTestId("connect-gate");

    // The origin is presented read-only; the name is pre-filled.
    const domain = screen.getByTestId("connect-domain");

    expect(domain).toHaveProperty("readOnly", true);
    expect(screen.getByTestId("connect-device-name")).toHaveProperty(
      "value",
      expect.stringMatching(/.+/)
    );

    await fillAndSubmit(CODE);

    // The capability readout (add-server-switcher tasks 2.3) sits between
    // enrollment and the shell; Continue is what advances to ready.
    await waitForTestId("connect-caps");
    fireEvent.click(screen.getByTestId("connect-caps-continue"));

    await waitForTestId("boot-child");

    // Credential minted and held, record pinned, gate gone.
    expect(getSessionToken()).toBe("sess-1");
    expect(loadDeviceRecord(window.localStorage)?.pinnedFingerprint).toMatch(
      /^[0-9a-f]{64}$/
    );
    expect(gateway.requests.map((r: FakeRequest) => r.path)).toEqual([
      "/v1/pair",
    ]);
    expect(screen.queryByTestId("connect-gate")).toBeNull();
    await view.unmount();
  });

  it("a rejected code shows the indistinguishable failure and nothing else", async () => {
    const { probe, deps, gateway } = harness();

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    await waitForTestId("connect-gate");
    await fillAndSubmit("WRONG-CODE");

    const message = await waitForTestId("connect-gate-error");

    expect(message.textContent).toBe("Pairing failed — check the code.");
    expect(message.getAttribute("role")).toBe("alert");
    // Nothing was persisted; the form stays for the retry.
    expect(loadDeviceRecord(window.localStorage)).toBeNull();
    expect(getSessionToken()).toBeNull();
    expect(gateway.requests.map((r: FakeRequest) => r.path)).toEqual([
      "/v1/pair",
    ]);
    await view.unmount();
  });

  it("keeps the submit disabled until a code is typed", async () => {
    const { probe, deps } = harness();

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    await waitForTestId("connect-gate");

    // SAFETY: the submit control is a kit Button; the native disabled flag
    // is what the form logic drives.
    const submit = screen.getByTestId("connect-submit") as HTMLButtonElement;

    expect(submit.disabled).toBe(true);

    await setInput(screen.getByTestId("connect-code"), CODE);

    expect(submit.disabled).toBe(false);
    await view.unmount();
  });
});

describe("ConnectGate: capability readout (add-server-switcher tasks 2.3)", () => {
  it("successful pairing renders the sorted capability set before continuing", async () => {
    const { probe, deps } = harness();

    // The mock answers unsorted; the readout must render the sorted set.
    mockedClient.appInfo.capabilities.mockResolvedValueOnce([
      "zeta-skill",
      "alpha-files",
      "mid-chat",
    ]);

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    await waitForTestId("connect-gate");
    await fillAndSubmit(CODE);
    await waitForTestId("connect-caps");

    // SAFETY: the container's children are the readout's own chip spans.
    const chipIds = Array.from(screen.getByTestId("connect-caps").children).map(
      (chip: Element): string | null => chip.getAttribute("data-testid")
    );

    expect(chipIds).toEqual([
      "connect-cap-alpha-files",
      "connect-cap-mid-chat",
      "connect-cap-zeta-skill",
    ]);
    expect(screen.queryByTestId("connect-caps-unknown")).toBeNull();

    fireEvent.click(screen.getByTestId("connect-caps-continue"));

    await waitForTestId("boot-child");
    await view.unmount();
  });

  it("a failed read renders unknown and still does not block", async () => {
    const { probe, deps } = harness();

    mockedClient.appInfo.capabilities.mockRejectedValueOnce(
      new Error("capabilities read failed")
    );

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    await waitForTestId("connect-gate");
    await fillAndSubmit(CODE);

    const unknown = await waitForTestId("connect-caps-unknown");

    expect(unknown.textContent).toBe(
      "This gateway did not report its capabilities."
    );
    expect(screen.queryByTestId("connect-caps")).toBeNull();

    // Non-blocking: pairing already established usability, so Continue
    // still hands over the shell.
    fireEvent.click(screen.getByTestId("connect-caps-continue"));

    await waitForTestId("boot-child");
    await view.unmount();
  });
});

describe("ConnectGate: re-mint without re-pairing", () => {
  it("401 probe with a stored device → challenge + sessions → boot proceeds", async () => {
    const { probe, deps, gateway, armRuntimeGate } = harness();
    // The enrollment happened on a previous launch; this load holds no
    // token in memory and the runtime gate is up again.
    await enroll(deps, { code: CODE, name: "Bench" });
    clearSessionToken();
    armRuntimeGate();
    gateway.requests.length = 0;

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    await waitForTestId("boot-child");

    // No pairing form ever rendered and NO second pairing happened.
    expect(screen.queryByTestId("connect-gate")).toBeNull();
    // Reconnection is not first contact: the paired surface never renders
    // and the HostCapabilities read is never made (design D7.3 scopes the
    // readout to in-page pairing).
    expect(screen.queryByTestId("connect-caps")).toBeNull();
    expect(screen.queryByTestId("connect-caps-unknown")).toBeNull();
    expect(mockedClient.appInfo.capabilities.mock.calls.length).toBe(0);
    expect(gateway.requests.map((r: FakeRequest) => r.path)).toEqual([
      "/v1/challenge",
      "/v1/sessions",
    ]);
    expect(getSessionToken()).toBe("sess-2");
    await view.unmount();
  });
});

describe("ConnectGate: server identity changed", () => {
  it("renders the refusal surface without sending the credential", async () => {
    const { probe, deps, gateway, armRuntimeGate } = harness();
    await enroll(deps, { code: CODE, name: "Bench" });
    clearSessionToken();
    await gateway.rotateIdentity();
    armRuntimeGate();
    gateway.requests.length = 0;

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    const refused = await waitForTestId("connect-refused");

    expect(refused.textContent).toContain("Server identity changed");
    expect(refused.textContent).toContain("Nothing was sent");
    expect(screen.queryByTestId("boot-child")).toBeNull();

    // The refusal came from the pin check: the challenge was issued, the
    // signature-checked sessions route was NEVER called, and the record
    // stays for the user's explicit decision.
    expect(gateway.requests.map((r: FakeRequest) => r.path)).toEqual([
      "/v1/challenge",
    ]);
    expect(loadDeviceRecord(window.localStorage)).not.toBeNull();
    await view.unmount();
  });

  it("re-pairs only through the explicit Pair again button", async () => {
    const { probe, deps, gateway, armRuntimeGate } = harness();
    await enroll(deps, { code: CODE, name: "Bench" });
    clearSessionToken();
    await gateway.rotateIdentity();
    armRuntimeGate();

    const view = await renderUI(
      <ConnectGate probe={probe} deps={deps}>
        {child()}
      </ConnectGate>
    );

    await waitForTestId("connect-refused");

    fireEvent.click(screen.getByTestId("connect-pair-again"));

    await waitForTestId("connect-gate");

    expect(loadDeviceRecord(window.localStorage)).toBeNull();
    expect(screen.queryByTestId("connect-refused")).toBeNull();

    // The fresh form completes a NEW enrollment against the new identity,
    // with the operator's re-minted code — through the paired readout and
    // its Continue, like any first contact.
    await fillAndSubmit(REPAIRED_CODE);
    await waitForTestId("connect-caps");
    fireEvent.click(screen.getByTestId("connect-caps-continue"));
    await waitForTestId("boot-child");
    expect(getSessionToken()).toBe("sess-2");
    await view.unmount();
  });
});
