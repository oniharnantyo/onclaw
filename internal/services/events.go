package services

import (
	"fmt"

	"github.com/oniharnantyo/buddies/internal/store"
)

// Event names forwarded to the frontend. Constant names are registered with
// the Wails binding generator (application.RegisterEvent in the desktop
// main) so the frontend gets typed event definitions; the per-session names
// are composed with SessionEventName.
const (
	// EventGatewayState carries gateway lifecycle changes. The payload is a
	// GatewayStateEvent.
	EventGatewayState = "gateway:state"
	// EventMCPOAuthCompleted announces the end of an MCP server's OAuth
	// authorization flow (design D2). The payload is an
	// MCPOAuthCompletedEvent.
	EventMCPOAuthCompleted = "mcp:oauth:completed"
	// EventSchedulesChanged announces a schedule mutation, fire, or miss
	// (add-scheduler design D10) so the frontend refetches instead of
	// polling. The payload is a SchedulesChangedEvent.
	EventSchedulesChanged = "schedules:changed"
	// EventKnowledgeChanged announces a knowledge-corpus mutation — upload,
	// delete, scope change, or description edit (add-knowledge-corpus
	// design D8) — so open knowledge surfaces re-list. The payload is a
	// KnowledgeChangedEvent.
	EventKnowledgeChanged = "knowledge:changed"
	// EventTurnsChanged announces an in-flight turn transition — a turn
	// started or reached a terminal outcome (add-grouped-session-rail design
	// D2) — so the frontend keeps the busy markers without a per-session
	// subscription. The payload is a TurnsChangedEvent.
	EventTurnsChanged = "turns:changed"
	// EventChannelChanged announces a channel mutation — configuration
	// change, enable/disable, allowlist or chat-state edit, pairing
	// resolved (add-telegram-channel task 1.4) — so the Channels pane
	// refetches instead of polling. The payload is a ChannelChangedEvent.
	EventChannelChanged = "channels:changed"
	// EventChannelState announces the channel connection's live state
	// (add-telegram-channel design D10): connected, degraded, error, or
	// disabled. The payload is a ChannelStateEvent.
	EventChannelState = "channels:state"
	// EventGroupsChanged announces an agent-group roster- or list-level
	// change — a group created, edited, or deleted, a membership or lead
	// change (add-agent-groups design D9) — so the frontend refetches the
	// group list instead of polling. The payload is a GroupsChangedEvent.
	EventGroupsChanged = "groups:changed"
	// EventWebhooksChanged announces a webhook endpoint mutation — save,
	// enable toggle, delete, a completed self-test (add-webhook-triggers
	// task 7.1) — so the Channels pane's Webhooks section refetches. The
	// payload is a WebhooksChangedEvent.
	EventWebhooksChanged = "webhooks:changed"
	// EventNotificationOpen announces a clicked notification
	// (add-desktop-notifications design D5) so the frontend navigates to the
	// session or group the notification concerned. The payload is a
	// NotificationOpenEvent.
	EventNotificationOpen = "notifications:open"
	// EventServersConnect announces a buddies://connect deep link accepted by
	// the desktop (add-server-switcher tasks 3.1): the frontend opens its
	// connect form prefilled. The payload is a ConnectLinkEvent.
	EventServersConnect = "servers:connect"
	// EventClientBridgeAnnounce is emitted by the desktop shell's client
	// action bridge (add-client-takeover task 1.3) and is delivered into
	// every window — remote gateway workspaces included — so the viewer's
	// takeover card learns which client actions the shell hosting it
	// supports. The payload is a ClientBridgeAnnounceEvent.
	EventClientBridgeAnnounce = "client-bridge:announce"
	// EventClientBridgeResult is the shell's answer to one bridge request
	// (add-client-takeover task 1.3): launch accepted, or the fixed reason
	// it was refused. The payload is a ClientBridgeResultEvent.
	EventClientBridgeResult = "client-bridge:result"
	// EventClientPresence announces that a gateway gained or lost a capable
	// connected client (add-client-takeover task 4.1): workspaces gate the
	// client takeover path on it. The payload is a ClientPresenceEvent.
	EventClientPresence = "client:presence"
)

// GatewayStateEvent is the payload of EventGatewayState. State mirrors
// gateway.State's String form ("stopped", "running", "paused") so the
// gateway package's types stay out of the binding surface.
type GatewayStateEvent struct {
	State string `json:"state"`
}

// MCPOAuthCompletedEvent is the payload of EventMCPOAuthCompleted. Error
// carries the failure reason when OK is false.
type MCPOAuthCompletedEvent struct {
	ServerID string `json:"serverId"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
}

// SchedulesChangedEvent is the payload of EventSchedulesChanged. SessionID is
// set only when a run just created a session; fields not applicable to the
// change are empty strings (add-scheduler design D10).
type SchedulesChangedEvent struct {
	ScheduleID string `json:"scheduleId"`
	SessionID  string `json:"sessionId"`
	AgentID    string `json:"agentId"`
}

// KnowledgeChangedEvent is the payload of EventKnowledgeChanged. It carries
// no fields: the change is corpus-wide from the surfaces' point of view, so
// they simply re-list (add-knowledge-corpus design D8).
type KnowledgeChangedEvent struct{}

// TurnsChangedEvent is the payload of EventTurnsChanged: SessionID names the
// session whose in-flight state flipped and Busy reports the new state —
// true when a turn claimed the session, false when it reached a terminal
// outcome (add-grouped-session-rail design D2). Parked carries the app-wide
// set of sessions parked on a pending approval at emit time
// (adopt-single-thread-per-agent) so the roster reads who is waiting without
// a per-session subscription: park installs and approval resolutions fire no
// in-flight transition, so they emit the event too, carrying the recomputed
// set. Empty when nothing is parked.
type TurnsChangedEvent struct {
	SessionID string   `json:"sessionId"`
	Busy      bool     `json:"busy"`
	Parked    []string `json:"parked,omitempty"`
}

// Channel connection states — the ChannelStateEvent.State vocabulary
// (add-telegram-channel design D10).
const (
	// ChannelStateConnected marks a healthy poll loop.
	ChannelStateConnected = "connected"
	// ChannelStateDegraded marks a working poll loop under retries or a
	// cooldown.
	ChannelStateDegraded = "degraded"
	// ChannelStateError marks a failed connection; Detail carries the
	// reason.
	ChannelStateError = "error"
	// ChannelStateDisabled marks the channel switched off by its row.
	ChannelStateDisabled = "disabled"
)

// ChannelChangedEvent is the payload of EventChannelChanged. ChannelID names
// the mutated channel (add-telegram-channel task 1.4).
type ChannelChangedEvent struct {
	ChannelID string `json:"channelId"`
}

// ChannelStateEvent is the payload of EventChannelState: the channel's live
// connection state, one of the ChannelState* values, with Detail carrying
// the failure reason when the state is error (add-telegram-channel design
// D10).
type ChannelStateEvent struct {
	ChannelID string `json:"channelId"`
	State     string `json:"state"`
	Detail    string `json:"detail,omitempty"`
}

// SessionEventName returns the event name carrying one session's live turn
// events: "session:<id>:event". The payload is a sessions.Event. The name is
// scoped per session (design D7) so the frontend subscribes only to the
// session it displays.
func SessionEventName(sessionID string) string {
	return fmt.Sprintf("session:%s:event", sessionID)
}

// The group event kinds — the GroupEvent.Kind vocabulary (add-agent-groups
// design D9), mirroring the groups package's GroupEventKind values as plain
// strings so the binding surface stays free of that package's types.
const (
	// GroupEventKindMessageAppended marks one appended transcript row;
	// MessageID and Seq name it and Message carries the row.
	GroupEventKindMessageAppended = "message-appended"
	// GroupEventKindTaskUpdated marks a task's state/owner/revision change;
	// TaskID names it.
	GroupEventKindTaskUpdated = "task-updated"
)

// GroupsChangedEvent is the payload of EventGroupsChanged. It carries no
// fields: the change is list-wide from the surfaces' point of view, so they
// simply refetch the group list (add-agent-groups design D9).
type GroupsChangedEvent struct{}

// WebhooksChangedEvent is the payload of EventWebhooksChanged. EndpointID
// names the mutated endpoint (add-webhook-triggers task 7.1).
type WebhooksChangedEvent struct {
	EndpointID string `json:"endpointId"`
}

// GroupEvent is the payload of GroupEventName(groupID): one per-group live
// update — an appended transcript row or a task state change
// (add-agent-groups design D9). Kind discriminates; exactly the fields
// matching Kind are set, mirroring groups.GroupEvent without the GroupID the
// event name already carries.
type GroupEvent struct {
	// Kind is the update's kind — one of the GroupEventKind* values.
	Kind string `json:"kind"`
	// MessageID and Seq name the appended transcript row
	// (GroupEventKindMessageAppended only).
	MessageID string `json:"messageId,omitempty"`
	Seq       int64  `json:"seq,omitempty"`
	// Message carries the appended transcript row
	// (GroupEventKindMessageAppended only), so an open transcript appends it
	// without a refetch.
	Message *store.AgentGroupMessage `json:"message,omitempty"`
	// TaskID names the task whose state changed (GroupEventKindTaskUpdated
	// only).
	TaskID string `json:"taskId,omitempty"`
}

// GroupEventName returns the event name carrying one group's live transcript
// and task events: "group:<id>:event", composed like SessionEventName. The
// payload is a GroupEvent. The name is scoped per group (add-agent-groups
// design D9) so the frontend subscribes only to the group it displays.
func GroupEventName(groupID string) string {
	return fmt.Sprintf("group:%s:event", groupID)
}

// NotificationOpenEvent is the payload of EventNotificationOpen. Kind
// mirrors the notifications engine's route kind — "session" or "group" — and
// ID names that session or group, not the notification
// (add-desktop-notifications design D5).
type NotificationOpenEvent struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// ConnectLinkEvent is the payload of EventServersConnect: the url and name
// parsed from a buddies://connect deep link (add-server-switcher design
// D4 — links carry no secrets, so there is no credential field to prefill;
// the pairing code stays typed by hand on the remote origin).
type ConnectLinkEvent struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// ClientBridgeAnnounceEvent is the payload of EventClientBridgeAnnounce.
// Actions lists the enumerated client action names the shell's bridge
// supports (add-client-takeover design D1 — the enumeration is the security
// model); Available is false when the bridge withdraws (switch turned off,
// workspace navigated away) so a takeover card stops offering the client
// path immediately (spec: disconnect removes the path).
type ClientBridgeAnnounceEvent struct {
	Available bool     `json:"available"`
	Actions   []string `json:"actions"`
}

// ClientBridgeResultEvent is the payload of EventClientBridgeResult. RequestID
// echoes the takeover request the result concerns; ReasonCode is empty on
// success and otherwise one of the bridge's fixed refusal reasons
// (add-client-takeover design D1/D2 — never free-form text, never secrets).
type ClientBridgeResultEvent struct {
	RequestID  string `json:"requestId"`
	OK         bool   `json:"ok"`
	ReasonCode string `json:"reasonCode,omitempty"`
}

// ClientPresenceEvent is the payload of EventClientPresence. Available says
// whether a capable client is currently announced to this gateway, and
// Capabilities lists the kebab capability strings it declared
// (add-client-takeover task 4.1; e.g. "client-takeover").
type ClientPresenceEvent struct {
	Available    bool     `json:"available"`
	Capabilities []string `json:"capabilities"`
}
