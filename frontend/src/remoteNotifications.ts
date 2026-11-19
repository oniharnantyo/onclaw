/**
 * Client-side browser notifications for remote clients (add-remote-
 * notifications tasks 1.1–1.3, design D1–D5): the browser tab raises its own
 * Web Notifications from the gateway events it already receives — the host's
 * notifier stays whatever it is (native on desktop, the deliberate no-op on
 * server; D1), and no event, route, or binding is added for this feature.
 *
 * Trigger mapping — the desktop engine's categories (internal/notifications
 * engine.go) onto the frontend's existing event surface:
 * - Turns: `turns:changed` with busy=false, the turn-terminal flip (a claim,
 *   busy=true, is not a signal).
 * - Schedules: `schedules:changed`, mirroring the desktop's schedule-change
 *   listener (internal/cli/notifications_wiring.go): the just-recorded row's
 *   last-run status decides — missed and failed notify (the failure reason
 *   rides the body), ran fires report through their session's turn completion
 *   instead, and plain roster mutations read a non-trigger status.
 * - Groups: per-group `group:<id>:event` task-updated events whose committed
 *   task row reached a reported terminal (completed, failed, paused) — the
 *   client-side mirror of the desktop's notifyingGroupsEvents wrapper, which
 *   reads the committed row at event time because the payload carries no
 *   task state. Group subscriptions rebuild on `groups:changed`.
 * - Attention: NO frontend event exists for attention parks (parks fire no
 *   turn transition — internal/agents/manager_impl.go — and no services
 *   event carries them), so the Attention category has no remote trigger
 *   yet; the desktop delivers it natively. This is the change's reported
 *   missing event, not a silent omission.
 *
 * Category filtering reads the synced NotificationSettings singleton (D2 —
 * the same row the desktop honors), cached at subscribe and refreshed on the
 * settings pane's save path (refreshRemoteNotificationSettings, the client
 * mirror of the engine's save-path cache refresh). Foreground suppression
 * mirrors the desktop rule exactly (D3): a candidate is dropped only when
 * the tab is visible AND the chat store's viewed conversation matches the
 * candidate's route — suppression requires positive knowledge. Construction
 * sticks to the Web Notifications common subset (D5): title, body, and a
 * per-conversation `tag` for burst stacking; no actions, no buttons, no
 * icons.
 *
 * Delivery gates, all required: the browser implements the API
 * (`"Notification" in window`), permission is granted, the client-local
 * toggle is on, the synced settings deliver the category, and the candidate
 * is not suppressed. Every client call is best-effort and silent (D3's
 * degradation posture): a missing surface or a failed read stays quiet —
 * in-app indicators already exist and keep working; no error is ever
 * surfaced for a notification attempt.
 */
import type {
  Agent,
  AgentGroupTask,
  NotificationSettings,
  Session,
} from "../bindings/github.com/oniharnantyo/buddies/internal/store/models";
import type {
  GroupEvent,
  SchedulesChangedEvent,
  TurnsChangedEvent,
} from "./lib/events";
import { useChatStore } from "./features/chat/store";
import { client } from "./lib/client";
import type { Unsubscribe } from "./lib/transport";
import { openConversation } from "./notificationOpen";

/** The client-local toggle's storage key (the `buddies.*` preference
 * pattern; deliberately NOT part of the synced NotificationSettings row —
 * the spec keeps this toggle client-side beside the synced settings). */
const TOGGLE_KEY = "buddies.remoteNotifications";

/** The notification categories, named by their NotificationSettings fields. */
type Category = "Turns" | "Attention" | "Schedules" | "Groups";

/** Where a notification routes on click: the desktop engine's Route pair. */
interface Route {
  kind: "session" | "group";
  id: string;
}

/** The browser's notification permission as this client sees it. */
export type RemotePermissionState =
  | "granted"
  | "denied"
  | "default"
  | "unsupported";

/** The cached synced-settings snapshot; null silences until the next read. */
let settings: NotificationSettings | null = null;

/** The live per-group event subscriptions, rebuilt on `groups:changed`. */
let groupUnsubscribes: Unsubscribe[] = [];

/** Group display names cached at subscription rebuild time (the desktop's
 * group name resolver), falling back to the route kind's label. */
const groupNames = new Map<string, string>();

/**
 * The Notification constructor when the browser implements the API, else
 * null. The feature test is the unsupported-browser gate (spec: behave as
 * denied, with no error and no repeated permission requests).
 */
function notificationAPI(): typeof Notification | null {
  return "Notification" in window ? window.Notification : null;
}

/**
 * Reads the browser's notification permission honestly; a browser without
 * the API reports "unsupported".
 */
export function remotePermissionState(): RemotePermissionState {
  const api = notificationAPI();

  if (api === null) return "unsupported";

  return api.permission;
}

/**
 * The client-local toggle's stored intent. A storage failure reads as off —
 * the toggle never blocks anything on a wedged storage (silent degradation).
 */
export function clientNotificationsEnabled(): boolean {
  try {
    return window.localStorage.getItem(TOGGLE_KEY) === "true";
  } catch {
    return false;
  }
}

function storeToggle(on: boolean): void {
  try {
    window.localStorage.setItem(TOGGLE_KEY, on ? "true" : "false");
  } catch {
    // Silent: a wedged storage keeps the session's in-memory state honest
    // (the toggle re-renders from the request's outcome) and nothing more.
  }
}

/**
 * Enables client notifications: on the first enable this asks the browser
 * for notification permission (spec: request on first enable) and persists
 * the toggle only when granted. Denied and unsupported resolve honestly
 * without persisting — the caller shows the state; no error is surfaced and
 * no repeated dialog can loop (browsers answer an already-denied request
 * immediately).
 */
export async function enableClientNotifications(): Promise<RemotePermissionState> {
  const api = notificationAPI();

  if (api === null) return "unsupported";

  let permission: NotificationPermission;

  try {
    permission = await api.requestPermission();
  } catch {
    // A rejected request degrades to denied, silently (spec).
    return "denied";
  }

  if (permission === "granted") {
    storeToggle(true);

    return "granted";
  }

  return permission === "denied" ? "denied" : "default";
}

/** Disables client notifications; the browser permission is untouched. */
export function disableClientNotifications(): void {
  storeToggle(false);
}

/**
 * Re-reads the synced notification settings (the settings pane's save path
 * calls this, mirroring the engine's save-path cache refresh so category
 * changes apply without a resubscribe). A failed read caches null, which
 * delivers nothing until the next successful read — silent, by contract.
 */
export async function refreshRemoteNotificationSettings(): Promise<void> {
  try {
    settings = await client.notifications.getNotificationSettings();
  } catch {
    settings = null;
  }
}

/**
 * Reports whether the candidate's category delivers under the synced
 * settings: the master flag plus the category's own flag — the engine's
 * categoryDelivers rule verbatim.
 */
function categoryDelivers(v: NotificationSettings, c: Category): boolean {
  if (!v.Enabled) return false;

  switch (c) {
    case "Turns":
      return v.Turns;
    case "Attention":
      return v.Attention;
    case "Schedules":
      return v.Schedules;
    case "Groups":
      return v.Groups;
  }
}

/**
 * The conversation the tab currently views, from the same store field pair
 * the focus-report hook reports (a group wins over a session; none is
 * possible) — the client-side focus mirror.
 */
function viewedRoute(): Route | null {
  const { activeGroupID, activeSessionID } = useChatStore.getState();

  if (activeGroupID !== null) return { kind: "group", id: activeGroupID };

  if (activeSessionID !== null) return { kind: "session", id: activeSessionID };

  return null;
}

/**
 * The desktop suppression rule verbatim (design D3): silence only when the
 * window is visible AND the mirrored focus matches the candidate's route.
 * A hidden tab and an absent focus both deliver — suppression requires
 * positive knowledge.
 */
function suppressed(route: Route): boolean {
  if (document.visibilityState !== "visible") return false;

  const focus = viewedRoute();

  if (focus === null) return false;

  return focus.kind === route.kind && focus.id === route.id;
}

/**
 * The cheap gates, checked before any title-resolving call: the synced
 * settings deliver the category, the client toggle is on, and the browser
 * implements the API with granted permission. The suppression rule runs
 * separately once the candidate's route is known (a schedule's route only
 * resolves from the just-read row).
 */
function gatesOpen(category: Category): boolean {
  if (settings === null || !categoryDelivers(settings, category)) return false;

  if (!clientNotificationsEnabled()) return false;

  const api = notificationAPI();

  return api !== null && api.permission === "granted";
}

/** Renders the desktop payload body (engine buildBody): the outcome, with
 * the detail on its own line when one exists. */
function withDetail(outcome: string, detail: string): string {
  if (detail === "") return outcome;

  return `${outcome}\n${detail}`;
}

/**
 * Constructs the browser notification (D5 common subset: title, body, tag)
 * and wires the click-through: focus the tab first (browser-standard
 * activation behavior, D4), then navigate — the desktop click-through's
 * exact routing through notificationOpen's shared openConversation. A
 * schedule notification with no fire session navigates nowhere, like the
 * desktop's window-surfacing click for a schedule that never ran.
 */
function show(route: Route, tag: string, title: string, body: string): void {
  const n = new window.Notification(title, { body, tag });

  n.onclick = (): void => {
    window.focus();
    openConversation(route.kind, route.id);
  };
}

/**
 * Resolves the conversation name a turn notification wears: the session's
 * agent's display name (the desktop engine's Agent resolver), falling back
 * to the route kind's label when the listings fail — the click path's same
 * best-effort posture.
 */
async function agentTitle(sessionID: string): Promise<string> {
  try {
    const [sessions, agents] = await Promise.all([
      client.chat.allSessions(),
      client.agents.list(),
    ]);

    const agentID = sessions.find(
      (session: Session): boolean => session.ID === sessionID
    )?.AgentID;

    const name = agents.find(
      (agent: Agent): boolean => agent.ID === agentID
    )?.Name;

    return name ?? "Session";
  } catch {
    return "Session";
  }
}

async function onTurnsChanged(event: TurnsChangedEvent): Promise<void> {
  // busy=true is a claim, not a signal; the terminal flip is the trigger.
  if (event.busy) return;

  if (!gatesOpen("Turns")) return;

  const route: Route = { kind: "session", id: event.sessionId };

  if (suppressed(route)) return;

  show(
    route,
    event.sessionId,
    await agentTitle(event.sessionId),
    "Turn finished."
  );
}

/**
 * The schedules listener: reads the just-recorded row like the desktop's
 * schedule-change listener and notifies only missed and failed fires —
 * ran fires report through their session's turn completion (the Turns path
 * above), and roster mutations read a non-trigger status.
 */
async function onSchedulesChanged(event: SchedulesChangedEvent): Promise<void> {
  if (event.scheduleId === "") return;

  if (!gatesOpen("Schedules")) return;

  let name: string;
  let status: string;
  let detail: string;
  let sessionID: string;

  try {
    const row = await client.schedules.get(event.scheduleId);

    if (row.lastRunStatus !== "missed" && row.lastRunStatus !== "failed") {
      return;
    }

    name = row.name;
    status = row.lastRunStatus;
    detail = row.lastRunStatus === "failed" ? row.lastRunError : "";
    sessionID = row.lastRunSessionId;
  } catch {
    return; // Silent: an unreadable row delivers nothing.
  }

  const route: Route = { kind: "session", id: sessionID };

  if (suppressed(route)) return;

  show(
    route,
    event.scheduleId,
    name !== "" ? name : "Schedule",
    withDetail(status, detail)
  );
}

/**
 * Rebuilds the per-group event subscriptions from a fresh group listing
 * (the groups:changed path and the subscribe-time initial wiring): the
 * client must subscribe each group's channel to hear its task updates.
 * A failed listing leaves no subscriptions — silent, like every read here.
 */
async function rebuildGroupSubscriptions(): Promise<void> {
  for (const off of groupUnsubscribes) off();

  groupUnsubscribes = [];

  let groups;

  try {
    groups = await client.groups.list();
  } catch {
    return;
  }

  for (const group of groups) {
    groupNames.set(group.ID, group.Name);
    groupUnsubscribes.push(
      client.groups.onGroupEvent(group.ID, (event: GroupEvent): void => {
        void onGroupEvent(group.ID, event);
      })
    );
  }
}

/**
 * The groups listener, mirroring the desktop's notifyingGroupsEvents
 * wrapper: a task-updated event whose committed task row reached a reported
 * terminal (completed, failed — detail the error; paused — detail the stop
 * reason) notifies under the Groups category; every other state is not a
 * reported terminal.
 */
async function onGroupEvent(groupID: string, event: GroupEvent): Promise<void> {
  if (event.kind !== "task-updated" || event.taskId === undefined) return;

  if (!gatesOpen("Groups")) return;

  let task: AgentGroupTask | undefined;

  try {
    // The event payload carries no task state, so the committed row is
    // read at event time — the desktop wrapper's exact move.
    task = (await client.groups.tasks(groupID)).find(
      (t: AgentGroupTask): boolean => t.TaskID === event.taskId
    );
  } catch {
    return;
  }

  if (task === undefined) return;

  let body: string;

  switch (task.State) {
    case "completed":
      body = "completed";
      break;
    case "failed":
      body = withDetail("failed", task.Error ?? "");
      break;
    case "paused":
      body = withDetail("paused", task.StopReason ?? "");
      break;
    default:
      return; // queued, running, waiting, cancelled: not reported terminals.
  }

  const route: Route = { kind: "group", id: groupID };

  if (suppressed(route)) return;

  show(route, groupID, groupNames.get(groupID) ?? "Group", body);
}

/**
 * Subscribes the client to its notification triggers; the returned function
 * unsubscribes everything (the shell calls it on unmount). Each
 * registration is best-effort: a host surface served without a channel (or
 * a runtime without the bridge) stops that category instead of crashing the
 * shell — the focus-report hook's never-crash posture.
 */
export function subscribeRemoteNotifications(): Unsubscribe {
  void refreshRemoteNotificationSettings();

  const offs: Unsubscribe[] = [];

  const sub = (register: () => Unsubscribe): void => {
    try {
      offs.push(register());
    } catch {
      // Silent degradation: notifications are an enhancement.
    }
  };

  sub(() =>
    client.events.onTurnsChanged((event: TurnsChangedEvent): void => {
      void onTurnsChanged(event);
    })
  );
  sub(() =>
    client.events.onSchedulesChanged((event: SchedulesChangedEvent): void => {
      void onSchedulesChanged(event);
    })
  );
  sub(() =>
    client.events.onGroupsChanged((): void => {
      void rebuildGroupSubscriptions();
    })
  );
  void rebuildGroupSubscriptions();

  return (): void => {
    for (const off of offs) off();

    for (const off of groupUnsubscribes.splice(0)) off();
  };
}
