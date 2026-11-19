/**
 * Component tests for the Devices pane (add-device-pairing tasks 3.3, spec
 * settings "Devices pane"): renders every enrolled device's secret-free row
 * (name, curve, enrolled date, last-seen with "never" for a device that has
 * not authenticated yet), revokes through the confirm dialog (the row then
 * disappears), renders the empty state, and renders no secret-looking
 * material anywhere. The lib client is mocked wholesale.
 */
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";
import userEvent from "@testing-library/user-event";
import type { DeviceView } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { Client } from "../../../lib/client";

import DevicesPane from "../components/DevicesPane";
import type { SettingsPaneConfig } from "../types";
import { renderUI } from "./test-utils";

/** Header config passed to the pane; mirrors the static nav entry. */
const pane: SettingsPaneConfig = {
  key: "devices",
  label: "Devices",
  icon: "shield",
  description:
    "Devices paired with this gateway — revoke one to end its sessions.",
};

/** The current listing the mocked client serves; revoke mutates it. */
let devices: DeviceView[];

vi.mock("../../../lib/client", () => ({
  client: {
    devices: {
      list: vi.fn(async (): Promise<DeviceView[]> => devices),
      revoke: vi.fn(async (deviceID: number): Promise<void> => {
        devices = devices.filter((device) => device.id !== deviceID);
      }),
    },
  },
}));

import { client } from "../../../lib/client";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  devices: {
    list: MockFn;
    revoke: MockFn;
  };
};

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

/** One enrolled, since-seen laptop (last-seen rides "just now"). */
function makeSeenLaptop(): DeviceView {
  return {
    id: 1,
    name: "Work laptop",
    curve: "ed25519",
    createdAt: "2026-01-02T03:04:05Z",
    lastSeenAt: new Date().toISOString(),
  };
}

/** One enrolled but never-authenticated phone (null last-seen). */
function makeNeverSeenPhone(): DeviceView {
  return {
    id: 2,
    name: "Phone",
    curve: "p256",
    createdAt: "2026-01-03T09:00:00Z",
    lastSeenAt: null,
  };
}

describe("DevicesPane", () => {
  beforeEach(() => {
    devices = [];
    vi.clearAllMocks();
  });

  it("renders every enrolled device with curve, enrolled date, and last-seen", async () => {
    devices = [makeSeenLaptop(), makeNeverSeenPhone()];

    const { findByTestId, getByTestId } = await renderUI(
      <DevicesPane pane={pane} />
    );

    expect(await findByTestId("devices-list")).toBeTruthy();
    expect(mockedClient.devices.list).toHaveBeenCalled();

    const laptop = getByTestId("device-1");
    expect(laptop.textContent).toContain("Work laptop");
    expect(laptop.textContent).toContain("ed25519");
    expect(laptop.textContent).toContain("Enrolled");
    expect(laptop.textContent).toContain("Last seen");

    // The never-authenticated device renders "never", not a raw timestamp.
    const phone = getByTestId("device-2");
    expect(phone.textContent).toContain("Phone");
    expect(phone.textContent).toContain("p256");
    expect(phone.textContent).toContain("Last seen never");
    expect(phone.textContent).not.toContain("Last seen 20");
  });

  it("renders no secret-looking material anywhere in the pane", async () => {
    devices = [makeSeenLaptop(), makeNeverSeenPhone()];

    const { findByTestId } = await renderUI(<DevicesPane pane={pane} />);

    await findByTestId("devices-list");

    // The pane body: no key/token/code-bearing words and no base64-shaped
    // run (spec settings "Devices pane": no secret material rendered).
    const body = document.querySelector('[data-testid="devices-pane"]');
    expect(body).toBeTruthy();
    const text = body?.textContent ?? "";
    expect(text).not.toMatch(/publicKey|public key|sessionToken|pairing code/i);
    expect(text).not.toMatch(/[A-Za-z0-9+/]{32,}/);
  });

  it("revokes through the confirm dialog and drops the row", async () => {
    devices = [makeSeenLaptop(), makeNeverSeenPhone()];
    const user = userEvent.setup();

    const { findByTestId, getByTestId, queryByTestId } = await renderUI(
      <DevicesPane pane={pane} />
    );

    await findByTestId("devices-list");

    await user.click(getByTestId("device-revoke-2"));

    // The confirmation step fronts the call.
    await findByTestId("devices-revoke-dialog");
    expect(mockedClient.devices.revoke).not.toHaveBeenCalled();

    await user.click(getByTestId("devices-revoke-confirm"));

    expect(mockedClient.devices.revoke).toHaveBeenCalledWith(2);

    // The revoked row is gone; the other device is untouched.
    await findByTestId("devices-list");
    expect(queryByTestId("device-2")).toBeNull();
    expect(getByTestId("device-1")).toBeTruthy();
  });

  it("cancels the revoke and keeps the row", async () => {
    devices = [makeSeenLaptop()];
    const user = userEvent.setup();

    const { findByTestId, getByTestId } = await renderUI(
      <DevicesPane pane={pane} />
    );

    await findByTestId("devices-list");

    await user.click(getByTestId("device-revoke-1"));
    await user.click(await findByTestId("devices-revoke-cancel"));

    expect(mockedClient.devices.revoke).not.toHaveBeenCalled();
    expect(getByTestId("device-1")).toBeTruthy();
  });

  it("renders the empty state when no device is paired", async () => {
    const { findByTestId, queryByTestId } = await renderUI(
      <DevicesPane pane={pane} />
    );

    expect(await findByTestId("devices-empty")).toBeTruthy();
    expect(queryByTestId("devices-list")).toBeNull();
  });

  it("renders the load failure without rows", async () => {
    mockedClient.devices.list.mockRejectedValueOnce(
      new Error("bridge unavailable")
    );

    const { findByTestId, queryByTestId } = await renderUI(
      <DevicesPane pane={pane} />
    );

    expect(await findByTestId("devices-error")).toBeTruthy();
    expect(queryByTestId("devices-list")).toBeNull();
  });

  it("shows a revoke failure and keeps the row", async () => {
    devices = [makeSeenLaptop()];
    mockedClient.devices.revoke.mockRejectedValueOnce(
      new Error("revoke failed")
    );
    const user = userEvent.setup();

    const { findByTestId, getByTestId } = await renderUI(
      <DevicesPane pane={pane} />
    );

    await findByTestId("devices-list");

    await user.click(getByTestId("device-revoke-1"));
    await user.click(getByTestId("devices-revoke-confirm"));

    expect(await findByTestId("devices-revoke-error")).toBeTruthy();
    expect(getByTestId("device-1")).toBeTruthy();
  });
});
