/**
 * Shell tests (redesign-shell-layout tasks 1.1–1.3): the quiet textless
 * strip, the Settings full-island swap of the Sessions island, and the
 * persisted rail hide (compact-nav-rail: the icon rail is the rail's
 * permanent grammar; hiding folds it to zero while mounted). The heavy view
 * modules are mocked wholesale; the real SessionRail renders against a
 * seeded chat store.
 */
import { act, createElement, type ReactElement } from "react";
import { fireEvent, screen, within } from "@testing-library/dom";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type {
  Agent,
  Session,
} from "../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import App from "../App";
import { useChatStore } from "../features/chat/store";
import { useNavStore } from "../stores/nav";
import { usePlatformStore } from "../stores/platform";
import { renderUI } from "./test-utils";

// The shell subscribes to the settings signal and the notification deep
// links (add-desktop-notifications task 6.3), and the theme store's platform
// sync touches windowTheme; all route through the mocked client.
// add-host-capabilities 3.2: the mounted CapabilitiesProvider probes the
// host's capability set once on mount — a rejected read is the safe default
// (the empty set), and the shell tests gate on nothing.
vi.mock("../lib/client", () => ({
  client: {
    appInfo: {
      capabilities: vi.fn(async (): Promise<string[]> => [
        "files-v1",
        "notifications",
      ]),
    },
    events: {
      onSettingsOpen: vi.fn((_handler: () => void) => (): void => undefined),
      // The desktop rail's workspace switcher (add-server-switcher tasks
      // 1.2/1.3) boots through these on its desktop-gated init; an empty
      // registry and no pending link keep the shell tests quiet.
      onServersConnect: vi.fn((_handler: () => void) => (): void => undefined),
    },
    notifications: {
      onNotificationOpen: vi.fn(
        (_handler: () => void) => (): void => undefined
      ),
    },
    servers: {
      list: vi.fn(async () => []),
      add: vi.fn(async () => null),
      remove: vi.fn(async (): Promise<void> => undefined),
      probe: vi.fn(async () => ({ alive: true, status: 200 })),
      open: vi.fn(async (): Promise<void> => undefined),
      takePendingConnect: vi.fn(async () => null),
    },
    windowTheme: {
      setLight: vi.fn((): Promise<void> => Promise.resolve()),
    },
  },
}));

// Heavy views are stubbed: the shell tests assert the chrome around them,
// not their contents.
vi.mock("../features/chat", () => ({
  default: (): ReactElement =>
    createElement("div", { "data-testid": "chat-view-mock" }),
}));

vi.mock("../features/settings", () => ({
  default: (): ReactElement =>
    createElement("div", { "data-testid": "settings-view-mock" }),
}));

vi.mock("../features/scheduler", () => ({
  default: (): ReactElement =>
    createElement("div", { "data-testid": "scheduler-view-mock" }),
}));

vi.mock("../features/knowledge", () => ({
  default: (): ReactElement =>
    createElement("div", { "data-testid": "knowledge-view-mock" }),
}));

const agent: Agent = {
  ID: "a1",
  Name: "Scout",
  ProviderID: "prov",
  Model: "gpt-test",
  Effort: "",
  Slug: "scout",
  Description: "",
  Brief: "",
  Avatar: null,
  SubagentsEnabled: true,
  PromptsStatus: "ready",
  PromptsError: "",
  ContextWindow: 0,
  Temperature: 0.7,
  MaxTokens: 0,
  Tools: null,
  Skills: null,
  MCPServers: null,
  CreatedAt: "2026-01-01T00:00:00Z",
  UpdatedAt: "2026-01-01T00:00:00Z",
};

const sessions: Session[] = [
  {
    ID: "s1",
    AgentID: "a1",
    Title: "First",
    Model: "",
    Effort: "",
    CreatedAt: "2026-01-01T00:00:00Z",
    LastActivityAt: "2026-01-01T00:00:00Z",
    ArchivedAt: "0001-01-01T00:00:00Z",
    Preview: "",
  },
  {
    ID: "s2",
    AgentID: "a1",
    Title: "Second",
    Model: "",
    Effort: "",
    CreatedAt: "2026-01-02T00:00:00Z",
    LastActivityAt: "2026-01-02T00:00:00Z",
    ArchivedAt: "0001-01-01T00:00:00Z",
    Preview: "",
  },
  {
    ID: "s3",
    AgentID: "a1",
    Title: "Third",
    Model: "",
    Effort: "",
    CreatedAt: "2026-01-03T00:00:00Z",
    LastActivityAt: "2026-01-03T00:00:00Z",
    ArchivedAt: "0001-01-01T00:00:00Z",
    Preview: "",
  },
];

function railAside(): HTMLElement {
  // SAFETY: the shell's nav rail is the aside carrying data-testid nav-rail
  // (design D7: the rail is a flat canvas column without a glass-chrome
  // card, so class-based lookup no longer applies).
  return document.querySelector('[data-testid="nav-rail"]') as HTMLElement;
}

function mobileBar(): HTMLElement {
  // SAFETY: the shell's mobile top bar hosts the only nav element in the
  // header island; the desktop rail is an aside, so the query cannot hit it.
  return document.querySelector("header nav") as HTMLElement;
}

function railNav(): HTMLElement {
  // SAFETY: the rail aside hosts the only nav descendant (the bar's nav
  // lives in the header), so the query cannot hit the mobile bar.
  return railAside().querySelector("nav") as HTMLElement;
}

beforeEach(() => {
  window.localStorage.clear();
  useChatStore.setState({
    agents: [agent],
    activeAgentID: "a1",
    activeSessionID: "s1",
    sessions,
    busy: false,
  });
  useNavStore.setState({
    menu: "chat",
    chatTarget: null,
    settingsPaneLabel: "Providers",
    // The rail hide tests flip this and persist it; every test starts from
    // the default (icon rail visible).
    railHidden: false,
  });
  usePlatformStore.setState({ isDesktopApp: false, isMac: false });
});

describe("App shell", () => {
  it("renders a textless chat strip with no interactive elements", async () => {
    const view = await renderUI(<App />);
    const strip = screen.getByTestId("titlebar-strip");
    // The strip is a quiet drag-zone band on chat: no copy — the header
    // below and the sessions rail carry the live state.
    expect(strip.textContent).not.toContain("Chat");
    expect(strip.textContent).not.toContain("sessions");
    expect(strip.querySelector("button")).toBeNull();
    expect(strip.querySelector("input")).toBeNull();
    await view.unmount();
  });

  // refine-right-bar-agent-home design D7 (app-shell spec "No agents
  // destination"): chat, schedules, knowledge, and settings are the only
  // destinations at any breakpoint — the icon rail and the below-lg bar
  // offer no Agents button, and the configuration surfaces the agents menu
  // hosted are reachable from the chat column and the agent home instead.
  it("offers no agents destination at any breakpoint", async () => {
    const view = await renderUI(<App />);

    // The icon rail's destinations (the bottom cluster's Settings sits
    // outside the nav) and the below-lg bar's row — enumerated, no Agents.
    expect(
      within(railNav())
        .getAllByRole("button")
        .map((row: HTMLElement) => row.getAttribute("aria-label"))
    ).toEqual(["Chat", "Schedules", "Knowledge"]);
    expect(
      within(mobileBar())
        .getAllByRole("button")
        .map((row: HTMLElement) => row.getAttribute("aria-label"))
    ).toEqual(["Chat", "Schedules", "Knowledge", "Settings"]);
    expect(screen.queryByRole("button", { name: "Agents" })).toBeNull();

    await view.unmount();
  });

  it("renders the schedules rail item and swaps the pane when activated", async () => {
    const view = await renderUI(<App />);
    // Icon rail (compact-nav-rail design D1): the destination is reachable
    // by accessible name — no text label renders in the rail.
    expect(
      within(railAside()).getByRole("button", { name: "Schedules" })
    ).toBeTruthy();

    await act(async () => {
      useNavStore.setState({ menu: "schedules" });
    });

    const main = document.querySelector("main");
    expect(main?.getAttribute("data-active-menu")).toBe("schedules");
    expect(screen.getByTestId("scheduler-view-mock")).toBeTruthy();
    // The strip is textless on schedules — the view's own PaneHeader is the
    // title (a strip copy rendered the word twice).
    expect(screen.getByTestId("titlebar-strip").textContent).not.toContain(
      "Schedules"
    );
    await view.unmount();
  });

  it("renders the knowledge rail item and swaps the pane when activated", async () => {
    const view = await renderUI(<App />);
    expect(
      within(railAside()).getByRole("button", { name: "Knowledge" })
    ).toBeTruthy();

    await act(async () => {
      useNavStore.setState({ menu: "knowledge" });
    });

    const main = document.querySelector("main");
    expect(main?.getAttribute("data-active-menu")).toBe("knowledge");
    expect(screen.getByTestId("knowledge-view-mock")).toBeTruthy();
    expect(screen.getByTestId("titlebar-strip").textContent).not.toContain(
      "Knowledge"
    );
    await view.unmount();
  });

  it("keeps the schedules item clickable in the icon rail", async () => {
    const view = await renderUI(<App />);

    // Icon-only rows: the name moves onto the button (no text label).
    expect(railAside().textContent).not.toContain("Schedules");

    await act(async () => {
      fireEvent.click(
        within(railAside()).getByRole("button", { name: "Schedules" })
      );
    });

    expect(
      document.querySelector("main")?.getAttribute("data-active-menu")
    ).toBe("schedules");
    expect(screen.getByTestId("scheduler-view-mock")).toBeTruthy();
    await view.unmount();
  });

  it("carries the schedules destination in the mobile bar", async () => {
    const view = await renderUI(<App />);

    await act(async () => {
      fireEvent.click(
        within(mobileBar()).getByRole("button", { name: "Schedules" })
      );
    });

    expect(
      document.querySelector("main")?.getAttribute("data-active-menu")
    ).toBe("schedules");
    await view.unmount();
  });

  it("mounts settings inside the island: rail visible, strip title shown, chat replaced and restored on return", async () => {
    const view = await renderUI(<App />);
    expect(screen.getByTestId("chat-session-rail")).toBeTruthy();
    expect(railAside()).toBeTruthy();

    await act(async () => {
      useNavStore.setState({ menu: "settings" });
    });

    // Rail remains visible when viewing settings
    expect(railAside()).toBeTruthy();

    // The strip is textless here too — settings names itself with a
    // PaneHeader inside the view, like knowledge/scheduler.
    const strip = screen.getByTestId("titlebar-strip");
    expect(strip.textContent).not.toContain("Settings");
    expect(strip.textContent).not.toContain("Chat");

    // Chat layer is absent, replaced by settings view
    expect(screen.queryByTestId("chat-session-rail")).toBeNull();
    expect(screen.getByTestId("settings-view-mock")).toBeTruthy();

    // Switching back to chat restores chat layer and active session
    await act(async () => {
      useNavStore.setState({ menu: "chat" });
    });
    expect(screen.getByTestId("chat-session-rail")).toBeTruthy();
    expect(useChatStore.getState().activeSessionID).toBe("s1");
    await view.unmount();
  });

  it("keeps the settings strip textless in both rail states (title lives in the view)", async () => {
    const view = await renderUI(<App />);
    await act(async () => {
      usePlatformStore.setState({ isDesktopApp: true });
      useNavStore.setState({ menu: "settings" });
    });

    // No strip copy in either rail state: the corner expand button owns
    // the band's left edge when the rail is hidden, and the view's own
    // PaneHeader is the title (a strip copy rendered under that button —
    // user report).
    const strip = screen.getByTestId("titlebar-strip");
    expect(strip.textContent).not.toContain("Settings");

    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-hide-rail"));
    });
    expect(screen.getByTestId("btn-toggle-rail")).toBeTruthy();
    expect(strip.textContent).not.toContain("Settings");

    await view.unmount();
  });

  it("reveals the session column on the shared motion grammar without gating the rail", async () => {
    const view = await renderUI(<App />);

    // ui-conventions (structural chrome): the session column rides the
    // existing od-fade onset — the shared grammar (--motion-base +
    // --ease-standard) — as the chat view mounts.
    const reveal = screen.getByTestId("session-column-reveal");
    expect(reveal.className).toContain("od-fade");
    // Opacity only: no transition on inline-size that could fight the
    // rail's own 1:1 drag resize.
    expect(reveal.className).not.toContain("transition-[width]");
    // Structural, not lazy: the rail's content is queryable immediately —
    // no delayed mount behind the reveal.
    expect(screen.getByTestId("chat-session-rail")).toBeTruthy();
    expect(screen.getByTestId("agent-row-a1")).toBeTruthy();

    await view.unmount();
  });

  it("hides the rail (fold to zero) and persists the preference", async () => {
    const view = await renderUI(<App />);
    expect(window.localStorage.getItem("buddies.railHidden")).toBeNull();

    // Design D8: the w-20 ↔ w-0 hide animates the rail's inline width
    // on the shared motion grammar (--motion-base 200ms, --ease-standard)
    // instead of snapping; reduced motion collapses it globally, so no
    // branch is asserted here.
    expect(railAside().className).toContain("transition-[width]");
    expect(railAside().className).toContain("duration-[var(--motion-base)]");
    expect(railAside().className).toContain("ease-[var(--ease-standard)]");
    // The resting grammar is the icon rail: no text labels render in it,
    // and the hide affordance rides the rail itself (design D3).
    expect(railAside().textContent).not.toContain("Agents");
    expect(
      railAside().querySelector('[data-testid="btn-hide-rail"]')
    ).toBeTruthy();

    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-hide-rail"));
    });

    // Hidden (design D2): folded to zero inline size while MOUNTED — the
    // w-0 class and the inline fold agree, nothing intercepts pointers,
    // the subtree goes inert, and the work area (flex-1 island) takes the
    // freed width.
    expect(railAside().className).toContain("w-0");
    expect(railAside().style.width).toBe("0px");
    expect(railAside().style.pointerEvents).toBe("none");
    expect(railAside().hasAttribute("inert")).toBe(true);
    // The folded rail stops contributing the row's flex gap: the island
    // sits at the same p-2 distance as the other edges (design D2).
    expect(railAside().parentElement?.className).toContain("gap-0");
    expect(screen.getByTestId("chat-view-mock")).toBeTruthy();
    expect(window.localStorage.getItem("buddies.railHidden")).toBe("1");
    // Restore affordances (design D3): on chat there is exactly ONE — the
    // sessions column's host above its label; the shell's island-corner
    // button stands down on chat unconditionally (it takes over off chat).
    // The rail itself hosts neither.
    expect(screen.getAllByTestId("btn-toggle-rail")).toHaveLength(1);
    expect(
      screen
        .getByTestId("chat-session-rail")
        .querySelector('[data-testid="btn-toggle-rail"]')
    ).toBeTruthy();
    expect(
      railAside().querySelector('[data-testid="btn-toggle-rail"]')
    ).toBeNull();

    // The sessions-rail host restores the rail in place.
    await act(async () => {
      fireEvent.click(
        // SAFETY: the host lives in the mounted sessions rail when the
        // roster is visible; the query above already proved both hosts.
        screen
          .getByTestId("chat-session-rail")
          .querySelector('[data-testid="btn-toggle-rail"]') as HTMLElement
      );
    });
    expect(railAside().className).not.toContain("w-0");
    expect(railAside().className).toContain("w-20");
    expect(railAside().hasAttribute("inert")).toBe(false);
    expect(window.localStorage.getItem("buddies.railHidden")).toBe("0");
    // The icon rail is back: destinations reachable by accessible name.
    expect(
      within(railAside()).getByRole("button", { name: "Schedules" })
    ).toBeTruthy();

    // Hide again: back on chat the sessions column's host is the one
    // control (the corner button stands down there).
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-hide-rail"));
    });
    expect(screen.getByTestId("chat-session-rail")).toBeTruthy();
    expect(screen.getAllByTestId("btn-toggle-rail")).toHaveLength(1);
    expect(
      screen
        .getByTestId("chat-session-rail")
        .querySelector('[data-testid="btn-toggle-rail"]')
    ).toBeTruthy();
    // Switch to schedules: the chat layer unmounts and the shell's island-
    // corner button takes over, alone on the non-chat menu.
    await act(async () => {
      useNavStore.setState({ menu: "schedules" });
    });
    const corner = screen.getByTestId("btn-toggle-rail");
    expect(corner.getAttribute("aria-label")).toBe("Expand navigation");
    expect(screen.queryByTestId("chat-session-rail")).toBeNull();
    expect(railAside().contains(corner)).toBe(false);

    await act(async () => {
      fireEvent.click(corner);
    });
    expect(railAside().className).not.toContain("w-0");
    expect(window.localStorage.getItem("buddies.railHidden")).toBe("0");
    await view.unmount();
  });

  it("restores the hidden rail from storage on a fresh mount", async () => {
    window.localStorage.setItem("buddies.railHidden", "1");
    const view = await renderUI(<App />);
    // The shell syncs the stored preference on mount: a restored session
    // opens with the rail folded (work area widened) and the restore
    // affordance reachable (design D2/D3) — on chat, the strip's host.
    expect(railAside().className).toContain("w-0");
    expect(railAside().style.width).toBe("0px");
    expect(screen.getAllByTestId("btn-toggle-rail")).toHaveLength(1);
    expect(
      document.querySelector("main")?.getAttribute("data-active-menu")
    ).toBe("chat");
    await view.unmount();
  });

  // compact-nav-rail design D4: with the rail hidden on the desktop app the
  // strip reserves the traffic lights' zone (the below-lg header's ps-20);
  // every other state keeps the ps-4 lead-in.
  it("reserves the traffic lights on the strip while hidden on the desktop app", async () => {
    const web = await renderUI(<App />);
    const strip = (): HTMLElement => screen.getByTestId("titlebar-strip");

    expect(strip().className).toContain("ps-4");
    expect(strip().className).not.toContain("ps-20");

    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-hide-rail"));
    });
    // Hidden on the web: no traffic lights, no reserve.
    expect(strip().className).toContain("ps-4");
    expect(strip().className).not.toContain("ps-20");
    await web.unmount();

    // Start the desktop mount from the visible rail again (the hide above
    // persisted through the module store and storage).
    window.localStorage.setItem("buddies.railHidden", "0");
    useNavStore.setState({ railHidden: false });
    usePlatformStore.setState({ isDesktopApp: true, isMac: true });
    const desktop = await renderUI(<App />);

    expect(strip().className).toContain("ps-4");
    expect(strip().className).not.toContain("ps-20");

    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-hide-rail"));
    });
    expect(strip().className).toContain("ps-20");
    expect(strip().className).not.toContain("ps-4");
    await desktop.unmount();
  });

  // Task 2.5 + compact-nav-rail design D1: the rail theme control is
  // icon-only — its accessible name carries the CURRENT preference (the
  // ThemeCycleButton contract, onclaw parity), no visible label renders,
  // and cycling from the rail walks light → dark → system in the aria-label
  // alone.
  it("rail theme control: the aria-label names the state and cycles with no visible label", async () => {
    const view = await renderUI(<App />);
    const button = screen.getByTestId("rail-theme");

    expect(button.textContent).toBe("");
    expect(button.getAttribute("aria-label")).toContain("Theme: system");

    await act(async () => {
      fireEvent.click(button);
    });
    expect(button.textContent).toBe("");
    expect(button.getAttribute("aria-label")).toContain("Theme: light");

    await act(async () => {
      fireEvent.click(button);
    });
    expect(button.getAttribute("aria-label")).toContain("Theme: dark");
    await view.unmount();
  });

  it("shows the web wordmark on the strip and omits it on desktop", async () => {
    const view = await renderUI(<App />);
    expect(screen.getByTestId("titlebar-strip").textContent).toContain(
      "buddies"
    );
    await view.unmount();

    usePlatformStore.setState({ isDesktopApp: true, isMac: true });
    const desktop = await renderUI(<App />);
    expect(screen.getByTestId("titlebar-strip").textContent).not.toContain(
      "buddies"
    );
    await desktop.unmount();
  });
});

// The rail's island pins the icon-row grammar (compact-nav-rail design D1,
// openspec replace-menu-island-git-helper, app-shell): a flat menu of icon
// controls where selection is an accent-tint pill + aria-current — not a
// text-color/weight change — and the bottom cluster shares the compact icon
// geometry, not a footer.
describe("App shell nav grammar", () => {
  it("renders the rail as a flat canvas column with no card of its own", async () => {
    const view = await renderUI(<App />);
    const rail = railAside();

    // Design D7 (git-helper's sidebar): the island is flush on the window
    // canvas — the content island stays the carded surface, not the rail.
    expect(rail.className).not.toContain("glass-chrome");
    expect(rail.className).not.toContain("border-line");
    expect(rail.className).not.toContain("bg-surface");
    expect(rail.className).not.toContain("rounded-lg");

    await view.unmount();
  });

  it("renders the island as three flat icon rows with accessible names and no text labels", async () => {
    const view = await renderUI(<App />);
    const rows = within(railNav()).getAllByRole("button");

    // Exactly the three destinations (refine-right-bar-agent-home design
    // D7: no agents destination): a group heading would be a non-button
    // child, so the exact count pins the flat grammar structurally.
    expect(rows).toHaveLength(3);
    expect(
      rows.map((row: HTMLElement) => row.getAttribute("aria-label"))
    ).toEqual(["Chat", "Schedules", "Knowledge"]);

    for (const row of rows) {
      // Icon-row geometry (compact-nav-rail design D1): 44px row, icon,
      // the name on the button — NO text label anywhere in the island.
      expect(row.className).toContain("h-11");
      expect(row.querySelector("svg")).toBeTruthy();
      expect(row.textContent).toBe("");
    }

    await view.unmount();
  });

  it("marks the active destination with the accent pill, not ink changes", async () => {
    const view = await renderUI(<App />);
    const chatRow = within(railNav()).getByRole("button", { name: "Chat" });

    expect(chatRow.getAttribute("aria-current")).toBe("page");
    // The 16% accent pill + weight carries selection on the icon row; the
    // accenttext ink rides the same pill (active vs. the idle muted ink).
    expect(chatRow.className).toContain("color-mix(in_oklab,var(--accent)_16%");
    expect(chatRow.className).toContain("font-semibold");
    expect(chatRow.className).toMatch(/\btext-accenttext\b/);

    const schedulesRow = within(railNav()).getByRole("button", {
      name: "Schedules",
    });

    expect(schedulesRow.getAttribute("aria-current")).toBeNull();
    expect(schedulesRow.className).not.toContain("var(--accent)_16%");
    // Idle rows only tint on hover.
    expect(schedulesRow.className).toContain(
      "hover:bg-[color-mix(in_oklab,var(--fg)_7%"
    );
    await view.unmount();
  });

  it("styles the bottom cluster as compact icon controls and swaps the pane on Settings", async () => {
    const view = await renderUI(<App />);
    const theme = screen.getByTestId("rail-theme");
    const settings = screen.getByTestId("rail-settings");

    // Same icon geometry as the destination rows: settings shares the
    // 44px rounded row; the theme control is the compact 36px icon button
    // (compact-nav-rail design D1 — the labeled rows are retired).
    expect(settings.className).toContain("h-11");
    expect(settings.className).toContain("rounded-[12px]");
    expect(theme.className).toContain("h-9");
    expect(theme.className).toContain("w-9");

    await act(async () => {
      fireEvent.click(settings);
    });

    expect(
      document.querySelector('main[data-active-menu="settings"]')
    ).toBeTruthy();
    expect(screen.getByTestId("settings-view-mock")).toBeTruthy();
    await view.unmount();
  });

  it("keeps knowledge and settings operable in the icon rail", async () => {
    const view = await renderUI(<App />);

    // Icon-only rows: the names move onto the buttons (no text labels).
    expect(railAside().textContent).not.toContain("Knowledge");
    expect(railAside().textContent).not.toContain("Settings");

    const knowledge = within(railAside()).getByRole("button", {
      name: "Knowledge",
    });

    expect(
      within(railAside()).getByRole("button", { name: "Settings" })
    ).toBeTruthy();

    await act(async () => {
      fireEvent.click(knowledge);
    });

    expect(
      document.querySelector("main")?.getAttribute("data-active-menu")
    ).toBe("knowledge");
    await view.unmount();
  });
});

describe("App shell titlebar drag", () => {
  // jsdom never compiles the imported styles.css, so the class assertions
  // below pin only the wiring; a source-level guard (the composerContext
  // token-contract pattern) reads the stylesheet directly to pin the flag
  // arithmetic the Wails double-click-to-zoom bridge depends on.
  const stylesCss = readFileSync(
    resolve(import.meta.dirname, "../styles.css"),
    "utf8"
  );

  it("keeps the drag-flag arithmetic in styles.css (source contract)", () => {
    expect(stylesCss).toMatch(
      /\.titlebar-drag \{\s*--wails-draggable: drag;\s*\}/
    );
    expect(stylesCss).toMatch(
      /\.titlebar-drag > \* \{\s*--wails-draggable: no-drag;\s*\}[\s\S]*?\.titlebar-drag > h1 \{\s*--wails-draggable: [\s\S]*?drag;/
    );
    expect(stylesCss).toMatch(
      /button,\s*\n\[role="button"\],[\s\S]{0,300}?--wails-draggable: no-drag;/
    );
    // The flag must stay scoped to the carriers — the template's body-wide
    // default would make every background a drag handle.
    expect(stylesCss).not.toMatch(/body\s*\{[^}]*--wails-draggable: drag/);
    expect(stylesCss).not.toMatch(/html\s*\{[^}]*--wails-draggable: drag/);
    expect(stylesCss).not.toMatch(
      /html, body[\s\S]{0,80}--wails-draggable: drag/
    );
  });

  it("flags the band carriers in the shell chrome", async () => {
    const view = await renderUI(<App />);
    // One carrier per band slice: the header (web / below-lg), the nav
    // rail's cleared row, and the sessions column's cleared strip.
    expect(
      document.querySelector("header")?.classList.contains("titlebar-drag")
    ).toBe(true);
    const rail = screen.getByTestId("nav-rail");
    expect(rail.querySelectorAll(".titlebar-drag").length).toBe(1);
    expect(
      screen
        .getByTestId("chat-session-rail")
        .classList.contains("titlebar-drag")
    ).toBe(true);
    // Controls inside a carrier opt out: the hide button must not be a
    // drag handle.
    expect(
      within(rail)
        .getByTestId("btn-hide-rail")
        .classList.contains("titlebar-drag")
    ).toBe(false);
    await view.unmount();
  });
});
