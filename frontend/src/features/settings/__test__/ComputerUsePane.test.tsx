import { beforeEach, describe, expect, it, vi } from "vite-plus/test";
import { act } from "react";
import userEvent from "@testing-library/user-event";
import type {
  ComputerConfigView,
  ComputerPermission,
  ComputerStatus,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { Client } from "../../../lib/client";
import { CapabilitiesProvider } from "../../../lib/capabilities";

import ComputerUsePane from "../components/ComputerUsePane";
import type { SettingsPaneConfig } from "../types";
import { renderUI } from "./test-utils";

/** Header config passed to the pane; mirrors the static nav entry. */
const pane: SettingsPaneConfig = {
  key: "computeruse",
  label: "Computer Use",
  icon: "eye",
  description: "The built-in Computer Use MCP server.",
};

/**
 * The client the capability provider injects: one member, the capability
 * read answering the scenario's advertised set (add-host-capabilities
 * design D5 — the pane reads the set through the context, so the tests
 * mount the provider above it with a mock client).
 */
function capabilitiesClient(caps: string[]): Client {
  // SAFETY: the pane and the provider touch only the members mocked here —
  // the appInfo capability read the provider routes through.
  return {
    appInfo: {
      capabilities: async (): Promise<string[]> => caps,
    },
  } as Client;
}

/**
 * Renders the pane under a capability provider advertising `caps`. Desktop
 * and display-capable server scenarios pass a set containing `computer-use`
 * (optionally with `sandbox-displays`); capability-absent scenarios pass [].
 */
async function renderPane(
  caps: string[] = ["computer-use"]
): Promise<ReturnType<typeof renderUI>> {
  const result = await renderUI(
    <CapabilitiesProvider client={capabilitiesClient(caps)}>
      <ComputerUsePane pane={pane} />
    </CapabilitiesProvider>
  );

  // The provider's capability read settles after mount; flush it inside act
  // so the pane re-renders with the advertised set before assertions.
  await act(async () => {});

  return result;
}

/** The persisted toggle the mocked round trip reads and writes. */
let computerSettings: ComputerConfigView = { enabled: false };

/** The status aggregate the mocked read returns. */
let statusRead: ComputerStatus;

/** The fresh status the next Check again returns; null keeps the base. */
let checkStatus: ComputerStatus | null = null;

/** The deep links the Manage clicks opened (the client opener records). */
const openedURLs: string[] = [];

/** The ungranted macOS pair the desktop probes report (design D6). */
function ungrantedPermissions(): ComputerStatus["permissions"] {
  return [
    {
      name: "Accessibility",
      granted: false,
      manage_url:
        "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
    },
    {
      name: "Screen Recording",
      granted: false,
      manage_url:
        "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
    },
  ];
}

/** The status aggregate fixture: desktop build, everything granted, ready —
 * tests patch toward the state under test. */
function makeStatus(patch: Partial<ComputerStatus> = {}): ComputerStatus {
  return {
    available: true,
    enabled: false,
    status: "off",
    permissions: [
      { name: "Accessibility", granted: true, manage_url: "" },
      { name: "Screen Recording", granted: true, manage_url: "" },
    ],
    driver: { state: "ready" },
    supervision: "connected",
    ...patch,
  };
}

vi.mock("../../../lib/client", () => ({
  client: {
    settings: {
      computerConfig: vi.fn(async (): Promise<ComputerConfigView> => ({
        ...computerSettings,
      })),
      saveComputerConfig: vi.fn(async (view: ComputerConfigView) => {
        computerSettings = { ...view };
        // Mirror the backend aggregate: the status read carries the toggle.
        statusRead = { ...statusRead, enabled: view.enabled };
      }),
      computerStatus: vi.fn(async (): Promise<ComputerStatus> => ({
        ...statusRead,
        permissions: statusRead.permissions
          ? statusRead.permissions.map((p: ComputerPermission) => ({ ...p }))
          : statusRead.permissions,
      })),
      // Mimic the backend Check again: a re-probe (whose grant change
      // restarts the driver backend-side) returning the fresh aggregate.
      checkComputerPermissions: vi.fn(async (): Promise<ComputerStatus> => {
        if (checkStatus) statusRead = checkStatus;

        return {
          ...statusRead,
          permissions: statusRead.permissions
            ? statusRead.permissions.map((p: ComputerPermission) => ({ ...p }))
            : statusRead.permissions,
        };
      }),
      promptComputerPermissions: vi.fn(async (): Promise<void> => undefined),
      // The Manage deep link rides the host opener through the bound
      // service (add-computer-use design D6); the mock records the URL.
      openComputerManageURL: vi.fn(async (url: string): Promise<void> => {
        openedURLs.push(url);
      }),
    },
  },
}));

import { client } from "../../../lib/client";

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  settings: {
    computerConfig: MockFn;
    saveComputerConfig: MockFn;
    computerStatus: MockFn;
    checkComputerPermissions: MockFn;
    promptComputerPermissions: MockFn;
  };
};

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

describe("ComputerUsePane", () => {
  beforeEach(() => {
    computerSettings = { enabled: false };
    statusRead = makeStatus();
    checkStatus = null;
    openedURLs.length = 0;
    vi.clearAllMocks();
  });

  it("fresh enable shows the permission path: ungranted rows with Manage actions, awaiting status, no daemon", async () => {
    computerSettings = { enabled: true };
    statusRead = makeStatus({
      enabled: true,
      status: "awaiting-permissions",
      permissions: ungrantedPermissions(),
      // Supervision stays unconnected — no daemon runs pre-grant (spec
      // computer-use "Permission warm-up gate": zero tools, no daemon).
      supervision: "unknown",
      driver: { state: "ready" },
    });

    const { findByTestId, getByTestId, queryAllByText } = await renderPane();

    await findByTestId("computeruse-pane");

    // The toggle carries the persisted enabled state.
    const toggle = getByTestId("computer-toggle");

    expect(toggle.getAttribute("aria-checked")).toBe("true");

    // Both permissions list with their live ungranted state and Manage.
    expect(
      getByTestId("computer-permission-Accessibility").getAttribute(
        "data-granted"
      )
    ).toBe("false");
    expect(
      getByTestId("computer-permission-Screen Recording").getAttribute(
        "data-granted"
      )
    ).toBe("false");
    expect(
      getByTestId("computer-permission-manage-Accessibility")
    ).toBeTruthy();
    expect(
      getByTestId("computer-permission-manage-Screen Recording")
    ).toBeTruthy();
    expect(queryAllByText("not granted").length).toBe(2);

    // The status line reports awaiting permissions (warn dot), not ready.
    expect(getByTestId("computer-status").getAttribute("data-status")).toBe(
      "awaiting-permissions"
    );
    expect(getByTestId("computer-status-dot").getAttribute("data-status")).toBe(
      "warn"
    );
    expect(getByTestId("computer-status").textContent).toContain(
      "waiting for permissions"
    );
    expect(getByTestId("computer-status").textContent).not.toContain("ready");
    // Probing on load never raises a prompt (design D6).
    expect(
      mockedClient.settings.promptComputerPermissions
    ).not.toHaveBeenCalled();
  });

  it("enabling saves first, then raises the OS prompts host-side (add-computer-use design D6)", async () => {
    const user = userEvent.setup();

    const { getByTestId, findByTestId } = await renderPane();

    await findByTestId("computeruse-pane");

    await user.click(getByTestId("computer-toggle"));

    expect(mockedClient.settings.saveComputerConfig).toHaveBeenCalledTimes(1);
    expect(mockedClient.settings.saveComputerConfig).toHaveBeenCalledWith({
      enabled: true,
    });
    expect(
      mockedClient.settings.promptComputerPermissions
    ).toHaveBeenCalledTimes(1);
    // The toggle flips and the status read refreshes after the round trip.
    expect(getByTestId("computer-toggle").getAttribute("aria-checked")).toBe(
      "true"
    );
    expect(mockedClient.settings.computerStatus).toHaveBeenCalledTimes(2);
  });

  it("disabling saves enabled=false and raises no prompt", async () => {
    computerSettings = { enabled: true };
    statusRead = makeStatus({ enabled: true, status: "ready" });
    const user = userEvent.setup();

    const { getByTestId, findByTestId } = await renderPane();

    await findByTestId("computeruse-pane");

    await user.click(getByTestId("computer-toggle"));

    expect(mockedClient.settings.saveComputerConfig).toHaveBeenCalledWith({
      enabled: false,
    });
    expect(
      mockedClient.settings.promptComputerPermissions
    ).not.toHaveBeenCalled();
  });

  it("Check again applies a grant: re-probes, reports granted, and advances toward ready", async () => {
    statusRead = makeStatus({
      enabled: true,
      status: "awaiting-permissions",
      permissions: ungrantedPermissions(),
      supervision: "unknown",
    });
    // The user granted everything in System Settings; Check again returns
    // the fresh aggregate (the backend restarted the driver on the change).
    checkStatus = makeStatus({
      enabled: true,
      status: "ready",
      permissions: [
        {
          name: "Accessibility",
          granted: true,
          manage_url:
            "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
        },
        {
          name: "Screen Recording",
          granted: true,
          manage_url:
            "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
        },
      ],
      supervision: "connected",
    });
    const user = userEvent.setup();

    const { getByTestId, findByTestId } = await renderPane();

    expect(getByTestId("computer-status").getAttribute("data-status")).toBe(
      "awaiting-permissions"
    );

    await user.click(getByTestId("computer-check-again"));

    expect(
      mockedClient.settings.checkComputerPermissions
    ).toHaveBeenCalledTimes(1);
    expect(getByTestId("computer-status").getAttribute("data-status")).toBe(
      "ready"
    );
    expect(getByTestId("computer-status-dot").getAttribute("data-status")).toBe(
      "running"
    );
    expect(
      (await findByTestId("computer-permission-Accessibility")).getAttribute(
        "data-granted"
      )
    ).toBe("true");
  });

  it("ready state renders green with granted permissions", async () => {
    computerSettings = { enabled: true };
    statusRead = makeStatus({ enabled: true, status: "ready" });

    const { getByTestId, findByTestId, queryAllByText } = await renderPane();

    await findByTestId("computeruse-pane");

    expect(getByTestId("computer-status").getAttribute("data-status")).toBe(
      "ready"
    );
    expect(getByTestId("computer-status-dot").getAttribute("data-status")).toBe(
      "running"
    );
    expect(getByTestId("computer-status").textContent).toContain("ready");
    expect(
      getByTestId("computer-permission-Accessibility").getAttribute(
        "data-granted"
      )
    ).toBe("true");
    expect(queryAllByText("not granted").length).toBe(0);
    expect(getByTestId("computer-driver").getAttribute("data-state")).toBe(
      "ready"
    );
  });

  it("a failed driver verification surfaces the integrity failure", async () => {
    computerSettings = { enabled: true };
    statusRead = makeStatus({
      enabled: true,
      status: "failed",
      status_detail: "digest mismatch for cua-driver 0.41.2",
      permissions: [],
      driver: {
        state: "failed",
        detail: "digest mismatch for cua-driver 0.41.2",
      },
    });

    const { findByTestId, getByTestId, queryByTestId } = await renderPane();

    await findByTestId("computeruse-pane");

    expect(getByTestId("computer-status-dot").getAttribute("data-status")).toBe(
      "error"
    );
    expect(getByTestId("computer-status-reason").textContent).toContain(
      "digest mismatch"
    );
    expect(getByTestId("computer-driver").getAttribute("data-state")).toBe(
      "failed"
    );
    expect(getByTestId("computer-driver-error").textContent).toContain(
      "digest mismatch for cua-driver 0.41.2"
    );
    // No permission ceremony on this fixture — no card renders.
    expect(queryByTestId("computer-permissions")).toBeNull();
  });

  it("a host that does not advertise computer-use presents the capability as unavailable with no working toggle (add-sandbox-seam two-gate rule)", async () => {
    statusRead = makeStatus({
      available: false,
      enabled: false,
      status: "unavailable",
      permissions: null,
      driver: { state: "pending" },
      supervision: "",
    });

    // The host advertises nothing — the unavailable presentation stands.
    const { getByTestId, findByTestId, queryByTestId } = await renderPane([]);

    await findByTestId("computeruse-pane");

    // The unavailable presentation replaces every control that cannot work.
    expect(getByTestId("computer-unavailable").textContent).toContain(
      "server mode"
    );
    expect(queryByTestId("computer-toggle")).toBeNull();
    expect(queryByTestId("computer-check-again")).toBeNull();
    expect(queryByTestId("computer-permissions")).toBeNull();
    expect(queryByTestId("computer-driver")).toBeNull();

    // The status line still names the state.
    expect(getByTestId("computer-status").getAttribute("data-status")).toBe(
      "unavailable"
    );
    expect(getByTestId("computer-status-dot").getAttribute("data-status")).toBe(
      "idle"
    );
  });

  it("an advertised computer-use capability presents the lane as available on a display-capable server (add-sandbox-seam)", async () => {
    // Server shape: no OS permission ceremony, no desktop-only rows — the
    // backend probes an empty permission list on such hosts.
    statusRead = makeStatus({
      enabled: false,
      status: "off",
      permissions: [],
      supervision: "connected",
    });

    const { getByTestId, findByTestId, queryByTestId } = await renderPane([
      "computer-use",
    ]);

    await findByTestId("computeruse-pane");

    // No unavailable card, full lane renders — including the toggle.
    expect(queryByTestId("computer-unavailable")).toBeNull();
    expect(getByTestId("computer-toggle")).toBeTruthy();
    expect(getByTestId("computer-enable")).toBeTruthy();
    // No permission card on a server host, and no desktop-only Linux note.
    expect(queryByTestId("computer-permissions")).toBeNull();
    expect(queryByTestId("computer-linux-note")).toBeNull();
    expect(queryByTestId("computer-sandbox-note")).toBeNull();
  });

  it("the computer-use capability gate wins over the status aggregate: unadvertised hides the available lane", async () => {
    // The status read claims available, but the host does not advertise the
    // capability — the two-gate rule keeps the controls hidden.
    statusRead = makeStatus({ available: true, status: "off" });

    const { getByTestId, findByTestId, queryByTestId } = await renderPane([]);

    await findByTestId("computeruse-pane");

    expect(getByTestId("computer-unavailable")).toBeTruthy();
    expect(queryByTestId("computer-toggle")).toBeNull();
    expect(queryByTestId("computer-enable")).toBeNull();
  });

  it("an advertised sandbox-displays capability renders the virtual-display helper note", async () => {
    statusRead = makeStatus({ enabled: true, status: "ready" });

    const { getByTestId, findByTestId } = await renderPane([
      "computer-use",
      "sandbox-displays",
    ]);

    await findByTestId("computeruse-pane");

    expect(getByTestId("computer-sandbox-note").textContent).toContain(
      "own virtual display"
    );
  });

  it("without sandbox-displays the virtual-display helper note does not render", async () => {
    statusRead = makeStatus({ enabled: true, status: "ready" });

    const { findByTestId, queryByTestId } = await renderPane(["computer-use"]);

    await findByTestId("computeruse-pane");

    expect(queryByTestId("computer-sandbox-note")).toBeNull();
  });

  it("Manage opens the permission's deep link into System Settings", async () => {
    statusRead = makeStatus({
      enabled: true,
      status: "awaiting-permissions",
      permissions: ungrantedPermissions(),
    });

    const { getByTestId, findByTestId } = await renderPane();

    await findByTestId("computeruse-pane");

    getByTestId("computer-permission-manage-Accessibility").click();

    expect(openedURLs).toEqual([
      "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
    ]);
  });
});
