/**
 * Chat store tests (tasks 2.1, 3.3): the session-override surface —
 * hydration from the session row, persist-on-pick through
 * SetSessionOverrides (with the D2 effort-compat drop and the D9 sticky
 * default), seed-on-mint for the send path's session-less mint — and the
 * cancellation terminal: a turn_cancelled event finalizes streaming entries
 * keeping their partial text, returns the store to idle, and drains the
 * queue. The /new archive flow (adopt-single-thread-per-agent D4/D5) and the
 * live-thread selection semantics (D3) have their own suites below, as do
 * the refine-roster-session-history seams: the archived-open read path
 * (design D4/D8), the resume-by-swap action (design D6), and the delete
 * landing on the live thread (design D7).
 */
import { act, createElement } from "react";
import { mockedSurface } from "./mockedSurface";
import { screen, waitFor } from "@testing-library/dom";
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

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
  Skill,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type {
  GroupEvent,
  ModelCapability,
  WorkspaceSkill,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { TurnsChangedEvent } from "../../../lib/events";
import type { Client } from "../../../lib/client";
import {
  activeTurnPhase,
  connectRunningSessions,
  STREAM_BEACON_INTERVAL_MS,
  STREAM_STALENESS_MS,
  TRANSCRIPT_PAGE_SIZE,
  turnPhaseOf,
  useChatStore,
} from "../store";
import { applyEvent } from "../entries";
import { SessionRail } from "../components/SessionRail";
import { renderUI } from "./test-utils";
import { usePanelStore } from "../../panel/store";
import type { PanelTab, PanelTabInput } from "../../panel/types";
import type { Entry, PickerSkill } from "../types";

const agents: Agent[] = [
  {
    ID: "a1",
    Name: "Scout",
    ProviderID: "prov",
    Model: "gpt-agent-default",
    Effort: "medium",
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
    Name: "Runner",
    ProviderID: "prov",
    Model: "claude-default",
    Effort: "",
    Slug: "runner",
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
];

const capabilities: ModelCapability[] = [
  {
    ID: "m-plain",
    ContextWindow: 8000,
    Efforts: [],
    ImageInput: false,
    PDFInput: false,
    VideoInput: false,
    PDFParts: true,
    VideoParts: true,
  },
  {
    ID: "m-reasoning",
    ContextWindow: 200000,
    Efforts: ["low", "high"],
    ImageInput: true,
    PDFInput: false,
    VideoInput: false,
    PDFParts: true,
    VideoParts: true,
  },
];

function row(id: string, model: string = "", effort: string = ""): Session {
  return {
    ID: id,
    AgentID: "a1",
    Title: "",
    Model: model,
    Effort: effort,
    CreatedAt: "2026-01-01T00:00:00Z",
    LastActivityAt: "2026-01-01T00:00:00Z",
    ArchivedAt: "0001-01-01T00:00:00Z",
    Preview: "",
  };
}

let sessions: Session[];

let liveHandler: ((e: SessionEvent) => void) | null = null;

const liveHandlers = new Map<string, (e: SessionEvent) => void>();

/** The turns:changed handler the client mock captured from the store's
 * connectRunningSessions wiring (add-grouped-session-rail D2). */
let turnsHandler: ((event: TurnsChangedEvent) => void) | null = null;

let turnSeq = 0;

/** The workspace skills tier the mocked `listWorkspaceSkills` serves (the
 * skill picker's per-agent merge; the suites only select the first agent). */
let workspaceSkills: WorkspaceSkill[] = [];

/** The group fixture the group-thread suites drive (add-group-threads):
 * the one open group of the suite. */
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

/** The thread listing the mocked `threads` serves: the live chapter first
 * (design D1 — most recent first pins it at the front), an archived chapter
 * behind it. Suites re-point it per scenario. */
let groupThreadsListing: AgentGroupThread[];

/** The page the mocked groups `transcriptPage` serves (the LIVE thread's
 * window). */
let groupLivePage: AgentGroupMessage[];

/** The page the mocked `groupThreadTranscript` serves (the ARCHIVED
 * chapter's window). */
let groupArchivedPage: AgentGroupMessage[];

/** The per-group live handlers the client mock captured — the archived-view
 * stand-down test fires them (add-group-threads tasks 3.1). */
const groupHandlers = new Map<string, (event: GroupEvent) => void>();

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

/** A group transcript row (the shared projection's input: Kind/AuthorKind
 * shape the mapped entry, ThreadID names its chapter). */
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

type MockFn = ReturnType<typeof vi.fn>;

/** The mocked client shape: the Client surface with vi.fn mock members. */
type MockedClient = Client & {
  agents: { list: MockFn; listWorkspaceSkills: MockFn };
  chat: {
    sessions: MockFn;
    allSessions: MockFn;
    runningSessions: MockFn;
    parkedSessions: MockFn;
    createSession: MockFn;
    startSession: MockFn;
    resumeSession: MockFn;
    send: MockFn;
    subscribe: MockFn;
    unsubscribe: MockFn;
    resync: MockFn;
    turnState: MockFn;
    transcript: MockFn;
    transcriptPage: MockFn;
    contextUsage: MockFn;
    setSessionOverrides: MockFn;
    cancel: MockFn;
    deleteSession: MockFn;
  };
  settings: {
    providers: MockFn;
    skills: MockFn;
    providerModels: MockFn;
  };
  groups: {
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
    onTurnsChanged: MockFn;
  };
};

function makeClient(): MockedClient {
  const c = {
    agents: {
      list: vi.fn(async () => agents),
      // The skill picker's per-agent merge reads the workspace tier through
      // this member; suites point workspaceSkills at it.
      listWorkspaceSkills: vi.fn(
        async (_agentID: string): Promise<WorkspaceSkill[]> => workspaceSkills
      ),
    },
    chat: {
      sessions: vi.fn(async (agentID: string) =>
        agentID === "a1" ? sessions : []
      ),
      allSessions: vi.fn(async (): Promise<Session[]> => sessions),
      runningSessions: vi.fn(async (): Promise<string[]> => []),
      parkedSessions: vi.fn(async (): Promise<string[]> => []),
      createSession: vi.fn(),
      startSession: vi.fn(),
      // The resume-by-swap seam (refine-roster-session-history design D6):
      // suites point it at the swap's resolved session or its refusal.
      resumeSession: vi.fn(),
      send: vi.fn(async () => {
        turnSeq += 1;

        return `turn-${turnSeq}`;
      }),
      subscribe: vi.fn(
        async (id: string, handler: (e: SessionEvent) => void) => {
          liveHandler = handler;
          liveHandlers.set(id, handler);

          return (): void => {
            if (liveHandler === handler) liveHandler = null;
            liveHandlers.delete(id);
          };
        }
      ),
      unsubscribe: vi.fn(async () => undefined),
      resync: vi.fn(async () => undefined),
      turnState: vi.fn(async () => ({ busy: false, turn_id: "" })),
      transcript: vi.fn(async () => []),
      transcriptPage: vi.fn(
        async (
          _sessionID: string,
          _beforeSeq: number,
          _limit: number
        ): Promise<SessionEvent[]> => []
      ),
      contextUsage: vi.fn(async () => ({ used: 0, limit: 200000 })),
      setSessionOverrides: vi.fn(async () => undefined),
      cancel: vi.fn(async () => undefined),
      deleteSession: vi.fn(async () => undefined),
    },
    settings: {
      providers: vi.fn(async () => []),
      skills: vi.fn(async (): Promise<Skill[]> => []),
      providerModels: vi.fn(async () => capabilities),
    },
    // The group-thread suites' surface (add-group-threads tasks 3.1/3.2):
    // the reads serve the fixture pages/listings above, the writes are
    // vi.fn()s the scenarios point at resolutions or refusals.
    groups: {
      get: vi.fn(async (id: string): Promise<AgentGroup> => ({
        ...groupFixture,
        ID: id,
      })),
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
        (groupID: string, handler: (event: GroupEvent) => void) => {
          groupHandlers.set(groupID, handler);

          return (): void => {
            groupHandlers.delete(groupID);
          };
        }
      ),
    },
    // The store's connectRunningSessions wiring subscribes to turns:changed
    // (add-grouped-session-rail D2); the mock captures the handler so tests
    // can fire it.
    events: {
      onTurnsChanged: vi.fn((handler: (event: TurnsChangedEvent) => void) => {
        turnsHandler = handler;

        return (): void => {
          if (turnsHandler === handler) turnsHandler = null;
        };
      }),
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

function emit(...events: SessionEvent[]): Promise<void> {
  for (const e of events) liveHandler?.(e);

  return Promise.resolve();
}

function resetStore(): void {
  useChatStore.setState({
    agents,
    providers: [],
    skills: [],
    activeAgentID: "a1",
    sessions,
    activeSessionID: null,
    // The group surface resets with everything else: no group open, no
    // cached listings, the live view (add-group-threads tasks 3.1).
    activeGroupID: null,
    groupMembers: [],
    groupMessages: [],
    groupTasks: [],
    busyGroups: new Set<string>(),
    groupRecipient: null,
    groupThreads: {},
    viewedGroupThreadID: null,
    models: [],
    modelOverride: "",
    effortOverride: "",
    entries: [],
    usage: null,
    loadingSession: false,
    error: null,
    busy: false,
    dispatching: false,
    activeTurnID: null,
    finishedTurnIDs: new Set<string>(),
    queue: [],
    runningSessions: new Set<string>(),
    parkedSessions: new Set<string>(),
    lastTurnOutcome: null,
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  window.localStorage.clear();
  sessions = [row("s1", "m-reasoning", "high"), row("s2")];
  liveHandler = null;
  liveHandlers.clear();
  turnsHandler = null;
  turnSeq = 0;
  workspaceSkills = [];
  // The group-thread fixtures (add-group-threads): the listing reads live
  // first, the archived chapter behind it; the pages carry one authored row
  // each. Suites re-point them per scenario.
  groupHandlers.clear();
  groupThreadsListing = [
    threadRow("th-live"),
    threadRow("th-arch-1", "2026-03-01T00:00:00Z", "first question"),
  ];
  groupLivePage = [groupMessageRow({})];
  groupArchivedPage = [
    groupMessageRow({ MessageID: "am1", Seq: 5, ThreadID: "th-arch-1" }),
    groupMessageRow({
      MessageID: "am2",
      Seq: 6,
      ThreadID: "th-arch-1",
      Kind: "message",
      AuthorKind: "agent",
      AuthorAgentID: "a1",
      Payload: JSON.stringify({ text: "an archived reply" }),
    }),
  ];
  resetStore();
  // The panel kit's store outlives a test like the chat store does (its tab
  // reducers are exercised below); reset the state they render from.
  usePanelStore.setState({
    tabs: [],
    activeID: null,
    collapsed: false,
    scopeKey: null,
  });
});

describe("chat store overrides (task 2.1)", () => {
  it("hydrates the model/effort overrides from the session row on select", async () => {
    await useChatStore.getState().selectSession("s1");
    expect(useChatStore.getState().modelOverride).toBe("m-reasoning");
    expect(useChatStore.getState().effortOverride).toBe("high");

    // An inherit row hydrates as empty on both.
    await useChatStore.getState().selectSession("s2");
    expect(useChatStore.getState().modelOverride).toBe("");
    expect(useChatStore.getState().effortOverride).toBe("");
  });

  it("persists a model pick through SetSessionOverrides and mirrors the row", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().setModelOverride("m-plain");

    expect(mockedClient.chat.setSessionOverrides).toHaveBeenCalledWith(
      "s1",
      "m-plain",
      ""
    );
    expect(useChatStore.getState().modelOverride).toBe("m-plain");
    expect(
      useChatStore.getState().sessions.find((s: Session) => s.ID === "s1")
        ?.Model
    ).toBe("m-plain");
  });

  it("drops an effort override the picked model cannot express (design D2)", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().setModelOverride("m-plain");

    // m-plain has no effort set; the inherited "high" from the old model
    // cannot survive the switch.
    expect(mockedClient.chat.setSessionOverrides).toHaveBeenCalledWith(
      "s1",
      "m-plain",
      ""
    );
    expect(useChatStore.getState().effortOverride).toBe("");
  });

  it("persists an effort pick alongside the current model override", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().setEffortOverride("low");

    expect(mockedClient.chat.setSessionOverrides).toHaveBeenCalledWith(
      "s1",
      "m-reasoning",
      "low"
    );
    expect(useChatStore.getState().effortOverride).toBe("low");
    expect(
      useChatStore.getState().sessions.find((s: Session) => s.ID === "s1")
        ?.Effort
    ).toBe("low");
  });

  it("records the sticky per-agent default on pick and clears it on inherit", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().setModelOverride("m-reasoning");
    await useChatStore.getState().setEffortOverride("low");

    expect(window.localStorage.getItem("buddies.chatDefaultModel.a1")).toBe(
      "m-reasoning"
    );
    expect(window.localStorage.getItem("buddies.chatDefaultEffort.a1")).toBe(
      "low"
    );

    await useChatStore.getState().setModelOverride("");
    expect(window.localStorage.getItem("buddies.chatDefaultModel.a1")).toBe("");
  });

  it("a failed persist leaves the override state untouched and surfaces the error", async () => {
    mockedClient.chat.setSessionOverrides.mockRejectedValueOnce(
      new Error("store busy")
    );
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().setModelOverride("m-plain");

    expect(useChatStore.getState().error).toContain("store busy");
    expect(useChatStore.getState().modelOverride).toBe("m-reasoning");
  });

  it("a pick with no open session only records the sticky default", async () => {
    useChatStore.setState({ activeSessionID: null, sessions: [] });
    await useChatStore.getState().setModelOverride("m-reasoning");

    expect(mockedClient.chat.setSessionOverrides).not.toHaveBeenCalled();
    expect(useChatStore.getState().modelOverride).toBe("m-reasoning");
    expect(window.localStorage.getItem("buddies.chatDefaultModel.a1")).toBe(
      "m-reasoning"
    );
  });

  it("the first send on a session-less agent mints through createSession and proceeds", async () => {
    // The send path is the session-less state's ONLY minter (adopt-single-
    // thread-per-agent design D3): selection never creates, and /new
    // archives instead of minting.
    mockedClient.chat.createSession.mockResolvedValue(row("s-new"));
    // The opened row comes back through selectAgent's all-agents refetch.
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      row("s-new"),
      ...sessions,
    ]);

    await useChatStore.getState().send("hello");

    expect(mockedClient.chat.createSession).toHaveBeenCalledWith("a1");
    // The minted thread opened, and the message went to it.
    expect(useChatStore.getState().activeSessionID).toBe("s-new");
    expect(mockedClient.chat.send).toHaveBeenCalledWith("s-new", "hello");
    expect(useChatStore.getState().activeTurnID).toBe("turn-1");
  });

  it("a mint that resolves the existing live thread joins it (race-safe mint-on-miss)", async () => {
    // A telegram message or a scheduled fire minted the agent's thread
    // first: createSession returns THAT thread and the desktop joins its
    // conversation instead of minting a sibling.
    mockedClient.chat.createSession.mockResolvedValue(row("s1"));

    await useChatStore.getState().send("hello");

    expect(mockedClient.chat.createSession).toHaveBeenCalledWith("a1");
    expect(useChatStore.getState().activeSessionID).toBe("s1");
    expect(mockedClient.chat.send).toHaveBeenCalledWith("s1", "hello");
  });

  it("the minted session seeds from the sticky per-agent default (design D9)", async () => {
    window.localStorage.setItem("buddies.chatDefaultModel.a1", "m-reasoning");
    window.localStorage.setItem("buddies.chatDefaultEffort.a1", "low");
    mockedClient.chat.createSession.mockResolvedValue(row("s-new"));
    // The opened row comes back through selectAgent's all-agents refetch;
    // the backend row carries the overrides that were just persisted onto
    // it. The send's running-set flip fires the freshness refetch too
    // (chat-session-previews design D3), so the same listing serves twice.
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      { ...row("s-new"), Model: "m-reasoning", Effort: "low" },
      ...sessions,
    ]);
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      { ...row("s-new"), Model: "m-reasoning", Effort: "low" },
      ...sessions,
    ]);

    await useChatStore.getState().send("hello");

    expect(mockedClient.chat.setSessionOverrides).toHaveBeenCalledWith(
      "s-new",
      "m-reasoning",
      "low"
    );

    const created = useChatStore
      .getState()
      .sessions.find((s: Session) => s.ID === "s-new");

    expect(created?.Model).toBe("m-reasoning");
    expect(created?.Effort).toBe("low");
    // The seeded session opens with its overrides hydrated.
    expect(useChatStore.getState().modelOverride).toBe("m-reasoning");
    expect(useChatStore.getState().effortOverride).toBe("low");
  });

  it("mints an unseeded session when no sticky default exists", async () => {
    mockedClient.chat.createSession.mockResolvedValue(row("s-new"));
    // One listing for the mint path's refetch, one for the running-set
    // flip's freshness refetch (chat-session-previews design D3).
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      row("s-new"),
      ...sessions,
    ]);
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      row("s-new"),
      ...sessions,
    ]);

    await useChatStore.getState().send("hello");

    expect(mockedClient.chat.setSessionOverrides).not.toHaveBeenCalled();
    expect(
      useChatStore.getState().sessions.find((s: Session) => s.ID === "s-new")
        ?.Model
    ).toBe("");
  });

  it("a failed mint records the store error and drops the send", async () => {
    mockedClient.chat.createSession.mockRejectedValueOnce(
      new Error("agent gone")
    );

    await useChatStore.getState().send("hello");

    expect(useChatStore.getState().error).toContain("agent gone");
    expect(useChatStore.getState().activeSessionID).toBeNull();
    expect(mockedClient.chat.send).not.toHaveBeenCalled();
  });

  it("selectAgent with no sessions resets the windowing marker too", async () => {
    // The no-sessions fallback lands on the same session-less transcript as
    // the rail's +; both paths must clear the windowing state.
    useChatStore.setState({ oldestSeq: 41, loadingEarlier: false });
    mockedClient.chat.allSessions.mockResolvedValueOnce([]);

    await useChatStore.getState().selectAgent("a1");

    expect(useChatStore.getState().activeSessionID).toBeNull();
    expect(useChatStore.getState().oldestSeq).toBeNull();
    expect(useChatStore.getState().loadingEarlier).toBe(false);
  });

  it("selectAgent populates the all-agents list (add-grouped-session-rail design D1)", async () => {
    const a2row = {
      ...row("s-a2"),
      AgentID: "a2",
      LastActivityAt: "2026-02-01T00:00:00Z",
    };

    mockedClient.chat.allSessions.mockResolvedValueOnce([row("s1"), a2row]);

    await useChatStore.getState().selectAgent("a1");

    expect(mockedClient.chat.allSessions).toHaveBeenCalled();
    // Rows from two agents, most recent activity first...
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["s-a2", "s1"]);
    // ...and the opened session belongs to the selected agent, not to the
    // globally newest row.
    expect(useChatStore.getState().activeSessionID).toBe("s1");
  });

  it("loads the active agent's provider model capabilities on selectAgent", async () => {
    await useChatStore.getState().selectAgent("a1");

    expect(mockedClient.settings.providerModels).toHaveBeenCalledWith("prov");
    await waitFor(() =>
      expect(useChatStore.getState().models).toEqual(capabilities)
    );
  });

  it("merges the agent's workspace skills into the picker list on selectAgent", async () => {
    mockedClient.settings.skills.mockResolvedValueOnce([
      {
        Name: "search",
        Description: "Web search",
        Version: "",
        Source: "",
        Enabled: true,
        CreatedAt: "",
        UpdatedAt: "",
      },
      {
        Name: "secret",
        Description: "",
        Version: "",
        Source: "",
        Enabled: false,
        CreatedAt: "",
        UpdatedAt: "",
      },
    ]);
    await useChatStore.getState().init();

    // The registry tier alone until an agent is selected (the boot-time
    // auto-selection is skipped: the store already holds an active agent).
    expect(
      useChatStore.getState().skills.map((s: PickerSkill) => s.Name)
    ).toEqual(["search"]);

    workspaceSkills = [{ Name: "akta-pendirian-pt", Description: "Generated" }];

    await useChatStore.getState().selectAgent("a1");

    await waitFor(() =>
      expect(useChatStore.getState().skills).toEqual([
        { Name: "search", Description: "Web search", Tier: "global" },
        { Name: "akta-pendirian-pt", Description: "Generated", Tier: "agent" },
      ])
    );
  });

  it("the workspace tier is always available and shadows a same-named global row", async () => {
    mockedClient.settings.skills.mockResolvedValueOnce([
      {
        Name: "mine",
        Description: "Global copy",
        Version: "",
        Source: "",
        Enabled: true,
        CreatedAt: "",
        UpdatedAt: "",
      },
    ]);
    await useChatStore.getState().init();

    // The agent curates a global allowlist that excludes "mine": the global
    // row is gated away…
    useChatStore.setState({
      agents: [{ ...agents[0], Skills: ["other"] }, agents[1]],
    });
    await useChatStore.getState().selectAgent("a1");
    await waitFor(() => expect(useChatStore.getState().skills).toEqual([]));

    // …but the agent's own workspace copy of that name is always available
    // to it, and serves in the global row's place.
    workspaceSkills = [{ Name: "mine", Description: "Personal copy" }];
    await useChatStore.getState().selectAgent("a1");

    await waitFor(() =>
      expect(useChatStore.getState().skills).toEqual([
        { Name: "mine", Description: "Personal copy", Tier: "agent" },
      ])
    );
  });
});

describe("live-thread selection (adopt-single-thread-per-agent design D3)", () => {
  it("agent switch to an agent with a live thread loads that transcript", async () => {
    // The listing is LIVE-ONLY: one row for a2 means exactly one live
    // thread, and selecting the agent opens it.
    const a2row = {
      ...row("s-a2"),
      AgentID: "a2",
      LastActivityAt: "2026-02-01T00:00:00Z",
    };

    mockedClient.chat.allSessions.mockResolvedValueOnce([row("s1"), a2row]);

    await useChatStore.getState().selectAgent("a2");

    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s-a2",
      expect.any(Function)
    );
    expect(useChatStore.getState().activeAgentID).toBe("a2");
    expect(useChatStore.getState().activeSessionID).toBe("s-a2");
  });

  it("agent switch to a session-less agent shows the empty state and never mints", async () => {
    // Zero live rows for a2 (a brand-new or post-archive agent): the empty
    // state is legitimate — and creation stays the send path's job.
    mockedClient.chat.allSessions.mockResolvedValueOnce([row("s1"), row("s2")]);

    await useChatStore.getState().selectAgent("a2");

    expect(useChatStore.getState().activeSessionID).toBeNull();
    expect(useChatStore.getState().entries).toEqual([]);
    expect(useChatStore.getState().loadingSession).toBe(false);
    expect(mockedClient.chat.createSession).not.toHaveBeenCalled();
  });

  it("a stale nav target naming a hidden session resolves the live thread", async () => {
    // A chat target carrying a session id the listing does not hold (a
    // deleted row) falls through to the agent's live thread instead of
    // opening a hidden session or the empty state. An ARCHIVED id the
    // listing holds resolves that exact row instead (the next suite).
    await useChatStore.getState().selectAgent("a1", "s-archived");

    expect(useChatStore.getState().activeSessionID).toBe("s1");
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s1",
      expect.any(Function)
    );
  });
});

describe("archived-open selection (refine-roster-session-history design D4/D8, task 3.2)", () => {
  it("an explicit archived session id opens that exact row through the same seam", async () => {
    // The listing holds EVERY session — the live thread AND the archived
    // rows (design D8: AllSessions never dropped them; v25's backfill
    // archived all but each agent's newest). The archived row here carries
    // the NEWER activity stamp, so a fall-through to the live resolution
    // would open s1 — resolving s-arch proves the explicit id wins.
    sessions = [
      {
        ...row("s-arch"),
        LastActivityAt: "2026-03-01T00:00:00Z",
        ArchivedAt: "2026-03-01T00:00:00Z",
      },
      row("s1"),
    ];
    resetStore();

    await useChatStore.getState().selectAgent("a1", "s-arch");

    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("s-arch");
    // The same open seam as a live row: subscribe, newest transcript page.
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s-arch",
      expect.any(Function)
    );
    expect(mockedClient.chat.transcriptPage).toHaveBeenCalledWith(
      "s-arch",
      0,
      TRANSCRIPT_PAGE_SIZE
    );
    expect(useChatStore.getState().loadingSession).toBe(false);
  });

  it("the roster's preview join matches the live row only — an archived snippet never renders", async () => {
    // Both rows carry snippets and the archived one ranks newer, so a join
    // that took the newest row (or ignored ArchivedAt) would leak the
    // archived snippet onto the quiet roster row. Only the live row's may.
    sessions = [
      {
        ...row("s-arch"),
        LastActivityAt: "2026-03-01T00:00:00Z",
        ArchivedAt: "2026-03-01T00:00:00Z",
        Preview: "archived snippet must never render",
      },
      { ...row("s1"), Preview: "live snippet" },
    ];
    resetStore();

    // createElement, not JSX: this suite's file is .ts (the same factory
    // the turn-phase suite below uses).
    await renderUI(createElement(SessionRail));

    const a1row = screen.getByTestId("agent-row-a1");
    expect(a1row.textContent).toContain("live snippet");
    expect(a1row.textContent).not.toContain("archived snippet");
  });
});

describe("the /new mint flow (refine-roster-session-history section 7)", () => {
  /** A fresh minted row the startSession mock resolves. */
  function mintRow(id: string, agentID: string): Session {
    return {
      ...row(id),
      AgentID: agentID,
      Title: "",
      LastActivityAt: "2026-03-05T00:00:00Z",
    };
  }

  it("mints a fresh live thread and lands the conversation on it", async () => {
    await useChatStore.getState().selectSession("s1");
    // A stale windowing marker from the session just left must not survive
    // the landing (the fresh-chat reset conventions).
    useChatStore.setState({ oldestSeq: 41, loadingEarlier: false });
    const fresh = mintRow("fresh-1", "a1");
    mockedClient.chat.startSession.mockResolvedValueOnce(fresh);
    // The landing's refetch: the mint joins the listing — the old thread
    // stays live beside it (the multi-live grammar).
    mockedClient.chat.allSessions.mockResolvedValueOnce([fresh, row("s1")]);

    await useChatStore.getState().newChat();

    expect(mockedClient.chat.startSession).toHaveBeenCalledWith("a1");
    // The landing names the minted row explicitly — the conversation moved.
    expect(useChatStore.getState().activeSessionID).toBe("fresh-1");
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().entries).toEqual([]);
    // The windowing state restarts with the fresh thread (task 6.1).
    expect(useChatStore.getState().oldestSeq).toBeNull();
    expect(useChatStore.getState().loadingEarlier).toBe(false);
    // The composer is immediately sendable: nothing in flight, nothing
    // queued, and the listing holds BOTH threads — nothing was archived.
    expect(useChatStore.getState().busy).toBe(false);
    expect(useChatStore.getState().queue).toEqual([]);
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["fresh-1", "s1"]);
    // A mint needs no announcement.
    expect(useChatStore.getState().error).toBeNull();
  });

  it("/new while a turn streams still mints — nothing is refused", async () => {
    await useChatStore.getState().selectSession("s1");
    const fresh = mintRow("fresh-2", "a1");
    mockedClient.chat.startSession.mockResolvedValueOnce(fresh);
    mockedClient.chat.allSessions.mockResolvedValueOnce([fresh, row("s1")]);
    // A turn in flight (the app-wide running set): the old grammar refused
    // here — the mint grammar mints anyway, the stream untouched.
    useChatStore.setState({ runningSessions: new Set(["s1"]) });

    await useChatStore.getState().newChat();

    expect(mockedClient.chat.startSession).toHaveBeenCalledWith("a1");
    expect(useChatStore.getState().activeSessionID).toBe("fresh-2");
    expect(useChatStore.getState().error).toBeNull();
    expect(
      useChatStore.getState().sessions.filter(
        (s: Session): boolean => s.ArchivedAt === "0001-01-01T00:00:00Z"
      ).length
    ).toBe(2); // both threads stay live mid-stream
  });

  it("an unexpected failure surfaces raw and mutates nothing", async () => {
    await useChatStore.getState().selectSession("s1");
    mockedClient.chat.startSession.mockRejectedValueOnce(
      new Error("agent missing")
    );

    await useChatStore.getState().newChat();

    expect(useChatStore.getState().error).toBe("agent missing");
    expect(useChatStore.getState().activeSessionID).toBe("s1");
  });

  it("the rail's per-agent + mints that agent's fresh thread and switches to it", async () => {
    const fresh = mintRow("fresh-3", "a2");
    mockedClient.chat.startSession.mockResolvedValueOnce(fresh);
    mockedClient.chat.allSessions.mockResolvedValueOnce([fresh]);

    await useChatStore.getState().newChat("a2");

    expect(mockedClient.chat.startSession).toHaveBeenCalledWith("a2");
    expect(useChatStore.getState().activeAgentID).toBe("a2");
    expect(useChatStore.getState().activeSessionID).toBe("fresh-3");
  });
});

describe("resume (refine-roster-session-history section 7, the unarchive revision)", () => {
  /** Seeds the viewed-archived state the banner's Resume here fires from:
   * the archived row is open, the agent's live thread sits behind it. */
  function seedArchivedView(): void {
    sessions = [
      {
        ...row("s-arch"),
        LastActivityAt: "2026-03-01T00:00:00Z",
        ArchivedAt: "2026-03-01T00:00:00Z",
      },
      row("s1"),
    ];
    resetStore();
  }

  it("a successful resume refreshes the listing and lands on the resumed session", async () => {
    seedArchivedView();
    await useChatStore.getState().selectSession("s-arch");
    expect(useChatStore.getState().activeSessionID).toBe("s-arch");

    // The unarchive resolves the resumed session (the result names it), and
    // the refetched listing shows the joined row — s-arch live again while
    // s1 STAYS live (the multi-live grammar: nothing was archived). Two
    // listings serve the flow: refreshSessions' refetch, then the landing
    // selectAgent's own.
    const resumed: Session = {
      ...row("s-arch"),
      LastActivityAt: "2026-03-03T00:00:00Z",
      ArchivedAt: "0001-01-01T00:00:00Z",
    };
    const postResume: Session[] = [
      resumed,
      row("s1"),
    ];
    mockedClient.chat.resumeSession.mockResolvedValueOnce({ live: resumed });
    mockedClient.chat.allSessions.mockResolvedValueOnce(postResume);
    mockedClient.chat.allSessions.mockResolvedValueOnce(postResume);

    await useChatStore.getState().resumeSession("a1", "s-arch");

    expect(mockedClient.chat.resumeSession).toHaveBeenCalledWith(
      "a1",
      "s-arch"
    );
    // The listing refreshed through the EXISTING refetch path — exactly the
    // two fetches (refresh, then landing) — and both rows landed LIVE.
    expect(mockedClient.chat.allSessions).toHaveBeenCalledTimes(2);
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["s-arch", "s1"]);
    expect(
      useChatStore
        .getState()
        .sessions.find((s: Session): boolean => s.ID === "s1")?.ArchivedAt
    ).toBe("0001-01-01T00:00:00Z"); // the previous live thread stays live
    // The conversation landed on the resumed session — now live, so plain
    // explicit selection opens it with the full subscribe/page load.
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("s-arch");
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s-arch",
      expect.any(Function)
    );
    expect(mockedClient.chat.transcriptPage).toHaveBeenCalledWith(
      "s-arch",
      0,
      TRANSCRIPT_PAGE_SIZE
    );
    // A success announces nothing (the landing IS the announcement).
    expect(useChatStore.getState().error).toBeNull();
  });

  it("a refusal surfaces the reason verbatim and mutates nothing", async () => {
    seedArchivedView();
    await useChatStore.getState().selectSession("s-arch");
    mockedClient.chat.resumeSession.mockRejectedValueOnce(
      new Error("resume session for agent a1: the session is already live")
    );
    mockedClient.chat.allSessions.mockClear();

    const before = useChatStore.getState();

    await useChatStore.getState().resumeSession("a1", "s-arch");

    // VERBATIM — the backend's reason, no sentinel surgery.
    expect(useChatStore.getState().error).toBe(
      "resume session for agent a1: the session is already live"
    );
    // NOTHING moved: the archived row stays open read-only exactly as
    // viewed, the listing is untouched.
    const after = useChatStore.getState();

    expect(after.activeSessionID).toBe("s-arch");
    expect(after.activeAgentID).toBe(before.activeAgentID);
    expect(after.sessions).toBe(before.sessions);
    expect(after.entries).toBe(before.entries);
    expect(after.busy).toBe(before.busy);
    expect(mockedClient.chat.allSessions).not.toHaveBeenCalled();
  });

  it("an unexpected failure surfaces raw and mutates nothing", async () => {
    seedArchivedView();
    await useChatStore.getState().selectSession("s-arch");
    mockedClient.chat.resumeSession.mockRejectedValueOnce(
      new Error("store unavailable")
    );
    mockedClient.chat.allSessions.mockClear();

    await useChatStore.getState().resumeSession("a1", "s-arch");

    expect(useChatStore.getState().error).toBe("store unavailable");
    expect(useChatStore.getState().activeSessionID).toBe("s-arch");
    expect(mockedClient.chat.allSessions).not.toHaveBeenCalled();
  });
});

describe("deleting the viewed archived session lands on the live thread (refine-roster-session-history design D7, task 5.3)", () => {
  it("deleting the viewed archived row lands on the agent's live thread, not the newest row", async () => {
    // The remaining archived sibling outranks the live thread on activity
    // (a just-flushed swap leftover can): the old plain-newest landing
    // would open another archived row — the live thread must win.
    sessions = [
      {
        ...row("s-viewed"),
        LastActivityAt: "2026-03-01T00:00:00Z",
        ArchivedAt: "2026-03-01T00:00:00Z",
      },
      {
        ...row("s-swap-leftover"),
        LastActivityAt: "2026-02-01T00:00:00Z",
        ArchivedAt: "2026-02-01T00:00:00Z",
      },
      row("s1"),
      { ...row("s-a2"), AgentID: "a2" },
    ];
    resetStore();
    await useChatStore.getState().selectSession("s-viewed");
    expect(useChatStore.getState().activeSessionID).toBe("s-viewed");

    await useChatStore.getState().deleteSession("s-viewed");

    expect(mockedClient.chat.deleteSession).toHaveBeenCalledWith("s-viewed");
    // The landing is the LIVE thread (the zero ArchivedAt row), not the
    // newer archived sibling — and it stays inside the deleted row's agent.
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(useChatStore.getState().activeSessionID).toBe("s1");
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s1",
      expect.any(Function)
    );
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["s-swap-leftover", "s1", "s-a2"]);
  });
});

describe("chat store cancellation (task 3.3)", () => {
  it("stop calls Cancel for the open session; a failure surfaces", async () => {
    await useChatStore.getState().selectSession("s1");
    useChatStore.getState().stop();
    await waitFor(() =>
      expect(mockedClient.chat.cancel).toHaveBeenCalledWith("s1")
    );

    mockedClient.chat.cancel.mockRejectedValueOnce(new Error("gone"));
    useChatStore.getState().stop();
    await waitFor(() =>
      expect(useChatStore.getState().error).toContain("gone")
    );
  });

  it("a turn_cancelled event keeps the partial text, returns to idle, and drains the queue", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().send("first");
    expect(useChatStore.getState().activeTurnID).toBe("turn-1");

    await emit(
      ev(Kind.KindTextDelta, { text: "Hel", turn_id: "turn-1" }),
      ev(Kind.KindTextDelta, { text: "lo", turn_id: "turn-1" })
    );
    // Second send joins the queue while the turn is in flight.
    await useChatStore.getState().send("second");
    expect(useChatStore.getState().queue).toHaveLength(1);

    await emit(
      ev(Kind.KindTurnCancelled, {
        turn_id: "turn-1",
        id: "evt-cancel",
        text: "Hello (partial)",
      })
    );

    await waitFor(() =>
      expect(mockedClient.chat.send).toHaveBeenCalledTimes(2)
    );
    await waitFor(() =>
      expect(useChatStore.getState().activeTurnID).toBe("turn-2")
    );
    expect(
      mockedClient.chat.send.mock.calls.map((call: unknown[]) => call[1])
    ).toEqual(["first", "second"]);

    const entries = useChatStore.getState().entries;
    const assistant = entries.find((en: Entry) => en.kind === "assistant");

    expect(assistant).toMatchObject({ text: "Hello", streaming: false });
    expect(useChatStore.getState().queue).toHaveLength(0);
  });

  it("stop mid-stream keeps the partial text and returns the control to idle", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().send("first");

    await emit(
      ev(Kind.KindTextDelta, { text: "partial re", turn_id: "turn-1" })
    );
    expect(useChatStore.getState().busy).toBe(true);

    useChatStore.getState().stop();
    await waitFor(() =>
      expect(mockedClient.chat.cancel).toHaveBeenCalledWith("s1")
    );

    await emit(
      ev(Kind.KindTurnCancelled, {
        turn_id: "turn-1",
        id: "evt-cancel",
        text: "partial reply",
      })
    );

    await waitFor(() => expect(useChatStore.getState().busy).toBe(false));
    expect(useChatStore.getState().activeTurnID).toBeNull();

    const assistant = useChatStore
      .getState()
      .entries.find((en: Entry) => en.kind === "assistant");

    expect(assistant).toMatchObject({ text: "partial re", streaming: false });
  });
});

describe("chat store session delete (task 6.5)", () => {
  it("delete removes the session and its transcript, then moves to the next", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().deleteSession("s1");

    expect(mockedClient.chat.deleteSession).toHaveBeenCalledWith("s1");
    expect(useChatStore.getState().sessions.map((s: Session) => s.ID)).toEqual([
      "s2",
    ]);
    // The view lands on the agent's remaining session.
    expect(useChatStore.getState().activeSessionID).toBe("s2");
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);
  });

  it("deleting the active session keeps the follow-up inside the same agent (add-grouped-session-rail design D1)", async () => {
    // The a2 session is globally newer than a1's remaining one — the old
    // plain-newest pick would cross the agent boundary.
    sessions = [
      { ...row("s-active"), LastActivityAt: "2026-03-01T00:00:00Z" },
      {
        ...row("s-a2"),
        AgentID: "a2",
        LastActivityAt: "2026-02-01T00:00:00Z",
      },
      { ...row("s-a1-old"), LastActivityAt: "2026-01-02T00:00:00Z" },
    ];
    resetStore();
    await useChatStore.getState().selectSession("s-active");

    await useChatStore.getState().deleteSession("s-active");

    expect(useChatStore.getState().activeSessionID).toBe("s-a1-old");
    expect(useChatStore.getState().activeAgentID).toBe("a1");
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["s-a2", "s-a1-old"]);
  });

  it("deleting the agent's last session clears the view but keeps the agent", async () => {
    sessions = [
      { ...row("s-only"), LastActivityAt: "2026-01-01T00:00:00Z" },
      {
        ...row("s-a2"),
        AgentID: "a2",
        LastActivityAt: "2026-02-01T00:00:00Z",
      },
    ];
    resetStore();
    await useChatStore.getState().selectSession("s-only");

    await useChatStore.getState().deleteSession("s-only");

    // Nothing left for the agent: the "nothing left" clearing branch keeps
    // activeAgentID (design D1).
    expect(useChatStore.getState().activeSessionID).toBeNull();
    expect(useChatStore.getState().activeAgentID).toBe("a1");
  });

  it("a refused delete (turn in flight) surfaces the reason and keeps the session", async () => {
    await useChatStore.getState().selectSession("s1");
    mockedClient.chat.deleteSession.mockRejectedValueOnce(
      new Error("session has a turn in flight")
    );

    await useChatStore.getState().deleteSession("s1");

    expect(useChatStore.getState().error).toContain("turn in flight");
    // Nothing moved: the row and the open session stay as they were.
    expect(useChatStore.getState().sessions.map((s: Session) => s.ID)).toEqual([
      "s1",
      "s2",
    ]);
    expect(useChatStore.getState().activeSessionID).toBe("s1");
  });
});

describe("chat store per-session running state (task 6.5)", () => {
  it("live turn events flag a background session until a terminal retires it", async () => {
    await useChatStore.getState().selectSession("s1");
    // SAFETY: subscribe's mock captured the handler; s1's survives the
    // switch (subscriptions persist across session switches).
    const s1Handler = liveHandler;
    await useChatStore.getState().selectSession("s2");

    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);

    // A turn starts in the background session (a trigger-started one has no
    // send() behind it — the live events are the only signal).
    s1Handler?.(ev(Kind.KindUserMessage, { turn_id: "t-bg", id: "e-bg1" }));
    s1Handler?.(ev(Kind.KindTextDelta, { text: "hi", turn_id: "t-bg" }));
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(true);

    // Background events never fold into the viewed transcript.
    expect(useChatStore.getState().entries).toHaveLength(0);

    s1Handler?.(ev(Kind.KindTurnCompleted, { turn_id: "t-bg", id: "e-bg2" }));
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);
  });

  it("an approval-paused turn keeps the session flagged until its terminal", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().send("go");
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(true);

    await emit(
      ev(Kind.KindApprovalRequired, {
        turn_id: "turn-1",
        id: "e-appr",
        approval: {
          interrupt_id: "int-1",
          command: "rm -rf /tmp/x",
          checkpoint_id: "adk_turn-1",
        },
      })
    );
    // Approval-paused is still a turn in flight.
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(true);

    await emit(
      ev(Kind.KindApprovalResolved, {
        turn_id: "turn-1",
        id: "e-appr2",
        approval: { interrupt_id: "int-1", outcome: "approved" },
      })
    );
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(true);

    await emit(ev(Kind.KindTurnCompleted, { turn_id: "turn-1", id: "e-done" }));
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);
  });
});

describe("running dots backend sources (add-grouped-session-rail design D2)", () => {
  it("init seeds the running set from the backend's runningSessions", async () => {
    mockedClient.chat.runningSessions.mockResolvedValue(["s2", "s9"]);
    useChatStore.setState({
      activeAgentID: null,
      sessions: [],
      runningSessions: new Set<string>(),
    });

    await useChatStore.getState().init();

    await waitFor(() => {
      expect(useChatStore.getState().runningSessions.has("s9")).toBe(true);
    });
    expect(useChatStore.getState().runningSessions.has("s2")).toBe(true);
  });

  it("a failed seed leaves the running set as it was (keep-going)", async () => {
    mockedClient.chat.runningSessions.mockRejectedValueOnce(new Error("boom"));
    useChatStore.setState({
      activeAgentID: null,
      sessions: [],
      runningSessions: new Set<string>(["s-keep"]),
    });

    await useChatStore.getState().init();

    await waitFor(() => {
      expect(mockedClient.chat.runningSessions).toHaveBeenCalled();
    });
    expect(useChatStore.getState().runningSessions.has("s-keep")).toBe(true);
    expect(useChatStore.getState().error).toBeNull();
  });

  it("a turns:changed delivery flips the set through the captured handler", async () => {
    const off = connectRunningSessions();

    expect(mockedClient.events.onTurnsChanged).toHaveBeenCalled();
    expect(turnsHandler).not.toBeNull();

    turnsHandler?.({ sessionId: "s2", busy: true });
    expect(useChatStore.getState().runningSessions.has("s2")).toBe(true);

    turnsHandler?.({ sessionId: "s2", busy: false });
    expect(useChatStore.getState().runningSessions.has("s2")).toBe(false);

    off();
    expect(turnsHandler).toBeNull();
  });

  it("a membership flip refreshes the all-session listing (chat-session-previews design D3)", async () => {
    const off = connectRunningSessions();

    // The start flip queries once…
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      row("s1"),
      {
        ...row("s2"),
        LastActivityAt: "2026-02-01T00:00:00Z",
        Preview: "fresh from the finished turn",
      },
    ]);

    turnsHandler?.({ sessionId: "s2", busy: true });

    await waitFor(() =>
      expect(mockedClient.chat.allSessions).toHaveBeenCalledTimes(1)
    );
    await waitFor(() =>
      expect(
        useChatStore
          .getState()
          .sessions.some(
            (s: Session): boolean =>
              s.ID === "s2" && s.Preview === "fresh from the finished turn"
          )
      ).toBe(true)
    );

    // …and the terminal flip queries again — the freshness beat that swaps
    // a background agent's presence word for its finished turn's snippet.
    mockedClient.chat.allSessions.mockResolvedValueOnce([
      row("s1"),
      { ...row("s2"), LastActivityAt: "2026-02-01T00:00:00Z" },
    ]);

    turnsHandler?.({ sessionId: "s2", busy: false });

    await waitFor(() =>
      expect(mockedClient.chat.allSessions).toHaveBeenCalledTimes(2)
    );
    await waitFor(() =>
      expect(
        useChatStore
          .getState()
          .sessions.every((s: Session): boolean => s.Preview === "")
      ).toBe(true)
    );

    // An equal-content delivery (no membership change) folds as a no-op:
    // the identity gate keeps it from querying.
    turnsHandler?.({ sessionId: "s2", busy: false });
    await act(async (): Promise<void> => undefined);
    expect(mockedClient.chat.allSessions).toHaveBeenCalledTimes(2);

    off();
  });
});

describe("parked sessions (adopt-single-thread-per-agent)", () => {
  it("init seeds the parked set from the backend's parkedSessions", async () => {
    mockedClient.chat.parkedSessions.mockResolvedValue(["s-parked"]);
    useChatStore.setState({
      activeAgentID: null,
      sessions: [],
      runningSessions: new Set<string>(),
      parkedSessions: new Set<string>(),
    });

    await useChatStore.getState().init();

    await waitFor(() => {
      expect(useChatStore.getState().parkedSessions.has("s-parked")).toBe(true);
    });
  });

  it("a failed parked seed leaves the set as it was (keep-going)", async () => {
    mockedClient.chat.parkedSessions.mockRejectedValueOnce(new Error("boom"));
    useChatStore.setState({
      activeAgentID: null,
      sessions: [],
      parkedSessions: new Set<string>(["s-keep"]),
    });

    await useChatStore.getState().init();

    await waitFor(() => {
      expect(mockedClient.chat.parkedSessions).toHaveBeenCalled();
    });
    expect(useChatStore.getState().parkedSessions.has("s-keep")).toBe(true);
    expect(useChatStore.getState().error).toBeNull();
  });

  it("a turns:changed delivery replaces the parked set wholesale — park and unpark alike", async () => {
    const off = connectRunningSessions();

    // The park install: the event carries the app-wide parked set with the
    // session in it.
    turnsHandler?.({ sessionId: "s1", busy: true, parked: ["s1", "s9"] });
    expect(useChatStore.getState().parkedSessions.has("s1")).toBe(true);
    expect(useChatStore.getState().parkedSessions.has("s9")).toBe(true);

    // The approval resolution: the turn stays busy, the recomputed set no
    // longer names the session — the roster flips waiting back to working.
    turnsHandler?.({ sessionId: "s1", busy: true, parked: ["s9"] });
    expect(useChatStore.getState().parkedSessions.has("s1")).toBe(false);
    expect(useChatStore.getState().parkedSessions.has("s9")).toBe(true);

    off();
    expect(turnsHandler).toBeNull();
  });

  it("an equal-content parked set keeps the store identity (no roster churn on unrelated flips)", async () => {
    const off = connectRunningSessions();

    turnsHandler?.({ sessionId: "s2", busy: true, parked: ["s9"] });
    const first = useChatStore.getState().parkedSessions;

    // An unrelated session's flip arrives with the same parked set: the
    // fold keeps the state identity, so the roster does not re-render.
    turnsHandler?.({ sessionId: "s2", busy: false, parked: ["s9"] });
    expect(useChatStore.getState().parkedSessions).toBe(first);

    off();
    expect(turnsHandler).toBeNull();
  });
});

function ev(
  kind: SessionEvent["kind"],
  extra: Partial<SessionEvent> = {}
): SessionEvent {
  return { kind, occurred_at: "2026-01-01T00:00:00Z", ...extra };
}

describe("refreshSessions (add-scheduler D10 + add-grouped-session-rail D1)", () => {
  it("refetches every agent's sessions on a background fire", async () => {
    // Distinct activity stamps so the assertion also pins sortSessions' order.
    sessions = [
      row("s1"),
      { ...row("s-new"), LastActivityAt: "2026-02-01T00:00:00Z" },
    ];

    await useChatStore.getState().refreshSessions("a1");

    expect(mockedClient.chat.allSessions).toHaveBeenCalled();
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["s-new", "s1"]);
  });

  it("refetches even when the fire names a non-active agent (design D1)", async () => {
    // The argument only labels the fire: a background fire for ANY agent
    // must update that agent's group count in the rail.
    const a2row = {
      ...row("s-a2"),
      AgentID: "a2",
      LastActivityAt: "2026-02-01T00:00:00Z",
    };

    mockedClient.chat.allSessions.mockResolvedValueOnce([...sessions, a2row]);

    await useChatStore.getState().refreshSessions("a2");

    expect(mockedClient.chat.allSessions).toHaveBeenCalled();
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["s-a2", "s1", "s2"]);
  });

  it("keeps the current list when the refetch fails", async () => {
    mockedClient.chat.allSessions.mockImplementationOnce(
      async (): Promise<Session[]> => {
        throw new Error("boom");
      }
    );

    await useChatStore.getState().refreshSessions("a1");

    expect(useChatStore.getState().sessions).toEqual(sessions);
    expect(useChatStore.getState().error).toBeNull();
  });

  it("does not write a superseded fetch after the agent switched", async () => {
    let resolveFetch: ((value: Session[]) => void) | null = null;
    mockedClient.chat.allSessions.mockImplementationOnce(
      (): Promise<Session[]> =>
        new Promise<Session[]>((resolve: (value: Session[]) => void) => {
          resolveFetch = resolve;
        })
    );

    const pending = useChatStore.getState().refreshSessions("a1");
    await useChatStore.getState().selectAgent("a2");

    await act(async () => {
      if (resolveFetch !== null) resolveFetch([row("s-stale")]);
    });
    await pending;

    expect(useChatStore.getState().activeAgentID).toBe("a2");
    // The stale write is dropped; the all-agents list the switch itself
    // fetched survives (the default mock lists both a1 rows).
    expect(
      useChatStore.getState().sessions.map((s: Session): string => s.ID)
    ).toEqual(["s1", "s2"]);
  });
});

describe("session subscription teardown and preservation (task 3.2)", () => {
  it("switching away and back preserves the active event feed without unsubscribing", async () => {
    // Select s1
    await useChatStore.getState().selectSession("s1");
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s1",
      expect.any(Function)
    );

    // Switch to s2
    await useChatStore.getState().selectSession("s2");
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s2",
      expect.any(Function)
    );
    expect(mockedClient.chat.unsubscribe).not.toHaveBeenCalled();

    // Switch back to s1
    await useChatStore.getState().selectSession("s1");
    // Verify client.chat.unsubscribe was never called during session switching
    expect(mockedClient.chat.unsubscribe).not.toHaveBeenCalled();

    // Emitting on s1 feeds the active transcript. The delta rides the
    // frame coalescer (task 5.1), so the assertion waits for the frame's
    // single commit instead of reading synchronously after the emit.
    await emit(
      ev(Kind.KindTextDelta, {
        turn_id: "t-live",
        text: "live delta on s1",
      })
    );

    await waitFor(() => {
      const entries = useChatStore.getState().entries;

      expect(entries).toHaveLength(1);
      expect(entries[0]).toMatchObject({
        kind: "assistant",
        turnID: "t-live",
        text: "live delta on s1",
      });
    });
  });

  it("pruning sessions on agent switch calls client.chat.unsubscribe", async () => {
    await useChatStore.getState().selectSession("s1");
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s1",
      expect.any(Function)
    );

    // Switch to agent a2 (which has no sessions in mock setup)
    await useChatStore.getState().selectAgent("a2");

    expect(mockedClient.chat.unsubscribe).toHaveBeenCalledWith("s1");
  });

  it("deleting a session calls client.chat.unsubscribe", async () => {
    await useChatStore.getState().selectSession("s1");
    expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
      "s1",
      expect.any(Function)
    );

    await useChatStore.getState().deleteSession("s1");

    expect(mockedClient.chat.deleteSession).toHaveBeenCalledWith("s1");
    expect(mockedClient.chat.unsubscribe).toHaveBeenCalledWith("s1");
  });
});

describe("initial load event buffering (task 4.1)", () => {
  it("live events arriving during initial page load survive the page fold", async () => {
    let resolveTranscriptPage: (
      events: SessionEvent[]
    ) => void = (): void => {};

    mockedClient.chat.transcriptPage.mockImplementationOnce(
      (): Promise<SessionEvent[]> =>
        new Promise<SessionEvent[]>(
          (resolve: (events: SessionEvent[]) => void): void => {
            resolveTranscriptPage = resolve;
          }
        )
    );

    const selectPromise = useChatStore.getState().selectSession("s1");

    // Wait until subscribe has completed and liveHandler is wired
    await waitFor(() => {
      expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
        "s1",
        expect.any(Function)
      );
    });

    // While transcriptPage is still resolving, live events arrive (e.g. catch-up snapshot delta)
    await emit(
      ev(Kind.KindTextDelta, {
        id: "snap-t1-partial",
        turn_id: "t1",
        text: "in-flight partial",
      })
    );

    // Now transcriptPage lands with historical user message
    resolveTranscriptPage([
      ev(Kind.KindUserMessage, {
        id: "e-user-1",
        turn_id: "t1",
        text: "hello world",
      }),
    ]);

    await selectPromise;

    // Both the durable page event and the buffered live delta survive
    const entries = useChatStore.getState().entries;

    expect(entries).toHaveLength(2);
    expect(entries[0]).toMatchObject({
      kind: "user",
      text: "hello world",
    });
    expect(entries[1]).toMatchObject({
      kind: "assistant",
      text: "in-flight partial",
      streaming: true,
    });
    expect(useChatStore.getState().loadingSession).toBe(false);
  });

  it("duplicate events between transcript page and buffer are deduped by event id", async () => {
    let resolveTranscriptPage: (
      events: SessionEvent[]
    ) => void = (): void => {};

    mockedClient.chat.transcriptPage.mockImplementationOnce(
      (): Promise<SessionEvent[]> =>
        new Promise<SessionEvent[]>(
          (resolve: (events: SessionEvent[]) => void): void => {
            resolveTranscriptPage = resolve;
          }
        )
    );

    const selectPromise = useChatStore.getState().selectSession("s1");

    await waitFor(() => {
      expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
        "s1",
        expect.any(Function)
      );
    });

    // Buffered event with an ID
    await emit(
      ev(Kind.KindUserMessage, {
        id: "e-shared-1",
        turn_id: "t1",
        text: "shared message",
      })
    );

    // Transcript page also contains the same event ID
    resolveTranscriptPage([
      ev(Kind.KindUserMessage, {
        id: "e-shared-1",
        turn_id: "t1",
        text: "shared message",
      }),
    ]);

    await selectPromise;

    const entries = useChatStore.getState().entries;

    expect(entries).toHaveLength(1);
    expect(entries[0]).toMatchObject({
      kind: "user",
      text: "shared message",
    });
  });

  it("superseded switch discards buffered events without writing state", async () => {
    let resolveFirstPage: (events: SessionEvent[]) => void = (): void => {};

    mockedClient.chat.transcriptPage.mockImplementationOnce(
      (): Promise<SessionEvent[]> =>
        new Promise<SessionEvent[]>(
          (resolve: (events: SessionEvent[]) => void): void => {
            resolveFirstPage = resolve;
          }
        )
    );

    const s1Promise = useChatStore.getState().selectSession("s1");

    await waitFor(() => {
      expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
        "s1",
        expect.any(Function)
      );
    });

    // Buffer event for s1
    const s1Handler = liveHandlers.get("s1");

    s1Handler?.(
      ev(Kind.KindTextDelta, {
        id: "snap-s1",
        turn_id: "t1",
        text: "buffered for s1",
      })
    );

    // Switch to s2 immediately
    await useChatStore.getState().selectSession("s2");

    // Late resolution of s1's transcriptPage
    resolveFirstPage([
      ev(Kind.KindUserMessage, { id: "e-s1", turn_id: "t1", text: "s1 msg" }),
    ]);
    await s1Promise;

    // Active session is s2 and s1's events did not overwrite state
    expect(useChatStore.getState().activeSessionID).toBe("s2");
  });
});

describe("re-adopt in-flight turn on re-entry (task 4.2)", () => {
  it("re-entering a busy session adopts activeTurnID and settles on turn_completed", async () => {
    mockedClient.chat.turnState.mockResolvedValueOnce({
      busy: true,
      turn_id: "t-in-flight",
    });

    await useChatStore.getState().selectSession("s1");

    expect(useChatStore.getState().activeTurnID).toBe("t-in-flight");
    expect(useChatStore.getState().busy).toBe(true);
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(true);

    // Terminal completion event arrives
    await emit(
      ev(Kind.KindTurnCompleted, {
        turn_id: "t-in-flight",
        id: "e-completed",
      })
    );

    expect(useChatStore.getState().activeTurnID).toBeNull();
    expect(useChatStore.getState().busy).toBe(false);
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);
  });

  it("re-entering a busy session settles on turn_cancelled", async () => {
    mockedClient.chat.turnState.mockResolvedValueOnce({
      busy: true,
      turn_id: "t-cancel-flight",
    });

    await useChatStore.getState().selectSession("s1");

    expect(useChatStore.getState().activeTurnID).toBe("t-cancel-flight");
    expect(useChatStore.getState().busy).toBe(true);
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(true);

    await emit(
      ev(Kind.KindTurnCancelled, {
        turn_id: "t-cancel-flight",
        id: "e-cancelled",
      })
    );

    expect(useChatStore.getState().activeTurnID).toBeNull();
    expect(useChatStore.getState().busy).toBe(false);
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);
  });

  it("re-entering an idle session after terminal event adopts nothing", async () => {
    mockedClient.chat.turnState.mockResolvedValueOnce({
      busy: false,
      turn_id: "",
    });

    await useChatStore.getState().selectSession("s1");

    expect(useChatStore.getState().activeTurnID).toBeNull();
    expect(useChatStore.getState().busy).toBe(false);
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);
  });

  it("terminal event arriving during load completes turn and does not adopt stale busy", async () => {
    let resolveTranscriptPage: (
      events: SessionEvent[]
    ) => void = (): void => {};

    mockedClient.chat.transcriptPage.mockImplementationOnce(
      (): Promise<SessionEvent[]> =>
        new Promise<SessionEvent[]>(
          (resolve: (events: SessionEvent[]) => void): void => {
            resolveTranscriptPage = resolve;
          }
        )
    );

    mockedClient.chat.turnState.mockResolvedValueOnce({
      busy: true,
      turn_id: "t-ended-mid-load",
    });

    const selectPromise = useChatStore.getState().selectSession("s1");

    await waitFor(() => {
      expect(mockedClient.chat.subscribe).toHaveBeenCalledWith(
        "s1",
        expect.any(Function)
      );
    });

    // Terminal completion event arrives during load (buffered)
    await emit(
      ev(Kind.KindTurnCompleted, {
        turn_id: "t-ended-mid-load",
        id: "e-completed-mid-load",
      })
    );

    resolveTranscriptPage([]);
    await selectPromise;

    // Because the turn terminal was folded, finishedTurnIDs prevented adopting stale busy state
    expect(useChatStore.getState().activeTurnID).toBeNull();
    expect(useChatStore.getState().busy).toBe(false);
    expect(useChatStore.getState().runningSessions.has("s1")).toBe(false);
  });
});

describe("catch-up sync on session open (enhance-resumable-streams tasks 1.2, design D1/D7)", () => {
  it("a mid-stream sync delivered at Subscribe resolution reconstructs the full partial", async () => {
    // The incident (tasks.md 1.2): pre-D1 the listener attached AFTER the
    // Subscribe RPC resolved, while the backend pumps the catch-up snapshot
    // before Subscribe returns — the snapshot landed listener-less and the
    // transcript opened without the in-flight partial. Post-D1 the sync is
    // delivered around Subscribe's resolution and must survive the
    // initial-load window (the eventBuffer seam) to fold on top of the
    // transcript page. Against the pre-D1 ordering this emission never
    // reaches the store and the streaming entry is missing entirely.
    mockedClient.chat.subscribe.mockImplementationOnce(
      async (
        id: string,
        handler: (e: SessionEvent) => void
      ): Promise<() => void> => {
        liveHandler = handler;
        liveHandlers.set(id, handler);

        // The backend pumps the catch-up snapshot before the RPC returns.
        handler(
          ev(Kind.KindStreamSync, {
            turn_id: "t-mid",
            stream: {
              text: "full partial text",
              reasoning: "mid-thought",
              tools: [],
              tasks: [],
              deltas: 4,
            },
          })
        );

        return (): void => {
          if (liveHandler === handler) liveHandler = null;
          liveHandlers.delete(id);
        };
      }
    );

    await useChatStore.getState().selectSession("s1");

    const entries = useChatStore.getState().entries;

    expect(entries).toHaveLength(2);
    expect(entries[0]).toMatchObject({
      kind: "assistant",
      text: "full partial text",
      streaming: true,
      turnID: "t-mid",
    });
    expect(entries[1]).toMatchObject({
      kind: "reasoning",
      text: "mid-thought",
      streaming: true,
    });
    expect(useChatStore.getState().loadingSession).toBe(false);
  });
});

describe("resync triggers (enhance-resumable-streams design D6)", () => {
  beforeEach(() => {
    // The tunables the watch and the assertions share are Date-driven, so
    // the fake clock must move both the timers and Date.now().
    vi.useFakeTimers({
      toFake: [
        "setTimeout",
        "clearTimeout",
        "setInterval",
        "clearInterval",
        "Date",
      ],
    });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  /** Opens s1 with a turn already in flight through the store's real
   * re-entry path (turnState adoption) — the busy flip arms the staleness
   * watch, exactly as a send or a re-entry would. */
  async function openBusyTurn(): Promise<void> {
    mockedClient.chat.turnState.mockResolvedValueOnce({
      busy: true,
      turn_id: "turn-1",
    });
    await useChatStore.getState().selectSession("s1");

    expect(useChatStore.getState().busy).toBe(true);
  }

  async function endBusyTurn(): Promise<void> {
    await emit(ev(Kind.KindTurnCompleted, { turn_id: "turn-1", id: "e-done" }));
  }

  it("a beacon whose counter exceeds the received deltas fires exactly one resync", async () => {
    await openBusyTurn();

    liveHandler?.(ev(Kind.KindTextDelta, { text: "a", turn_id: "turn-1" }));
    liveHandler?.(ev(Kind.KindTextDelta, { text: "b", turn_id: "turn-1" }));
    expect(mockedClient.chat.resync).not.toHaveBeenCalled();

    liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 5 }));
    expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);
    expect(mockedClient.chat.resync).toHaveBeenCalledWith("s1");

    // The in-flight guard collapses the burst: pings that keep mismatching
    // while the resync round-trip is still open do not stack calls.
    liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 6 }));
    expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);

    // The guard clears when the promise settles: the next gap heals again.
    await act(async (): Promise<void> => {});
    liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 7 }));
    expect(mockedClient.chat.resync).toHaveBeenCalledTimes(2);

    await endBusyTurn();
  });

  it("a busy session silent past the staleness window fires one resync, not a timer loop", async () => {
    await openBusyTurn();

    vi.advanceTimersByTime(STREAM_BEACON_INTERVAL_MS);
    expect(mockedClient.chat.resync).not.toHaveBeenCalled();

    vi.advanceTimersByTime(STREAM_BEACON_INTERVAL_MS);
    expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);
    expect(mockedClient.chat.resync).toHaveBeenCalledWith("s1");

    // Design D6: triggers fire on transitions, not on a busy timer loop —
    // the silence episode fired once and stays quiet without a liveness
    // observation.
    vi.advanceTimersByTime(STREAM_BEACON_INTERVAL_MS * 4);
    expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);

    // A beacon re-arms the episode: the next silent window fires again.
    liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 0 }));
    // The first resync's promise settles between the episodes.
    await act(async (): Promise<void> => {});
    vi.advanceTimersByTime(STREAM_STALENESS_MS);
    expect(mockedClient.chat.resync).toHaveBeenCalledTimes(2);

    await endBusyTurn();
  });

  it("regaining focus while busy fires one resync; focus while idle never does", async () => {
    const off = connectRunningSessions();

    try {
      await openBusyTurn();

      window.dispatchEvent(new Event("focus"));
      expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);
      expect(mockedClient.chat.resync).toHaveBeenCalledWith("s1");

      await endBusyTurn();

      window.dispatchEvent(new Event("focus"));
      expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);
    } finally {
      off();
    }
  });

  it("a burst of all three triggers collapses to exactly one resync", async () => {
    const off = connectRunningSessions();

    try {
      await openBusyTurn();

      // All three fire in one tick: a mismatching beacon, the staleness
      // window, and focus regain.
      liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 9 }));
      window.dispatchEvent(new Event("focus"));
      vi.advanceTimersByTime(STREAM_STALENESS_MS);

      expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);
      expect(mockedClient.chat.resync).toHaveBeenCalledWith("s1");
    } finally {
      off();
    }

    await endBusyTurn();
  });

  it("a folded sync rebaselines the counter, so stale pings stop firing", async () => {
    await openBusyTurn();

    liveHandler?.(
      ev(Kind.KindStreamSync, {
        turn_id: "turn-1",
        stream: {
          text: "healed partial",
          reasoning: "",
          tools: [],
          tasks: [],
          deltas: 7,
        },
      })
    );
    expect(mockedClient.chat.resync).not.toHaveBeenCalled();

    // Stale beacons from before the gap: their counters no longer exceed
    // the rebaselined received count.
    liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 7 }));
    liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 5 }));
    expect(mockedClient.chat.resync).not.toHaveBeenCalled();

    // The sync also folded: the streaming entry carries the snapshot text.
    const streaming = useChatStore
      .getState()
      .entries.find((en: Entry) => en.kind === "assistant");

    expect(streaming).toMatchObject({
      kind: "assistant",
      text: "healed partial",
      streaming: true,
    });

    // A fresh gap still heals: the rebaseline only covers stale pings.
    liveHandler?.(ev(Kind.KindStreamPing, { turn_id: "turn-1", deltas: 8 }));
    expect(mockedClient.chat.resync).toHaveBeenCalledTimes(1);

    await endBusyTurn();
  });

  it("an idle session never resyncs", async () => {
    const off = connectRunningSessions();

    try {
      await useChatStore.getState().selectSession("s1");

      window.dispatchEvent(new Event("focus"));
      vi.advanceTimersByTime(STREAM_STALENESS_MS * 4);

      expect(mockedClient.chat.resync).not.toHaveBeenCalled();
    } finally {
      off();
    }
  });
});

describe("lastTurnOutcome (add-live-agent-avatar design D4)", () => {
  it("starts null before any live terminal arrives", () => {
    expect(useChatStore.getState().lastTurnOutcome).toBeNull();
  });

  it("a live turn_completed for the active session records the outcome", async () => {
    await useChatStore.getState().selectSession("s1");

    await emit(
      ev(Kind.KindTurnCompleted, {
        turn_id: "t-done",
        id: "e-done",
        occurred_at: "2026-02-01T12:00:00Z",
      })
    );

    expect(useChatStore.getState().lastTurnOutcome).toEqual({
      turnID: "t-done",
      kind: Kind.KindTurnCompleted,
      at: "2026-02-01T12:00:00Z",
    });
  });

  it("turn_error and turn_cancelled likewise record their kinds", async () => {
    await useChatStore.getState().selectSession("s1");

    await emit(ev(Kind.KindTurnError, { turn_id: "t-err", id: "e-err" }));
    expect(useChatStore.getState().lastTurnOutcome).toMatchObject({
      turnID: "t-err",
      kind: Kind.KindTurnError,
    });

    await emit(
      ev(Kind.KindTurnCancelled, { turn_id: "t-cancel", id: "e-cancel" })
    );
    expect(useChatStore.getState().lastTurnOutcome).toMatchObject({
      turnID: "t-cancel",
      kind: Kind.KindTurnCancelled,
    });
  });

  it("a non-terminal event leaves the last outcome unchanged", async () => {
    await useChatStore.getState().selectSession("s1");

    await emit(ev(Kind.KindTurnCompleted, { turn_id: "t-1", id: "e-done" }));
    const outcome = useChatStore.getState().lastTurnOutcome;

    expect(outcome).not.toBeNull();
    await emit(
      ev(Kind.KindTextDelta, { turn_id: "t-1", text: "streaming", id: "e-d1" })
    );

    expect(useChatStore.getState().lastTurnOutcome).toBe(outcome);
  });

  it("a terminal for a background session never moves the viewed outcome", async () => {
    await useChatStore.getState().selectSession("s1");
    // SAFETY: subscribe's mock captured the handler; s1's survives the
    // switch (subscriptions persist across session switches).
    const s1Handler = liveHandler;
    await useChatStore.getState().selectSession("s2");

    s1Handler?.(ev(Kind.KindTurnCompleted, { turn_id: "t-bg", id: "e-bg" }));

    expect(useChatStore.getState().lastTurnOutcome).toBeNull();
  });

  it("two consecutive completions mint two different outcome identities", async () => {
    await useChatStore.getState().selectSession("s1");

    await emit(ev(Kind.KindTurnCompleted, { turn_id: "t-1", id: "e-c1" }));
    const first = useChatStore.getState().lastTurnOutcome;

    await emit(ev(Kind.KindTurnCompleted, { turn_id: "t-2", id: "e-c2" }));
    const second = useChatStore.getState().lastTurnOutcome;

    expect(first).not.toBeNull();
    expect(second).not.toBeNull();
    expect(second).not.toBe(first);
  });

  it("selectSession resets the outcome to null for the session being opened", async () => {
    await useChatStore.getState().selectSession("s1");
    await emit(ev(Kind.KindTurnCompleted, { turn_id: "t-1", id: "e-done" }));
    expect(useChatStore.getState().lastTurnOutcome).not.toBeNull();

    await useChatStore.getState().selectSession("s2");
    expect(useChatStore.getState().lastTurnOutcome).toBeNull();
  });
});

describe("panel tabs — pinned identity tab (add-pinned-identity-tab)", () => {
  /** A workspace-file preview tab literal: the reducers only touch
   * id/identity, so the panelRenderers builder is not needed here. The tab
   * reducers moved to the panel kit's store (add-panel-host D3) — the same
   * scenarios now run against its open/activate/close surface. */
  function fileTab(relPath: string): PanelTabInput {
    return {
      kind: "workspace-file",
      identity: `workspace-file:a1:${relPath}`,
      title: relPath,
      data: { agentID: "a1", relPath, name: relPath },
    };
  }

  function tabIDs(): string[] {
    return usePanelStore.getState().tabs.map((t: PanelTab) => t.id);
  }

  it("activate(null) keeps the open tabs and raises the home surface", () => {
    usePanelStore.getState().open(fileTab("notes.md"));
    usePanelStore.getState().open(fileTab("plan.md"));
    const ids = tabIDs();

    usePanelStore.getState().activate(null);

    expect(tabIDs()).toEqual(ids);
    expect(usePanelStore.getState().activeID).toBeNull();
  });

  it("closing a background tab while the home is active keeps it", () => {
    usePanelStore.getState().open(fileTab("notes.md"));
    usePanelStore.getState().open(fileTab("plan.md"));
    const ids = tabIDs();
    usePanelStore.getState().activate(null);

    usePanelStore.getState().close(ids[0]);

    expect(tabIDs()).toEqual([ids[1]]);
    expect(usePanelStore.getState().activeID).toBeNull();
  });

  it("a preview from the home takes over; the last close returns home", () => {
    usePanelStore.getState().open(fileTab("notes.md"));
    usePanelStore.getState().activate(null);

    // Opening from the home surface makes the new preview the active tab.
    usePanelStore.getState().open(fileTab("plan.md"));
    const openedID = tabIDs()[1];
    expect(usePanelStore.getState().activeID).toBe(openedID);

    usePanelStore.getState().close(openedID);
    usePanelStore.getState().close(tabIDs()[0]);

    expect(usePanelStore.getState().tabs).toEqual([]);
    expect(usePanelStore.getState().activeID).toBeNull();
  });

  it("closing the active tab of two raises the last remaining one", () => {
    usePanelStore.getState().open(fileTab("notes.md"));
    usePanelStore.getState().open(fileTab("plan.md"));
    const ids = tabIDs();

    usePanelStore.getState().close(ids[1]);

    expect(usePanelStore.getState().activeID).toBe(ids[0]);
    expect(tabIDs()).toEqual([ids[0]]);
  });
});

describe("deleted-agent tab sweep (refine-right-bar-agent-home design D4)", () => {
  /** A workspace-file tab through the production factory's grammar — the
   * agent-scoped kind the init sweep reads (the title voice is the file's
   * display name). */
  function wsFileTabFor(agentID: string, relPath: string): PanelTabInput {
    return {
      kind: "workspace-file",
      identity: `workspace-file:${agentID}:${relPath}`,
      title: relPath,
      data: { agentID, relPath, name: relPath },
    };
  }

  /** A non-workspace-file session tab the sweep must not touch. */
  function knowledgeTab(): PanelTabInput {
    return {
      kind: "knowledge-doc",
      identity: "knowledge-doc:doc-1",
      title: "handbook.md",
      data: { docId: "doc-1", filename: "handbook.md", mime: "text/markdown" },
    };
  }

  it("init's fresh agents list closes the workspace-file tabs of agents it no longer contains", async () => {
    // a9's workspace-file tab survived in the panel store: a delete can
    // land while the chat view is unmounted, and the store holds tabs
    // across the remount. a1 is on the refreshed roster, so its tab stays.
    usePanelStore.getState().open(wsFileTabFor("a1", "notes.md"));
    usePanelStore.getState().open(wsFileTabFor("a9", "stale.md"));
    usePanelStore.getState().open(knowledgeTab());

    // init re-derives the roster (a1, a2 — a9 is gone) and lands the sweep.
    await useChatStore.getState().init();

    const { tabs, activeID } = usePanelStore.getState();

    expect(tabs.map((t: PanelTab) => t.identity)).toEqual([
      "workspace-file:a1:notes.md",
      "knowledge-doc:doc-1",
    ]);
    // A background close keeps the surface (the knowledge tab — another
    // kind, not the sweep's — was active).
    expect(activeID).toBe(tabs[1]?.id ?? null);
  });

  it("a deleted agent's active workspace-file tab falls back to the most recent survivor", async () => {
    usePanelStore.getState().open(wsFileTabFor("a1", "notes.md"));
    usePanelStore.getState().open(wsFileTabFor("a9", "stale.md"));

    // a9's tab is the active surface (the last open) when the refresh drops
    // it: the sweep's fallback raises the most recent survivor.
    await useChatStore.getState().init();

    const { tabs, activeID } = usePanelStore.getState();

    expect(tabs.map((t: PanelTab) => t.identity)).toEqual([
      "workspace-file:a1:notes.md",
    ]);
    expect(activeID).toBe(tabs[0]?.id ?? null);
  });
});

describe("updateAgent — the roster row-replace seam (refine-right-bar-agent-home task 6.4)", () => {
  it("replaces the saved row in place so the home header re-derives", () => {
    const saved: Agent = { ...agents[0], Model: "big-model", Effort: "high" };

    useChatStore.getState().updateAgent(saved);

    expect(useChatStore.getState().agents[0]?.Model).toBe("big-model");
    expect(useChatStore.getState().agents[0]?.Effort).toBe("high");
    // The rest of the roster is untouched.
    expect(useChatStore.getState().agents[1]?.ID).toBe("a2");
    expect(useChatStore.getState().agents).toHaveLength(agents.length);
  });

  it("an unknown id is a no-op (creation rides init/selectAgent)", () => {
    const ghost: Agent = { ...agents[0], ID: "ghost", Name: "Ghost" };

    useChatStore.getState().updateAgent(ghost);

    expect(
      useChatStore.getState().agents.find((a: Agent) => a.ID === "ghost")
    ).toBeUndefined();
    expect(useChatStore.getState().agents).toHaveLength(agents.length);
  });
});

describe("input expiry (add-browser-login-handover, 'Expired pending request')", () => {
  function inputRequiredEvent(): SessionEvent {
    return {
      kind: Kind.KindInputRequired,
      occurred_at: "2026-01-01T00:00:01Z",
      turn_id: "t1",
      id: "ev-input",
      input: { interrupt_id: "int-1", prompt: "Enter the password" },
    };
  }

  it("a transcript ending in a bare input_required with the session NOT busy folds expired", async () => {
    mockedClient.chat.transcriptPage.mockResolvedValueOnce([
      {
        kind: Kind.KindUserMessage,
        occurred_at: "2026-01-01T00:00:00Z",
        turn_id: "t1",
        id: "ev-user",
        text: "sign in",
      } as SessionEvent,
      inputRequiredEvent(),
    ]);

    await useChatStore.getState().selectSession("s1");

    const input = useChatStore
      .getState()
      .entries.find((en: Entry): boolean => (en.kind as string) === "input");

    expect(input).toMatchObject({ resolved: true, outcome: "expired" });
  });

  it("the same transcript while the session IS busy (live-parked) stays pending", async () => {
    mockedClient.chat.turnState.mockResolvedValueOnce({
      busy: true,
      turn_id: "t1",
    });
    mockedClient.chat.transcriptPage.mockResolvedValueOnce([
      {
        kind: Kind.KindUserMessage,
        occurred_at: "2026-01-01T00:00:00Z",
        turn_id: "t1",
        id: "ev-user",
        text: "sign in",
      } as SessionEvent,
      inputRequiredEvent(),
    ]);

    await useChatStore.getState().selectSession("s1");

    const input = useChatStore
      .getState()
      .entries.find((en: Entry): boolean => (en.kind as string) === "input");

    expect(input).toMatchObject({ resolved: false });
  });

  it("a busy→false transition with a pending input and no receipt flips it expired", async () => {
    await useChatStore.getState().selectSession("s1");

    // A live parked request: the card folds pending, the turn is active.
    act((): void => {
      emit(inputRequiredEvent());
      useChatStore.setState({ busy: true, activeTurnID: "t1" });
    });

    expect(
      useChatStore
        .getState()
        .entries.find((en: Entry): boolean => (en.kind as string) === "input")
    ).toMatchObject({ resolved: false });

    // The turn ends without any input_resolved receipt — the sweep expires.
    act((): void => {
      emit({
        kind: Kind.KindTurnCompleted,
        occurred_at: "2026-01-01T00:00:02Z",
        turn_id: "t1",
        id: "ev-done",
      });
    });

    const input = useChatStore
      .getState()
      .entries.find((en: Entry): boolean => (en.kind as string) === "input");

    expect(input).toMatchObject({ resolved: true, outcome: "expired" });
    expect(useChatStore.getState().busy).toBe(false);
  });
});

describe("turn-phase selector (refine-main-chat-surface design D1)", () => {
  it("reads idle with no turn in flight — including a session-less agent and no open session", () => {
    const s = useChatStore.getState();

    // s1 is a1's live thread and nothing is running on it.
    expect(turnPhaseOf(s, "a1")).toBe("idle");
    expect(turnPhaseOf(s, "s1")).toBe("idle");
    // a2 has no live thread row: quiet, like the roster's idle row.
    expect(turnPhaseOf(s, "a2")).toBe("idle");
    // No open session (the session-less empty state): the header's
    // convenience reads idle too.
    expect(activeTurnPhase(s)).toBe("idle");
  });

  it("reads working while a turn streams and retires at the terminal", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().send("go");

    await emit(
      ev(Kind.KindTextDelta, { text: "hi", turn_id: "turn-1", id: "e-d1" })
    );

    const s = useChatStore.getState();
    expect(turnPhaseOf(s, "s1")).toBe("working");
    expect(turnPhaseOf(s, "a1")).toBe("working");
    expect(activeTurnPhase(s)).toBe("working");

    // Streaming churn rewrites the entries but never flips the phase.
    await emit(
      ev(Kind.KindTextDelta, { text: " there", turn_id: "turn-1", id: "e-d2" })
    );
    expect(turnPhaseOf(useChatStore.getState(), "a1")).toBe("working");

    await emit(ev(Kind.KindTurnCompleted, { turn_id: "turn-1", id: "e-done" }));

    const done = useChatStore.getState();
    expect(turnPhaseOf(done, "a1")).toBe("idle");
    expect(activeTurnPhase(done)).toBe("idle");
  });

  it("reads waiting-approval while the open thread parks on a pending approval (the entries refinement)", async () => {
    await useChatStore.getState().selectSession("s1");
    await useChatStore.getState().send("go");

    // The approval card folds into the open transcript before the
    // turns:changed carrying the app-wide parked set lands: the viewed
    // thread's own entries refine the phase through that transit gap —
    // the same signal the approval card renders against.
    await emit(
      ev(Kind.KindApprovalRequired, {
        turn_id: "turn-1",
        id: "e-appr",
        approval: {
          interrupt_id: "int-1",
          command: "rm -rf /tmp/x",
          checkpoint_id: "adk_turn-1",
        },
      })
    );

    const s = useChatStore.getState();
    expect(turnPhaseOf(s, "a1")).toBe("waiting-approval");
    expect(turnPhaseOf(s, "s1")).toBe("waiting-approval");
    // The viewed thread's phase: waiting outranks the busy read.
    expect(activeTurnPhase(s)).toBe("waiting-approval");

    // The resolution retires the word: the card resolves, the refinement
    // drops, and the phase reads idle again at the terminal.
    await emit(
      ev(Kind.KindApprovalResolved, {
        turn_id: "turn-1",
        id: "e-appr2",
        approval: { interrupt_id: "int-1", outcome: "approved" },
      })
    );
    await emit(ev(Kind.KindTurnCompleted, { turn_id: "turn-1", id: "e-done" }));

    expect(turnPhaseOf(useChatStore.getState(), "a1")).toBe("idle");
  });

  it("reads waiting-approval from the app-wide parked set — a background parked thread, never opened here", () => {
    // A second agent with its own live thread, parked on the backend's
    // authority (turns:changed / boot re-query): the roster's waiting word
    // must not require the thread to have been opened.
    const a2row = { ...row("s9"), AgentID: "a2" };
    useChatStore.setState({
      sessions: [...sessions, a2row],
      activeSessionID: "s1",
      runningSessions: new Set(["s9"]),
      parkedSessions: new Set(["s9"]),
    });

    const s = useChatStore.getState();
    expect(turnPhaseOf(s, "a2")).toBe("waiting-approval");
    expect(turnPhaseOf(s, "s9")).toBe("waiting-approval");
    // The parked phase never leaks onto another agent's row: the open,
    // un-parked thread stays idle.
    expect(turnPhaseOf(s, "a1")).toBe("idle");

    // The approval resolves: the recomputed parked set no longer names the
    // session, the turn stays busy — waiting flips back to working.
    useChatStore.setState({ parkedSessions: new Set<string>() });
    expect(turnPhaseOf(useChatStore.getState(), "a2")).toBe("working");
  });

  it("the viewed conversation's phase covers the dispatch window (busy, sets not caught up)", () => {
    // send() marks the store busy synchronously (design D7): the header's
    // working word holds from dispatch until the first live event the
    // app-wide running set catches.
    useChatStore.setState({ activeSessionID: "s1", busy: true });

    expect(activeTurnPhase(useChatStore.getState())).toBe("working");
  });

  it("agrees with what SessionRail renders for the same seeded state", async () => {
    // The rail's own waiting scenario (SessionRail.test.tsx seeds the same
    // shape): the open thread parks on a pending approval while a second
    // agent's turn keeps streaming — one glance, waiting and working side by
    // side, both words from the one selector.
    const a2row = { ...row("s2"), AgentID: "a2" };
    useChatStore.setState({
      sessions: [...sessions, a2row],
      activeSessionID: "s1",
      busy: true,
      runningSessions: new Set(["s1", "s2"]),
      entries: applyEvent([], {
        kind: Kind.KindApprovalRequired,
        occurred_at: "2026-01-01T00:00:00Z",
        id: "appr-1",
        turn_id: "turn-1",
        approval: {
          interrupt_id: "int-1",
          command: "rm -rf /tmp/x",
          checkpoint_id: "adk_turn-1",
        },
      }),
    });

    // The selector's phases for the seeded state…
    const s = useChatStore.getState();
    expect(turnPhaseOf(s, "a1")).toBe("waiting-approval");
    expect(turnPhaseOf(s, "a2")).toBe("working");

    // …and the roster rendering the SAME state through the same selector.
    // createElement, not JSX: this suite's file is .ts, so the element is
    // minted through the factory.
    await renderUI(createElement(SessionRail));

    const waiting = screen.getByTestId("agent-presence-a1");
    expect(waiting.textContent).toContain("waiting…");
    // The presence dot rides the row's trailing corner (SideRow's right
    // slot), not the word's line (chat-session-previews design D1). The
    // query scopes to the ROW BODY's button — under the multi-live grammar
    // a streaming live CHILD legitimately pulses inside the branch.
    expect(
      screen
        .getByTestId("agent-row-a1")
        .querySelector(":scope > div > button .od-live")
    ).toBeNull();

    const working = screen.getByTestId("agent-presence-a2");
    expect(working.textContent).toContain("working…");
    expect(
      screen
        .getByTestId("agent-row-a2")
        .querySelector(":scope > div > button .od-live")
    ).toBeTruthy();
  });
});

describe("group threads (add-group-threads tasks 3.1/3.2)", () => {
  /** Opens the group through the real path so every suite starts from the
   * state the rail's group activation produces. */
  async function openGroup(): Promise<void> {
    await useChatStore.getState().openGroup("g1");
  }

  it("the group open fetches the threads listing — live pinned first, archived behind", async () => {
    await openGroup();

    expect(mockedClient.groups.threads).toHaveBeenCalledWith("g1");
    const listing = useChatStore.getState().groupThreads["g1"];

    expect(listing?.map((t: AgentGroupThread): string => t.ID)).toEqual([
      "th-live",
      "th-arch-1",
    ]);
    // The zero-time convention rides the listing: the front row is live,
    // the archived row carries its stamp (the Session mapping precedent).
    expect(listing?.[0].ArchivedAt).toBe("0001-01-01T00:00:00Z");
    expect(listing?.[1].ArchivedAt).toBe("2026-03-01T00:00:00Z");
    // The open itself stays the live view.
    expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
    expect(useChatStore.getState().activeGroupID).toBe("g1");
  });

  it("a failed listing fetch keeps the current listing (keep-going) and the open still lands", async () => {
    mockedClient.groups.threads.mockRejectedValueOnce(
      new Error("group threads: store unavailable")
    );

    await openGroup();

    // The open itself is untouched — keep-going, the refreshGroups contract.
    expect(useChatStore.getState().activeGroupID).toBe("g1");
    expect(useChatStore.getState().error).toBeNull();
    expect(useChatStore.getState().groupThreads["g1"]).toBeUndefined();
  });

  it("startGroupThread refreshes the listing and lands on the fresh live thread", async () => {
    await openGroup();

    // The mint: an untitled successor (design D5/D9), and the post-start
    // listing reads the archived old chapter behind the new live one.
    mockedClient.groups.startThread.mockResolvedValueOnce(
      threadRow("th-2")
    );
    groupThreadsListing = [
      threadRow("th-2"),
      threadRow("th-live", "2026-03-02T00:00:00Z", "first question"),
    ];
    // The successor's transcript pages EMPTY — TranscriptPage is
    // live-scoped, and nothing has landed in the new chapter yet.
    groupLivePage = [];

    await useChatStore.getState().startGroupThread("g1");

    expect(mockedClient.groups.startThread).toHaveBeenCalledWith("g1");
    // The listing refreshed — the action's own refresh plus the landing
    // open's refetch, on top of the suite's initial open (the resume
    // precedent's refresh-then-landing pair).
    expect(mockedClient.groups.threads).toHaveBeenCalledTimes(3);
    expect(
      useChatStore
        .getState()
        .groupThreads["g1"].map((t: AgentGroupThread): string => t.ID)
    ).toEqual(["th-2", "th-live"]);
    // The conversation landed on the fresh live thread: the empty new
    // chapter, the live view restored.
    expect(useChatStore.getState().activeGroupID).toBe("g1");
    expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
    expect(useChatStore.getState().groupMessages).toEqual([]);
    expect(useChatStore.getState().entries).toEqual([]);
    expect(useChatStore.getState().loadingSession).toBe(false);
    expect(mockedClient.groups.transcriptPage).toHaveBeenLastCalledWith(
      "g1",
      0,
      TRANSCRIPT_PAGE_SIZE
    );
    // A success announces nothing — the landing IS the announcement.
    expect(useChatStore.getState().error).toBeNull();
  });

  it("a turn-in-flight refusal surfaces verbatim and mutates nothing", async () => {
    await openGroup();

    // The exact wrapped chain the groups service rejects with
    // (internal/groups/threads.go wrapping ErrStartBusyTurn).
    mockedClient.groups.startThread.mockRejectedValueOnce(
      new Error("start thread: a member turn is in flight")
    );

    const before = useChatStore.getState();

    await useChatStore.getState().startGroupThread("g1");

    // VERBATIM — the backend's reason, no sentinel surgery (the
    // resumeSession precedent).
    expect(useChatStore.getState().error).toBe(
      "start thread: a member turn is in flight"
    );
    // NOTHING moved: the listing was not refetched, the view stayed.
    expect(mockedClient.groups.threads).toHaveBeenCalledTimes(1);
    const after = useChatStore.getState();

    expect(after.activeGroupID).toBe(before.activeGroupID);
    expect(after.viewedGroupThreadID).toBe(before.viewedGroupThreadID);
    expect(after.groupMessages).toBe(before.groupMessages);
    expect(after.groupThreads).toBe(before.groupThreads);
  });

  it("a task-in-flight refusal surfaces verbatim and mutates nothing", async () => {
    await openGroup();

    mockedClient.groups.startThread.mockRejectedValueOnce(
      new Error("start thread: a group task is in flight")
    );

    const before = useChatStore.getState();

    await useChatStore.getState().startGroupThread("g1");

    expect(useChatStore.getState().error).toBe(
      "start thread: a group task is in flight"
    );
    expect(mockedClient.groups.threads).toHaveBeenCalledTimes(1);
    expect(useChatStore.getState().groupMessages).toBe(
      before.groupMessages
    );
    expect(useChatStore.getState().groupThreads).toBe(before.groupThreads);
  });

  it("deleteGroupThread removes an archived chapter, refreshes the listing, and leaves the live view alone", async () => {
    await openGroup();

    groupThreadsListing = [threadRow("th-live")];

    await useChatStore.getState().deleteGroupThread("g1", "th-arch-1");

    expect(mockedClient.groups.deleteGroupThread).toHaveBeenCalledWith(
      "th-arch-1"
    );
    // The listing refreshed; the row is gone.
    expect(mockedClient.groups.threads).toHaveBeenCalledTimes(2);
    expect(
      useChatStore
        .getState()
        .groupThreads["g1"].map((t: AgentGroupThread): string => t.ID)
    ).toEqual(["th-live"]);
    // The view never moved: the live thread stays open exactly as viewed —
    // the landing guard (the VIEWED-thread check) never fired, so no
    // transcript repagination ran.
    expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
    expect(useChatStore.getState().activeGroupID).toBe("g1");
    expect(mockedClient.groups.transcriptPage).toHaveBeenCalledTimes(1);
    expect(useChatStore.getState().error).toBeNull();
  });

  it("a live-thread delete refusal surfaces verbatim and mutates nothing", async () => {
    await openGroup();

    // The store's refusal chain (internal/store/sqlite/agentgroups.go
    // wrapping store.ErrLiveThread) through the service's two wrappers.
    mockedClient.groups.deleteGroupThread.mockRejectedValueOnce(
      new Error(
        "delete group thread: delete group thread: delete group thread th-live: live thread"
      )
    );

    const before = useChatStore.getState();

    await useChatStore.getState().deleteGroupThread("g1", "th-live");

    expect(useChatStore.getState().error).toBe(
      "delete group thread: delete group thread: delete group thread th-live: live thread"
    );
    // NOTHING moved — no listing refresh, no view change.
    expect(mockedClient.groups.threads).toHaveBeenCalledTimes(1);
    expect(useChatStore.getState().groupThreads).toBe(before.groupThreads);
    expect(useChatStore.getState().groupMessages).toBe(
      before.groupMessages
    );
  });

  it("deleting the viewed archived thread lands on the group's live thread", async () => {
    await openGroup();

    // The archived chapter is open read-only (the banner's state).
    await useChatStore.getState().openGroupThread("g1", "th-arch-1");
    expect(useChatStore.getState().viewedGroupThreadID).toBe("th-arch-1");

    groupThreadsListing = [threadRow("th-live")];

    await useChatStore.getState().deleteGroupThread("g1", "th-arch-1");

    expect(mockedClient.groups.deleteGroupThread).toHaveBeenCalledWith(
      "th-arch-1"
    );
    // The landing is the LIVE thread — the deleteSession rule mirrored:
    // the read-only marker cleared, the live transcript repaginated.
    expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
    expect(useChatStore.getState().activeGroupID).toBe("g1");
    expect(mockedClient.groups.transcriptPage).toHaveBeenCalledTimes(2);
    expect(mockedClient.groups.transcriptPage).toHaveBeenLastCalledWith(
      "g1",
      0,
      TRANSCRIPT_PAGE_SIZE
    );
    expect(useChatStore.getState().groupMessages).toEqual(groupLivePage);
    expect(useChatStore.getState().error).toBeNull();
  });

  it("openGroupThread pages the archived chapter into the read-only view", async () => {
    await openGroup();

    await useChatStore.getState().openGroupThread("g1", "th-arch-1");

    expect(mockedClient.groups.groupThreadTranscript).toHaveBeenCalledWith(
      "th-arch-1",
      0,
      TRANSCRIPT_PAGE_SIZE
    );
    // The marker names the read-only view — the archived banner's source.
    expect(useChatStore.getState().viewedGroupThreadID).toBe("th-arch-1");
    expect(useChatStore.getState().activeGroupID).toBe("g1");
    // The chapter's rows mapped into the shared entries (the same fold the
    // live open uses), and the windowing cursor tracks the page.
    expect(useChatStore.getState().groupMessages).toEqual(groupArchivedPage);
    expect(
      useChatStore.getState().entries.map((e: Entry): string => e.kind)
    ).toEqual(["user", "assistant"]);
    expect(useChatStore.getState().oldestSeq).toBeNull();
    expect(useChatStore.getState().loadingSession).toBe(false);
  });

  it("a live append stands down while the archived chapter is browsed", async () => {
    await openGroup();
    await useChatStore.getState().openGroupThread("g1", "th-arch-1");

    // A webhook delivery lands on the LIVE thread while the user reads the
    // archive: the read-only view must not fold it.
    await act(async () => {
      groupHandlers.get("g1")?.({
        kind: "message-appended",
        messageId: "live-9",
        seq: 99,
        message: groupMessageRow({
          MessageID: "live-9",
          Seq: 99,
          AuthorKind: "agent",
          AuthorAgentID: "a1",
          Payload: JSON.stringify({ text: "a live reply" }),
        }),
      });
    });

    expect(useChatStore.getState().groupMessages).toEqual(groupArchivedPage);
    expect(useChatStore.getState().viewedGroupThreadID).toBe("th-arch-1");

    // Going back to live is the existing open path: the marker clears and
    // the live transcript repaginates.
    await useChatStore.getState().openGroup("g1");

    expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
    expect(useChatStore.getState().groupMessages).toEqual(groupLivePage);
    expect(mockedClient.groups.groupThreadTranscript).toHaveBeenCalledTimes(1);
  });

  it("the archived view's load-earlier pages the SAME thread, not the live one", async () => {
    // A full page (the window's size) so the cursor survives the open —
    // the archived chapter has more history to page back through.
    groupArchivedPage = Array.from({ length: TRANSCRIPT_PAGE_SIZE }, (_, i) =>
      groupMessageRow({
        MessageID: `am${i}`,
        Seq: i + 10,
        ThreadID: "th-arch-1",
      })
    );

    await openGroup();
    await useChatStore.getState().openGroupThread("g1", "th-arch-1");

    expect(useChatStore.getState().oldestSeq).toBe(10);

    groupArchivedPage = [
      groupMessageRow({ MessageID: "am-old", Seq: 8, ThreadID: "th-arch-1" }),
    ];

    await useChatStore.getState().loadEarlier();

    // The fetch routed by the marker: GroupThreadTranscript with the
    // cursor, TranscriptPage untouched since the open.
    expect(mockedClient.groups.groupThreadTranscript).toHaveBeenLastCalledWith(
      "th-arch-1",
      10,
      TRANSCRIPT_PAGE_SIZE
    );
    expect(mockedClient.groups.transcriptPage).toHaveBeenCalledTimes(1);
    // The older rows PREPENDED — 60 + 1 rows, and the short page ends the
    // chapter's history (the cursor clears).
    expect(useChatStore.getState().groupMessages).toHaveLength(
      TRANSCRIPT_PAGE_SIZE + 1
    );
    expect(useChatStore.getState().oldestSeq).toBeNull();
    expect(useChatStore.getState().loadingEarlier).toBe(false);
  });

  it("/new with a group open routes into the start flow — the archive path stays out", async () => {
    await openGroup();

    mockedClient.groups.startThread.mockResolvedValueOnce(threadRow("th-2"));
    groupThreadsListing = [
      threadRow("th-2"),
      threadRow("th-live", "2026-03-02T00:00:00Z", "first question"),
    ];
    groupLivePage = [];

    await useChatStore.getState().newChat();

    // The GROUP path ran…
    expect(mockedClient.groups.startThread).toHaveBeenCalledWith("g1");
    // …and the AGENT path never did.
    expect(mockedClient.chat.startSession).not.toHaveBeenCalled();
    // The same landing the start action produces.
    expect(useChatStore.getState().viewedGroupThreadID).toBeNull();
    expect(useChatStore.getState().groupMessages).toEqual([]);
    expect(useChatStore.getState().error).toBeNull();
  });

  it("/new with a group open surfaces a refusal verbatim and the archive path stays out", async () => {
    await openGroup();

    mockedClient.groups.startThread.mockRejectedValueOnce(
      new Error("start thread: a member turn is in flight")
    );

    const before = useChatStore.getState();

    await useChatStore.getState().newChat();

    expect(useChatStore.getState().error).toBe(
      "start thread: a member turn is in flight"
    );
    expect(mockedClient.chat.startSession).not.toHaveBeenCalled();
    expect(mockedClient.groups.threads).toHaveBeenCalledTimes(1);
    expect(useChatStore.getState().activeGroupID).toBe(
      before.activeGroupID
    );
    expect(useChatStore.getState().groupMessages).toBe(
      before.groupMessages
    );
  });

  it("/new with an agent open keeps the agent path — the mint, not the group path", async () => {
    // The default reset store: agent a1 active, no group open.
    const fresh = { ...row("fresh-9"), Title: "" };
    mockedClient.chat.startSession.mockResolvedValueOnce(fresh);
    mockedClient.chat.allSessions.mockResolvedValueOnce([fresh]);

    await useChatStore.getState().newChat();

    expect(mockedClient.chat.startSession).toHaveBeenCalledWith("a1");
    expect(mockedClient.groups.startThread).not.toHaveBeenCalled();
    expect(useChatStore.getState().activeSessionID).toBe("fresh-9");
  });
});
