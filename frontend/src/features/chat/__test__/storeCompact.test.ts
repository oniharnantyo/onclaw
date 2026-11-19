/**
 * Chat store /compact tests (add-manual-compaction task 2.1, design D3):
 * the compactSession action — the open session compacts through
 * client.chat.compactSession and resolves true with no announcement (the
 * transcript's compaction marker IS the success notice); the two refusals
 * surface their sentinel sentence alone (the plumbing prefix stripped, the
 * archive guard's matching precedent), unrecognized failures surface raw,
 * the quiet no-op surfaces the backend's note, and the session-less state
 * answers without a roundtrip. Every failure path resolves false and
 * touches no view state, so the composer's draft survives.
 */
import { mockedSurface } from "./mockedSurface";
import { beforeEach, describe, expect, it, vi } from "vite-plus/test";

import type {
  Agent,
  Session,
  Skill,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type {
  ModelCapability,
  WorkspaceSkill,
} from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { Client } from "../../../lib/client";
import { useChatStore } from "../store";

const agents: Agent[] = [
  {
    ID: "a1",
    Name: "Scout",
    ProviderID: "prov",
    Model: "m-reasoning",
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
];

const capabilities: ModelCapability[] = [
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

function row(id: string): Session {
  return {
    ID: id,
    AgentID: "a1",
    Title: "",
    Model: "",
    Effort: "",
    CreatedAt: "2026-01-01T00:00:00Z",
    LastActivityAt: "2026-01-01T00:00:00Z",
    ArchivedAt: "0001-01-01T00:00:00Z",
    Preview: "",
  };
}

let sessions: Session[];

let workspaceSkills: WorkspaceSkill[] = [];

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
    archiveSession: MockFn;
    compactSession: MockFn;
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
  events: {
    onTurnsChanged: MockFn;
  };
};

function makeClient(): MockedClient {
  const c = {
    agents: {
      list: vi.fn(async () => agents),
      listWorkspaceSkills: vi.fn(
        async (_agentID: string): Promise<WorkspaceSkill[]> => workspaceSkills
      ),
    },
    chat: {
      sessions: vi.fn(async () => sessions),
      allSessions: vi.fn(async (): Promise<Session[]> => sessions),
      runningSessions: vi.fn(async (): Promise<string[]> => []),
      parkedSessions: vi.fn(async (): Promise<string[]> => []),
      createSession: vi.fn(),
      archiveSession: vi.fn(),
      compactSession: vi.fn(
        async (
          _sessionID: string
        ): Promise<{
          compacted: boolean;
          note: string;
        }> => ({ compacted: true, note: "" })
      ),
      send: vi.fn(async () => "turn-1"),
      // The compact flow never folds live events, so the handler capture
      // the event suites need is unnecessary here.
      subscribe: vi.fn(async (): Promise<() => void> => (): void => undefined),
      unsubscribe: vi.fn(async () => undefined),
      resync: vi.fn(async () => undefined),
      turnState: vi.fn(async () => ({ busy: false, turn_id: "" })),
      transcript: vi.fn(async () => []),
      transcriptPage: vi.fn(async (): Promise<SessionEvent[]> => []),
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
    // The store's connectRunningSessions wiring subscribes to turns:changed
    // (add-grouped-session-rail D2); this suite never wires it, so the
    // member only needs its shape.
    events: {
      onTurnsChanged: vi.fn((): (() => void) => (): void => undefined),
    },
  };

  // SAFETY: the literal mocks only the surface each suite exercises; the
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

// The transcript page's element type, derived from the client surface so
// the mock needs no extra import.
type SessionEvent = Parameters<
  NonNullable<Parameters<Client["chat"]["subscribe"]>[1]>
>[0];

function resetStore(): void {
  useChatStore.setState({
    agents,
    providers: [],
    skills: [],
    activeAgentID: "a1",
    sessions,
    activeSessionID: null,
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
  sessions = [row("s1")];
  workspaceSkills = [];
  resetStore();
});

describe("the store's /compact flow (add-manual-compaction design D3)", () => {
  it("compacts the open session, resolves true, and announces nothing", async () => {
    await useChatStore.getState().selectSession("s1");
    mockedClient.chat.compactSession.mockResolvedValueOnce({
      compacted: true,
      note: "compacted: the conversation was summarized",
    });

    const compacted = await useChatStore.getState().compactSession();

    expect(compacted).toBe(true);
    expect(mockedClient.chat.compactSession).toHaveBeenCalledWith("s1");
    // A success needs no error-slot announcement: the marker arriving
    // through the live stream IS the announcement.
    expect(useChatStore.getState().error).toBeNull();
  });

  it("a busy refusal surfaces the sentinel sentence alone and mutates nothing", async () => {
    await useChatStore.getState().selectSession("s1");
    // The exact wrapped chain the ChatService rejects with (the plumbing
    // prefix before the stable sentence).
    mockedClient.chat.compactSession.mockRejectedValueOnce(
      new Error("compact session s1: the session has a turn in flight")
    );

    const before = useChatStore.getState();
    const compacted = await useChatStore.getState().compactSession();

    expect(compacted).toBe(false);
    expect(useChatStore.getState().error).toBe(
      "the session has a turn in flight"
    );
    // NOTHING moved: the viewed session stays open exactly as it was.
    const after = useChatStore.getState();

    expect(after.activeSessionID).toBe("s1");
    expect(after.sessions).toBe(before.sessions);
    expect(after.entries).toBe(before.entries);
    expect(after.busy).toBe(before.busy);
    expect(after.queue).toBe(before.queue);
  });

  it("a pending-approval refusal surfaces the parked command and mutates nothing", async () => {
    await useChatStore.getState().selectSession("s1");
    mockedClient.chat.compactSession.mockRejectedValueOnce(
      new Error(
        'compact session s1: the session is waiting on a pending approval: awaiting approval of "rm -rf /tmp/x"'
      )
    );

    const compacted = await useChatStore.getState().compactSession();

    expect(compacted).toBe(false);
    expect(useChatStore.getState().error).toBe(
      'the session is waiting on a pending approval: awaiting approval of "rm -rf /tmp/x"'
    );
    expect(useChatStore.getState().activeSessionID).toBe("s1");
  });

  it("an unexpected failure surfaces raw and mutates nothing", async () => {
    await useChatStore.getState().selectSession("s1");
    mockedClient.chat.compactSession.mockRejectedValueOnce(
      new Error("summarizer exploded")
    );

    const compacted = await useChatStore.getState().compactSession();

    expect(compacted).toBe(false);
    expect(useChatStore.getState().error).toBe("summarizer exploded");
    expect(useChatStore.getState().activeSessionID).toBe("s1");
  });

  it("the quiet no-op surfaces the backend's note and resolves false", async () => {
    await useChatStore.getState().selectSession("s1");
    mockedClient.chat.compactSession.mockResolvedValueOnce({
      compacted: false,
      note: "nothing to compact yet",
    });

    const compacted = await useChatStore.getState().compactSession();

    expect(compacted).toBe(false);
    expect(mockedClient.chat.compactSession).toHaveBeenCalledWith("s1");
    expect(useChatStore.getState().error).toBe("nothing to compact yet");
  });

  it("with no open session the note surfaces without a roundtrip", async () => {
    // The fresh-chat state: an agent is open, the send path has not minted
    // a thread yet.
    const compacted = await useChatStore.getState().compactSession();

    expect(compacted).toBe(false);
    expect(mockedClient.chat.compactSession).not.toHaveBeenCalled();
    expect(useChatStore.getState().error).toBe("nothing to compact yet");
  });
});
