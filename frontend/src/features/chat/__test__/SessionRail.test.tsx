/**
 * Sessions rail tests — the named-row roster (adopt-single-thread-per-agent
 * tasks 5.1–5.3, design D7): one SideRow per agent inside the content island
 * with the agent's avatar, name, and a presence sub derived from the store's
 * single turn-phase selector — the app-wide running and approval-parked sets
 * joined with the agent's live thread row — so a turn in flight reads
 * "working…" beside the pulsing running dot, a turn parked on a pending
 * approval reads "waiting…" beside the still warn dot (ANY agent's, not just
 * the open thread), and idle rows are quiet. Activating a row moves the
 * whole conversation context to that agent's live thread (selectAgent, the
 * real store action) and the active row keeps the accent tint.
 *
 * Every row carries its inline controls as SIBLINGS of the row button (no
 * nested-button HTML): the new-chat control (the archive flow, design
 * D4/D5) calls store.newChat(agentID) active or not — a busy agent's click
 * refuses through the store's error slot, announced as a danger toast with
 * the thread untouched — and the details affordance (add-buddy-panel, task
 * 1.1) opens the agent's buddy tab through the panel store's open, scoped
 * to that agent, the row's own activation untouched.
 *
 * The permanent search input filters the roster rows by agent name as the
 * user types; clearing restores the full roster with the active row
 * highlighted — a pure client-side filter that never moves the active
 * thread (no selectAgent, no history reload) and reads a narrow "No
 * matching agents" line on zero hits. The column is drag-resizable by its
 * right edge with keyboard resize (fix-ui-audit-findings 3.3): the width
 * persists under buddies.sessionRailWidth and clamps to sane bounds.
 * Group rows keep their existing grammar (add-agent-groups design D9) under
 * their own Groups header — title-or-name row text, busy dot, openGroup —
 * and when the nav rail is hidden (compact-nav-rail design D3) this column
 * hosts the rail's expand control above the Sessions label. The retired
 * compact-chat-roster affordances stay gone: no collapse/hidden two-state,
 * no right-click context menu, no popover search.
 *
 * The lib client is mocked wholesale like ChatView's suite (now including
 * the store's archiveSession surface); the store is seeded directly — real
 * store actions are driven where the flow owns them (row activation, the
 * archive flow's refusal and success), and newChat/selectAgent/openGroup
 * are replaced with spies where the rail's own contract (passing the row's
 * agent or group id) is what's under test.
 */
import { mockedSurface } from "./mockedSurface";
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import { Kind } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type {
  Agent,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { Client } from "../../../lib/client";
import { dismissToast, getToasts, type Toast } from "../../../lib/toasts";
import { useNavStore } from "../../../stores/nav";
import { usePanelStore } from "../../panel/store";
import { applyEvent } from "../entries";
import { SessionRail } from "../components/SessionRail";
import { useChatStore } from "../store";
import type { Entry } from "../types";
import { renderUI, type RenderResult } from "./test-utils";

const agents: Agent[] = [
  {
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
  },
  {
    ID: "a2",
    Name: "Mule",
    ProviderID: "prov",
    Model: "gpt-test",
    Effort: "",
    Slug: "mule",
    Description: "",
    Brief: "",
    Avatar: null,
    SubagentsEnabled: false,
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
  },
  {
    ID: "a3",
    Name: "Iris",
    ProviderID: "prov",
    Model: "gpt-test",
    Effort: "",
    Slug: "iris",
    Description: "",
    Brief: "",
    Avatar: null,
    SubagentsEnabled: false,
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
  },
];

let sessions: Session[];

function makeSession(
  id: string,
  agentID: string,
  title: string,
  recency: number
): Session {
  return {
    ID: id,
    AgentID: agentID,
    Title: title,
    Model: "",
    Effort: "",
    CreatedAt: minutesAgo(recency),
    LastActivityAt: minutesAgo(recency),
    // The zero time reads a live session (design D1) — every fixture here is
    // a live thread.
    ArchivedAt: "0001-01-01T00:00:00Z",
    Preview: "",
  };
}

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

/**
 * The open transcript's pending-approval state, minted through the same
 * reducer the live path uses: folding an approval_required event is the only
 * way kind "approval" entries come into being (task 4.5, design D4).
 */
function pendingApproval(turnID: string): Entry[] {
  return applyEvent([], {
    kind: Kind.KindApprovalRequired,
    occurred_at: "2026-01-01T00:00:00Z",
    id: `appr-${turnID}`,
    turn_id: turnID,
    approval: {
      interrupt_id: "int-1",
      command: "rm -rf /tmp/x",
      checkpoint_id: "adk_turn-1",
    },
  });
}

// jsdom has no matchMedia; the reduced-motion stub follows the pattern from
// OnboardingLoader's suite (restored after each test that stubs it).
const savedMatchMedia = window.matchMedia;

/** The piece of MediaQueryList the rail reads. */
interface MediaMatches {
  matches: boolean;
}

function stubMatchMedia(matches: boolean): void {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: (query: string): MediaMatches => ({
      matches: matches && query === "(prefers-reduced-motion: reduce)",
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

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  agents: {
    list: MockFn;
    get: MockFn;
    create: MockFn;
    update: MockFn;
    delete: MockFn;
  };
  chat: {
    sessions: MockFn;
    // The one-thread-per-agent surface: the live-only listing the store's
    // selectAgent resolves, the app-wide running set the roster's presence
    // reads, and the archive binding the new-chat control drives.
    allSessions: MockFn;
    runningSessions: MockFn;
    createSession: MockFn;
    archiveSession: MockFn;
    send: MockFn;
    subscribe: MockFn;
    transcript: MockFn;
    transcriptPage: MockFn;
    turnState: MockFn;
    unsubscribe: MockFn;
    contextUsage: MockFn;
  };
  settings: {
    providers: MockFn;
    skills: MockFn;
  };
  events: {
    onTurnsChanged: MockFn;
  };
};

function makeClient(): MockedClient {
  const unsubscribe = (): void => undefined;

  const c = {
    agents: {
      list: vi.fn(async () => agents),
      get: vi.fn(),
      create: vi.fn(),
      update: vi.fn(),
      delete: vi.fn(),
    },
    chat: {
      sessions: vi.fn(async () => sessions),
      allSessions: vi.fn(async () => sessions),
      runningSessions: vi.fn(async (): Promise<string[]> => []),
      createSession: vi.fn(),
      archiveSession: vi.fn(
        async (): Promise<{ flushed: boolean; note: string }> => ({
          flushed: true,
          note: "",
        })
      ),
      send: vi.fn(async () => "turn-1"),
      subscribe: vi.fn(async () => unsubscribe),
      transcript: vi.fn(async () => []),
      transcriptPage: vi.fn(async () => []),
      turnState: vi.fn(async () => ({ busy: false, turn_id: "" })),
      unsubscribe: vi.fn(async () => undefined),
      contextUsage: vi.fn(async () => ({ used: 0, limit: 1 })),
    },
    settings: {
      providers: vi.fn(async () => []),
      skills: vi.fn(async () => []),
    },
    events: {
      onTurnsChanged: vi.fn((): (() => void) => unsubscribe),
    },
  };

  // SAFETY: the object literal above satisfies the Client surface with its
  // vi.fn members matching the MockedClient contract.
  // The literal mocks only the surface each suite exercises; the
  // Client-typed intersection defeats the structural check, so the
  // conversion funnels through the shared mockedSurface bridge.
  return mockedSurface<MockedClient, object>(c);
}

vi.mock("../../../lib/client", () => ({ client: makeClient() }));

import { client } from "../../../lib/client";

// Typed alias exposing the vi.fn mocks behind the Client-shaped export.
// SAFETY: the client module is mocked with makeClient(), so its runtime shape
// is exactly this mock object.
const mockedClient = client as MockedClient;

async function renderIsland(): Promise<RenderResult> {
  return renderUI(<SessionRail />);
}

/** A roster row: the wrapper div carrying the row's testid. */
function agentRow(id: string): HTMLElement {
  return screen.getByTestId(`agent-row-${id}`);
}

/** The row's SideRow activation button (the od-id seam ChatView drives). */
function rowButton(id: string): HTMLButtonElement {
  // SAFETY: the row renders one SideRow with this od-id by contract.
  return document.querySelector(
    `[data-od-id="chat-agent-${id}"]`
  ) as HTMLButtonElement;
}

/** SideRow's active fill: a 15% accent tint over the surface. */
const ACTIVE_TINT = "bg-[color-mix(in_oklab,var(--accent)_15%,transparent)]";

function seedStore(): void {
  useChatStore.setState({
    agents,
    activeAgentID: "a1",
    // One live thread per agent (adopt-single-thread-per-agent): the
    // listing holds at most one row per agent.
    sessions,
    activeSessionID: "sA",
    entries: [],
    error: null,
    busy: false,
    runningSessions: new Set<string>(),
    parkedSessions: new Set<string>(),
  });
}

// The store is module-level, so the new-chat/selectAgent spies some tests
// install must not leak into the next: the pristine actions are captured
// once and restored before every test.
const realNewChat = useChatStore.getState().newChat;

const realSelectAgent = useChatStore.getState().selectAgent;

beforeEach(() => {
  vi.clearAllMocks();
  // Leftover toasts would leak into the announcement assertions (the
  // 3.2s auto-dismiss rides real timers).
  getToasts().forEach((t: Toast): void => dismissToast(t.id));
  // The panel kit's store outlives a test like the chat store does: a
  // details click's tab must not leak into the next render.
  usePanelStore.setState({
    tabs: [],
    activeID: null,
    collapsed: false,
    scopeKey: null,
  });
  useChatStore.setState({
    agents: [],
    activeAgentID: null,
    sessions: [],
    activeSessionID: null,
    entries: [],
    error: null,
    busy: false,
    runningSessions: new Set<string>(),
    parkedSessions: new Set<string>(),
    newChat: realNewChat,
    selectAgent: realSelectAgent,
  });
  // The nav store is module-level too, and its shell preferences persist
  // across tests: every test starts from the defaults (nav rail visible).
  useNavStore.setState({ railHidden: false });
  window.localStorage.removeItem("buddies.railHidden");
  // One live thread per agent; a1 is active with its thread open.
  sessions = [
    makeSession("sA", "a1", "Scout thread", 2),
    makeSession("sC", "a2", "Mule thread", 10),
    makeSession("sD", "a3", "Iris thread", 20),
  ];
  seedStore();
});

describe("SessionRail roster (named rows, adopt-single-thread-per-agent design D7)", () => {
  it("renders one named row per agent with avatar, name, and inline controls", async () => {
    await renderIsland();
    const rail = screen.getByTestId("chat-session-rail");

    expect(rail).toBeTruthy();
    // The island column's own border separates it from the conversation;
    // the width rides the CSS custom property the resize handle drives.
    expect(rail.className).toContain("w-[var(--rail-width)]");
    expect(rail.className).toContain("border-e");
    // One row per agent; the name is visible row text (SideRow's label).
    expect(agentRow("a1").textContent).toContain("Scout");
    expect(agentRow("a2").textContent).toContain("Mule");
    expect(agentRow("a3").textContent).toContain("Iris");
    // The od-id seam ChatView's suite activates through survives.
    expect(rowButton("a2")).toBeTruthy();
    // SideRow's title falls back to the label (onclaw-v2 parity).
    expect(rowButton("a1").title).toBe("Scout");
    expect(rowButton("a2").title).toBe("Mule");
    expect(rowButton("a3").title).toBe("Iris");
    // Idle rows are quiet: no presence sub at rest.
    expect(screen.queryByTestId("agent-presence-a1")).toBeNull();
    expect(screen.queryByTestId("agent-presence-a2")).toBeNull();
    expect(screen.queryByTestId("agent-presence-a3")).toBeNull();
    // The trailing inline controls (siblings of the row button): new chat
    // and details, named for the row's agent.
    expect(
      screen.getByTestId("agent-new-chat-a2").getAttribute("aria-label")
    ).toBe("New chat with Mule");
    expect(
      screen.getByTestId("roster-details-a2").getAttribute("aria-label")
    ).toBe("Details for Mule");
  });

  it("keeps the retired compact-grammar affordances gone and the named-row chrome back", async () => {
    await renderIsland();

    // No session entries under any row (the od-id seam the old session
    // rows carried) and no per-agent accordion scaffolding.
    expect(document.querySelector('[data-od-id="chat-session-sA"]')).toBeNull();
    expect(screen.queryByTestId("agent-group-a1")).toBeNull();
    expect(screen.queryByTestId("group-count-a1")).toBeNull();
    expect(screen.queryByTestId("group-sessions-a1")).toBeNull();

    // No progressive list and no per-entry delete.
    expect(screen.queryByTestId("group-load-more-a1")).toBeNull();
    expect(screen.queryByText("Load more sessions")).toBeNull();
    expect(screen.queryByTestId("session-delete-sA")).toBeNull();
    expect(screen.queryByTestId("confirm-delete-session")).toBeNull();

    // The named-row chrome is back: the always-on search input (search is
    // NOT a popover here), the drag-resize handle, the inline per-row
    // Plus/Info buttons, and the Sessions/Groups label rows.
    expect(screen.getByTestId("session-search")).toBeTruthy();
    expect(screen.getByTestId("session-rail-resize")).toBeTruthy();
    expect(screen.getByTestId("roster-details-a2")).toBeTruthy();
    expect(screen.getByTestId("agent-new-chat-a2")).toBeTruthy();
    expect(screen.getByText("Sessions")).toBeTruthy();
    expect(screen.getByText("Groups")).toBeTruthy();

    // No accordion scaffolding survives either: not a single aria-expanded
    // inside the list (one live thread per agent — nothing expands), and
    // the compact grammar's retired affordances appear nowhere in this
    // suite (search is the permanent input above; the rows carry their
    // inline controls, not a right-click menu).
    expect(
      screen.getByTestId("session-list").querySelectorAll("[aria-expanded]")
        .length
    ).toBe(0);
  });

  it("keeps the active agent's row tinted with aria-current, the rest plain", async () => {
    await renderIsland();
    const active = rowButton("a1");

    // The row keeps the accent tint fill and the semantic state.
    expect(active.className).toContain(ACTIVE_TINT);
    expect(active.getAttribute("aria-current")).toBe("true");

    const idle = rowButton("a2");
    expect(idle.className).not.toContain(ACTIVE_TINT);
    expect(rowButton("a3").getAttribute("aria-current")).toBeNull();
  });

  it("activating a row calls selectAgent with the row's agent", async () => {
    const selectAgent = vi.fn(
      async (_agentID: string): Promise<void> => undefined
    );

    useChatStore.setState({ selectAgent });
    await renderIsland();

    await act(async () => {
      fireEvent.click(rowButton("a2"));
    });

    // The row's agent id rides the call, active or not (a1 is active).
    expect(selectAgent).toHaveBeenCalledWith("a2");
  });

  it("activating a row moves the whole conversation context and the tint", async () => {
    await renderIsland();

    await act(async () => {
      fireEvent.click(rowButton("a2"));
    });

    // The live-thread resolution ran through the real selectAgent.
    await waitFor(() =>
      expect(useChatStore.getState().activeAgentID).toBe("a2")
    );
    expect(useChatStore.getState().activeSessionID).toBe("sC");
    await waitFor(() =>
      expect(mockedClient.chat.transcriptPage).toHaveBeenCalledWith("sC", 0, 60)
    );
    // The active tint moved with the context.
    await waitFor(() =>
      expect(rowButton("a2").getAttribute("aria-current")).toBe("true")
    );
    expect(rowButton("a1").getAttribute("aria-current")).toBeNull();
    expect(rowButton("a2").className).toContain(ACTIVE_TINT);
    expect(rowButton("a1").className).not.toContain(ACTIVE_TINT);
  });

  it("reads presence at a glance: working…, waiting…, quiet idle (delta scenario)", async () => {
    // The delta scenario (chat-view spec, "Roster reads presence at a
    // glance"): one agent's turn streams, a second's is paused on an
    // approval, a third is idle — the roster shows working, waiting, quiet,
    // in one glance. The parked agent was never opened here: the app-wide
    // parked set (backend-fed) is the waiting authority for background rows.
    useChatStore.setState({
      runningSessions: new Set(["sA", "sC"]),
      parkedSessions: new Set(["sC"]),
    });
    await renderIsland();

    // Streaming: the running dot pulses beside the working word — the word
    // is visible row text now, not a tooltip, and the dot rides the row's
    // trailing corner (SideRow's right slot), not the word's line.
    const working = screen.getByTestId("agent-presence-a1");
    expect(working.textContent).toContain("working…");
    expect(agentRow("a1").querySelector(".od-live")).toBeTruthy();

    // Background parked: the waiting state — the still warn dot, waiting
    // word — exactly like the open thread's own pause reads.
    const waiting = screen.getByTestId("agent-presence-a2");
    expect(waiting.textContent).toContain("waiting…");
    expect(agentRow("a2").querySelector(".od-live")).toBeNull();

    // Idle: quiet.
    expect(screen.queryByTestId("agent-presence-a3")).toBeNull();
  });

  it("shows the waiting state when the open thread is parked on a pending approval", async () => {
    useChatStore.setState({
      busy: true,
      runningSessions: new Set(["sA", "sC"]),
      entries: pendingApproval("turn-1"),
    });
    await renderIsland();

    // The active agent's thread is paused on the user: the waiting state —
    // the warn dot sits still (no pulse), the word says waiting.
    const waiting = screen.getByTestId("agent-presence-a1");
    expect(waiting.textContent).toContain("waiting…");
    expect(agentRow("a1").querySelector(".od-live")).toBeNull();

    // A second agent's turn keeps streaming: working.
    const working = screen.getByTestId("agent-presence-a2");
    expect(working.textContent).toContain("working…");
    expect(agentRow("a2").querySelector(".od-live")).toBeTruthy();
  });

  it("keeps the word but drops the pulse under reduced motion", async () => {
    stubMatchMedia(true);
    useChatStore.setState({ runningSessions: new Set(["sC"]) });
    await renderIsland();

    const presence = screen.getByTestId("agent-presence-a2");
    expect(presence.textContent).toContain("working…");
    expect(agentRow("a2").querySelector(".od-live")).toBeNull();
  });

  it("renders the quiet line when the store has no agents", async () => {
    useChatStore.setState({ agents: [], activeAgentID: null });
    await renderIsland();
    expect(screen.getByText("No agents yet")).toBeTruthy();
  });
});

describe("SessionRail two-line previews (chat-session-previews design D1/D3)", () => {
  it("renders an idle agent's derived Preview as the second line under the name", async () => {
    useChatStore.setState({
      sessions: [
        sessions[0],
        { ...sessions[1], Preview: "here is the plan" },
        sessions[2],
      ],
    });
    await renderIsland();

    // The snippet is the row's second line: visible text under the name,
    // joined from the live session row's derived Preview.
    expect(agentRow("a2").textContent).toContain("Mule");
    expect(agentRow("a2").textContent).toContain("here is the plan");
    // SideRow's variant appends the plain-string snippet to the fallback
    // tooltip; the quiet single-line rows keep the bare label.
    expect(rowButton("a2").title).toBe("Mule here is the plan");
    expect(rowButton("a1").title).toBe("Scout");
    // Idle: no presence node and no trailing dot.
    expect(screen.queryByTestId("agent-presence-a2")).toBeNull();
    expect(agentRow("a2").querySelector(".bg-warn, .bg-success")).toBeNull();
  });

  it("replaces the snippet with the presence word while the agent works", async () => {
    useChatStore.setState({
      runningSessions: new Set(["sA"]),
      sessions: [{ ...sessions[0], Preview: "draft reply" }, sessions[1]],
    });
    await renderIsland();

    // Working outranks the snippet: the word takes the secondary line and
    // the preview text does not surface anywhere in the row.
    const presence = screen.getByTestId("agent-presence-a1");

    expect(presence.textContent).toContain("working…");
    expect(agentRow("a1").textContent).not.toContain("draft reply");
  });

  it("rides the dot on the row's trailing corner while working or waiting, and drops it when idle", async () => {
    // Working: the running dot is the row button's right slot — the
    // button's last element child (the trailing corner), outside the
    // presence word's line.
    useChatStore.setState({ runningSessions: new Set(["sA"]) });
    await renderIsland();

    const runningDot = rowButton("a1").querySelector(".od-live");

    expect(runningDot).toBeTruthy();
    expect(rowButton("a1").lastElementChild).toBe(runningDot?.parentElement);

    // Waiting (turn parked on a pending approval): the still warn dot in
    // the same slot, no pulse.
    useChatStore.setState({
      runningSessions: new Set(["sC"]),
      parkedSessions: new Set(["sC"]),
    });
    await renderIsland();

    const warnDot = rowButton("a2").querySelector(".bg-warn");

    expect(warnDot).toBeTruthy();
    expect(rowButton("a2").lastElementChild).toBe(warnDot?.parentElement);

    // Idle: no trailing node at all — the label column ends the row.
    expect(rowButton("a3").querySelector(".bg-warn, .bg-success")).toBeNull();
    expect(rowButton("a3").querySelector('[role="status"]')).toBeNull();
  });

  it("keeps session-less agents and empty-preview threads quiet", async () => {
    // a2 has no live thread row at all; a3's row carries an empty (and a
    // whitespace-only) preview — no snippet line for either (spec: rows
    // without messages stay quiet).
    useChatStore.setState({
      sessions: [sessions[0], { ...sessions[2], Preview: "" }],
    });
    await renderIsland();

    expect(screen.queryByTestId("agent-presence-a2")).toBeNull();
    expect(rowButton("a2").querySelector(".text-muted")).toBeNull();
    expect(screen.queryByTestId("agent-presence-a3")).toBeNull();
    expect(rowButton("a3").querySelector(".text-muted")).toBeNull();
    expect(agentRow("a3").textContent).toContain("Iris");
  });

  it("stays quiet when the agent's only thread row is archived", async () => {
    // Between new-chat's archive and the next send the agent has no live
    // thread: the archived row's stamped ArchivedAt keeps its snippet out
    // of the roster (spec: rows without messages stay quiet) — while a
    // live row still previews.
    useChatStore.setState({
      sessions: [
        { ...sessions[0], Preview: "live snippet" },
        {
          ...sessions[1],
          ArchivedAt: "2026-11-19T10:00:00Z",
          Preview: "stale snippet",
        },
        sessions[2],
      ],
    });
    await renderIsland();

    expect(agentRow("a2").textContent).not.toContain("stale snippet");
    expect(rowButton("a2").querySelector(".text-muted")).toBeNull();
    expect(agentRow("a1").textContent).toContain("live snippet");
  });
});

describe("SessionRail new chat (the archive flow, design D4/D5)", () => {
  it("New chat archives a NON-active agent's live thread from the row", async () => {
    const newChat = vi.fn(async (): Promise<void> => undefined);

    useChatStore.setState({ newChat });
    await renderIsland();

    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-new-chat-a2"));
    });

    // The agent's id rides the call, active or not (adopt-single-thread-
    // per-agent design D6).
    expect(newChat).toHaveBeenCalledWith("a2");
    // The control is the row's alone: no context move.
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("sA");
    // Nothing minted: the control archives, it never creates a session.
    expect(mockedClient.chat.createSession).not.toHaveBeenCalled();
  });

  it("an idle agent's New chat archives and lands on the session-less empty state", async () => {
    // The active agent's own control: archive succeeds, the landing refetch
    // sees no live thread, and the fresh-chat empty state takes over (the
    // send path mints the fresh thread on the first send).
    mockedClient.chat.allSessions.mockResolvedValueOnce([]);
    await renderIsland();

    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-new-chat-a1"));
    });

    await waitFor(() =>
      expect(mockedClient.chat.archiveSession).toHaveBeenCalledWith("a1")
    );
    await waitFor(() =>
      expect(useChatStore.getState().activeSessionID).toBeNull()
    );
    expect(useChatStore.getState().entries).toEqual([]);
    expect(mockedClient.chat.createSession).not.toHaveBeenCalled();
    // A clean archive needs no announcement.
    expect(useChatStore.getState().error).toBeNull();
    expect(getToasts()).toHaveLength(0);
  });

  it("a busy agent's New chat refuses with the reason and the thread stays untouched", async () => {
    // The exact wrapped chain the ChatService rejects with
    // (internal/services/chat.go wrapping the agents.ErrArchiveBusy
    // sentinel) — the real newChat flow runs.
    mockedClient.chat.archiveSession.mockRejectedValueOnce(
      new Error(
        "archive session for agent a2: archive session: the live thread has a turn in flight"
      )
    );
    await renderIsland();

    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-new-chat-a2"));
    });

    await waitFor(() =>
      expect(
        getToasts().some(
          (t: Toast): boolean =>
            t.kind === "danger" && t.text.includes("turn in flight")
        )
      ).toBe(true)
    );
    // NOTHING moved: a1's thread stays open exactly as viewed, and a2's
    // thread keeps its row.
    expect(useChatStore.getState().activeSessionID).toBe("sA");
    expect(useChatStore.getState().sessions).toBe(sessions);
    expect(mockedClient.chat.createSession).not.toHaveBeenCalled();
  });
});

describe("SessionRail details (add-buddy-panel, task 1.1)", () => {
  it("Details opens the buddy tab scoped to that agent", async () => {
    await renderIsland();

    await act(async () => {
      fireEvent.click(screen.getByTestId("roster-details-a2"));
    });

    // The panel store holds the agent's buddy tab: the identity pins
    // the agent id (a re-activation raises, another agent's stacks), the
    // data carries it, and the kind stamps the session scope the context
    // sweep reads.
    const { tabs, activeID } = usePanelStore.getState();

    expect(tabs).toHaveLength(1);
    expect(tabs[0]?.kind).toBe("buddy");
    expect(tabs[0]?.identity).toBe("buddy:a2");
    expect(tabs[0]?.data).toEqual({ agentID: "a2" });
    expect(tabs[0]?.scope).toBe("session");
    expect(activeID).toBe(tabs[0]?.id ?? null);

    // The control is the row's alone — no context move happened.
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("sA");
  });
});

describe("SessionRail roster search (the permanent input)", () => {
  it("typing filters the roster rows by name", async () => {
    await renderIsland();

    // The input is PERMANENT column chrome inside the rail (not a floating
    // popover): the historical session-search seam.
    // SAFETY: the column renders exactly one input carrying the testid.
    const input = screen
      .getByTestId("chat-session-rail")
      .querySelector('[data-testid="session-search"]') as HTMLInputElement;

    expect(input.getAttribute("placeholder")).toBe("Search agents");

    // "u" is a substring of Scout and Mule, not of Iris: two match, one
    // does not (spec "Filter roster by agent name").
    await act(async () => {
      fireEvent.change(input, { target: { value: "u" } });
    });
    expect(agentRow("a1")).toBeTruthy();
    expect(agentRow("a2")).toBeTruthy();
    expect(screen.queryByTestId("agent-row-a3")).toBeNull();
  });

  it("keeps the active row's highlight when it matches and hides it when it does not", async () => {
    await renderIsland();

    // SAFETY: the column renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    await act(async () => {
      fireEvent.change(input, { target: { value: "u" } });
    });

    // a1 is active and matches: the tint fill and aria-current stay
    // (spec: the active agent's row keeps its highlight).
    const active = rowButton("a1");
    expect(active.className).toContain(ACTIVE_TINT);
    expect(active.getAttribute("aria-current")).toBe("true");

    await act(async () => {
      fireEvent.change(input, { target: { value: "ir" } });
    });

    // Now only Iris matches: the ACTIVE agent hides like any non-matching
    // row — the filter narrows the roster, it does not protect rows.
    expect(screen.queryByTestId("agent-row-a1")).toBeNull();
    expect(agentRow("a3")).toBeTruthy();
  });

  it("clearing the filter restores the full roster with the active highlight", async () => {
    await renderIsland();

    // SAFETY: the column renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    await act(async () => {
      fireEvent.change(input, { target: { value: "u" } });
    });
    expect(screen.queryByTestId("agent-row-a3")).toBeNull();

    await act(async () => {
      fireEvent.change(input, { target: { value: "" } });
    });

    // The full roster is back and the active agent is still highlighted
    // (spec "Clearing the filter"), the open thread untouched throughout.
    expect(agentRow("a1")).toBeTruthy();
    expect(agentRow("a2")).toBeTruthy();
    expect(agentRow("a3")).toBeTruthy();
    expect(rowButton("a1").className).toContain(ACTIVE_TINT);
    expect(rowButton("a1").getAttribute("aria-current")).toBe("true");
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("sA");
  });

  it("filtering never moves the conversation context or touches the store", async () => {
    const selectAgent = vi.fn(
      async (_agentID: string): Promise<void> => undefined
    );

    useChatStore.setState({ selectAgent });
    await renderIsland();

    // SAFETY: the column renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    await act(async () => {
      fireEvent.change(input, { target: { value: "u" } });
    });

    // Pure client-side narrowing (spec: Filtering SHALL NOT change which
    // thread is active or reload history): no selectAgent call, no history
    // reload, the active thread and the store's list untouched.
    expect(selectAgent).not.toHaveBeenCalled();
    expect(mockedClient.chat.transcriptPage).not.toHaveBeenCalled();
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("sA");
    expect(useChatStore.getState().sessions).toBe(sessions);
  });

  it("reads the narrow empty line when the filter matches nothing", async () => {
    await renderIsland();

    // SAFETY: the column renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    await act(async () => {
      fireEvent.change(input, { target: { value: "zzz" } });
    });

    // Zero hits: the filtered empty line, every row hidden.
    expect(screen.getByText("No matching agents")).toBeTruthy();
    expect(screen.queryByTestId("agent-row-a1")).toBeNull();
    expect(screen.queryByTestId("agent-row-a2")).toBeNull();
    expect(screen.queryByTestId("agent-row-a3")).toBeNull();
  });
});

describe("SessionRail resize (fix-ui-audit-findings 3.3, design D7c)", () => {
  beforeEach(() => {
    window.localStorage.removeItem("buddies.sessionRailWidth");
  });

  it("carries the drag-resize handle reporting the rail's width", async () => {
    await renderIsland();

    const handle = screen.getByTestId("session-rail-resize");
    const rail = screen.getByTestId("chat-session-rail");

    // A vertical separator exposing the width for assistive tech.
    expect(handle.getAttribute("role")).toBe("separator");
    expect(handle.getAttribute("aria-orientation")).toBe("vertical");
    expect(handle.getAttribute("aria-label")).toBe("Resize sessions list");
    expect(handle.getAttribute("aria-valuemin")).toBe("176");
    expect(handle.getAttribute("aria-valuemax")).toBe("400");
    // The default width rides both the ARIA state and the CSS custom
    // property the width class consumes.
    expect(handle.getAttribute("aria-valuenow")).toBe("224");
    expect(rail.style.getPropertyValue("--rail-width")).toBe("224px");
  });

  it("keyboard resize steps the width, clamps it, and persists it", async () => {
    await renderIsland();

    // SAFETY: the rail renders one resize handle carrying the testid by
    // contract.
    const handle = screen.getByTestId("session-rail-resize") as HTMLElement;
    const rail = screen.getByTestId("chat-session-rail");

    // The handle rides the rail's right edge: ArrowRight grows it…
    await act(async () => {
      fireEvent.keyDown(handle, { key: "ArrowRight" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("228");
    expect(rail.style.getPropertyValue("--rail-width")).toBe("228px");
    // …and every set persists (the same write a drag release takes).
    expect(window.localStorage.getItem("buddies.sessionRailWidth")).toBe("228");

    // ArrowLeft shrinks.
    await act(async () => {
      fireEvent.keyDown(handle, { key: "ArrowLeft" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("224");

    // Home jumps to the lower clamp, which then holds.
    await act(async () => {
      fireEvent.keyDown(handle, { key: "Home" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("176");
    await act(async () => {
      fireEvent.keyDown(handle, { key: "ArrowLeft" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("176");

    // End jumps to the upper clamp.
    await act(async () => {
      fireEvent.keyDown(handle, { key: "End" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("400");
    expect(window.localStorage.getItem("buddies.sessionRailWidth")).toBe("400");
  });
});

describe("SessionRail groups (add-agent-groups design D9)", () => {
  // The group rows' open action is a spy: the real openGroup fetches
  // through a client surface this suite does not mock.
  const openGroup = vi.fn(async (_groupID: string): Promise<void> => undefined);

  beforeEach(() => {
    // SAFETY: the seed writes exactly the surface the rail reads; the cast
    // relabels the partial record for setState's Partial parameter.
    useChatStore.setState({
      openGroup,
    } as Partial<ReturnType<typeof useChatStore.getState>>);
  });

  it("renders named group rows beside the agent rows with the busy dot", async () => {
    useChatStore.setState({
      groups: [
        {
          ID: "g1",
          Name: "research",
          Title: "Research",
          Instructions: "",
          LeadAgentID: null,
          Archived: false,
          Revision: 1,
          CreatedAt: "2026-01-01T00:00:00Z",
          UpdatedAt: "2026-01-01T00:00:00Z",
        },
      ],
      busyGroups: new Set<string>(["g1"]),
    });
    await renderIsland();

    // The Groups label row sits above the rows (the "+" rides its action
    // slot) and the named rows render under it.
    expect(screen.getByText("Groups")).toBeTruthy();
    expect(screen.getByTestId("group-list")).toBeTruthy();

    // SAFETY: the group renders one SideRow with the od-id seam by contract.
    const row = document.querySelector<HTMLElement>(
      '[data-od-id="chat-group-g1"]'
    );

    expect(row).not.toBeNull();
    // The group's title-or-name voice is visible row text.
    expect(row!.textContent).toContain("Research");
    // The busy dot rides the row's sub while a member turn is in flight,
    // pulsing like the agents' running dot.
    const busy = screen.getByTestId("group-busy-g1");
    expect(busy.querySelector(".od-live")).toBeTruthy();

    // Activating the row swaps the whole conversation surface through
    // openGroup.
    await act(async () => {
      // SAFETY: the null assertion above establishes the row, so the click
      // target is the element node the selector matched.
      fireEvent.click(row as HTMLElement);
    });
    expect(openGroup).toHaveBeenCalledWith("g1");
  });

  it("keeps the Groups label and create-group + reachable with zero groups", async () => {
    useChatStore.setState({ groups: [], busyGroups: new Set<string>() });
    await renderIsland();

    // The label (and its +) stays with zero groups — the pinned spec
    // scenario — while no rows render.
    expect(screen.queryByTestId("group-list")).toBeNull();
    expect(screen.getByText("Groups")).toBeTruthy();
    expect(screen.getByTestId("btn-new-group")).toBeTruthy();
    expect(screen.getByTestId("btn-new-group").getAttribute("aria-label")).toBe(
      "New group"
    );
  });

  it("hides the whole section with zero agents", async () => {
    useChatStore.setState({ agents: [], activeAgentID: null, groups: [] });
    await renderIsland();

    expect(screen.queryByText("Groups")).toBeNull();
    expect(screen.queryByTestId("group-list")).toBeNull();
    expect(screen.queryByTestId("btn-new-group")).toBeNull();
  });
});

describe("SessionRail rail chrome (preserved column behaviors)", () => {
  // While the nav rail is hidden (compact-nav-rail design D3) its expand
  // control rides this column's top — a row ABOVE the Sessions label (the
  // shell's island-corner button defers to this host on chat, so exactly
  // one control renders); clicking it flips the nav store (and persists)
  // and the control disappears with the rail restored.
  it("hosts the rail expand control above the Sessions label while the nav rail is hidden", async () => {
    useNavStore.setState({ railHidden: true });
    await renderIsland();
    const button = screen.getByTestId("btn-toggle-rail");

    expect(button.getAttribute("aria-label")).toBe("Expand navigation");
    // The kit IconButton's 32px box.
    expect(button.className).toContain("size-8");

    // Above the label: the host row leads the column, and the Sessions
    // label follows it in document order.
    const rail = screen.getByTestId("chat-session-rail");
    // SAFETY: the IconButton is a bare button — its parent is the host row
    // div by contract.
    const host = button.parentElement as HTMLElement;

    expect(rail.firstElementChild).toBe(host);
    const label = screen.getByText("Sessions");

    expect(
      host.compareDocumentPosition(label) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();

    await act(async () => {
      fireEvent.click(button);
    });
    expect(useNavStore.getState().railHidden).toBe(false);
    expect(window.localStorage.getItem("buddies.railHidden")).toBe("0");
    expect(screen.queryByTestId("btn-toggle-rail")).toBeNull();
  });

  it("renders no expand control while the nav rail is visible", async () => {
    await renderIsland();
    expect(screen.queryByTestId("btn-toggle-rail")).toBeNull();
  });

  it("carries the titlebar band and clears it at lg+ (unchanged composition)", async () => {
    await renderIsland();
    const rail = screen.getByTestId("chat-session-rail");

    // App.test.tsx pins the rail as a titlebar-drag carrier; the column
    // keeps the carrier and the below-md/lg-pt rules verbatim.
    expect(rail.className).toContain("titlebar-drag");
    expect(rail.className).toContain("hidden");
    expect(rail.className).toContain("md:flex");
    expect(rail.className).toContain("lg:pt-2");
  });
});
