/**
 * Client-takeover availability store tests (add-client-takeover tasks
 * 3.1/4.1): the two halves of the dual gate fold exactly as the events say
 * — the shell's announce requires the takeover-client action, the gateway's
 * presence requires the client-takeover capability, empty/null lists
 * normalize to withdrawn — the offered flag is the AND of both halves, and
 * the module's subscriptions register exactly once per page load no matter
 * how many consumers import the store.
 */
import { act } from "react";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";
import { createElement } from "react";

import { renderUI } from "../../__test__/test-utils";

/** The announce handlers the mocked bridge client captured. */
const announceHandlers: ((event: unknown) => void)[] = [];

/** The presence handlers the mocked client captured. */
const presenceHandlers: ((event: unknown) => void)[] = [];

vi.mock("../../lib/bridgeClient", () => ({
  onClientBridgeAnnounce: vi.fn(
    (handler: (event: unknown) => void): (() => void) => {
      announceHandlers.push(handler);

      return (): void => undefined;
    }
  ),
  // The store's membership test keys on the bridge's one enumerated action.
  TAKEOVER_CLIENT_ACTION: "takeover-client",
}));

vi.mock("../../lib/client", () => ({
  client: {
    events: {
      onClientPresence: vi.fn(
        (handler: (event: unknown) => void): (() => void) => {
          presenceHandlers.push(handler);

          return (): void => undefined;
        }
      ),
    },
  },
}));

import { client } from "../../lib/client";
import { onClientBridgeAnnounce } from "../../lib/bridgeClient";

/** Announces the shell bridge's state the way the shell emits it, inside
 * an act window so subscribed components flush with the update. */
function announce(available: boolean, actions: string[] | null): void {
  act((): void => {
    for (const handler of announceHandlers) {
      handler({ available, actions });
    }
  });
}

/** Announces gateway presence the way the gateway emits it, inside an act
 * window so subscribed components flush with the update. */
function present(available: boolean, capabilities: string[] | null): void {
  act((): void => {
    for (const handler of presenceHandlers) {
      handler({ available, capabilities });
    }
  });
}

beforeEach((): void => {
  // The store subscribes at module init, so every case re-imports the
  // module for a fresh registry (the platform store suite's pattern).
  vi.resetModules();
  announceHandlers.length = 0;
  presenceHandlers.length = 0;
  vi.clearAllMocks();
});

describe("client takeover availability store", () => {
  it("starts fully withdrawn and registers each listener exactly once", async () => {
    const { useClientTakeoverStore, useClientTakeoverAvailable } =
      await import("../clientTakeover");

    expect(useClientTakeoverStore.getState().clientBridgeActions).toBe(false);
    expect(useClientTakeoverStore.getState().gatewayClientTakeover).toBe(false);

    // A second import in the same module registry — the remount shape —
    // hands out the same store and must not stack duplicate listeners.
    const again = await import("../clientTakeover");

    expect(again.useClientTakeoverStore).toBe(useClientTakeoverStore);
    expect(announceHandlers).toHaveLength(1);
    expect(presenceHandlers).toHaveLength(1);
    expect(vi.mocked(onClientBridgeAnnounce)).toHaveBeenCalledTimes(1);
    expect(vi.mocked(client.events.onClientPresence)).toHaveBeenCalledTimes(1);

    // The offered flag reads the AND of the two withdrawn defaults.
    const probe = await renderUI(
      createElement((): string =>
        useClientTakeoverAvailable() ? "offered" : "withdrawn"
      )
    );

    expect(probe.container.textContent).toBe("withdrawn");

    await probe.unmount();
  });

  it("folds the announce: offered only when available names the takeover-client action", async () => {
    const { useClientTakeoverStore } = await import("../clientTakeover");

    announce(true, ["takeover-client"]);
    expect(useClientTakeoverStore.getState().clientBridgeActions).toBe(true);

    // Available but the action is missing from the enumeration.
    announce(true, ["something-else"]);
    expect(useClientTakeoverStore.getState().clientBridgeActions).toBe(false);

    // The vocabulary rides even a withdrawal; available=false wins.
    announce(false, ["takeover-client"]);
    expect(useClientTakeoverStore.getState().clientBridgeActions).toBe(false);

    // The bridge maps an empty Go slice to null; withdrawn either way.
    announce(true, null);
    expect(useClientTakeoverStore.getState().clientBridgeActions).toBe(false);

    announce(true, ["takeover-client"]);
    expect(useClientTakeoverStore.getState().clientBridgeActions).toBe(true);
  });

  it("folds the presence: offered only when available names client-takeover", async () => {
    const { useClientTakeoverStore } = await import("../clientTakeover");

    present(true, ["client-takeover"]);
    expect(useClientTakeoverStore.getState().gatewayClientTakeover).toBe(true);

    // Connected but not declaring the takeover capability.
    present(true, ["files-v1"]);
    expect(useClientTakeoverStore.getState().gatewayClientTakeover).toBe(false);

    // The gateway's goodbye carries the capability list and available=false.
    present(false, ["client-takeover"]);
    expect(useClientTakeoverStore.getState().gatewayClientTakeover).toBe(false);

    // Null capabilities (empty Go slice) read as withdrawn.
    present(true, null);
    expect(useClientTakeoverStore.getState().gatewayClientTakeover).toBe(false);

    present(true, ["client-takeover"]);
    expect(useClientTakeoverStore.getState().gatewayClientTakeover).toBe(true);
  });

  it("offers only when both halves say yes", async () => {
    const { useClientTakeoverAvailable } = await import("../clientTakeover");

    const probe = await renderUI(
      createElement((): string =>
        useClientTakeoverAvailable() ? "offered" : "withdrawn"
      )
    );

    const read = (): string | null => probe.container.textContent;

    // Shell only: withdrawn.
    announce(true, ["takeover-client"]);
    expect(read()).toBe("withdrawn");

    // Both: offered.
    present(true, ["client-takeover"]);
    expect(read()).toBe("offered");

    // Gateway goodbye alone withdraws the offer.
    present(false, ["client-takeover"]);
    expect(read()).toBe("withdrawn");

    await probe.unmount();
  });
});
