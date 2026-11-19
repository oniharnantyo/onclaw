/**
 * Capabilities provider tests (add-host-capabilities task 3.1, design D5):
 * the provider reads the host's capability set exactly once per mount, a
 * full desktop set answers has=true for its strings, a reduced server set
 * answers has=false exactly for the absent ones, `has` is false while the
 * read is in flight and after a rejected probe (the safe default — gated
 * affordances hide, never flash-then-fail), unknown strings answer false
 * without error or logging, and the module-level snapshot the non-React
 * readers use stays in step with the provider's read (null ⇒ false).
 *
 * The client is injected through the provider's `client` prop — the
 * sanctioned injection seam (design D5's props contract), so the module
 * singleton is never touched.
 */
import { act } from "react";
import { screen } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import type { Client } from "../client";
import {
  CapabilitiesProvider,
  hasCapability,
  setCapabilitySnapshot,
  useCapabilities,
} from "../capabilities";
import { renderUI } from "../../components/__test__/test-utils";

/** The desktop host's full set (spec "Desktop host reports full set"). */
const FULL_SET = [
  "clipboard",
  "computer-use",
  "files-v1",
  "notifications",
  "notifications-send",
  "save-dialog",
  "takeover",
  "theme",
];

/** The headless server's reduced set (spec "Server host reports reduced
 * set"): host-shape-independent strings only. */
const REDUCED_SET = ["files-v1", "notifications"];

/** The deferred read handle: the scenario holds the read in flight until
 * the test resolves or rejects it. */
interface DeferredRead {
  promise: Promise<string[]>;
  resolve: (caps: string[]) => void;
  reject: (err: Error) => void;
}

/** A deferred capabilities read for the in-flight scenarios. */
function deferredRead(): DeferredRead {
  let resolve!: (caps: string[]) => void;
  let reject!: (err: Error) => void;

  const promise = new Promise<string[]>(
    (res: (caps: string[]) => void, rej: (err: Error) => void): void => {
      resolve = res;
      reject = rej;
    }
  );

  return { promise, resolve, reject };
}

/** The mock client the scenarios inject: one member, the capability read. */
function clientWith(read: () => Promise<string[]>): Client {
  const partial = { appInfo: { capabilities: read } };

  // SAFETY: the provider only reaches appInfo.capabilities on the client it
  // is given, so the partial literal stands in for the Client surface; the
  // relabel is this suite's one documented seam (the mockedSurface bridge's
  // rule), not a chained assertion.
  return partial as Client;
}

/** The probe the scenarios mount inside the provider: surfaces the two
 * context fields as DOM so the assertions stay render-shaped. Testids are
 * cap-scoped so several probes share one render. */
function Probe({ cap }: { cap: string }): React.ReactElement {
  const { has, ready } = useCapabilities();

  return (
    <div>
      <span data-testid={`probe-ready-${cap}`}>
        {ready ? "ready" : "pending"}
      </span>
      <span data-testid={`probe-has-${cap}`}>{has(cap) ? "yes" : "no"}</span>
    </div>
  );
}

beforeEach((): void => {
  // The snapshot is module state every scenario reads through; the null
  // default is the contract each test starts from.
  setCapabilitySnapshot(null);
});

afterEach((): void => {
  setCapabilitySnapshot(null);
});

describe("CapabilitiesProvider (add-host-capabilities design D5)", () => {
  it("resolves the full desktop set and reads it exactly once", async () => {
    const read = vi.fn(async (): Promise<string[]> => [...FULL_SET]);

    const { unmount } = await renderUI(
      <CapabilitiesProvider
        client={clientWith((): Promise<string[]> => read())}
      >
        <Probe cap="save-dialog" />
      </CapabilitiesProvider>
    );

    await act(async () => {});

    expect(screen.getByTestId("probe-ready-save-dialog").textContent).toBe(
      "ready"
    );
    expect(screen.getByTestId("probe-has-save-dialog").textContent).toBe("yes");
    // Design D5 immutability: one read per provider mount, never re-read.
    expect(read).toHaveBeenCalledTimes(1);

    await unmount();
  });

  it("answers has=false exactly for the strings a reduced set omits", async () => {
    const { unmount } = await renderUI(
      <CapabilitiesProvider
        client={clientWith(async (): Promise<string[]> => [...REDUCED_SET])}
      >
        <Probe cap="save-dialog" />
        <Probe cap="notifications" />
      </CapabilitiesProvider>
    );

    await act(async () => {});

    expect(screen.getByTestId("probe-has-save-dialog").textContent).toBe("no");
    expect(screen.getByTestId("probe-has-notifications").textContent).toBe(
      "yes"
    );

    await unmount();
  });

  it("answers has=false and ready=false while the read is in flight", async () => {
    const gate = deferredRead();

    const { unmount } = await renderUI(
      <CapabilitiesProvider
        client={clientWith((): Promise<string[]> => gate.promise)}
      >
        <Probe cap="save-dialog" />
      </CapabilitiesProvider>
    );

    // In flight: nothing is advertised yet — a gated control renders
    // nothing rather than flashing and failing later.
    expect(screen.getByTestId("probe-ready-save-dialog").textContent).toBe(
      "pending"
    );
    expect(screen.getByTestId("probe-has-save-dialog").textContent).toBe("no");

    await act(async () => {
      gate.resolve([...FULL_SET]);
    });

    expect(screen.getByTestId("probe-ready-save-dialog").textContent).toBe(
      "ready"
    );
    expect(screen.getByTestId("probe-has-save-dialog").textContent).toBe("yes");

    await unmount();
  });

  it("a rejected probe stores the empty set: ready, but everything gated off", async () => {
    const gate = deferredRead();

    const { unmount } = await renderUI(
      <CapabilitiesProvider
        client={clientWith((): Promise<string[]> => gate.promise)}
      >
        <Probe cap="save-dialog" />
        <Probe cap="notifications" />
      </CapabilitiesProvider>
    );

    await act(async () => {
      gate.reject(new Error("binding refused"));
    });

    // The safe default: the read settled (ready), a failed probe hides
    // every gated affordance.
    expect(screen.getByTestId("probe-ready-save-dialog").textContent).toBe(
      "ready"
    );
    expect(screen.getByTestId("probe-has-save-dialog").textContent).toBe("no");
    expect(screen.getByTestId("probe-has-notifications").textContent).toBe(
      "no"
    );

    await unmount();
  });

  it("a string the host does not advertise answers false without error or logging", async () => {
    const errorSpy = vi
      .spyOn(console, "error")
      .mockImplementation((): void => undefined);

    try {
      const { unmount } = await renderUI(
        <CapabilitiesProvider
          client={clientWith(async (): Promise<string[]> => [...FULL_SET])}
        >
          <Probe cap="warp-drive" />
          <Probe cap="clipboard" />
        </CapabilitiesProvider>
      );

      await act(async () => {});

      // Not in the set: plain false, no gate crash, and the known strings
      // still answer normally.
      expect(screen.getByTestId("probe-has-warp-drive").textContent).toBe("no");
      expect(screen.getByTestId("probe-has-clipboard").textContent).toBe("yes");
      expect(errorSpy).not.toHaveBeenCalled();

      await unmount();
    } finally {
      errorSpy.mockRestore();
    }
  });

  it("an older client against a newer host renders normally: the unrecognized string is ignored", async () => {
    const errorSpy = vi
      .spyOn(console, "error")
      .mockImplementation((): void => undefined);

    try {
      // A newer host advertises a string this client has never heard of
      // (spec "Older client, newer host").
      const { unmount } = await renderUI(
        <CapabilitiesProvider
          client={clientWith(async (): Promise<string[]> => [
            ...FULL_SET,
            "warp-drive",
          ])}
        >
          <Probe cap="clipboard" />
        </CapabilitiesProvider>
      );

      await act(async () => {});

      // Rendering is normal — no error logged, the known strings still
      // answer — and no feature gates on the unknown string because none
      // reads it.
      expect(screen.getByTestId("probe-ready-clipboard").textContent).toBe(
        "ready"
      );
      expect(screen.getByTestId("probe-has-clipboard").textContent).toBe("yes");
      expect(errorSpy).not.toHaveBeenCalled();

      await unmount();
    } finally {
      errorSpy.mockRestore();
    }
  });

  it("renders children immediately while the read is still pending", async () => {
    const gate = deferredRead();

    const { unmount } = await renderUI(
      <CapabilitiesProvider
        client={clientWith((): Promise<string[]> => gate.promise)}
      >
        <span data-testid="shell-child">mounted</span>
      </CapabilitiesProvider>
    );

    // The read never blocks the shell (task 3.1: children render in both
    // settle cases and while unknown).
    expect(screen.getByTestId("shell-child").textContent).toBe("mounted");

    await act(async () => {
      gate.resolve([...FULL_SET]);
    });

    await unmount();
  });
});

describe("the non-React snapshot (copyText / theme store readers)", () => {
  it("syncs the snapshot after the provider's read resolves", async () => {
    const { unmount } = await renderUI(
      <CapabilitiesProvider
        client={clientWith(async (): Promise<string[]> => [...FULL_SET])}
      >
        <span>shell</span>
      </CapabilitiesProvider>
    );

    await act(async () => {});

    expect(hasCapability("clipboard")).toBe(true);
    expect(hasCapability("theme")).toBe(true);
    expect(hasCapability("save-dialog")).toBe(true);
    // Unknown strings: ignored without error (spec).
    expect(hasCapability("warp-drive")).toBe(false);

    await unmount();
  });

  it("a rejected probe empties the snapshot; null answers false", async () => {
    // A synced provider stores the empty set on rejection...
    const { unmount } = await renderUI(
      <CapabilitiesProvider
        client={clientWith(async (): Promise<string[]> =>
          Promise.reject(new Error("refused"))
        )}
      >
        <span>shell</span>
      </CapabilitiesProvider>
    );

    await act(async () => {});

    expect(hasCapability("clipboard")).toBe(false);

    await unmount();

    // ...and the not-read-yet default (null) answers false too — a call
    // made before any provider synced never reaches a host binding.
    setCapabilitySnapshot(null);
    expect(hasCapability("clipboard")).toBe(false);

    // Tests (and only tests) drive the snapshot directly.
    setCapabilitySnapshot(["clipboard"]);
    expect(hasCapability("clipboard")).toBe(true);
  });
});
