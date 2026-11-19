/**
 * Speaking-header tests (refine-main-chat-surface task 1.2, spec chat-view
 * "Speaking header"): the header carries the conversation's identity — the
 * agent's avatar beside the conversation's title (the active session's, the
 * rail's "Untitled session" convention, the agent's name before any session
 * exists) — and a live status word taken from the store's ONE turn-phase
 * derivation (design D1, activeTurnPhase): working… while a turn is in
 * flight, waiting for you while parked on a pending approval, NO word when
 * idle. The naming flow is minted the way the store suites do: the mocked
 * client's allSessions refetch lands the minted title and the header updates
 * without a reload. The right sidebar's toggle stays hosted here (the
 * sidebar hides entirely when minimized, so the header is its only
 * affordance), the header carries no configuration affordances (model and
 * effort live in the composer's pill), and the token-grammar classes both
 * themes ride are pinned.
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
  Agent,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import { mockedSurface } from "./mockedSurface";
import { ChatHeader } from "../components/ChatHeader";
import { useChatStore } from "../store";
import { renderUI } from "./test-utils";
import { usePanelStore } from "../../panel/store";
import type { Client } from "../../../lib/client";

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

const session: Session = {
  ID: "s1",
  AgentID: "a1",
  Title: "Weekly notes",
  Model: "",
  Effort: "",
  CreatedAt: "2026-01-01T00:00:00Z",
  LastActivityAt: "2026-01-01T00:00:00Z",
  ArchivedAt: "0001-01-01T00:00:00Z",
  Preview: "",
};

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  chat: { allSessions: MockFn };
};

function makeClient(): Client {
  // SAFETY: the literal covers exactly the surface the suite drives (the
  // naming flow's allSessions refetch); the bridge only relabels the object.
  return mockedSurface<Client, { chat: { allSessions: MockFn } }>({
    chat: { allSessions: vi.fn(async (): Promise<Session[]> => []) },
  });
}

vi.mock("../../../lib/client", () => ({ client: makeClient() }));

import { client } from "../../../lib/client";

// SAFETY: the client module is mocked with makeClient() above, so its
// runtime shape is exactly the mock object this suite drives.
const mockedClient = client as MockedClient;

function seedStore(): void {
  useChatStore.setState({
    agents: [agent],
    sessions: [session],
    activeAgentID: "a1",
    activeSessionID: "s1",
    busy: false,
    entries: [],
    runningSessions: new Set<string>(),
    parkedSessions: new Set<string>(),
  });
}

beforeEach(() => {
  useChatStore.setState({
    agents: [],
    sessions: [],
    activeAgentID: null,
    activeSessionID: null,
    busy: false,
    entries: [],
    runningSessions: new Set<string>(),
    parkedSessions: new Set<string>(),
  });
  seedStore();
});

// jsdom has no matchMedia; the reduced-motion stub follows the rail suite's
// pattern (restored after each test that stubs it). The stub also carries
// no-op change listeners — useReducedMotion subscribes to the live query.
const savedMatchMedia = window.matchMedia;

/** The piece of MediaQueryList the reduced-motion hook reads. */
interface MediaMatches {
  matches: boolean;
  addEventListener: (type: string, listener: () => void) => void;
  removeEventListener: (type: string, listener: () => void) => void;
}

function stubMatchMedia(reduced: boolean): void {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: (query: string): MediaMatches => ({
      matches: reduced && query === "(prefers-reduced-motion: reduce)",
      addEventListener: (): void => undefined,
      removeEventListener: (): void => undefined,
    }),
  });
}

afterEach(() => {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: savedMatchMedia,
  });
});

describe("ChatHeader (speaking header)", () => {
  it("leads with the identity: the avatar beside the active session's title, no word when idle", async () => {
    await renderUI(<ChatHeader />);
    expect(screen.getByTestId("chat-header-title").textContent).toBe(
      "Weekly notes"
    );
    // The legacy session-title handle stays on the h1 — the view's
    // top-level heading (and the titlebar's drag target via the > h1 rule).
    const heading = screen.getByTestId("chat-header-session-title");
    expect(heading.tagName).toBe("H1");
    expect(screen.getByTestId("chat-header-avatar")).not.toBeNull();
    // Idle: no word at all.
    expect(screen.queryByTestId("chat-header-status")).toBeNull();
    // The drag carrier is pinned: the header holds the titlebar band.
    expect(screen.getByTestId("chat-header").className).toContain(
      "titlebar-drag"
    );
  });

  it("follows the store's session selection while the agent identity stays", async () => {
    await renderUI(<ChatHeader />);

    await act(async () => {
      useChatStore.setState({
        sessions: [
          ...useChatStore.getState().sessions,
          {
            ...session,
            ID: "s2",
            Title: "Retro planning",
          },
        ],
        activeSessionID: "s2",
      });
    });

    expect(screen.getByTestId("chat-header-title").textContent).toBe(
      "Retro planning"
    );
    // The identity is the roster-selected agent's, unchanged by the switch.
    expect(screen.getByTestId("chat-header-avatar")).not.toBeNull();
  });

  it("names an untitled session after the first turn mints the title — without a reload", async () => {
    useChatStore.setState({ sessions: [{ ...session, Title: "" }] });
    await renderUI(<ChatHeader />);
    expect(screen.getByTestId("chat-header-title").textContent).toBe(
      "Untitled session"
    );

    // The naming flow, minted the way the store suites drive it: the
    // backend names the session after the first turn and the all-agents
    // refetch (refreshSessions) lands the persisted row. The header reads
    // the store's live sessions slice, so the minted name repaints the
    // SAME mounted tree — no remount, no reload.
    const before = screen.getByTestId("chat-header-session-title");
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      { ...session, Title: "Weekly notes" },
    ]);

    await act(async () => {
      await useChatStore.getState().refreshSessions("a1");
    });

    expect(screen.getByTestId("chat-header-title").textContent).toBe(
      "Weekly notes"
    );
    expect(screen.getByTestId("chat-header-session-title")).toBe(before);
  });

  it("falls back to the agent's name before any session exists, avatar beside it", async () => {
    useChatStore.setState({ activeSessionID: null, sessions: [] });
    await renderUI(<ChatHeader />);
    expect(screen.getByTestId("chat-header-title").textContent).toBe("Scout");
    expect(screen.getByTestId("chat-header-avatar")).not.toBeNull();
  });

  it("shows working… while a turn is in flight and retires it at the terminal outcome", async () => {
    // The backend-truth running set (turns:changed-fed) names the session:
    // the same signal the roster's working word reads.
    useChatStore.setState({ runningSessions: new Set(["s1"]) });
    await renderUI(<ChatHeader />);

    const word = screen.getByTestId("chat-header-status");
    expect(word.textContent).toContain("working…");
    // Motion allowed (jsdom's matchMedia reads as no-preference): the dot
    // pulses.
    expect(word.querySelector(".od-live")).not.toBeNull();

    // The terminal outcome drops the session from the running set: the
    // word retires.
    await act(async () => {
      useChatStore.setState({ runningSessions: new Set<string>() });
    });
    expect(screen.queryByTestId("chat-header-status")).toBeNull();
  });

  it("holds working… through the dispatch window (busy before the sets catch up)", async () => {
    // send() marks the store busy synchronously (design D7): the app-wide
    // sets have not caught up with the first live event yet, and the
    // activeTurnPhase fallback covers that window.
    useChatStore.setState({ busy: true });
    await renderUI(<ChatHeader />);
    expect(screen.getByTestId("chat-header-status").textContent).toContain(
      "working…"
    );

    await act(async () => {
      useChatStore.setState({ busy: false });
    });
    expect(screen.queryByTestId("chat-header-status")).toBeNull();
  });

  it("shows waiting for you while parked on a pending approval, and drops the word when idle", async () => {
    // The app-wide parked set is the waiting authority (backend-fed).
    useChatStore.setState({ parkedSessions: new Set(["s1"]) });
    await renderUI(<ChatHeader />);

    const word = screen.getByTestId("chat-header-status");
    expect(word.textContent).toContain("waiting for you");
    // The warn dot sits still — the turn is paused on the user, not
    // progressing.
    expect(word.querySelector(".od-live")).toBeNull();

    // The approval resolves: the phase reads idle, the word is gone.
    await act(async () => {
      useChatStore.setState({ parkedSessions: new Set<string>() });
    });
    expect(screen.queryByTestId("chat-header-status")).toBeNull();
  });

  it("flattens the running pulse under reduced motion", async () => {
    stubMatchMedia(true);
    useChatStore.setState({ runningSessions: new Set(["s1"]) });
    await renderUI(<ChatHeader />);

    // The word stays (state changes still land); only the pulse flattens —
    // useReducedMotion reads the live query, so the dot never gets od-live.
    const word = screen.getByTestId("chat-header-status");
    expect(word.textContent).toContain("working…");
    expect(word.querySelector(".od-live")).toBeNull();
  });

  it("carries no configuration affordances — the toggle is the header's only control", async () => {
    await renderUI(<ChatHeader />);
    const header = screen.getByTestId("chat-header");

    // No model chip, no effort picker (they live in the composer pill).
    expect(screen.queryByTestId("chat-header-model")).toBeNull();
    expect(screen.queryByTestId("chat-header-effort")).toBeNull();
    // The sidebar toggle is the only interactive control.
    expect(header.querySelectorAll("button").length).toBe(1);
  });

  it("rides the token grammar so both themes re-skin it", async () => {
    await renderUI(<ChatHeader />);
    const el = screen.getByTestId("chat-header");

    expect(el.className).toContain("bg-surface");
    expect(el.className).toContain("border-line");
  });

  // The right bar hides entirely when minimized, so the header hosts its
  // toggle: the accessible name states the CURRENT state and clicking flips
  // the panel store flag the host renders from (add-panel-host D5).
  it("hosts the sidebar toggle and flips the store state", async () => {
    await renderUI(<ChatHeader />);
    const button = screen.getByTestId("btn-toggle-sidebar");

    expect(button.getAttribute("aria-label")).toBe("Collapse sidebar");

    await act(async () => {
      fireEvent.click(button);
    });
    expect(usePanelStore.getState().collapsed).toBe(true);
    expect(button.getAttribute("aria-label")).toBe("Expand sidebar");

    await act(async () => {
      fireEvent.click(button);
    });
    expect(usePanelStore.getState().collapsed).toBe(false);
  });
});
