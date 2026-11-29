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
 * The rows carry exactly TWO buttons (refine-roster-session-history tasks
 * 4.1–4.4, design D1): the activation and the trailing disclosure chevron —
 * the per-row new-chat control stays retired (refine-roster-space-search
 * design D5, the composer's `/new` command is the fresh-thread path) with
 * the details affordance (refine-right-bar-agent-home design D6, the buddy
 * tab kind). The chevron toggles the agent's session branch IN PLACE
 * without store writes — the live thread pinned first with the `now`
 * marker, archived rows most-recent-first behind the 4+8 window, hover
 * delete on the archived children (confirm dialog, danger toast on
 * refusal) — all covered in the branch describe below. The Sessions header
 * carries the section's one create control
 * (refine-roster-space-search design D4): a "+" choice popover routing
 * New agent (the agents menu's create wizard) and New group (the group
 * pane's create mode).
 *
 * The permanent search input is a UNIFIED filter (refine-roster-space-
 * search design D3): the same needle narrows the roster rows by agent name
 * AND the group rows by title-or-name; clearing restores the full roster
 * with the active row highlighted — a pure client-side filter that never
 * moves the active thread (no selectAgent, no history reload) and reads a
 * narrow "No matching agents or groups" line on zero hits, the Groups
 * header staying up (the section collapsed to its header) while the filter
 * is active. The column is drag-resizable by its
 * right edge with keyboard resize (fix-ui-audit-findings 3.3): the width
 * defaults to 280 (design D1), persists under buddies.sessionRailWidth and
 * clamps to sane bounds.
 * Group rows keep their add-agent-groups design D9 row body under
 * their own bare Groups header — title-or-name row text, busy dot,
 * openGroup — now under the SAME disclosure grammar as the agent rows,
 * one shared branch component (add-group-threads task 4.1, design D7):
 * the group rows' own coverage lives in SessionRailGroups' suite.
 * and when the nav rail is hidden (compact-nav-rail design D3) this column
 * hosts the rail's expand control above the Sessions label. The retired
 * compact-chat-roster affordances stay gone: no collapse/hidden two-state,
 * no right-click context menu, no popover search.
 *
 * The lib client is mocked wholesale like ChatView's suite (now including
 * the store's archiveSession surface); the store is seeded directly — real
 * store actions are driven where the flow owns them (row activation), and
 * selectAgent/openGroup are replaced with spies where the rail's own
 * contract (passing the row's agent or group id) is what's under test.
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

/**
 * An archived fixture row (refine-roster-session-history design D3): the
 * same shape with a stamped ArchivedAt — any non-zero time reads archived;
 * the rail's branch filters on the zero time exactly like the preview join.
 */
function makeArchivedSession(
  id: string,
  agentID: string,
  title: string,
  recency: number
): Session {
  return {
    ...makeSession(id, agentID, title, recency),
    ArchivedAt: minutesAgo(recency),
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
    // The one-thread-per-agent surface: the all-agents listing the store's
    // selectAgent resolves (including archived rows — the rail's branch
    // children read them), the app-wide running set the roster's presence
    // reads, and the archive binding the new-chat control drives.
    allSessions: MockFn;
    runningSessions: MockFn;
    createSession: MockFn;
    archiveSession: MockFn;
    deleteSession: MockFn;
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
      // The archived child's delete seam (refine-roster-session-history
      // design D7): resolves (the store removes the row) unless a test
      // queues a refusal.
      deleteSession: vi.fn(async (): Promise<void> => undefined),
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
// The row BODY's trailing presence dot — scoped past the branch reveal,
// whose live children carry their own pulses under the multi-live grammar.
function rowBodyDot(id: string): Element | null {
  return agentRow(id).querySelector(":scope > div > button .od-live");
}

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

// The store is module-level, so the selectAgent spies some tests install
// must not leak into the next: the pristine action is captured once and
// restored before every test.
const realSelectAgent = useChatStore.getState().selectAgent;

beforeEach(() => {
  vi.clearAllMocks();
  // Leftover toasts would leak into the announcement assertions (the
  // 3.2s auto-dismiss rides real timers).
  getToasts().forEach((t: Toast): void => dismissToast(t.id));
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
  it("renders one named row per agent with avatar and name", async () => {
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
    // No sibling control on any row: the details affordance retired with
    // the buddy tab kind (refine-right-bar-agent-home design D6).
    expect(screen.queryByTestId("roster-details-a2")).toBeNull();
  });

  it("keeps the retired compact-grammar affordances gone and the named-row chrome back", async () => {
    await renderIsland();

    // The active agent's branch is anchored open at mount (the old rail's
    // anchor): its live thread rides the od-id seam the old session rows
    // carried — but as the PINNED FIRST child, not a retired accordion
    // group. The old grammar's scaffolding testids stay gone.
    expect(
      document.querySelector('[data-od-id="chat-session-sA"]')
    ).not.toBeNull();
    expect(screen.queryByTestId("agent-group-a1")).toBeNull();
    expect(screen.queryByTestId("group-count-a1")).toBeNull();
    expect(screen.queryByTestId("group-sessions-a1")).toBeNull();

    // No progressive list (zero archived rows — the window is exhausted)
    // and no untriggered delete dialog. The LIVE child carries delete now —
    // with /new no longer archiving, delete is the only removal path for a
    // minted thread (refine-roster-session-history section 7) — but nothing
    // has triggered it here.
    expect(screen.queryByTestId("group-load-more-a1")).toBeNull();
    expect(screen.queryByTestId("agent-load-more-a1")).toBeNull();
    expect(screen.queryByText("Load more sessions")).toBeNull();
    expect(screen.getByTestId("session-delete-sA")).toBeTruthy();
    expect(screen.queryByTestId("confirm-delete-session")).toBeNull();

    // The named-row chrome is back: the always-on search input (search is
    // NOT a popover here), the drag-resize handle, the Sessions/Groups
    // label rows, and the Sessions header's create control
    // (refine-roster-space-search design D4) — while the retired per-row
    // new-chat control stays gone (design D5) and the details affordance
    // stays gone too (refine-right-bar-agent-home design D6).
    expect(screen.getByTestId("session-search")).toBeTruthy();
    expect(screen.getByTestId("session-rail-resize")).toBeTruthy();
    expect(screen.queryByTestId("roster-details-a2")).toBeNull();
    expect(screen.queryByTestId("agent-new-chat-a2")).toBeNull();
    expect(screen.getByTestId("roster-create")).toBeTruthy();
    expect(screen.getByText("Sessions")).toBeTruthy();
    expect(screen.getByText("Groups")).toBeTruthy();

    // The expansion grammar's only new a11y state: one disclosure chevron
    // per agent row carrying aria-expanded (the active agent's anchored
    // open, the rest closed) — the group rows' own chevrons (add-group-
    // threads task 4.1) are the grammar's only other carriers; nothing
    // else in the list expands.
    const expanded = screen
      .getByTestId("session-list")
      .querySelectorAll('[data-testid^="agent-chevron-"]');

    expect(expanded).toHaveLength(3);
    expect(screen.getByTestId("agent-chevron-a1").ariaExpanded).toBe("true");
    expect(screen.getByTestId("agent-chevron-a2").ariaExpanded).toBe("false");
    expect(screen.getByTestId("agent-chevron-a3").ariaExpanded).toBe("false");
    expect(
      Array.from(
        screen.getByTestId("session-list").querySelectorAll("[aria-expanded]")
      ).every((el: Element): boolean =>
        /^(agent|group)-chevron-/.test(el.getAttribute("data-testid") ?? "")
      )
    ).toBe(true);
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
    expect(rowBodyDot("a1")).toBeTruthy();

    // Background parked: the waiting state — the still warn dot, waiting
    // word — exactly like the open thread's own pause reads. (The checks
    // scope to the row body's trailing dot: under the multi-live grammar a
    // streaming live CHILD pulses inside the branch, sC here.)
    const waiting = screen.getByTestId("agent-presence-a2");
    expect(waiting.textContent).toContain("waiting…");
    expect(rowBodyDot("a2")).toBeNull();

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
    // The checks scope to the row body's trailing dot (the branch's live
    // children pulse on their own — sA streams under the waiting row here).
    const waiting = screen.getByTestId("agent-presence-a1");
    expect(waiting.textContent).toContain("waiting…");
    expect(rowBodyDot("a1")).toBeNull();

    // A second agent's turn keeps streaming: working.
    const working = screen.getByTestId("agent-presence-a2");
    expect(working.textContent).toContain("working…");
    expect(rowBodyDot("a2")).toBeTruthy();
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
    // the same slot, no pulse. The set lands on the mounted rail, so it
    // rides act like a real store event.
    await act(async () => {
      useChatStore.setState({
        runningSessions: new Set(["sC"]),
        parkedSessions: new Set(["sC"]),
      });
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

describe("SessionRail row grammar (refine-right-bar-agent-home design D6)", () => {
  it("renders exactly two buttons per row — activation and disclosure chevron (task 4.1)", async () => {
    await renderIsland();

    // Every roster row renders exactly two buttons: the SideRow activation
    // (the od-id seam) and the trailing disclosure chevron (refine-roster-
    // session-history design D1 — the row's ONE inline control). The count
    // scopes to the roster row itself (the wrapper's first child): an
    // expanded branch's child rows live in the wrapper's reveal section
    // beneath it and carry their own buttons. The former siblings stay
    // retired — the per-row new-chat control (refine-roster-space-search
    // design D5, the composer's `/new` command being the fresh-thread path)
    // and the details affordance, which died with the buddy tab kind
    // (refine-right-bar-agent-home design D6). The live child DOES carry
    // delete on the agent rows now (refine-roster-session-history section
    // 7 — delete is the only removal path for minted threads), but that
    // lives in the branch reveal, not the row body this count scopes to.
    for (const id of ["a1", "a2", "a3"]) {
      // SAFETY: the wrapper renders the roster row div as its first child
      // and the branch reveal as the second, by contract.
      const row = agentRow(id).children[0] as HTMLElement;
      const buttons = row.querySelectorAll("button");

      expect(buttons).toHaveLength(2);
      expect(buttons[0]?.getAttribute("data-od-id")).toBe(`chat-agent-${id}`);
      expect(screen.queryByTestId(`roster-details-${id}`)).toBeNull();
    }

    expect(screen.queryByTestId(/^agent-new-chat-/)).toBeNull();
  });
});

describe("SessionRail session branch (refine-roster-session-history tasks 4.1–4.4, design D1/D2/D3/D7)", () => {
  /**
   * A branch fixture: the agent's live thread plus a few archived rows in
   * the slice order the store's sortSessions leaves (most recent activity
   * first) — the rail filters without re-sorting (design D3), so the seed
   * order IS the rendered order for the archived rows.
   */
  function seedBranch(
    live: Session,
    archived: Session[],
    rest: Session[] = []
  ): void {
    useChatStore.setState({ sessions: [live, ...archived, ...rest] });
  }

  it("the chevron toggles branches in place without store writes (task 4.1)", async () => {
    const selectAgent = vi.fn(
      async (_agentID: string, _sessionID?: string | null): Promise<void> =>
        undefined
    );

    useChatStore.setState({ selectAgent });
    await renderIsland();

    // At mount the anchor has the active agent's branch open (design D2),
    // the rest closed — the aria-expanded sweep test above pins the counts.
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("false");

    // Opening a2's branch collapses a1's IN PLACE: no conversation move,
    // no store write — the open thread stays exactly where it was.
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-chevron-a2"));
    });
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("false");
    expect(selectAgent).not.toHaveBeenCalled();
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("sA");
    expect(mockedClient.chat.transcriptPage).not.toHaveBeenCalled();

    // Exactly one branch at a time: a third chevron moves the expansion.
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-chevron-a3"));
    });
    expect(
      screen.getByTestId("agent-chevron-a3").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("false");

    // The expanded branch's own chevron collapses it (toggle-off), and the
    // store stayed untouched through the whole round-trip.
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-chevron-a3"));
    });
    expect(
      screen.getByTestId("agent-chevron-a3").getAttribute("aria-expanded")
    ).toBe("false");
    expect(selectAgent).not.toHaveBeenCalled();
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("sA");
  });

  it("every context move re-anchors the expansion on the moved-to agent (task 4.1)", async () => {
    await renderIsland();

    // Open a2's branch by hand (the active agent's branch collapses).
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-chevron-a2"));
    });
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("false");

    // Move the conversation to a3 through its row body — the real
    // selectAgent, like a real context move.
    await act(async () => {
      fireEvent.click(rowButton("a3"));
    });
    await waitFor(() =>
      expect(useChatStore.getState().activeAgentID).toBe("a3")
    );

    // The anchor (design D2): the moved-to agent's branch expands, the
    // previously expanded branch collapses with the rest.
    await waitFor(() =>
      expect(
        screen.getByTestId("agent-chevron-a3").getAttribute("aria-expanded")
      ).toBe("true")
    );
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("false");
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("false");
  });

  it("pins the live thread first with the now marker; archived follow most-recent-first (task 4.2)", async () => {
    // The live thread is deliberately the OLDEST of the branch's rows: its
    // first position can only be the pin (design D3), never a recency
    // accident. The seed order is the store's sortSessions output.
    const live = makeSession("sA", "a1", "Scout thread", 300);
    const recent = makeArchivedSession("a1-r", "a1", "Yesterday", 30);
    const mid = makeArchivedSession("a1-m", "a1", "Last night", 90);
    const old = makeArchivedSession("a1-o", "a1", "Last week", 60 * 24 * 6);

    seedBranch(live, [recent, mid, old], [sessions[1], sessions[2]]);
    await renderIsland(); // a1's branch is anchored open at mount

    const ids = (): string[] =>
      Array.from(
        screen
          .getByTestId("agent-sessions-a1")
          .querySelectorAll("[data-testid^='agent-child-']")
      ).map((el: Element): string => el.getAttribute("data-testid") ?? "");

    // Live pinned FIRST, then the archived rows in the store's
    // most-recent-first order.
    expect(ids()).toEqual([
      "agent-child-sA",
      "agent-child-a1-r",
      "agent-child-a1-m",
      "agent-child-a1-o",
    ]);

    // The live child's markers (the revised spec "Expansion lists the live
    // threads over history"): the `now` meta on the newest live child and
    // the accent dot; the live child carries delete on the agent rows now
    // (section 7 — delete is the only removal path for minted threads).
    expect(screen.getByTestId("session-meta-sA").textContent).toBe("now");
    expect(screen.getByTestId("agent-live-sA").querySelector(".bg-accent")).toBeTruthy();
    expect(screen.getByTestId("session-delete-sA")).toBeTruthy();

    // The archived children read relative last-activity times.
    expect(screen.getByTestId("session-meta-a1-r").textContent).toBe("30m");
    expect(screen.getByTestId("session-meta-a1-m").textContent).toBe("1h");
    expect(screen.getByTestId("session-meta-a1-o").textContent).toBe("6d");
  });

  it("the live child's accent dot pulses only while the agent's turn streams (task 4.2)", async () => {
    await renderIsland(); // a1's branch anchored open, idle

    // Quiet: the accent dot sits still.
    expect(
      screen.getByTestId("agent-live-sA").querySelector(".od-live")
    ).toBeNull();

    // The agent's turn streams (the same store phase the row presence
    // reads): the pinned dot carries the running pulse. The set lands on
    // the mounted rail, so it rides act like a real store event.
    await act(async () => {
      useChatStore.setState({ runningSessions: new Set(["sA"]) });
    });
    await waitFor(() =>
      expect(
        screen.getByTestId("agent-live-sA").querySelector(".od-live")
      ).toBeTruthy()
    );
    expect(
      screen.getByTestId("agent-live-sA").querySelector(".bg-accent")
    ).toBeTruthy();
  });

  it("the live child's pulse drops under reduced motion (task 4.1)", async () => {
    // Static under the reduce setting — the shared motion contract, read
    // once at mount like the roster row's own pulse.
    stubMatchMedia(true);
    useChatStore.setState({ runningSessions: new Set(["sA"]) });
    await renderIsland();

    expect(
      screen.getByTestId("agent-live-sA").querySelector(".od-live")
    ).toBeNull();
    expect(
      screen.getByTestId("agent-live-sA").querySelector(".bg-accent")
    ).toBeTruthy();
  });

  it("opens the four most recent archived and load-more appends batches of eight until exhausted (task 4.2)", async () => {
    const live = makeSession("sA", "a1", "Scout thread", 2);
    const archived = Array.from({ length: 13 }, (_, i: number): Session =>
      makeArchivedSession(`a1-h${i + 1}`, "a1", `History ${i + 1}`, 10 + i)
    );

    seedBranch(live, archived, [sessions[1], sessions[2]]);
    await renderIsland(); // a1's branch anchored open

    const ids = (): string[] =>
      Array.from(
        screen
          .getByTestId("agent-sessions-a1")
          .querySelectorAll("[data-testid^='agent-child-']")
      ).map((el: Element): string => el.getAttribute("data-testid") ?? "");

    // Initial window (design D3): the pinned live thread + the FOUR most
    // recent archived, behind the load-more control.
    expect(ids()).toEqual([
      "agent-child-sA",
      "agent-child-a1-h1",
      "agent-child-a1-h2",
      "agent-child-a1-h3",
      "agent-child-a1-h4",
    ]);
    expect(screen.getByTestId("agent-load-more-a1")).toBeTruthy();

    // First activation appends the next batch of eight; twelve of the
    // thirteen archived rows are in, so the control stays.
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-load-more-a1"));
    });
    expect(ids()).toHaveLength(13); // live + 12 archived
    expect(ids()).toContain("agent-child-a1-h12");
    expect(ids()).not.toContain("agent-child-a1-h13");
    expect(screen.getByTestId("agent-load-more-a1")).toBeTruthy();

    // Second activation exhausts the archive — the control retires
    // (spec "Load more extends the window").
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-load-more-a1"));
    });
    expect(ids()).toHaveLength(14); // live + all 13 archived
    expect(ids()).toContain("agent-child-a1-h13");
    expect(screen.queryByTestId("agent-load-more-a1")).toBeNull();
    expect(screen.queryByText("Load more sessions")).toBeNull();
  });

  it("child clicks land explicitly: an archived child opens read-only, the live child returns the thread (task 4.2)", async () => {
    const selectAgent = vi.fn(
      async (_agentID: string, _sessionID?: string | null): Promise<void> =>
        undefined
    );

    useChatStore.setState({ selectAgent });
    seedBranch(
      sessions[0],
      [makeArchivedSession("a1-r", "a1", "Yesterday", 90)],
      [sessions[1], sessions[2]]
    );
    await renderIsland(); // a1's branch anchored open

    // The archived child: the explicit session id rides the call — the
    // read-only open path (the surface owns the banner; the rail owns the
    // click).
    await act(async () => {
      // SAFETY: the branch renders one child SideRow with this od-id.
      fireEvent.click(
        document.querySelector(
          '[data-od-id="chat-session-a1-r"]'
        ) as HTMLButtonElement
      );
    });
    expect(selectAgent).toHaveBeenCalledWith("a1", "a1-r");

    // The live child: the explicit LIVE row's id — the call that lands on
    // the live thread even when an archived row is newer (the store's
    // bare-agent fallback would resolve the newest row instead).
    await act(async () => {
      // SAFETY: the branch renders one child SideRow with this od-id.
      fireEvent.click(
        document.querySelector(
          '[data-od-id="chat-session-sA"]'
        ) as HTMLButtonElement
      );
    });
    expect(selectAgent).toHaveBeenCalledWith("a1", "sA");
    expect(selectAgent).toHaveBeenCalledTimes(2);
  });

  it("the delete affordance confirms before removing, and cancel leaves everything (task 4.3)", async () => {
    seedBranch(
      sessions[0],
      [makeArchivedSession("a1-r", "a1", "Yesterday", 90)],
      [sessions[1], sessions[2]]
    );
    await renderIsland(); // a1's branch anchored open

    // The a11y labels (task 4.3): the control names its session.
    const del = screen.getByTestId(
      "session-delete-a1-r"
    ) as HTMLButtonElement;
    expect(del.getAttribute("aria-label")).toBe("Delete Yesterday");
    expect(del.title).toBe("Delete session");

    // Activation opens the app's confirmation dialog — nothing deleted yet.
    await act(async () => {
      fireEvent.click(del);
    });
    expect(screen.getByTestId("confirm-delete-session")).toBeTruthy();
    expect(mockedClient.chat.deleteSession).not.toHaveBeenCalled();

    // Cancel: the dialog closes, the row survives untouched.
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-cancel-delete-session"));
    });
    expect(screen.queryByTestId("confirm-delete-session")).toBeNull();
    expect(mockedClient.chat.deleteSession).not.toHaveBeenCalled();
    expect(
      useChatStore
        .getState()
        .sessions.some((s: Session): boolean => s.ID === "a1-r")
    ).toBe(true);
    expect(screen.getByTestId("agent-child-a1-r")).toBeTruthy();

    // Confirm: the store's deleteSession removes the archived row, and no
    // toast fires on success.
    await act(async () => {
      fireEvent.click(del);
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete-session"));
    });
    await waitFor(() =>
      expect(mockedClient.chat.deleteSession).toHaveBeenCalledWith("a1-r")
    );
    await waitFor(() =>
      expect(
        useChatStore
          .getState()
          .sessions.some((s: Session): boolean => s.ID === "a1-r")
      ).toBe(false)
    );
    expect(screen.queryByTestId("agent-child-a1-r")).toBeNull();
    expect(getToasts()).toHaveLength(0);
  });

  it("a backend delete refusal keeps the row and announces a danger toast (task 4.3)", async () => {
    mockedClient.chat.deleteSession.mockRejectedValueOnce(
      new Error("session has a turn in flight")
    );
    seedBranch(
      sessions[0],
      [makeArchivedSession("a1-r", "a1", "Yesterday", 90)],
      [sessions[1], sessions[2]]
    );
    await renderIsland(); // a1's branch anchored open

    await act(async () => {
      fireEvent.click(screen.getByTestId("session-delete-a1-r"));
    });
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-confirm-delete-session"));
    });

    // The refusal rides the store's error slot and the danger toast; the
    // archived row stays in place.
    await waitFor(() =>
      expect(useChatStore.getState().error).toBe(
        "session has a turn in flight"
      )
    );
    await waitFor(() =>
      expect(
        getToasts().some((t: Toast): boolean => t.kind === "danger")
      ).toBe(true)
    );
    expect(
      getToasts().find((t: Toast): boolean => t.kind === "danger")?.text
    ).toBe("session has a turn in flight");
    expect(
      useChatStore
        .getState()
        .sessions.some((s: Session): boolean => s.ID === "a1-r")
    ).toBe(true);
    expect(screen.getByTestId("agent-child-a1-r")).toBeTruthy();
  });

  it("the search needle filters rows but never toggles expansion (task 4.4)", async () => {
    await renderIsland(); // a1's branch anchored open

    // Open a2's branch by hand: a1's collapses (one at a time).
    await act(async () => {
      fireEvent.click(screen.getByTestId("agent-chevron-a2"));
    });
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("false");

    // The needle narrows the roster (only Mule matches) WITHOUT touching
    // the expansion state (design D2 — search resets nothing).
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    await act(async () => {
      fireEvent.change(input, { target: { value: "mule" } });
    });
    expect(agentRow("a2")).toBeTruthy();
    expect(screen.queryByTestId("agent-row-a1")).toBeNull();
    expect(screen.queryByTestId("agent-row-a3")).toBeNull();
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("true");

    // The round-trip: clearing restores the full roster and the expansion
    // is exactly where the search found it.
    await act(async () => {
      fireEvent.change(input, { target: { value: "" } });
    });
    expect(
      screen.getByTestId("agent-chevron-a2").getAttribute("aria-expanded")
    ).toBe("true");
    expect(
      screen.getByTestId("agent-chevron-a1").getAttribute("aria-expanded")
    ).toBe("false");
    expect(useChatStore.getState().activeAgentID).toBe("a1");
  });

  it("group rows join the grammar under their own voice (add-group-threads task 4.1 — the kinds never share testids)", async () => {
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

    // The group row renders the shared grammar's chevron under the GROUP
    // voice (add-group-threads task 4.1, design D7 — the same component,
    // prefixed per kind), collapsed while no group conversation is open;
    // the agent-kind testids stay the agent rows' alone — the two kinds
    // can never collide on a testid.
    expect(
      document.querySelector('[data-od-id="chat-group-g1"]')
    ).not.toBeNull();
    expect(screen.getByTestId("group-chevron-g1").ariaExpanded).toBe("false");
    expect(screen.queryByTestId("agent-chevron-g1")).toBeNull();
    expect(screen.queryByTestId("agent-sessions-g1")).toBeNull();
    expect(screen.getByTestId("group-sessions-g1")).toBeTruthy();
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

    // Zero hits across BOTH lists: the filtered empty line (refine-roster-
    // space-search design D3 — the unified needle), every row hidden.
    expect(screen.getByText("No matching agents or groups")).toBeTruthy();
    expect(screen.queryByTestId("agent-row-a1")).toBeNull();
    expect(screen.queryByTestId("agent-row-a2")).toBeNull();
    expect(screen.queryByTestId("agent-row-a3")).toBeNull();
    // The Groups header stays up while searching (the section collapsed to
    // its header); nothing renders under it.
    expect(screen.getByText("Groups")).toBeTruthy();
    expect(screen.queryByTestId("group-list")).toBeNull();
  });

  it("collapses the Groups section to its header when no group matches the needle", async () => {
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
    });
    await renderIsland();

    // SAFETY: the column renders one search input carrying the testid by
    // contract.
    const input = screen.getByTestId("session-search") as HTMLInputElement;

    // "u" matches Scout and Mule but not "Research": the agents keep their
    // rows while the groups section collapses to its bare header (refine-
    // roster-space-search design D3 — header stays, rows hide).
    await act(async () => {
      fireEvent.change(input, { target: { value: "u" } });
    });

    expect(agentRow("a1")).toBeTruthy();
    expect(screen.getByText("Groups")).toBeTruthy();
    expect(screen.queryByTestId("group-list")).toBeNull();

    // "research" matches only the group: the inverse collapse — the group
    // row renders, every agent row hides.
    await act(async () => {
      fireEvent.change(input, { target: { value: "research" } });
    });

    expect(screen.queryByTestId("agent-row-a1")).toBeNull();
    expect(screen.queryByTestId("agent-row-a2")).toBeNull();
    expect(screen.getByTestId("group-list")).toBeTruthy();
    expect(
      document.querySelector('[data-od-id="chat-group-g1"]')
    ).not.toBeNull();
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
    // property the width class consumes (refine-roster-space-search design
    // D1's 280 default).
    expect(handle.getAttribute("aria-valuenow")).toBe("280");
    expect(rail.style.getPropertyValue("--rail-width")).toBe("280px");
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
    expect(handle.getAttribute("aria-valuenow")).toBe("284");
    expect(rail.style.getPropertyValue("--rail-width")).toBe("284px");
    // …and every set persists (the same write a drag release takes).
    expect(window.localStorage.getItem("buddies.sessionRailWidth")).toBe("284");

    // ArrowLeft shrinks.
    await act(async () => {
      fireEvent.keyDown(handle, { key: "ArrowLeft" });
    });
    expect(handle.getAttribute("aria-valuenow")).toBe("280");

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

  it("keeps the bare Groups label with zero groups (its + moved to the Sessions header)", async () => {
    useChatStore.setState({ groups: [], busyGroups: new Set<string>() });
    await renderIsland();

    // The label stays with zero groups — the pinned spec scenario — while
    // no rows render; its old "+" is gone (refine-roster-space-search
    // design D4 moved group creation into the Sessions header's choice).
    expect(screen.queryByTestId("group-list")).toBeNull();
    expect(screen.getByText("Groups")).toBeTruthy();
    expect(screen.queryByTestId("btn-new-group")).toBeNull();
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
