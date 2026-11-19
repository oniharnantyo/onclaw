/**
 * PanelHost tests (add-panel-host, task 1.4): the ported shell contract.
 * The consumer's home element IS the host's content at zero tabs (island),
 * the pinned first strip entry leads the strip with tabs open (no close
 * affordance, aria-current while home is active, clicking it returns home
 * while every tab stays listed), closing the last tab returns home, no home
 * and no tabs renders nothing, `tabsEnabled = false` suppresses the tab
 * surface (group sessions, D5), the collapsed fold stays mounted and inert
 * with `open()` restoring it (D5), the drag/keyboard resizer persists the
 * width under the width preference key, and an unknown kind renders the
 * not-registered fallback without crashing the host (D2).
 */
import { act } from "react";
import { fireEvent, screen } from "@testing-library/dom";
import { beforeEach, describe, expect, it } from "vite-plus/test";

import { PanelHost } from "../PanelHost";
import { NOT_REGISTERED_TESTID, registerPanelView } from "../registry";
import { usePanelStore } from "../store";
import type { PanelTab } from "../types";
import { renderUI, stubLocalStorage } from "./test-utils";

// A registered view the host renders for an open tab; the component narrows
// its own data from `unknown` (design D2's trust model).
registerPanelView({
  kind: "host-note",
  scope: "session",
  component: ({ tab }: { tab: PanelTab }) => {
    // SAFETY: the registry hands every def `data: unknown` — this test
    // renderer is the boundary that narrows its own payload shape.
    const text = String((tab.data as { text?: string }).text ?? "");

    return <div data-testid="host-note-view">{text}</div>;
  },
});

// The consumer's home element — ONE element object handed to both surfaces
// (D5 shared-element rule).
const home = <div data-testid="host-home">Home island</div>;

const homeTab = { label: "Home", ariaLabel: "Home" };

/** Opens a tab through the store's public action. */
async function openTab(
  input: Parameters<ReturnType<typeof usePanelStore.getState>["open"]>[0]
): Promise<void> {
  await act(async () => {
    usePanelStore.getState().open(input);
  });
}

/** The only open tab's id (tabs are addressed by position — ids are minted
 * by a module-level counter). */
function onlyTabID(): string {
  const tabs = usePanelStore.getState().tabs;

  if (tabs.length !== 1)
    throw new Error(`expected one tab, got ${tabs.length}`);

  return tabs[0]!.id;
}

function closeButtons(): NodeListOf<HTMLElement> {
  return screen
    .getByTestId("panel-tabs")
    .querySelectorAll("[data-testid^='panel-tab-close-']");
}

beforeEach(() => {
  stubLocalStorage();

  return act(async () => {
    usePanelStore.setState({
      tabs: [],
      activeID: null,
      collapsed: false,
      scopeKey: null,
    });
  });
});

describe("PanelHost — home slot (design D5)", () => {
  it("renders the home element as the host's content at zero tabs", async () => {
    await renderUI(<PanelHost home={home} homeTab={homeTab} />);

    // The island: the docked glass aside, the home element inside, no strip.
    const bar = screen.getByTestId("chat-right-bar");

    expect(bar.className).toContain("glass-panel");
    expect(bar.className).toContain("hidden");
    expect(bar.className).toContain("xl:flex");
    expect(bar.contains(screen.getByTestId("host-home"))).toBe(true);
    expect(screen.queryByTestId("panel-tabs")).toBeNull();
    expect(screen.queryByTestId("panel-identity-tab")).toBeNull();
    // The resize affordance exists in the island too (one width preference).
    expect(screen.getByTestId("sidebar-resize")).toBeTruthy();
  });

  it("renders nothing with no home and no tabs", async () => {
    await renderUI(<PanelHost homeTab={homeTab} />);

    expect(screen.queryByTestId("chat-right-bar")).toBeNull();
  });

  it("renders the tab shell without a pinned entry when tabs are open and no home is provided", async () => {
    const view = await renderUI(<PanelHost homeTab={homeTab} />);

    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note",
      data: {},
    });

    expect(screen.getByTestId("chat-right-bar")).toBeTruthy();
    expect(screen.queryByTestId("panel-identity-tab")).toBeNull();
    expect(closeButtons()).toHaveLength(1);

    await view.unmount();
  });

  it("suppresses the tab surface entirely when tabsEnabled is false (group sessions)", async () => {
    // A tab open in the store (e.g. opened before the group session): the
    // suppression runs before any tab rendering — the island holds the home
    // content alone and the open tab stays invisible in the store.
    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note",
      data: {},
    });

    await renderUI(
      <PanelHost home={home} homeTab={homeTab} tabsEnabled={false} />
    );

    expect(screen.getByTestId("host-home")).toBeTruthy();
    expect(screen.queryByTestId("panel-tabs")).toBeNull();
    expect(screen.queryByTestId("panel-identity-tab")).toBeNull();
    expect(screen.queryByTestId("host-note-view")).toBeNull();
  });
});

describe("PanelHost — tab shell", () => {
  it("swaps the SAME aside to the overlay shell on open and leads the strip with the pinned home entry", async () => {
    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);

    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note 1",
      data: { text: "hello note" },
    });

    // Exactly one bar: the tab shell replaced the island in place.
    expect(screen.getAllByTestId("chat-right-bar")).toHaveLength(1);
    expect(screen.queryByTestId("host-home")).toBeNull();

    // Overlay sheet below xl, docked column at xl (the ported classes).
    const bar = screen.getByTestId("chat-right-bar");

    expect(bar.className).toContain("absolute");
    expect(bar.className).toContain("inset-y-0");
    expect(bar.className).toContain("z-30");
    expect(bar.className).toContain("xl:relative");
    expect(bar.className).toContain("xl:w-[var(--sidebar-width)]");

    // The pinned entry leads the strip: first child, the consumer's label,
    // no close affordance of its own.
    const pinned = screen.getByTestId("panel-identity-tab");

    expect(screen.getByTestId("panel-tabs").firstElementChild).toBe(pinned);
    expect(pinned.getAttribute("aria-label")).toBe("Home");
    expect(pinned.getAttribute("title")).toBe("Home");
    expect(
      pinned.querySelectorAll("[data-testid^='panel-tab-close-']")
    ).toHaveLength(0);
    expect(closeButtons()).toHaveLength(1);

    // The preview tab is the active surface; the pinned entry reads inactive.
    const tabButton = screen.getByTestId(`panel-tab-${onlyTabID()}`);

    expect(tabButton.getAttribute("aria-selected")).toBe("true");
    expect(pinned.getAttribute("aria-current")).toBeNull();
    expect(tabButton.getAttribute("aria-current")).toBeNull();

    // The registered renderer mounted with the tab.
    await screen.findByTestId("host-note-view");
    expect(screen.getByTestId("panel-content").textContent).toContain(
      "hello note"
    );

    // The content surface is the panel labelled by the active tab, and the
    // pinned entry stays outside the tablist group.
    const surface = screen.getByTestId("panel-surface");

    expect(surface.className).toContain("od-fade");
    expect(surface.getAttribute("role")).toBe("tabpanel");
    expect(surface.getAttribute("aria-labelledby")).toBe(tabButton.id);
    expect(screen.getByRole("tablist").contains(pinned)).toBe(false);

    await view.unmount();
  });

  it("activating the pinned entry shows the home element inside the shell, tabs still listed", async () => {
    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);

    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note 1",
      data: { text: "hello note" },
    });

    await act(async () => {
      fireEvent.click(screen.getByTestId("panel-identity-tab"));
    });

    // The SAME home element now renders inside the shell's surface (D5).
    const surface = screen.getByTestId("panel-surface");

    expect(surface.contains(screen.getByTestId("host-home"))).toBe(true);
    expect(screen.getByTestId("panel-content").textContent).not.toContain(
      "hello note"
    );

    // Every open tab stays listed; the pinned entry reads active.
    expect(closeButtons()).toHaveLength(1);
    expect(
      screen.getByTestId("panel-identity-tab").getAttribute("aria-current")
    ).toBe("true");
    expect(
      screen
        .getByTestId(`panel-tab-${onlyTabID()}`)
        .getAttribute("aria-selected")
    ).toBe("false");

    // Clicking the tab takes the surface back.
    await act(async () => {
      fireEvent.click(screen.getByTestId(`panel-tab-${onlyTabID()}`));
    });

    await screen.findByTestId("host-note-view");
    expect(screen.queryByTestId("host-home")).toBeNull();

    await view.unmount();
  });

  it("closing the last tab returns the host to the home element", async () => {
    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);

    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note 1",
      data: {},
    });

    await act(async () => {
      fireEvent.click(screen.getByTestId(`panel-tab-close-${onlyTabID()}`));
    });

    // The island is back — the home element as the host's content, no strip.
    expect(screen.getByTestId("chat-right-bar").className).toContain(
      "glass-panel"
    );
    expect(screen.getByTestId("host-home")).toBeTruthy();
    expect(screen.queryByTestId("panel-tabs")).toBeNull();

    await view.unmount();
  });

  it("raises an already-open identity instead of duplicating the strip entry", async () => {
    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);

    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note 1",
      data: {},
    });
    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note 1 again",
      data: {},
    });

    expect(closeButtons()).toHaveLength(1);

    await view.unmount();
  });

  it("renders the not-registered fallback for an unknown kind and stays interactive", async () => {
    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);

    await openTab({
      kind: "host-never-registered",
      identity: "ghost",
      title: "Ghost view",
      data: {},
    });

    // The fallback notice renders instead of crashing (design D2).
    const fallback = screen.getByTestId(NOT_REGISTERED_TESTID);

    expect(fallback.textContent).toContain("Ghost view");
    expect(fallback.textContent).toContain("host-never-registered");

    // The host stays interactive: the tab closes normally and home returns.
    await act(async () => {
      fireEvent.click(screen.getByTestId(`panel-tab-close-${onlyTabID()}`));
    });

    expect(screen.getByTestId("host-home")).toBeTruthy();

    await view.unmount();
  });
});

describe("PanelHost — collapsed fold (design D5)", () => {
  it("folds keep-mounted to zero size, inert, and restores in place", async () => {
    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);
    const bar = screen.getByTestId("chat-right-bar");

    await act(async () => {
      usePanelStore.getState().setCollapsed(true);
    });

    // Keep-mounted fold: the SAME aside, zero inline size, nothing
    // focusable inside — the home content survives inside it.
    expect(screen.getByTestId("chat-right-bar")).toBe(bar);
    expect(bar.hasAttribute("inert")).toBe(true);
    expect(bar.style.width).toBe("0px");
    expect(bar.style.pointerEvents).toBe("none");
    expect(bar.style.overflow).toBe("hidden");
    expect(bar.contains(screen.getByTestId("host-home"))).toBe(true);

    await act(async () => {
      usePanelStore.getState().setCollapsed(false);
    });

    // Restored from the same nodes — not a remount.
    expect(screen.getByTestId("chat-right-bar")).toBe(bar);
    expect(bar.hasAttribute("inert")).toBe(false);
    expect(bar.style.width).toBe("");

    await view.unmount();
  });

  it("restores the host when a view opens into the collapsed bar", async () => {
    await act(async () => {
      usePanelStore.getState().setCollapsed(true);
    });

    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);
    const bar = screen.getByTestId("chat-right-bar");

    expect(bar.hasAttribute("inert")).toBe(true);

    await openTab({
      kind: "host-note",
      identity: "n1",
      title: "Note 1",
      data: { text: "hello note" },
    });

    // open() un-collapses (D5): the fold drops, the new tab shows.
    expect(usePanelStore.getState().collapsed).toBe(false);
    expect(screen.getByTestId("chat-right-bar")).toBe(bar);
    expect(bar.hasAttribute("inert")).toBe(false);
    expect(bar.style.width).toBe("");
    expect(screen.getByTestId("panel-tabs")).toBeTruthy();
    await screen.findByTestId("host-note-view");

    await view.unmount();
  });
});

describe("PanelHost — resize persistence", () => {
  it("persists the dragged width clamped to the minimum under the width key", async () => {
    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);

    await act(async () => {
      fireEvent.pointerDown(screen.getByTestId("sidebar-resize"));
      // jsdom rects are all zero, so the bar's right edge sits at x=0:
      // dragging the pointer right of it drives the width below the clamp.
      window.dispatchEvent(new MouseEvent("pointermove", { clientX: 1000 }));
      window.dispatchEvent(new MouseEvent("pointerup"));
    });

    expect(localStorage.getItem("buddies.chatSidebarWidth")).toBe("220");

    await view.unmount();
  });

  it("resizes by the 4px step with the arrow keys and clamps with Home/End", async () => {
    stubLocalStorage({ "buddies.chatSidebarWidth": "300" });

    const view = await renderUI(<PanelHost home={home} homeTab={homeTab} />);
    const handle = screen.getByTestId("sidebar-resize");

    expect(handle.getAttribute("aria-valuenow")).toBe("300");

    await act(async () => {
      fireEvent.keyDown(handle, { key: "ArrowLeft" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("304");
    expect(localStorage.getItem("buddies.chatSidebarWidth")).toBe("304");

    await act(async () => {
      fireEvent.keyDown(handle, { key: "ArrowRight" });
    });
    expect(localStorage.getItem("buddies.chatSidebarWidth")).toBe("300");

    await act(async () => {
      fireEvent.keyDown(handle, { key: "Home" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("220");

    await act(async () => {
      fireEvent.keyDown(handle, { key: "End" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("560");
    expect(localStorage.getItem("buddies.chatSidebarWidth")).toBe("560");

    await view.unmount();
  });

  it("namespaces the width preference under the widthKey prop", async () => {
    const view = await renderUI(
      <PanelHost
        home={home}
        homeTab={homeTab}
        widthKey="buddies.testPanelWidth"
      />
    );

    await act(async () => {
      fireEvent.pointerDown(screen.getByTestId("sidebar-resize"));
      window.dispatchEvent(new MouseEvent("pointermove", { clientX: 1000 }));
      window.dispatchEvent(new MouseEvent("pointerup"));
    });

    expect(localStorage.getItem("buddies.testPanelWidth")).toBe("220");
    // The default chat key stayed untouched.
    expect(localStorage.getItem("buddies.chatSidebarWidth")).toBeNull();

    await view.unmount();
  });
});
