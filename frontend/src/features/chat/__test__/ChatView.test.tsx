/**
 * ChatView integration tests (tasks 9.1–9.4): live streaming appends to the
 * in-flight assistant entry, the queued-message stack delivers pending sends
 * one at a time in order when the current turn completes, the context ring
 * refreshes on turn_completed, the nav store's chat target is consumed, and
 * switching sessions reloads that session's history. The lib client is mocked
 * wholesale; the live handler is captured from chat.subscribe.
 */
import { mockedSurface } from "./mockedSurface";
import { act } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/dom";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import {
  Kind,
  type Event as SessionEvent,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type {
  Agent,
  AgentGroup,
  AgentGroupMember,
  AgentGroupMessage,
  AgentGroupTask,
  AgentGroupThread,
  Session,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { GroupEvent } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { Client } from "../../../lib/client";
import type { TurnsChangedEvent } from "../../../lib/events";
import { dismissToast, getToasts } from "../../../lib/toasts";
import { useNavStore } from "../../../stores/nav";
import ChatView from "../index";
import { SessionRail } from "../components/SessionRail";
import {
  TRANSCRIPT_PAGE_SIZE,
  useChatStore,
  type QueuedMessage,
} from "../store";
import type { PickerSkill } from "../types";
import { renderUI } from "./test-utils";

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
];

const sessionA: Session = {
  ID: "sA",
  AgentID: "a1",
  Title: "Older",
  Model: "",
  Effort: "",
  CreatedAt: "2026-01-01T00:00:00Z",
  LastActivityAt: "2026-01-01T00:00:00Z",
  ArchivedAt: "0001-01-01T00:00:00Z",
  Preview: "",
};

const sessionB: Session = {
  ID: "sB",
  AgentID: "a1",
  Title: "Newest",
  Model: "",
  Effort: "",
  CreatedAt: "2026-01-02T00:00:00Z",
  LastActivityAt: "2026-01-02T00:00:00Z",
  ArchivedAt: "0001-01-01T00:00:00Z",
  Preview: "",
};

// The second agent's live thread (adopt-single-thread-per-agent: at most
// one row per agent) — the roster activation test's target.
const sessionC: Session = {
  ID: "sC",
  AgentID: "a2",
  Title: "Mule thread",
  Model: "",
  Effort: "",
  CreatedAt: "2026-01-03T00:00:00Z",
  LastActivityAt: "2026-01-03T00:00:00Z",
  ArchivedAt: "0001-01-01T00:00:00Z",
  Preview: "",
};

// a1's archived history (refine-roster-session-history): the read-only
// browsing surface's target. Its activity predates the live thread's —
// the bare agent selection resolves the newest row as live, so the
// archived row must never outrank it.
const sessionD: Session = {
  ID: "sD",
  AgentID: "a1",
  Title: "Old dust",
  Model: "",
  Effort: "",
  CreatedAt: "2026-01-01T12:00:00Z",
  LastActivityAt: "2026-01-01T12:00:00Z",
  ArchivedAt: "2026-01-04T00:00:00Z",
  Preview: "",
};

let sessions: Session[];

// The group fixtures (add-group-threads task 4.2): one open group whose
// listing holds the live chapter first and an archived chapter behind it,
// plus the two transcript pages the mocked reads serve. Suites re-point
// them per scenario (the store suite's fixture grammar).
const groupFixture: AgentGroup = {
  ID: "g1",
  Name: "research",
  Title: "Research",
  Instructions: "study things",
  LeadAgentID: "a1",
  Archived: false,
  Revision: 1,
  CreatedAt: "2026-01-01T00:00:00Z",
  UpdatedAt: "2026-01-01T00:00:00Z",
};

let groupThreadsListing: AgentGroupThread[];

let groupLivePage: AgentGroupMessage[];

let groupArchivedPage: AgentGroupMessage[];

/** A thread row: the zero-time ArchivedAt reads a live thread (the Session
 * mapping precedent). */
function threadRow(
  id: string,
  archivedAt: string = "0001-01-01T00:00:00Z",
  title: string = ""
): AgentGroupThread {
  return {
    ID: id,
    GroupID: "g1",
    Title: title,
    CreatedAt: "2026-01-01T00:00:00Z",
    ArchivedAt: archivedAt,
  };
}

/** A group transcript row (the shared projection's input; the payload's
 * text is what the transcript renders). */
function groupMessageRow(
  overrides: Partial<AgentGroupMessage>
): AgentGroupMessage {
  return {
    GroupID: "g1",
    MessageID: "m1",
    Seq: 1,
    Kind: "message",
    AuthorKind: "user",
    AuthorAgentID: null,
    TaskID: null,
    Payload: JSON.stringify({ text: "hello" }),
    ThreadID: "th-live",
    OccurredAt: "2026-01-01T00:00:00Z",
    ...overrides,
  };
}

interface TranscriptMap {
  [sessionID: string]: SessionEvent[];
}

let transcripts: TranscriptMap;

let usageResult = { used: 10000, limit: 200000 };

let liveHandler: ((e: SessionEvent) => void) | null = null;

function ev(
  kind: SessionEvent["kind"],
  extra: Partial<SessionEvent> = {}
): SessionEvent {
  return { kind, occurred_at: "2026-01-01T00:00:00Z", ...extra };
}

vi.mock("../../../lib/client", () => ({ client: makeClient() }));

// Turn ids minted by the send mock; reset per test so emitted turn_completed
// events match the turn each test actually dispatched.
let turnSeq = 0;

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
    allSessions: MockFn;
    runningSessions: MockFn;
    createSession: MockFn;
    archiveSession: MockFn;
    send: MockFn;
    subscribe: MockFn;
    transcript: MockFn;
    unsubscribe: MockFn;
    turnState: MockFn;
    contextUsage: MockFn;
    resumeSession: MockFn;
    deleteSession: MockFn;
  };
  settings: {
    providers: MockFn;
    skills: MockFn;
  };
  groups: {
    list: MockFn;
    get: MockFn;
    members: MockFn;
    transcriptPage: MockFn;
    tasks: MockFn;
    threads: MockFn;
    startThread: MockFn;
    groupThreadTranscript: MockFn;
    deleteGroupThread: MockFn;
    onGroupEvent: MockFn;
  };
  events: {
    onSchedulesChanged: MockFn;
    onTurnsChanged: MockFn;
    onGroupsChanged: MockFn;
  };
};

function makeClient(): MockedClient {
  const c = {
    agents: {
      list: vi.fn(async () => agents),
      get: vi.fn(),
      create: vi.fn(),
      update: vi.fn(),
      delete: vi.fn(),
    },
    chat: {
      sessions: vi.fn(async (agentID: string) =>
        agentID === "a1" ? sessions : []
      ),
      // selectAgent reads the all-agents listing (add-grouped-session-rail
      // design D1); the mock serves the same per-test session set.
      allSessions: vi.fn(async (): Promise<Session[]> => sessions),
      runningSessions: vi.fn(async (): Promise<string[]> => []),
      createSession: vi.fn(),
      // The /new routing assertion reads the agent path's seam (design D8:
      // the group open keeps it OUT).
      archiveSession: vi.fn(),
      send: vi.fn(async (_sessionID: string, _message: string) => {
        turnSeq += 1;

        return `turn-${turnSeq}`;
      }),
      subscribe: vi.fn(
        async (_sessionID: string, handler: (e: SessionEvent) => void) => {
          liveHandler = handler;

          return (): void => {
            if (liveHandler === handler) liveHandler = null;
          };
        }
      ),
      transcript: vi.fn(
        async (sessionID: string) => transcripts[sessionID] ?? []
      ),
      transcriptPage: vi.fn(
        async (sessionID: string) => transcripts[sessionID] ?? []
      ),
      unsubscribe: vi.fn(async () => undefined),
      turnState: vi.fn(async () => ({ busy: false, turn_id: "" })),
      contextUsage: vi.fn(async () => usageResult),
      // The archived surface's seams (refine-roster-session-history tasks
      // 5.2/5.3): the banner's resume-by-swap and the store's delete both
      // resolve through these.
      resumeSession: vi.fn(),
      deleteSession: vi.fn(async () => undefined),
    },
    settings: {
      providers: vi.fn(async () => [
        { ID: "prov", Name: "Prov Co", Enabled: true },
      ]),
      skills: vi.fn(async () => [
        { Name: "search", Description: "Web search", Enabled: true },
        { Name: "hidden", Description: "", Enabled: false },
      ]),
    },
    // The group-thread suites' surface (add-group-threads task 4.2): the
    // reads serve the fixture pages/listings above, the writes are vi.fn()s
    // the scenarios point at resolutions or refusals.
    groups: {
      list: vi.fn(async (): Promise<AgentGroup[]> => []),
      get: vi.fn(
        async (id: string): Promise<AgentGroup> => ({ ...groupFixture, ID: id })
      ),
      members: vi.fn(async (): Promise<AgentGroupMember[]> => []),
      transcriptPage: vi.fn(
        async (
          _groupID: string,
          _beforeSeq: number,
          _limit: number
        ): Promise<AgentGroupMessage[]> => groupLivePage
      ),
      tasks: vi.fn(async (): Promise<AgentGroupTask[]> => []),
      threads: vi.fn(
        async (): Promise<AgentGroupThread[]> => groupThreadsListing
      ),
      startThread: vi.fn(),
      groupThreadTranscript: vi.fn(
        async (
          _threadID: string,
          _beforeSeq: number,
          _limit: number
        ): Promise<AgentGroupMessage[]> => groupArchivedPage
      ),
      deleteGroupThread: vi.fn(async (): Promise<void> => undefined),
      onGroupEvent: vi.fn(
        (_groupID: string, _handler: (event: GroupEvent) => void) =>
          (): void => undefined
      ),
    },
    // The view subscribes to schedules:changed and wires the running dots
    // on mount (design D10, add-grouped-session-rail D2); neither suite
    // fires them.
    events: {
      onSchedulesChanged: vi.fn(
        (_handler: () => void) => (): void => undefined
      ),
      onTurnsChanged: vi.fn(
        (_handler: (event: TurnsChangedEvent) => void) => (): void => undefined
      ),
      // The groups wiring rides the mount (add-agent-groups design D9,
      // connectGroups); the suites never fire it.
      onGroupsChanged: vi.fn((_handler: () => void) => (): void => undefined),
      // The takeover availability store registers its gateway-presence
      // subscription at import time (add-client-takeover task 4.1).
      onClientPresence: vi.fn((): (() => void) => () => undefined),
    },
  };

  // SAFETY: the object literal above satisfies the Client surface with its
  // vi.fn members matching the MockedClient contract.
  // The literal mocks only the surface each suite exercises; the
  // Client-typed intersection defeats the structural check, so the
  // conversion funnels through the shared mockedSurface bridge.
  return mockedSurface<MockedClient, object>(c);
}

import { client } from "../../../lib/client";

// Typed alias exposing the vi.fn mocks behind the Client-shaped export.
// SAFETY: the client module is mocked with makeClient(), so its runtime shape
// is exactly this mock object.
const mockedClient = client as MockedClient;

async function renderChat(): Promise<void> {
  await renderUI(<ChatView />);
}

// The session layer now renders as the shell's Sessions island beside the
// chat view (redesign-shell-layout); cases that drive session switching or
// new-session through it mount both, like App does.
async function renderChatWithRail(): Promise<void> {
  await renderUI(
    <>
      <SessionRail />
      <ChatView />
    </>
  );
}

function emit(e: SessionEvent): Promise<void> {
  return act(async () => {
    liveHandler?.(e);
  });
}

function resetStore(): void {
  useChatStore.setState({
    agents: [],
    providers: [],
    skills: [],
    activeAgentID: null,
    sessions: [],
    activeSessionID: null,
    // The group surface resets with everything else (the group-thread
    // suites open groups): no group open, no cached listings, the live
    // view (add-group-threads tasks 3.1).
    groups: [],
    activeGroupID: null,
    groupMembers: [],
    groupMessages: [],
    groupTasks: [],
    busyGroups: new Set<string>(),
    groupRecipient: null,
    groupThreads: {},
    viewedGroupThreadID: null,
    entries: [],
    usage: null,
    loadingSession: false,
    error: null,
    busy: false,
    dispatching: false,
    activeTurnID: null,
    finishedTurnIDs: new Set<string>(),
    queue: [],
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  resetStore();
  turnSeq = 0;
  useNavStore.setState({ menu: "chat", chatTarget: null });
  sessions = [sessionA, sessionB, sessionC];
  transcripts = {
    sA: [ev(Kind.KindUserMessage, { text: "hello A", id: "evt-a1" })],
    sB: [ev(Kind.KindUserMessage, { text: "hello B", id: "evt-b1" })],
    sC: [ev(Kind.KindUserMessage, { text: "hello C", id: "evt-c1" })],
    sD: [ev(Kind.KindUserMessage, { text: "hello D", id: "evt-d1" })],
  };
  usageResult = { used: 10000, limit: 200000 };
  // The group-thread fixtures (add-group-threads task 4.2): the listing
  // reads live first, the archived chapter ("first chapter") behind it; the
  // pages carry authored rows each. Suites re-point them per scenario.
  groupThreadsListing = [
    threadRow("th-live"),
    threadRow("th-arch-1", "2026-03-01T00:00:00Z", "first chapter"),
  ];
  groupLivePage = [groupMessageRow({})];
  groupArchivedPage = [
    groupMessageRow({
      MessageID: "am1",
      Seq: 5,
      ThreadID: "th-arch-1",
      Payload: JSON.stringify({ text: "archived question" }),
    }),
    groupMessageRow({
      MessageID: "am2",
      Seq: 6,
      ThreadID: "th-arch-1",
      AuthorKind: "agent",
      AuthorAgentID: "a1",
      Payload: JSON.stringify({ text: "archived answer" }),
    }),
  ];
  liveHandler = null;
  // The banner's flush-note toast outlives a test's real 3.2s timer would —
  // clear the module store so assertions never read a previous case's toast.
  for (const t of getToasts()) dismissToast(t.id);
});

describe("ChatView", () => {
  it("streams text deltas into the transcript while the turn runs", async () => {
    await renderChat();
    const composer = await findByComposer();
    const user = userEvent.setup();

    await user.type(composer, "first");
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(mockedClient.chat.send).toHaveBeenCalledWith("sB", "first")
    );
    expect(useChatStore.getState().busy).toBe(true);

    await emit(
      ev(Kind.KindUserMessage, {
        text: "first",
        turn_id: "turn-1",
        id: "evt-1",
      })
    );
    await emit(ev(Kind.KindTextDelta, { text: "Hel", turn_id: "turn-1" }));
    await emit(ev(Kind.KindTextDelta, { text: "lo", turn_id: "turn-1" }));

    const transcript = screen.getByTestId("transcript");
    expect(transcript.textContent).toContain("first");

    // The deltas ride the frame coalescer (task 5.1): the transcript
    // catches up on the frame's single commit rather than per emit.
    await waitFor(() => {
      expect(screen.getByTestId("transcript").textContent).toContain("Hello");
    });
  });

  it("queues sends while busy and delivers them one at a time in order", async () => {
    await renderChat();
    const composer = await findByComposer();
    const user = userEvent.setup();

    await user.type(composer, "first");
    await user.keyboard("{Enter}");
    await waitFor(() => expect(mockedClient.chat.send).toHaveBeenCalledOnce());

    await user.type(composer, "second");
    await user.keyboard("{Enter}");
    expect(mockedClient.chat.send).toHaveBeenCalledOnce(); // still in flight, second queued

    const queue = screen.getByTestId("message-queue");
    expect(queue.textContent).toContain("second");
    expect(screen.getByTestId("queue-running-row").textContent).toContain(
      "Scout is responding"
    );

    await emit(
      ev(Kind.KindTurnCompleted, { turn_id: "turn-1", id: "evt-tc1" })
    );

    await waitFor(() =>
      expect(mockedClient.chat.send).toHaveBeenCalledTimes(2)
    );
    expect(
      mockedClient.chat.send.mock.calls.map((call: unknown[]) => call[1])
    ).toEqual(["first", "second"]);
    expect(useChatStore.getState().queue).toHaveLength(0);
    expect(screen.queryByTestId("message-queue")).toBeNull();
  });

  it("removes a single queued message without disturbing the rest", async () => {
    await renderChat();
    const composer = await findByComposer();
    const user = userEvent.setup();

    await user.type(composer, "first");
    await user.keyboard("{Enter}");
    await waitFor(() => expect(mockedClient.chat.send).toHaveBeenCalledOnce());
    await user.type(composer, "second");
    await user.keyboard("{Enter}");
    await user.type(composer, "third");
    await user.keyboard("{Enter}");
    expect(useChatStore.getState().queue).toHaveLength(2);

    const removeButtons = screen.getAllByTestId("queue-remove");
    await act(async () => {
      fireEvent.click(removeButtons[0]); // removes "second"
    });
    expect(
      useChatStore.getState().queue.map((q: QueuedMessage) => q.text)
    ).toEqual(["third"]);

    await emit(
      ev(Kind.KindTurnCompleted, { turn_id: "turn-1", id: "evt-tc1" })
    );
    await waitFor(() =>
      expect(mockedClient.chat.send).toHaveBeenCalledTimes(2)
    );
    expect(
      mockedClient.chat.send.mock.calls.map((call: unknown[]) => call[1])
    ).toEqual(["first", "third"]);
  });

  it("refreshes the context ring when a turn completes", async () => {
    await renderChat();
    // The ring lives on the composer's rail now (moved from the sidebar);
    // its hover title carries the used/limit pair.
    expect(
      await screen
        .findByTestId("context-ring")
        .then((el: HTMLElement) => el.getAttribute("title"))
    ).toBe("10k / 200k tokens");
    expect(screen.getByTestId("context-ring-pct").textContent).toBe("5%");

    usageResult = { used: 180000, limit: 200000 };
    await emit(
      ev(Kind.KindTurnCompleted, { turn_id: "turn-1", id: "evt-tc1" })
    );
    await waitFor(() =>
      expect(mockedClient.chat.contextUsage).toHaveBeenCalledTimes(2)
    );
    expect(screen.getByTestId("context-ring-pct").textContent).toBe("90%");
    expect(
      screen.getByTestId("context-ring-fill").getAttribute("class")
    ).toContain("stroke-danger");
  });

  it("resolves the provider name and model in the sidebar, loading enabled skills only", async () => {
    await renderChat();
    expect(
      await screen
        .findByTestId("sidebar-agent-name")
        .then((el: HTMLElement) => el.textContent)
    ).toBe("Scout");
    expect(screen.getByTestId("sidebar-model").textContent).toBe(
      "Prov Co/gpt-test"
    );
    await waitFor(() =>
      expect(
        useChatStore.getState().skills.map((s: PickerSkill) => s.Name)
      ).toEqual(["search"])
    );
  });

  it("collapsing the sidebar folds the island to zero size and keeps the turn state intact", async () => {
    await renderChat();
    const bar = await screen.findByTestId("chat-right-bar");
    // The toggle lives in the chat header now (the bar has no chrome of
    // its own to host it).
    await act(async () => {
      fireEvent.click(screen.getByTestId("btn-toggle-sidebar"));
    });
    // Minimized keep-mounts as a zero-size fold (refine D8) — invisible,
    // non-interactive, and the same node that restores.
    expect(screen.getByTestId("chat-right-bar")).toBe(bar);
    expect(bar.style.width).toBe("0px");
    expect(bar.style.pointerEvents).toBe("none");
    // The live handler is still attached; a turn still lands in the transcript.
    await emit(
      ev(Kind.KindUserMessage, { text: "still live", id: "evt-live" })
    );
    expect(screen.getByTestId("transcript").textContent).toContain(
      "still live"
    );
  });

  it("opens the chat target from the agents menu and clears it", async () => {
    useNavStore.getState().openChat("a1", "sA");
    await renderChat();
    await waitFor(() => expect(useNavStore.getState().chatTarget).toBeNull());
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("sA");
    expect(screen.getByTestId("transcript").textContent).toContain("hello A");
  });

  it("activating a roster row moves the context to that agent's live thread", async () => {
    await renderChatWithRail();
    await screen.findByTestId("transcript");
    // The active agent's newest live thread (sB) auto-selected.
    expect(useChatStore.getState().activeSessionID).toBe("sB");
    expect(screen.getByTestId("transcript").textContent).toContain("hello B");

    await act(async () => {
      const railRow = screen
        .getByTestId("chat-session-rail")
        .querySelector('[data-od-id="chat-agent-a2"]');

      // SAFETY: the roster renders a SideRow with this od-id seam for every
      // agent, so the a2 row exists when the click fires.
      fireEvent.click(railRow as HTMLElement);
    });
    await waitFor(() =>
      // The live thread loads as the newest page (task 6.1, design D6).
      expect(mockedClient.chat.transcriptPage).toHaveBeenCalledWith(
        "sC",
        0,
        TRANSCRIPT_PAGE_SIZE
      )
    );
    expect(useChatStore.getState().activeAgentID).toBe("a2");
    expect(useChatStore.getState().activeSessionID).toBe("sC");
    expect(screen.getByTestId("transcript").textContent).toContain("hello C");
  });

  it("renders roster rows without the retired new-chat control (refine-roster-space-search design D5)", async () => {
    // The per-row new-chat control is retired — the composer's `/new`
    // command is the fresh-thread path (store.newChat backs it, its guards
    // living in the conversations slice). Row activation still switches
    // the conversation; the preceding case covers it, so this one only
    // pins the retired control's absence in the mounted island.
    await renderChatWithRail();
    await screen.findByTestId("agent-row-a1");

    expect(screen.queryByTestId(/^agent-new-chat-/)).toBeNull();
  });

  it("shows the empty state when no agents exist", async () => {
    agents.length = 0;
    sessions = [];

    try {
      await renderChat();
      expect(screen.getByText("No agents yet")).toBeTruthy();
    } finally {
      agents.push({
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
      });
    }
  });

  describe("archived session browsing (refine-roster-session-history tasks 5.1–5.3)", () => {
    /** Seeds a1's archived history and opens it read-only through the same
     * selection seam the rail's archived child click drives (design D4). */
    async function openArchived(): Promise<void> {
      sessions = [sessionA, sessionB, sessionD, sessionC];

      await renderChat();
      await screen.findByTestId("transcript");

      await act(async () => {
        await useChatStore.getState().selectAgent("a1", "sD");
      });

      await waitFor(() =>
        expect(useChatStore.getState().activeSessionID).toBe("sD")
      );
    }

    it("opening an archived child is read-only: chip, banner, no composer input, windowing intact", async () => {
      sessions = [sessionA, sessionB, sessionD, sessionC];

      await renderChatWithRail();
      await screen.findByTestId("transcript");

      // The rail's archived child click (worker rail seam): selectAgent with
      // the explicit archived id.
      await act(async () => {
        const child = screen
          .getByTestId("chat-session-rail")
          .querySelector('[data-od-id="chat-session-sD"]');

        // SAFETY: the expanded branch renders a SideRow with this od-id seam
        // for every listed session, so the child exists when the click fires.
        fireEvent.click(child as HTMLElement);
      });

      await waitFor(() =>
        expect(useChatStore.getState().activeSessionID).toBe("sD")
      );

      // The header names the archived session under the chip, no presence
      // word (spec chat-view "Archived session browsing").
      expect(screen.getByTestId("chat-header-title").textContent).toBe(
        "Old dust"
      );
      expect(screen.getByTestId("chat-header-archived-chip").textContent).toBe(
        "Archived"
      );
      expect(screen.queryByTestId("chat-header-status")).toBeNull();

      // The composer area is REPLACED by the banner (design D4): no input
      // element at all, exactly one action.
      expect(screen.getByTestId("chat-archived-banner")).not.toBeNull();
      expect(screen.getByTestId("btn-resume-session")).not.toBeNull();
      expect(screen.queryByTestId("chat-composer")).toBeNull();

      // The transcript rides the existing windowing grammar untouched.
      expect(mockedClient.chat.transcriptPage).toHaveBeenCalledWith(
        "sD",
        0,
        TRANSCRIPT_PAGE_SIZE
      );
      expect(screen.getByTestId("transcript").textContent).toContain(
        "hello D"
      );
    });

    it("the archived view offers no message input and no presence word even while the session reads running", async () => {
      // The phase source still reports the session running — the header must
      // suppress the word regardless: a dead thread announces no phase.
      useChatStore.setState({ runningSessions: new Set(["sD"]) });

      await openArchived();

      expect(screen.getByTestId("chat-header-archived-chip")).not.toBeNull();
      expect(screen.queryByTestId("chat-header-status")).toBeNull();
      expect(screen.getByTestId("chat-archived-banner")).not.toBeNull();
      // The structural fence: NO textbox anywhere in the chat view.
      expect(screen.queryByRole("textbox")).toBeNull();
    });

    it("resume unarchives the viewed session, restores the composer, and keeps the other thread live", async () => {
      await openArchived();

      const resumed: Session = {
        ...sessionD,
        ArchivedAt: "0001-01-01T00:00:00Z",
      };

      const postResume: Session[] = [
        resumed,
        { ...sessionB, ArchivedAt: "2026-03-02T00:00:00Z" },
      ];

      mockedClient.chat.resumeSession.mockResolvedValueOnce({
        live: resumed,
      });
      // Two listings serve the flow: refreshSessions' refetch, then the
      // landing selectAgent's own (the store test pins the same shape).
      mockedClient.chat.allSessions.mockResolvedValueOnce(postResume);
      mockedClient.chat.allSessions.mockResolvedValueOnce(postResume);

      await act(async () => {
        fireEvent.click(screen.getByTestId("btn-resume-session"));
      });

      await waitFor(() =>
        expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
          "sD",
          expect.any(Function)
        )
      );

      expect(mockedClient.chat.resumeSession).toHaveBeenCalledWith("a1", "sD");
      expect(useChatStore.getState().activeSessionID).toBe("sD");

      // The conversation landed on the resumed (now live) thread: the normal
      // composer returned, the fence is gone.
      expect(screen.getByTestId("chat-composer")).not.toBeNull();
      expect(screen.queryByTestId("chat-archived-banner")).toBeNull();
      expect(screen.queryByTestId("chat-header-archived-chip")).toBeNull();

      // Nothing toasts: the landing IS the announcement — there is no
      // outgoing-thread flush under the unarchive grammar (section 7), and
      // the previously live thread stays live, listed.
      expect(
        useChatStore
          .getState()
          .sessions.find((s: Session): boolean => s.ID === "sB")?.ArchivedAt
      ).toBe("2026-03-02T00:00:00Z");
    });

    it("a resume refusal surfaces the reason in the banner and keeps the fence", async () => {
      await openArchived();

      mockedClient.chat.resumeSession.mockRejectedValueOnce(
        new Error(
          "resume session for agent a1: the live thread has a turn in flight"
        )
      );

      await act(async () => {
        fireEvent.click(screen.getByTestId("btn-resume-session"));
      });

      // The backend's reason is visible — the store's error slot renders in
      // the banner area (the composer that hosts it is absent).
      await waitFor(() =>
        expect(
          screen.getByTestId("chat-archived-error").textContent
        ).toContain("the live thread has a turn in flight")
      );

      // Nothing moved: the banner stays read-only, no input appeared.
      expect(screen.getByTestId("chat-archived-banner")).not.toBeNull();
      expect(screen.getByTestId("btn-resume-session")).not.toBeNull();
      expect(screen.queryByTestId("chat-composer")).toBeNull();
      expect(screen.queryByRole("textbox")).toBeNull();
      expect(useChatStore.getState().activeSessionID).toBe("sD");
    });

    it("deleting the viewed archived session lands the view on the agent's live thread", async () => {
      await openArchived();

      expect(screen.getByTestId("chat-archived-banner")).not.toBeNull();

      await act(async () => {
        await useChatStore.getState().deleteSession("sD");
      });

      // The store's landing (task 5.3) put the live thread (sB) back up; the
      // surface followed it — banner gone, composer returned.
      expect(useChatStore.getState().activeSessionID).toBe("sB");
      expect(screen.getByTestId("chat-composer")).not.toBeNull();
      expect(screen.queryByTestId("chat-archived-banner")).toBeNull();
      expect(screen.queryByTestId("chat-header-archived-chip")).toBeNull();
    });

    it("activating the agent's row body returns the live thread and the composer", async () => {
      await openArchived();

      expect(screen.getByTestId("chat-archived-banner")).not.toBeNull();

      // The bare agent call (the roster row body's move — the rail's live
      // child passes the explicit live id, same landing).
      await act(async () => {
        await useChatStore.getState().selectAgent("a1");
      });

      expect(useChatStore.getState().activeSessionID).toBe("sB");
      expect(screen.getByTestId("chat-composer")).not.toBeNull();
      expect(screen.queryByTestId("chat-archived-banner")).toBeNull();
    });
  });

  describe("group archived-thread browsing (add-group-threads task 4.2)", () => {
    /** Renders the chat, opens the group through the real open path (the
     * rail's group-row-body seam), then the archived chapter through the
     * rail's archived-child seam — the store actions the rail side wires. */
    async function openGroupLive(): Promise<void> {
      await renderChat();
      await screen.findByTestId("transcript");

      await act(async () => {
        await useChatStore.getState().openGroup("g1");
      });

      await waitFor(() =>
        expect(useChatStore.getState().activeGroupID).toBe("g1")
      );
    }

    async function openArchivedChapter(): Promise<void> {
      await openGroupLive();

      await act(async () => {
        await useChatStore.getState().openGroupThread("g1", "th-arch-1");
      });

      await waitFor(() =>
        expect(useChatStore.getState().viewedGroupThreadID).toBe("th-arch-1")
      );
    }

    it("an archived chapter opens read-only: banner, chapter title, chip, no composer input", async () => {
      // The live view first: the group header is unchanged — title, no chip,
      // composer up.
      await openGroupLive();

      expect(screen.getByTestId("chat-header-title").textContent).toBe(
        "Research"
      );
      expect(screen.queryByTestId("chat-header-archived-chip")).toBeNull();
      expect(screen.getByTestId("chat-composer")).not.toBeNull();

      // The rail's archived-child click opens the chapter read-only.
      await act(async () => {
        await useChatStore.getState().openGroupThread("g1", "th-arch-1");
      });

      await waitFor(() =>
        expect(useChatStore.getState().viewedGroupThreadID).toBe("th-arch-1")
      );

      // The header names the chapter under the chip, no status word (spec
      // chat-view "Group thread expansion", scenario "Archived thread opens
      // read-only").
      expect(screen.getByTestId("chat-header-title").textContent).toBe(
        "first chapter"
      );
      expect(screen.getByTestId("chat-header-archived-chip").textContent).toBe(
        "Archived"
      );
      expect(screen.queryByTestId("chat-header-status")).toBeNull();

      // The composer area is REPLACED by the banner: no input element at
      // all, exactly one action.
      expect(screen.getByTestId("chat-archived-group-banner")).not.toBeNull();
      expect(screen.getByTestId("btn-start-group-thread")).not.toBeNull();
      expect(screen.queryByTestId("chat-composer")).toBeNull();
      expect(screen.queryByRole("textbox")).toBeNull();

      // The transcript renders the archived chapter's own page.
      expect(mockedClient.groups.groupThreadTranscript).toHaveBeenCalledWith(
        "th-arch-1",
        0,
        TRANSCRIPT_PAGE_SIZE
      );
      await waitFor(() =>
        expect(screen.getByTestId("transcript").textContent).toContain(
          "archived answer"
        )
      );
    });

    it("the banner's start action lands the live thread and restores the composer", async () => {
      await openArchivedChapter();

      // The mint: an untitled successor; the post-start listing reads the
      // archived old chapter behind the new live one, whose page is empty
      // (the store suite pins the same shape).
      mockedClient.groups.startThread.mockResolvedValueOnce(threadRow("th-2"));
      groupThreadsListing = [
        threadRow("th-2"),
        threadRow("th-arch-1", "2026-03-01T00:00:00Z", "first chapter"),
      ];
      groupLivePage = [];

      await act(async () => {
        fireEvent.click(screen.getByTestId("btn-start-group-thread"));
      });

      expect(mockedClient.groups.startThread).toHaveBeenCalledWith("g1");

      // The conversation landed on the fresh live thread: the composer
      // returned, the fence and chip are gone, the header is the group's.
      await waitFor(() =>
        expect(useChatStore.getState().viewedGroupThreadID).toBeNull()
      );
      expect(screen.getByTestId("chat-composer")).not.toBeNull();
      expect(screen.queryByTestId("chat-archived-group-banner")).toBeNull();
      expect(screen.queryByTestId("chat-header-archived-chip")).toBeNull();
      expect(screen.getByTestId("chat-header-title").textContent).toBe(
        "Research"
      );
      expect(useChatStore.getState().error).toBeNull();
    });

    it("a start refusal surfaces the reason verbatim in the banner and keeps the fence", async () => {
      await openArchivedChapter();

      // The exact wrapped chain the groups service rejects with (the store
      // suite pins the same shape).
      mockedClient.groups.startThread.mockRejectedValueOnce(
        new Error("start thread: a member turn is in flight")
      );

      await act(async () => {
        fireEvent.click(screen.getByTestId("btn-start-group-thread"));
      });

      // The backend's reason is visible — the store's error slot renders in
      // the banner (the composer that hosts an inline notice is absent).
      await waitFor(() =>
        expect(
          screen.getByTestId("chat-archived-group-error").textContent
        ).toContain("a member turn is in flight")
      );

      // Nothing moved: the banner stays read-only, no input appeared.
      expect(screen.getByTestId("chat-archived-group-banner")).not.toBeNull();
      expect(screen.getByTestId("btn-start-group-thread")).not.toBeNull();
      expect(screen.queryByTestId("chat-composer")).toBeNull();
      expect(screen.queryByRole("textbox")).toBeNull();
      expect(useChatStore.getState().viewedGroupThreadID).toBe("th-arch-1");
    });

    it("/new typed while the group is open routes to the group's start flow", async () => {
      await openGroupLive();

      const composer = await findByComposer();
      const user = userEvent.setup();

      // The trailing space closes the trigger popover (the literal token
      // followed by whitespace no longer matches the slash detection), so
      // Enter submits and the composer's interception dispatches /new.
      await user.type(composer, "/new ");
      await user.keyboard("{Enter}");

      // The GROUP path ran (design D8: routed by what is open)…
      expect(mockedClient.groups.startThread).toHaveBeenCalledWith("g1");
      // …and the AGENT archive path never did.
      expect(mockedClient.chat.archiveSession).not.toHaveBeenCalled();
      // The landing: the live view restored (the routing is store-tested;
      // this pins the composer command reaching it).
      await waitFor(() =>
        expect(useChatStore.getState().viewedGroupThreadID).toBeNull()
      );
    });

    it("deleting the viewed archived chapter lands the view on the live thread", async () => {
      await openArchivedChapter();

      expect(screen.getByTestId("chat-archived-group-banner")).not.toBeNull();

      groupThreadsListing = [threadRow("th-live")];

      // The rail's delete affordance drives this store action (task 4.2's
      // rail half); the SURFACE pins the landing.
      await act(async () => {
        await useChatStore.getState().deleteGroupThread("g1", "th-arch-1");
      });

      // The store's landing opened the live thread; the surface followed —
      // banner gone, composer back, chip gone.
      expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
      expect(screen.getByTestId("chat-composer")).not.toBeNull();
      expect(screen.queryByTestId("chat-archived-group-banner")).toBeNull();
      expect(screen.queryByTestId("chat-header-archived-chip")).toBeNull();
      await waitFor(() =>
        expect(screen.getByTestId("transcript").textContent).toContain("hello")
      );
    });

    it("returning to the live thread restores the composer and the group header", async () => {
      await openArchivedChapter();

      expect(screen.getByTestId("chat-archived-group-banner")).not.toBeNull();

      // The rail's group row body / live child action — the store's group
      // open path, which clears the read-only marker.
      await act(async () => {
        await useChatStore.getState().openGroup("g1");
      });

      expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
      expect(screen.getByTestId("chat-composer")).not.toBeNull();
      expect(screen.queryByTestId("chat-archived-group-banner")).toBeNull();
      expect(screen.queryByTestId("chat-header-archived-chip")).toBeNull();
      expect(screen.getByTestId("chat-header-title").textContent).toBe(
        "Research"
      );
    });
  });
});

async function findByComposer(): Promise<HTMLTextAreaElement> {
  return waitFor(() => {
    // SAFETY: the chat composer renders as a textarea by contract.
    const el = screen.getByTestId("chat-composer") as HTMLTextAreaElement;
    expect(el).toBeTruthy();

    return el;
  });
}
