/**
 * Backend event channel names, mirroring internal/services/events.go.
 * Keep in sync with the Go constants; the strings are composed here rather
 * than duplicated at each call site.
 */

import type {
  ChannelChangedEvent,
  ChannelStateEvent,
  ClientBridgeAnnounceEvent,
  ClientBridgeResultEvent,
  ClientPresenceEvent,
  ConnectLinkEvent,
  GroupEvent,
  GroupsChangedEvent,
  KnowledgeChangedEvent,
  MCPOAuthCompletedEvent,
  NotificationOpenEvent,
  SchedulesChangedEvent,
  TurnsChangedEvent,
  WebhooksChangedEvent,
} from "../../bindings/github.com/oniharnantyo/buddies/internal/services/models";

/** Event carrying gateway lifecycle changes; payload is GatewayStateEvent. */
export const GATEWAY_STATE_EVENT = "gateway:state";

/**
 * Event announcing any channel mutation (add-telegram-channel task 1.4):
 * every channel configuration and pairing change emits it; payload is
 * ChannelChangedEvent, so the Channels pane refetches.
 */
export const CHANNELS_CHANGED_EVENT = "channels:changed";

/** The generated payload of CHANNELS_CHANGED_EVENT, re-exported so callers
 * keep one import surface beside the constant. */
export type { ChannelChangedEvent };

/**
 * Event announcing one channel's live connection state (add-telegram-channel
 * design D10); payload is ChannelStateEvent.
 */
export const CHANNELS_STATE_EVENT = "channels:state";

/** The generated payload of CHANNELS_STATE_EVENT, re-exported so callers
 * keep one import surface beside the constant. */
export type { ChannelStateEvent };

/**
 * Event announcing the end of an MCP server's OAuth authorization flow
 * (design D2); payload is MCPOAuthCompletedEvent.
 */
export const MCP_OAUTH_COMPLETED_EVENT = "mcp:oauth:completed";

/** The generated payload of MCP_OAUTH_COMPLETED_EVENT, re-exported so
 * callers keep one import surface beside the constant. */
export type { MCPOAuthCompletedEvent };

/**
 * Event announcing any schedules change (add-scheduler design D10): every
 * mutation, fire, and miss emits it; payload is SchedulesChangedEvent.
 */
export const SCHEDULES_CHANGED_EVENT = "schedules:changed";

/** The generated payload of SCHEDULES_CHANGED_EVENT, re-exported so
 * callers keep one import surface beside the constant. */
export type { SchedulesChangedEvent };

/**
 * Event announcing one session's in-flight turn flip (add-grouped-session-
 * rail design D2): emitted when a turn claims the session and again when it
 * reaches a terminal outcome; payload is TurnsChangedEvent.
 */
export const TURNS_CHANGED_EVENT = "turns:changed";

/** The generated payload of TURNS_CHANGED_EVENT, re-exported so
 * callers keep one import surface beside the constant. */
export type { TurnsChangedEvent };

/**
 * Event announcing any knowledge corpus change (add-knowledge-corpus design
 * D8): every mutation — upload, agent save, scope change, description edit,
 * delete — emits it; the payload is empty, so surfaces simply re-list.
 */
export const KNOWLEDGE_CHANGED_EVENT = "knowledge:changed";

/** The generated payload of KNOWLEDGE_CHANGED_EVENT, re-exported so
 * callers keep one import surface beside the constant. */
export type { KnowledgeChangedEvent };

/**
 * Untyped signal emitted by the native application menu's Settings… item
 * (design D5): the Go side emits this string with no payload, so no event
 * type is registered for it.
 */
export const SETTINGS_OPEN_EVENT = "settings:open";

/**
 * Event announcing any agent-group roster or list change (add-agent-groups
 * design D9): every group mutation emits it with an empty payload, so the
 * surfaces simply re-list; payload is GroupsChangedEvent.
 */
export const GROUPS_CHANGED_EVENT = "groups:changed";

/** The generated payload of GROUPS_CHANGED_EVENT, re-exported so callers
 * keep one import surface beside the constant. */
export type { GroupsChangedEvent };

/**
 * Event announcing a clicked desktop notification (add-desktop-notifications
 * design D5): the Go side emits it when the user clicks a notification, with
 * the session or group that notification concerned, so the frontend opens
 * it; payload is NotificationOpenEvent.
 */
export const NOTIFICATIONS_OPEN_EVENT = "notifications:open";

/** The generated payload of NOTIFICATIONS_OPEN_EVENT, re-exported so callers
 * keep one import surface beside the constant. */
export type { NotificationOpenEvent };

/**
 * Event requesting the desktop connect form (add-server-switcher design
 * D7.4): the buddies://connect deep-link intake emits it with the parsed
 * {url, name}, and the native menu's Add Gateway… item emits it with an
 * empty url, so the form opens blank. Links carry no secrets (design D4) —
 * the payload can only prefill url and name; payload is ConnectLinkEvent.
 */
export const SERVERS_CONNECT_EVENT = "servers:connect";

/** The generated payload of SERVERS_CONNECT_EVENT, re-exported so callers
 * keep one import surface beside the constant. */
export type { ConnectLinkEvent };

/**
 * Event announcing any webhook endpoint mutation (add-webhook-triggers task
 * 7.1): saves, the enable toggle, deletes, and completed self-tests emit it;
 * payload is WebhooksChangedEvent, so the Channels pane's Webhooks section
 * refetches.
 */
export const WEBHOOKS_CHANGED_EVENT = "webhooks:changed";

/** The generated payload of WEBHOOKS_CHANGED_EVENT, re-exported so callers
 * keep one import surface beside the constant. */
export type { WebhooksChangedEvent };

/**
 * Event announcing which client actions the desktop shell's bridge supports
 * (add-client-takeover task 1.3): emitted by the SHELL into every window —
 * remote gateway workspaces included — so a viewer page's takeover card
 * learns the client path exists. The payload is ClientBridgeAnnounceEvent;
 * Available is false when the bridge withdraws, so offers stop immediately.
 */
export const CLIENT_BRIDGE_ANNOUNCE_EVENT = "client-bridge:announce";

/** The generated payload of CLIENT_BRIDGE_ANNOUNCE_EVENT, re-exported so
 * callers keep one import surface beside the constant. */
export type { ClientBridgeAnnounceEvent };

/**
 * Event carrying the desktop shell's answer to one client-bridge request
 * (add-client-takeover task 1.3): launch accepted, or the fixed refusal
 * reason. The payload is ClientBridgeResultEvent.
 */
export const CLIENT_BRIDGE_RESULT_EVENT = "client-bridge:result";

/** The generated payload of CLIENT_BRIDGE_RESULT_EVENT, re-exported so
 * callers keep one import surface beside the constant. */
export type { ClientBridgeResultEvent };

/**
 * Event announcing that a gateway gained or lost a capable connected client
 * (add-client-takeover task 4.1): emitted by the gateway to its workspaces,
 * so pages gate the client takeover path on it. The payload is
 * ClientPresenceEvent.
 */
export const CLIENT_PRESENCE_EVENT = "client:presence";

/** The generated payload of CLIENT_PRESENCE_EVENT, re-exported so callers
 * keep one import surface beside the constant. */
export type { ClientPresenceEvent };

/**
 * Event announcing one agent-group's live transcript and task updates
 * (add-agent-groups design D9); payload is GroupEvent, composed per group
 * through groupEventName.
 */
export type { GroupEvent };

/** Event name carrying one group's live transcript/task events; payload is services.GroupEvent. */
export function groupEventName(groupID: string): string {
  return `group:${groupID}:event`;
}

/** Event name carrying one session's live turn events; payload is sessions.Event. */
export function sessionEventName(sessionID: string): string {
  return `session:${sessionID}:event`;
}
