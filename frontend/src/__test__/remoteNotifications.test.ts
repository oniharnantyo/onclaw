/**
 * Module tests for the client-side browser notifications (add-remote-
 * notifications tasks 1.4, 3.2): category filtering per the synced settings
 * (each category and the master switch on/off), foreground suppression (the
 * viewed conversation stays quiet while the tab is visible), click-through
 * targeting (session and group paths, tab focus first), burst stacking via
 * the per-conversation tag, the permission lifecycle (granted/denied/
 * unsupported), and the server-mode parity scenario — the same trigger
 * through the event flow a server build serves, honoring categories and
 * suppression with no native notifier client-side. The lib client is mocked
 * wholesale; the chat and nav stores are real.
 */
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
  AgentGroup,
  AgentGroupTask,
  NotificationSettings,
  Session,
} from "../../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type { ScheduleView } from "../../bindings/github.com/oniharnantyo/buddies/internal/scheduler/models";
import type {
  GroupEvent,
  SchedulesChangedEvent,
  TurnsChangedEvent,
} from "../lib/events";
import type { Client } from "../lib/client";
import { client } from "../lib/client";
import { useChatStore } from "../features/chat/store";
import { useNavStore } from "../stores/nav";

type MockFn = ReturnType<typeof vi.fn>;

/**
 * The fake Web Notifications API: permission and requestPermission are
 * static (the real surface), and instances record what the module built so
 * tests assert title/body/tag and drive onclick.
 */
class FakeNotification {
  static permission: string = "granted";
  static requestPermission: MockFn = vi.fn(
    async (): Promise<string> => FakeNotification.permission
  );
  static instances: FakeNotification[] = [];

  onclick: (() => void) | null = null;
  readonly body: string;
  readonly tag: string;

  constructor(
    readonly title: string,
    options?: { body?: string; tag?: string }
  ) {
    this.body = options?.body ?? "";
    this.tag = options?.tag ?? "";
    FakeNotification.instances.push(this);
  }

  static install(): void {
    // SAFETY: jsdom ships no Notification; defineProperty plants the fake
    // without fighting lib.dom's `typeof Notification` typing.
    Object.defineProperty(window, "Notification", {
      configurable: true,
      writable: true,
      value: FakeNotification,
    });
  }

  static uninstall(): void {
    Reflect.deleteProperty(window, "Notification");
  }

  static reset(): void {
    FakeNotification.permission = "granted";
    FakeNotification.instances = [];
    FakeNotification.requestPermission.mockClear();
  }

  /** Simulates the user activating the notification. */
  click(): void {
    this.onclick?.();
  }
}

// The mocked client shape: the Client surface this module touches, with
// vi.fn mock members.
type MockedClient = Client & {
  notifications: { getNotificationSettings: MockFn };
  events: {
    onTurnsChanged: MockFn;
    onSchedulesChanged: MockFn;
    onGroupsChanged: MockFn;
  };
  groups: {
    list: MockFn;
    onGroupEvent: MockFn;
    tasks: MockFn;
  };
  schedules: { get: MockFn };
  chat: { allSessions: MockFn };
  agents: { list: MockFn };
};

// SAFETY: the client module is mocked with vi.fn members above.
const mockedClient = client as MockedClient;

// The registered trigger handlers, captured from the subscription so tests
// fire events without the Wails runtime.
let turnsHandler: ((event: TurnsChangedEvent) => void) | null = null;

let schedulesHandler: ((event: SchedulesChangedEvent) => void) | null = null;

const groupHandlers = new Map<string, (event: GroupEvent) => void>();

// The fixture rows each mocked read serves.
let settingsRow: NotificationSettings;

let groupsResult: AgentGroup[] = [];

let tasksResult: AgentGroupTask[] = [];

let schedulesRow: ScheduleView;

let sessionsResult: Session[] = [];

let agentsResult: Agent[] = [];

vi.mock("../lib/client", () => ({
  client: {
    notifications: {
      getNotificationSettings: vi.fn(
        async (): Promise<NotificationSettings> => settingsRow
      ),
    },
    events: {
      onTurnsChanged: vi.fn(
        (h: (event: TurnsChangedEvent) => void): (() => void) => {
          turnsHandler = h;

          return (): void => {
            turnsHandler = null;
          };
        }
      ),
      onSchedulesChanged: vi.fn(
        (h: (event: SchedulesChangedEvent) => void): (() => void) => {
          schedulesHandler = h;

          return (): void => {
            schedulesHandler = null;
          };
        }
      ),
      onGroupsChanged: vi.fn((_h: () => void): (() => void) => {
        return (): void => undefined;
      }),
    },
    groups: {
      list: vi.fn(async (): Promise<AgentGroup[]> => groupsResult),
      onGroupEvent: vi.fn(
        (groupID: string, h: (event: GroupEvent) => void): (() => void) => {
          groupHandlers.set(groupID, h);

          return (): void => {
            groupHandlers.delete(groupID);
          };
        }
      ),
      tasks: vi.fn(async (): Promise<AgentGroupTask[]> => tasksResult),
    },
    schedules: {
      get: vi.fn(async (): Promise<ScheduleView> => schedulesRow),
    },
    chat: {
      allSessions: vi.fn(async (): Promise<Session[]> => sessionsResult),
    },
    agents: {
      list: vi.fn(async (): Promise<Agent[]> => agentsResult),
    },
  },
}));

import {
  clientNotificationsEnabled,
  disableClientNotifications,
  enableClientNotifications,
  refreshRemoteNotificationSettings,
  subscribeRemoteNotifications,
} from "../remoteNotifications";
import type { Unsubscribe } from "../lib/transport";

const TOGGLE_KEY = "buddies.remoteNotifications";

function makeSettings(
  patch: Partial<NotificationSettings> = {}
): NotificationSettings {
  return {
    Enabled: true,
    Turns: true,
    Attention: true,
    Schedules: true,
    Groups: true,
    UpdatedAt: "2026-01-01T00:00:00Z",
    ...patch,
  };
}

function session(id: string, agentID: string): Session {
  return {
    ID: id,
    AgentID: agentID,
    Title: id,
    Model: "",
    Effort: "",
    CreatedAt: "2026-01-01T00:00:00Z",
    LastActivityAt: "2026-01-01T00:00:00Z",
    ArchivedAt: "0001-01-01T00:00:00Z",
    Preview: "",
  };
}

function agent(id: string, name: string): Agent {
  return {
    ID: id,
    Name: name,
    ProviderID: "prov",
    Model: "m",
    Effort: "",
    Slug: id,
    Description: "",
    Brief: "",
    Avatar: null,
    SubagentsEnabled: false,
    PromptsStatus: "ready",
    PromptsError: "",
    ContextWindow: 0,
    Temperature: 0,
    MaxTokens: 0,
    Tools: null,
    Skills: null,
    MCPServers: null,
    CreatedAt: "2026-01-01T00:00:00Z",
    UpdatedAt: "2026-01-01T00:00:00Z",
  };
}

function group(id: string, name: string): AgentGroup {
  return {
    ID: id,
    Name: name,
    Title: name,
    Instructions: "",
    LeadAgentID: null,
    Archived: false,
    Revision: 1,
    CreatedAt: "2026-01-01T00:00:00Z",
    UpdatedAt: "2026-01-01T00:00:00Z",
  };
}

function task(groupID: string, taskID: string, state: string): AgentGroupTask {
  return {
    TaskID: taskID,
    GroupID: groupID,
    ParentTaskID: null,
    RootTaskID: taskID,
    OwnerAgentID: null,
    RequestMessageID: "m1",
    Instruction: "do it",
    ExpectedResult: "",
    State: state,
    StopReason: null,
    Revision: 1,
    AssignmentCount: 1,
    Error: null,
  };
}

function scheduleView(patch: Partial<ScheduleView> = {}): ScheduleView {
  return {
    id: "sc1",
    name: "Nightly",
    agentId: "a1",
    prompt: "run",
    cron: "@daily",
    description: "every day",
    enabled: true,
    nextFireAt: null,
    lastRunAt: null,
    lastRunStatus: "",
    lastRunError: "",
    lastRunSessionId: "",
    createdAt: "2026-01-01T00:00:00Z",
    updatedAt: "2026-01-01T00:00:00Z",
    ...patch,
  };
}

/** Drains the module's async chains (settings read, group listing, title
 * resolution) — microtasks flush before a zero timer fires. */
const flush = (): Promise<void> =>
  new Promise((resolve: () => void) => setTimeout(resolve, 0));

/** Subscribes and waits for the settings snapshot to land. */
async function start(): Promise<Unsubscribe> {
  const off = subscribeRemoteNotifications();

  await flush();

  return off;
}

/** Fires one turns:changed terminal and drains the delivery chain. */
async function fireTurn(
  sessionID: string,
  busy: boolean = false
): Promise<void> {
  turnsHandler?.({ sessionId: sessionID, busy });
  await flush();
}

describe("remoteNotifications categories", () => {
  beforeEach(() => {
    FakeNotification.install();
    FakeNotification.reset();
    window.localStorage.clear();
    // The enabled client is the default posture here; the toggle-off test
    // removes the key explicitly.
    window.localStorage.setItem(TOGGLE_KEY, "true");
    turnsHandler = null;
    schedulesHandler = null;
    groupHandlers.clear();
    settingsRow = makeSettings();
    groupsResult = [];
    tasksResult = [];
    schedulesRow = scheduleView();
    sessionsResult = [];
    agentsResult = [];
    useChatStore.setState({
      activeAgentID: null,
      activeSessionID: null,
      activeGroupID: null,
    });
    useNavStore.setState({ menu: "chat", chatTarget: null });
  });

  it("constructs a browser notification for a turn terminal, naming the agent", async () => {
    sessionsResult = [session("s1", "a1")];
    agentsResult = [agent("a1", "Scout")];
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(1);
    expect(FakeNotification.instances[0].title).toBe("Scout");
    expect(FakeNotification.instances[0].body).toBe("Turn finished.");
    expect(FakeNotification.instances[0].tag).toBe("s1");
    off();
  });

  it("falls back to the route label when the listings fail", async () => {
    mockedClient.chat.allSessions.mockRejectedValueOnce(
      new Error("bridge unavailable")
    );
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(1);
    expect(FakeNotification.instances[0].title).toBe("Session");
    off();
  });

  it("stays silent when the Turns category is disabled", async () => {
    settingsRow = makeSettings({ Turns: false });
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("stays silent when the master switch is off", async () => {
    settingsRow = makeSettings({ Enabled: false });
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("treats a turn claim (busy=true) as no signal", async () => {
    const off = await start();

    await fireTurn("s1", true);

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("stays silent while the client toggle is off", async () => {
    window.localStorage.removeItem(TOGGLE_KEY);
    // No stored toggle: the client has never been enabled.
    expect(clientNotificationsEnabled()).toBe(false);
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("stays silent without granted permission", async () => {
    FakeNotification.permission = "denied";
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("stays silent when the browser lacks the notification API", async () => {
    FakeNotification.uninstall();
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("notifies a missed fire under the Schedules category", async () => {
    schedulesRow = scheduleView({ lastRunStatus: "missed" });
    const off = await start();

    schedulesHandler?.({ scheduleId: "sc1", sessionId: "", agentId: "" });
    await flush();

    expect(FakeNotification.instances).toHaveLength(1);
    expect(FakeNotification.instances[0].title).toBe("Nightly");
    expect(FakeNotification.instances[0].body).toBe("missed");
    expect(FakeNotification.instances[0].tag).toBe("sc1");
    off();
  });

  it("carries the failure reason for a failed fire", async () => {
    schedulesRow = scheduleView({
      lastRunStatus: "failed",
      lastRunError: "agent gone",
    });
    const off = await start();

    schedulesHandler?.({ scheduleId: "sc1", sessionId: "", agentId: "" });
    await flush();

    expect(FakeNotification.instances[0].body).toBe("failed\nagent gone");
    off();
  });

  it("stays silent for a ran fire or a roster mutation", async () => {
    schedulesRow = scheduleView({ lastRunStatus: "ran" });
    const off = await start();

    schedulesHandler?.({
      scheduleId: "sc1",
      sessionId: "s9",
      agentId: "",
    });
    await flush();

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("notifies a reported group task terminal, naming the group", async () => {
    groupsResult = [group("g1", "Rally")];
    tasksResult = [task("g1", "t1", "completed")];
    const off = await start();

    // The rebuild subscribes each listed group's channel.
    const handler = groupHandlers.get("g1");
    expect(handler).toBeTruthy();

    handler?.({ kind: "task-updated", taskId: "t1" });
    await flush();

    expect(FakeNotification.instances).toHaveLength(1);
    expect(FakeNotification.instances[0].title).toBe("Rally");
    expect(FakeNotification.instances[0].body).toBe("completed");
    expect(FakeNotification.instances[0].tag).toBe("g1");
    off();
  });

  it("stays silent for non-terminal group task states", async () => {
    groupsResult = [group("g1", "Rally")];
    tasksResult = [task("g1", "t1", "running")];
    const off = await start();

    groupHandlers.get("g1")?.({ kind: "task-updated", taskId: "t1" });
    await flush();

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("carries the error detail for a failed group task", async () => {
    groupsResult = [group("g1", "Rally")];
    const failed = task("g1", "t1", "failed");
    failed.Error = "tool exploded";
    tasksResult = [failed];
    const off = await start();

    groupHandlers.get("g1")?.({ kind: "task-updated", taskId: "t1" });
    await flush();

    expect(FakeNotification.instances[0].body).toBe("failed\ntool exploded");
    off();
  });

  it("detaches every trigger on unsubscribe", async () => {
    groupsResult = [group("g1", "Rally")];
    const off = await start();

    off();

    expect(turnsHandler).toBeNull();
    expect(schedulesHandler).toBeNull();
    expect(groupHandlers.has("g1")).toBe(false);
  });
});

describe("remoteNotifications suppression", () => {
  beforeEach(() => {
    FakeNotification.install();
    FakeNotification.reset();
    window.localStorage.setItem(TOGGLE_KEY, "true");
    settingsRow = makeSettings();
    sessionsResult = [session("s1", "a1")];
    agentsResult = [agent("a1", "Scout")];
    useChatStore.setState({
      activeAgentID: null,
      activeSessionID: null,
      activeGroupID: null,
    });
  });

  it("suppresses the conversation the tab is viewing while visible", async () => {
    useChatStore.setState({ activeSessionID: "s1" });
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(0);

    // A different conversation still delivers.
    await fireTurn("s2");

    expect(FakeNotification.instances).toHaveLength(1);
    off();
  });

  it("suppresses the viewed group like the desktop rule", async () => {
    window.localStorage.setItem(TOGGLE_KEY, "true");
    groupsResult = [group("g1", "Rally")];
    tasksResult = [task("g1", "t1", "completed")];
    useChatStore.setState({ activeGroupID: "g1" });
    const off = await start();

    groupHandlers.get("g1")?.({ kind: "task-updated", taskId: "t1" });
    await flush();

    expect(FakeNotification.instances).toHaveLength(0);
    off();
  });

  it("delivers for the viewed conversation when the tab is hidden", async () => {
    useChatStore.setState({ activeSessionID: "s1" });
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      value: "hidden",
    });
    const off = await start();

    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(1);
    off();
  });

  afterEach(() => {
    // Restore jsdom's visible default for the later describes.
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      value: "visible",
    });
  });
});

describe("remoteNotifications click-through", () => {
  beforeEach(() => {
    FakeNotification.install();
    FakeNotification.reset();
    window.localStorage.setItem(TOGGLE_KEY, "true");
    settingsRow = makeSettings();
    sessionsResult = [session("s1", "a1")];
    agentsResult = [agent("a1", "Scout")];
    useChatStore.setState({
      activeAgentID: null,
      activeSessionID: null,
      activeGroupID: null,
    });
    useNavStore.setState({ menu: "settings", chatTarget: null });
    vi.spyOn(window, "focus").mockImplementation(() => {});
  });

  it("focuses the tab and opens the session for a turn notification", async () => {
    const off = await start();

    await fireTurn("s1");

    FakeNotification.instances[0].click();
    await flush();

    expect(window.focus).toHaveBeenCalled();
    expect(useNavStore.getState().menu).toBe("chat");
    expect(useNavStore.getState().chatTarget).toEqual({
      agentID: "a1",
      sessionID: "s1",
    });
    off();
  });

  it("opens the group for a group task notification", async () => {
    groupsResult = [group("g1", "Rally")];
    tasksResult = [task("g1", "t1", "completed")];
    const off = await start();

    groupHandlers.get("g1")?.({ kind: "task-updated", taskId: "t1" });
    await flush();

    FakeNotification.instances[0].click();
    await flush();

    expect(window.focus).toHaveBeenCalled();
    expect(useNavStore.getState().chatTarget).toEqual({ groupID: "g1" });
    off();
  });

  it("navigates nowhere for a schedule notification with no fire session", async () => {
    schedulesRow = scheduleView({ lastRunStatus: "missed" });
    const off = await start();

    schedulesHandler?.({ scheduleId: "sc1", sessionId: "", agentId: "" });
    await flush();

    FakeNotification.instances[0].click();
    await flush();

    expect(window.focus).toHaveBeenCalled();
    expect(useNavStore.getState().chatTarget).toBeNull();
    off();
  });
});

describe("remoteNotifications burst stacking", () => {
  beforeEach(() => {
    FakeNotification.install();
    FakeNotification.reset();
    window.localStorage.setItem(TOGGLE_KEY, "true");
    settingsRow = makeSettings();
    sessionsResult = [session("s1", "a1"), session("s2", "a1")];
    agentsResult = [agent("a1", "Scout")];
    useChatStore.setState({
      activeAgentID: null,
      activeSessionID: null,
      activeGroupID: null,
    });
  });

  it("reuses one tag per conversation so bursts stack", async () => {
    const off = await start();

    await fireTurn("s1");
    await fireTurn("s1");
    await fireTurn("s2");

    expect(FakeNotification.instances).toHaveLength(3);
    expect(FakeNotification.instances[0].tag).toBe("s1");
    expect(FakeNotification.instances[1].tag).toBe("s1");
    expect(FakeNotification.instances[2].tag).toBe("s2");
    off();
  });
});

describe("remoteNotifications permission lifecycle", () => {
  beforeEach(() => {
    FakeNotification.install();
    FakeNotification.reset();
    window.localStorage.clear();
  });

  it("requests permission on first enable and persists the granted toggle", async () => {
    const state = await enableClientNotifications();

    expect(state).toBe("granted");
    expect(FakeNotification.requestPermission).toHaveBeenCalledTimes(1);
    expect(window.localStorage.getItem(TOGGLE_KEY)).toBe("true");
    expect(clientNotificationsEnabled()).toBe(true);
  });

  it("stays off and reports denied without persisting", async () => {
    FakeNotification.permission = "denied";

    const state = await enableClientNotifications();

    expect(state).toBe("denied");
    expect(window.localStorage.getItem(TOGGLE_KEY)).toBeNull();
    expect(clientNotificationsEnabled()).toBe(false);
  });

  it("reports unsupported without ever requesting permission", async () => {
    FakeNotification.uninstall();

    const state = await enableClientNotifications();

    expect(state).toBe("unsupported");
    expect(FakeNotification.requestPermission).not.toHaveBeenCalled();
    expect(window.localStorage.getItem(TOGGLE_KEY)).toBeNull();
  });

  it("disable clears the stored toggle without touching permission", async () => {
    await enableClientNotifications();

    disableClientNotifications();

    expect(clientNotificationsEnabled()).toBe(false);
    expect(FakeNotification.requestPermission).toHaveBeenCalledTimes(1);
  });
});

describe("remoteNotifications server-mode parity", () => {
  beforeEach(() => {
    FakeNotification.install();
    FakeNotification.reset();
    window.localStorage.setItem(TOGGLE_KEY, "true");
    sessionsResult = [session("s1", "a1")];
    agentsResult = [agent("a1", "Scout")];
    useChatStore.setState({
      activeAgentID: null,
      activeSessionID: null,
      activeGroupID: null,
    });
    useNavStore.setState({ menu: "chat", chatTarget: null });
  });

  // Task 3.2: against the server build there is no native notifier — the
  // tab is the only delivery site. The same trigger arrives through the
  // same event channel the gateway serves, the synced settings row (read
  // through the same bound settings surface) decides the categories, and
  // the viewed-conversation suppression applies unchanged.
  it("raises browser notifications from the server build's event flow, honoring categories and suppression", async () => {
    settingsRow = makeSettings({ Turns: false });
    const off = await start();

    // Category off: the synced row keeps the tab silent…
    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(0);

    // …the pane's save path refreshes the snapshot and the category
    // applies live (the engine's save-path cache refresh, client-side)…
    settingsRow = makeSettings();
    await refreshRemoteNotificationSettings();
    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(1);
    expect(FakeNotification.instances[0].title).toBe("Scout");

    // …and the viewed conversation stays quiet, like the desktop.
    useChatStore.setState({ activeSessionID: "s1" });
    await fireTurn("s1");

    expect(FakeNotification.instances).toHaveLength(1);
    off();
  });
});
