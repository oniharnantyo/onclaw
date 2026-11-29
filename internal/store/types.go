package store

import "time"

// Invariant Documentation:
//
// 1. Sentinels Across Boundary:
// Store implementations return ErrNotFound for absent rows and never leak
// driver- or database-specific error types across the interface boundary.
//
// 2. App-Managed Timestamps:
// CreatedAt and UpdatedAt are stamped by the store layer (UTC) so behavior
// is identical across adapters. Zero timestamps on write are filled in;
// non-zero ones are preserved.
//
// 3. Store-Assigned Identity:
// Entity IDs are assigned by the store when empty (Create/Upsert) and are
// immutable afterwards. Skills are keyed by name instead: the registry
// indexes on-disk skill directories whose natural key is the name.

// Prompt document lifecycle states for Agent.PromptsStatus. The status moves
// generating → ready | failed only; the services layer owns the transitions
// and the startup sweep.
const (
	// PromptsStatusGenerating marks a create/regeneration in flight; a row
	// still in this state at startup is crash-orphaned.
	PromptsStatusGenerating = "generating"
	// PromptsStatusReady marks the workspace documents as usable.
	PromptsStatusReady = "ready"
	// PromptsStatusFailed marks the last generation as failed;
	// PromptsError then carries the reason and the agent stays usable.
	PromptsStatusFailed = "failed"
)

// Agent is one chat agent definition.
type Agent struct {
	ID   string
	Name string
	// Slug is the DNS-label identifier (see the workspaces package) that
	// names the agent's workspace directory. It is unique among agents and
	// immutable after create; empty only on rows not yet backfilled.
	Slug string
	// Description is the optional multi-line card summary.
	Description string
	// Brief is the persona instruction prompt generation runs from.
	Brief string
	// Avatar is the agent's stored procedural-avatar config — the wizard's
	// AvatarPicker output, persisted verbatim as a JSON object (opaque JSON,
	// the Hook.Config pattern). A nil map means "no stored avatar": surfaces
	// derive the face from the agent id instead.
	Avatar map[string]any
	// PromptsStatus is the prompt-document lifecycle state (one of the
	// PromptsStatus* constants); PromptsError carries the last failure's
	// reason and is empty otherwise.
	PromptsStatus string
	PromptsError  string

	ProviderID string
	Model      string
	// Effort is the agent's default reasoning effort ("" = provider default).
	// Its options are the selected model's capability set (see the agents
	// package catalog).
	Effort      string
	Temperature float64
	// MaxTokens is the per-turn output cap; 0 means the provider default.
	MaxTokens int
	// ContextWindow overrides the model catalog's context window when
	// non-zero; 0 means use the catalog value.
	ContextWindow int
	// Tools, Skills, and MCPServers are allowlists of identifiers the agent's
	// turns may use; an empty list permits every enabled one (design D3).
	Tools      []string
	Skills     []string
	MCPServers []string
	// SubagentsEnabled turns the agent tool on for this agent's turns
	// (design D3: a dedicated column, not an allowlist entry). The column
	// defaults on; callers set the flag explicitly.
	SubagentsEnabled bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Provider is one model provider configuration. The API key is stored in the
// clear for the base design (single-user local assumption).
type Provider struct {
	ID        string
	Type      string
	Name      string
	BaseURL   string
	APIKey    string
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// MCPServer is one MCP server definition. Status and StatusError persist the
// last connection probe outcome and MAY be stale between probes.
type MCPServer struct {
	ID        string
	Name      string
	Transport string
	Command   string
	Args      []string
	Env       map[string]string
	URL       string
	Headers   map[string]string
	// Auth is the server's authentication settings (design D4); the zero
	// value means static headers only.
	Auth MCPServerAuth
	// Service is the optional integration catalog tag; empty for raw MCP
	// servers (add-integrations design D1: an integration is a tagged
	// MCPServer row, not a separate entity).
	Service string
	// CredentialSet and CredentialHint are computed/redacted views for
	// listings (add-integrations design D4): only whether an integration
	// credential exists and its last four characters. Plain row fields —
	// never persisted (no column, never part of the auth JSON document);
	// the store populates them on read.
	CredentialSet  bool
	CredentialHint string
	// ClientSecretSet and ClientSecretHint are computed/redacted views like
	// CredentialSet/CredentialHint above (fix-bridge-secret-redaction
	// design D1): only whether the OAuth client secret — pre-registered or
	// DCR-issued — exists and its last four characters. Plain row fields —
	// never persisted (no column, never part of the auth JSON document);
	// the settings service computes them at the redaction choke point, so
	// they are empty on rows read straight from the store.
	ClientSecretSet  bool
	ClientSecretHint string
	Enabled          bool
	Status           string
	StatusError      string
	ToolCount        int
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// MCP server authentication modes — the MCPServerAuth.Mode vocabulary.
const (
	// MCPAuthModeNone marks a server that authenticates with static
	// configured headers only. An empty Mode means the same.
	MCPAuthModeNone = "none"
	// MCPAuthModeOAuth marks a server that authenticates with OAuth 2.1.
	MCPAuthModeOAuth = "oauth"
)

// Credential header styles — the MCPServerAuth.CredentialHeaderStyle
// vocabulary (add-integrations design D3). Each style declares how the
// integration credential is rendered into a request at dial time.
const (
	// MCPAuthHeaderStyleBearer sends "Authorization: Bearer <credential>".
	// The empty style means the same.
	MCPAuthHeaderStyleBearer = "bearer"
	// MCPAuthHeaderStyleTokenEq sends "Authorization: token <credential>".
	MCPAuthHeaderStyleTokenEq = "token="
	// MCPAuthHeaderStyleBasic sends "Authorization: Basic <base64(credential)>".
	MCPAuthHeaderStyleBasic = "basic"
	// MCPAuthHeaderStyleCustomPrefix marks a "<custom>: <credential>"
	// Authorization scheme; the scheme follows the "custom:" prefix.
	MCPAuthHeaderStyleCustomPrefix = "custom:"
	// MCPAuthHeaderStyleHeaderPrefix marks a named header carrying the
	// credential verbatim; the header name follows the "header:" prefix.
	MCPAuthHeaderStyleHeaderPrefix = "header:"
)

// MCPServerAuth is an MCP server's authentication settings, persisted as
// JSON in mcp_servers.auth (design D4). An empty Mode means none (static
// headers). The registered client survives Disconnect so re-authorizing
// never re-registers.
type MCPServerAuth struct {
	Mode                  string   `json:"mode,omitempty"`
	ClientID              string   `json:"client_id,omitempty"`
	ClientSecret          string   `json:"client_secret,omitempty"`
	Issuer                string   `json:"issuer,omitempty"`
	ResourceMetadataURL   string   `json:"resource_metadata_url,omitempty"`
	AuthServerMetadataURL string   `json:"auth_server_metadata_url,omitempty"`
	RedirectURI           string   `json:"redirect_uri,omitempty"`
	Scopes                []string `json:"scopes,omitempty"`

	// IntegrationCredential is the token/API key entered through the
	// connect sheet (add-integrations design D4). Stored in the auth JSON,
	// never in Headers (credential secrecy).
	IntegrationCredential string `json:"integration_credential,omitempty"`
	// CredentialHeaderStyle declares how to render the credential at dial
	// time: one of the MCPAuthHeaderStyle* values, including the "custom:"
	// and "header:" prefixed forms. Empty means bearer. Catalog-declared
	// per service (design D3).
	CredentialHeaderStyle string `json:"credential_header_style,omitempty"`
	// ExtraAuthParams are extra query parameters appended to the authorize
	// URL by the OAuth flow (add-integrations design D3): Google needs
	// access_type=offline and prompt=consent to hand back a refresh token.
	ExtraAuthParams map[string]string `json:"extra_auth_params,omitempty"`
}

// IsOAuth reports whether the server authenticates with OAuth 2.1.
func (a MCPServerAuth) IsOAuth() bool { return a.Mode == MCPAuthModeOAuth }

// MCPOAuthToken is one server's persisted OAuth token set. Token is the MCP
// client's opaque JSON encoding.
type MCPOAuthToken struct {
	ServerID  string
	Token     []byte
	UpdatedAt time.Time
}

// Schedule run outcomes — the Schedule.LastRunStatus vocabulary. An empty
// status means the schedule has never fired.
const (
	// ScheduleRunStatusRan marks a fire that started a run successfully.
	ScheduleRunStatusRan = "ran"
	// ScheduleRunStatusFailed marks a fire that could not start a run (store
	// error, agent gone); ScheduleFire.Error carries the reason.
	ScheduleRunStatusFailed = "failed"
	// ScheduleRunStatusMissed marks a slot the process could not fire on
	// time (off, asleep, paused) that was skipped rather than run late.
	ScheduleRunStatusMissed = "missed"
)

// Schedule binds an agent and a prompt to a five-field cron recurrence
// (local time). Enabled and NextFireAt together drive the scheduler's
// three-way due state machine (add-scheduler design D3): an enabled schedule
// with NextFireAt at or before now is due.
type Schedule struct {
	ID   string
	Name string
	// AgentID locates the run's agent; deleting the agent deletes the
	// schedule with it (FK cascade).
	AgentID string
	// Prompt is sent to the agent on every fire.
	Prompt string
	// Cron is the five-field cron expression, evaluated in the host's local
	// zone at computation time.
	Cron    string
	Enabled bool
	// NextFireAt is the persisted due slot the scheduler advances on every
	// fire; nil when disabled or not yet computed.
	NextFireAt *time.Time
	// LastRunAt, LastRunStatus, LastRunError, and LastRunSessionID record
	// the most recent fire; LastRunStatus is "" (never fired) or one of the
	// ScheduleRunStatus* constants, and LastRunError carries the failure
	// reason when the status is failed.
	LastRunAt        *time.Time
	LastRunStatus    string
	LastRunError     string
	LastRunSessionID string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ScheduleFire is the last-run state RecordFire writes in one UPDATE
// (mark-and-advance before the run starts, so a crash mid-fire can never
// double-fire).
type ScheduleFire struct {
	// At is the fire time stamped into LastRunAt.
	At     time.Time
	Status string
	Error  string
	// SessionID locates the run the fire started, when one exists.
	SessionID string
	// NextFireAt is the advanced slot; nil clears the stored one.
	NextFireAt *time.Time
}

// Hook is one lifecycle hook definition. Matcher and Config are opaque JSON
// documents owned by the settings service; the store persists them verbatim.
type Hook struct {
	ID          string
	Name        string
	Event       string
	Matcher     string
	HandlerType string
	Config      string
	TimeoutMS   int
	OnFailure   string
	Enabled     bool
	Position    int
	Status      string
	StatusError string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// GatewaySettings is the singleton gateway configuration. Absence of a saved
// row is a normal state: Get returns (nil, nil) and callers apply defaults.
type GatewaySettings struct {
	Enabled        bool
	DefaultAgentID string
	// WebhookAddr is the webhook receiver's listen address
	// (add-webhook-triggers design D7); empty means unset — callers apply
	// the loopback default.
	WebhookAddr string
	UpdatedAt   time.Time
}

// NotificationSettings is the singleton desktop-notification configuration
// (add-desktop-notifications design D4): the master toggle plus one toggle
// per trigger category. Absence of a saved row is a normal state: Get
// returns (nil, nil) and callers apply defaults.
type NotificationSettings struct {
	Enabled bool
	// Turns gates user-originated turn terminals for non-group sessions.
	Turns bool
	// Attention gates the needs-attention parks (approval-required and
	// input-required): sessions parked indefinitely on a shell approval or
	// a browser sign-in.
	Attention bool
	// Schedules gates scheduled-run completions and missed/failed fires.
	Schedules bool
	// Groups gates group task terminal states.
	Groups    bool
	UpdatedAt time.Time
}

// DefaultNotificationSettings returns the settings applied when no row was
// ever saved: notifications on, every category on.
func DefaultNotificationSettings() NotificationSettings {
	return NotificationSettings{
		Enabled:   true,
		Turns:     true,
		Attention: true,
		Schedules: true,
		Groups:    true,
	}
}

// Webhook verifier engine kinds — the WebhookVerifier.Kind vocabulary
// (add-webhook-triggers design D3/D7). Every engine compares in constant
// time; presets (GitLab, GitHub, Stripe, Slack, Zoom, Shopify, Linear,
// Header) are named configs over these engines.
const (
	// WebhookVerifierPath authenticates the path token segment of the
	// endpoint URL.
	WebhookVerifierPath = "path"
	// WebhookVerifierHeader compares a named header against a shared
	// static value.
	WebhookVerifierHeader = "header"
	// WebhookVerifierRawHMAC verifies an HMAC over the exact raw body bytes
	// (GitHub, Shopify, Linear).
	WebhookVerifierRawHMAC = "raw-hmac"
	// WebhookVerifierStdWeb verifies the Standard Webhooks scheme
	// (webhook-id / webhook-timestamp / webhook-signature).
	WebhookVerifierStdWeb = "stdweb"
	// WebhookVerifierTsHMAC verifies a timestamp-composite HMAC over the
	// raw body (Stripe, Slack, Zoom).
	WebhookVerifierTsHMAC = "ts-hmac"
)

// Webhook delivery outcomes — the WebhookDelivery.Outcome vocabulary. An
// outcome records why the receiver answered the way it did; Status carries
// the HTTP status that went with it.
const (
	// WebhookOutcomeAccepted marks a delivery whose payload was accepted
	// for dispatch (202).
	WebhookOutcomeAccepted = "accepted"
	// WebhookOutcomeAuthFailed marks a delivery carrying an expected
	// signature that failed verification (401, fail-closed).
	WebhookOutcomeAuthFailed = "auth-failed"
	// WebhookOutcomePaused marks a delivery refused while the gateway is
	// paused or stopped (503; sender retry is the queue).
	WebhookOutcomePaused = "paused"
	// WebhookOutcomeTooLarge marks a delivery over the body size cap (413).
	WebhookOutcomeTooLarge = "too-large"
	// WebhookOutcomeDuplicate marks a redelivered sender delivery id
	// answered from the log without re-firing (200).
	WebhookOutcomeDuplicate = "duplicate"
	// WebhookOutcomeFailed marks a delivery that could not be dispatched
	// (dead target, dispatch error).
	WebhookOutcomeFailed = "failed"
	// WebhookOutcomeRan marks a delivery whose dispatch started
	// successfully (session or group message produced).
	WebhookOutcomeRan = "ran"
)

// WebhookEndpoint is one inbound webhook trigger (add-webhook-triggers
// design D7): a named route whose deliveries render the sender's payload
// into Prompt and dispatch to an agent (fresh fire session) or a group
// (transcript ingress as the user).
type WebhookEndpoint struct {
	ID   string
	Name string
	// AgentID and GroupID locate the target; exactly one is set. Neither is
	// a foreign key — the endpoint survives its target's deletion so
	// dispatch can record the dead target (add-webhook-triggers task 5.4),
	// mirroring the agent_groups precedent for columns that outlive the
	// referenced row.
	AgentID string
	GroupID string
	// Prompt is the template every delivery renders its payload block into.
	Prompt  string
	Enabled bool
	// Verifiers is the endpoint's ordered credential list, populated by
	// reads and replaced wholesale by SaveVerifiers; Save does not write
	// it.
	Verifiers []WebhookVerifier
	CreatedAt time.Time
	UpdatedAt time.Time
}

// WebhookVerifier is one ordered credential row of an endpoint
// (add-webhook-triggers design D7): an engine kind, its non-secret
// configuration, and the secret material. Any verifier passing
// authenticates the delivery.
type WebhookVerifier struct {
	ID         string
	EndpointID string
	// Position orders the verifiers within the endpoint; the store assigns
	// it from the slice order on save.
	Position int
	// Kind is one of the WebhookVerifier* engine constants.
	Kind string
	// Preset names the preset gallery card the verifier was configured
	// from; empty for manually built verifiers. It doubles as the `via`
	// label the delivery log records.
	Preset string
	// HeaderName, Algo, Encoding, Prefix, Scheme, and TimestampHeader are
	// the engine's non-secret configuration (add-webhook-triggers design
	// D7: explicit columns, not JSON); each engine reads the subset it
	// needs and leaves the rest empty.
	HeaderName      string
	Algo            string
	Encoding        string
	Prefix          string
	Scheme          string
	TimestampHeader string
	// Secret is the verifier's secret material. Stored in the clear
	// locally (channels.BotToken precedent), write-only through the
	// service layer: a blank save keeps the stored secret and no read
	// surfaces it to the frontend.
	Secret    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// WebhookDelivery is one row of an endpoint's bounded delivery log
// (add-webhook-triggers design D7): what the receiver answered and what the
// delivery became, kept per endpoint newest-first with the oldest rows
// evicted past WebhookDeliveryRetention.
type WebhookDelivery struct {
	ID         string
	EndpointID string
	// AttemptedAt is when the receiver answered the delivery.
	AttemptedAt time.Time
	// Status is the HTTP status the receiver answered with.
	Status int
	// Outcome is one of the WebhookOutcome* constants.
	Outcome string
	// SessionID locates the agent-target fire session and MessageID the
	// group transcript message; exactly the produced one is set when the
	// delivery dispatched.
	SessionID string
	MessageID string
	// Via is the preset label of the verifier that authenticated the
	// delivery; empty when none did (or none was configured).
	Via string
	// SenderDeliveryID is the sender's own delivery id (Standard Webhooks
	// webhook-id) when present — the retry-dedupe marker.
	SenderDeliveryID string
	// Note is the human-readable reason recorded with the delivery — why
	// it failed or was refused (dead target, disabled endpoint); empty
	// when nothing needs explaining.
	Note      string
	CreatedAt time.Time
}

// SessionEvent is one record of the append-only session event log. Seq is
// assigned by the store on append and is monotonically increasing per
// session; Payload is opaque JSON owned by the session layer.
type SessionEvent struct {
	SessionID  string
	EventID    string
	TurnID     string
	Seq        int64
	Kind       string
	Payload    []byte
	OccurredAt time.Time
}

// Session is one chat session: the queryable identity of a conversation with
// an agent. The conversation content lives in the session event log; this row
// only carries what the session list renders plus the session's optional
// model/effort overrides (design D1: empty means inherit the agent's
// configuration).
type Session struct {
	ID      string
	AgentID string
	Title   string
	// Model and Effort are the session's per-conversation overrides over the
	// agent's configuration; empty inherits.
	Model string
	// Effort is the session's reasoning-effort override ("" = inherit).
	Effort string
	// LastActivityAt is advanced by the store layer whenever events are
	// appended to the session.
	CreatedAt      time.Time
	LastActivityAt time.Time
	// ArchivedAt marks the session archived (adopt-single-thread-per-agent
	// design D1); the zero time reads a live session — at most one live
	// session per agent exists (schema v25's partial unique index).
	ArchivedAt time.Time
	// Preview is the last-message snippet shown under the session's title in
	// the chat rail. It is derived at query time, never persisted (no
	// sessions column exists for it): the text of the session's latest
	// user_message or assistant_message event — whitespace runs and line
	// breaks collapsed to single spaces, trimmed, and cut to 200 runes with
	// a trailing ellipsis (chat-session-previews design D2). Reads populate
	// it; a session whose log holds no such event reads an empty preview.
	Preview string
}

// Attachment is one stored upload's registry row (design D5). Key is the
// unguessable capability key naming both the row and the file on disk under
// the attachments directory; Name, Mime, and Size are the transcript
// metadata. Raw filesystem paths never live here — the key is the only
// address any surface sees. SessionID records the upload's foldering
// (schema v19): a 32-hex session id means the file lives at
// <attachments>/<sessionID>/<key>; empty means the flat legacy layout
// <attachments>/<key> (pre-convention rows and session-less fresh-chat
// uploads alike).
type Attachment struct {
	Key       string
	Name      string
	Mime      string
	Size      int64
	SessionID string
}

// ToolState is one stored global toggle of a built-in catalog tool. Rows
// exist only for explicitly toggled tools; absence means enabled.
type ToolState struct {
	Name      string
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Skill is one registry row indexing an on-disk skill directory. Name is the
// natural key and matches the directory name under ~/.buddies/skills/.
type Skill struct {
	Name        string
	Description string
	Version     string
	Source      string
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// AgentHook is one ordered assignment of a hook to an agent (design D4): a
// link row, not a copy — deleting the agent or the hook removes it. An
// assigned hook leaves the global tier: it applies only on turns of the
// agents it is assigned to.
type AgentHook struct {
	AgentID  string
	HookID   string
	Position int
}

// Hook execution outcomes — the audit values of the hooks decision contract.
const (
	// HookOutcomeAllowed marks an evaluation that did not block.
	HookOutcomeAllowed = "allowed"
	// HookOutcomeBlocked marks an evaluation whose decision blocked the
	// prompt submit or tool call.
	HookOutcomeBlocked = "blocked"
	// HookOutcomeError marks an evaluation whose handler failed or timed
	// out; HookExecution.Error carries the reason.
	HookOutcomeError = "error"
)

// HookExecution is one audit row of a hook evaluation during a turn. The
// trail is append-only and outlives the hook: rows are kept when the hook
// is deleted.
type HookExecution struct {
	ID     string
	HookID string
	// AgentID, SessionID, and TurnID locate the turn the evaluation ran in;
	// empty when there is no session context (e.g. a dry-run).
	AgentID   string
	SessionID string
	TurnID    string
	// Event is the lifecycle point that fired the hook (the Hook.Event
	// value).
	Event string
	// Outcome is one of the HookOutcome* constants (allowed, blocked,
	// error); Error carries the failure reason when the outcome is error.
	Outcome    string
	Error      string
	DurationMS int
	// OccurredAt is stamped by the store (UTC) when empty.
	OccurredAt time.Time
}

// ProviderModel is one model row stored for a provider (design D2).
type ProviderModel struct {
	ID            int64  `json:"id"`
	ProviderID    string `json:"provider_id"`
	ModelID       string `json:"model_id"`
	ContextWindow int    `json:"context_window"`
	ImageInput    bool   `json:"image_input"`
	PDFInput      bool   `json:"pdf_input"`
	VideoInput    bool   `json:"video_input"`
	// Efforts is the row's declared reasoning-effort set in declared order.
	// Empty means undeclared; readers resolve an undeclared row to high.
	Efforts   []string  `json:"efforts"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Channel is one messaging-channel configuration row (add-telegram-channel
// design D3): a slug ID ("telegram" today) and its connection settings. The
// bot token is stored in the clear per the providers API-key precedent
// (single-user local app); surfaces never echo it back — readers project it
// to presence plus a last-four hint.
type Channel struct {
	ID string
	// Enabled gates the channel's poll loop; a disabled row stays inert.
	Enabled bool
	// BotToken is the Telegram Bot API token. Write-only by convention: a
	// blank save keeps the stored token (handled by the service layer).
	BotToken string
	// ProxyURL is the optional HTTP(S)/SOCKS proxy the Bot API client dials
	// through; empty connects directly.
	ProxyURL  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ChannelUser is one allowlisted Telegram user (add-telegram-channel design
// D4): the DM allowlist. Only allowlisted users may open DM turns.
type ChannelUser struct {
	// TelegramUserID is the sender's numeric Telegram user id; unique.
	TelegramUserID int64
	DisplayName    string
	CreatedAt      time.Time
}

// Channel chat kinds — the ChannelChat.Kind vocabulary.
const (
	// ChannelChatKindDM marks a private chat with one user.
	ChannelChatKindDM = "dm"
	// ChannelChatKindGroup marks a group chat.
	ChannelChatKindGroup = "group"
)

// ChannelChat is one Telegram chat's persisted state (add-telegram-channel
// design D3/D5): the session binding, the agent override, the single-home
// marker, and the group free-response gate.
type ChannelChat struct {
	// ChatID is the numeric Telegram chat id; unique.
	ChatID int64
	// Kind is one of the ChannelChatKind* values.
	Kind string
	// Title is the chat's display title at last contact.
	Title string
	// SessionID pins the chat's persistent session (design D5); empty until
	// the first message creates one. /new clears it.
	SessionID string
	// PinnedAgentID overrides the chat's agent (design D7's resolution
	// order); nil inherits the default. Storing nil also normalizes a
	// pointer to the empty string: both read as "no override".
	PinnedAgentID *string
	// IsHome marks the announcement target (design D13): at most one row
	// carries it — saving a row with it set clears every other (single
	// home).
	IsHome bool
	// FreeResponse lets a group chat's unaddressed messages trigger turns
	// (design D4); meaningful for kind=group only.
	FreeResponse bool
}

// ChannelPairing is one pending authorization request (add-telegram-channel
// design D4): an unknown sender offered for approval. The pending cap is a
// service concern; the store keeps one row per user.
type ChannelPairing struct {
	TelegramUserID int64
	DisplayName    string
	RequestedAt    time.Time
}

// ChannelUpdateReceipt marks one Bot API update as processed
// (add-telegram-channel design D9): the Bot API redelivers unacked updates
// for 24h, so the (bot username, update id) pair is the dedupe marker across
// polls and restarts. Receipts are pruned after a retention window.
type ChannelUpdateReceipt struct {
	BotUsername string
	UpdateID    int64
	CreatedAt   time.Time
}

// Agent group message kinds — the AgentGroupMessage.Kind vocabulary
// (add-agent-groups design D1/D7): authored transcript rows and the
// coordinator's routing lines.
const (
	// GroupMessageKindMessage marks an authored conversation message.
	GroupMessageKindMessage = "message"
	// GroupMessageKindAssigned marks a coordinator routing line
	// ("Assigned to Scout") written for a task- or member-targeted route.
	GroupMessageKindAssigned = "assigned"
	// GroupMessageKindResult marks a reported task result.
	GroupMessageKindResult = "result"
	// GroupMessageKindError marks a failure note.
	GroupMessageKindError = "error"
	// GroupMessageKindChange marks a roster or settings change line.
	GroupMessageKindChange = "change"
)

// Agent group author kinds — the AgentGroupMessage.AuthorKind vocabulary
// (add-agent-groups design D7).
const (
	// GroupAuthorKindUser marks a message the user typed into the group.
	GroupAuthorKindUser = "user"
	// GroupAuthorKindAgent marks a message copied back from a member's
	// turn; AuthorAgentID then names the author.
	GroupAuthorKindAgent = "agent"
	// GroupAuthorKindCoordinator marks a system routing line written by
	// the group service itself.
	GroupAuthorKindCoordinator = "coordinator"
)

// Agent group task states — the AgentGroupTask.State vocabulary
// (add-agent-groups design D6/D8). Queued/running/waiting/paused are the
// open states a restart re-drains; completed/failed/cancelled are terminal.
const (
	// GroupTaskStateQueued marks a persisted dispatch waiting for the
	// agent's lane (or a group budget slot) to free up.
	GroupTaskStateQueued = "queued"
	// GroupTaskStateRunning marks a dispatch whose member turn is in
	// flight.
	GroupTaskStateRunning = "running"
	// GroupTaskStateWaiting marks a task paused on the owner's follow-up
	// or an external dependency.
	GroupTaskStateWaiting = "waiting"
	// GroupTaskStatePaused marks a task stopped by the user or by agent
	// cleanup; StopReason then carries the visible reason.
	GroupTaskStatePaused = "paused"
	// GroupTaskStateCompleted marks a task whose result landed in the
	// transcript.
	GroupTaskStateCompleted = "completed"
	// GroupTaskStateFailed marks a task whose turn errored out; Error
	// carries the failure reason.
	GroupTaskStateFailed = "failed"
	// GroupTaskStateCancelled marks a task ended by a root-chain cancel.
	GroupTaskStateCancelled = "cancelled"
)

// GroupTaskOpenStates is the set of non-terminal task states a restart (or
// the scheduler's drain) considers outstanding.
var GroupTaskOpenStates = []string{
	GroupTaskStateQueued,
	GroupTaskStateRunning,
	GroupTaskStateWaiting,
	GroupTaskStatePaused,
}

// AgentGroup is one agent group aggregate (add-agent-groups design D1): a
// named roster of agents sharing one authored transcript.
type AgentGroup struct {
	ID   string
	Name string
	// Title is the group's display title; empty means derive from Name.
	Title string
	// Instructions are the group's standing instruction prompt.
	Instructions string
	// LeadAgentID names the group's lead (design D5: exactly one lead,
	// the default routing target); nil until the first member arrives.
	LeadAgentID *string
	// Archived soft-hides the group without deleting its transcript.
	Archived bool
	// Revision guards group edits the way tasks are revision-guarded.
	Revision  int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AgentGroupMember is one roster row (add-agent-groups design D1): a link,
// not a copy — the agent definition lives in the agents table. PK
// (group_id, agent_id): a duplicate add is ErrDuplicate.
type AgentGroupMember struct {
	GroupID string
	AgentID string
	AddedAt time.Time
}

// AgentGroupMessage is one row of the group's shared transcript
// (add-agent-groups design D1/D7): an ordered, authored log keyed by
// (group_id, seq) with a stable MessageID per authored message (the turn id
// for copy-back rows) so regenerate replaces in place.
type AgentGroupMessage struct {
	GroupID string
	// MessageID is stable per authored message across retries and
	// regenerates; UNIQUE within the group.
	MessageID string
	// Seq is the store-allocated per-group sequence, gapless and
	// monotonically increasing.
	Seq int64
	// Kind is one of the GroupMessageKind* values.
	Kind string
	// AuthorKind is one of the GroupAuthorKind* values.
	AuthorKind string
	// AuthorAgentID names the agent author; nil for user and coordinator
	// rows.
	AuthorAgentID *string
	// TaskID links the message to a task (results, assignments); nil when
	// unlinked.
	TaskID *string
	// Payload is opaque JSON owned by the groups service (attachments,
	// routing details) carried as JSON TEXT so it round-trips the Wails
	// bindings unchanged — a []byte would base64-marshal and the frontend
	// could not decode it.
	Payload string
	// ThreadID assigns the row to one group thread (add-group-threads
	// design D2). The store persists it exactly as given — the groups
	// service resolves the live thread and stamps it; the per-group Seq
	// allocation is untouched. Empty means unstamped (only pre-migration
	// rows read before the v26 backfill, or rows appended before the
	// groups-service wave stamps them).
	ThreadID string
	// OccurredAt is stamped by the store (UTC) when empty.
	OccurredAt time.Time
}

// AgentGroupContext is one member's acceptance cursor (add-agent-groups
// design D1/D3): the member's own session, the transcript Seq its packets
// have been delivered through, and the summary version it has accepted.
type AgentGroupContext struct {
	GroupID string
	AgentID string
	// SessionID is the member's real per-(group, member) session row.
	SessionID string
	// ThroughSeq is the last transcript Seq the member has been sent.
	ThroughSeq int64
	// SummaryVersion is the version of the transcript summary the
	// member's packets have incorporated.
	SummaryVersion int64
}

// AgentGroupTask is one unit of group work (add-agent-groups design D1/D8):
// revision-guarded so a stale dispatch can never complete a task, and
// persisted before dispatch so a crash never double-dispatches.
type AgentGroupTask struct {
	// TaskID is store-assigned when empty and immutable afterwards.
	TaskID  string
	GroupID string
	// ParentTaskID names the parent task of a delegated child; nil for a
	// root task.
	ParentTaskID *string
	// RootTaskID is the chain's root task id (the task itself for a root).
	RootTaskID string
	// OwnerAgentID names the member the task is assigned to; nil while
	// unassigned.
	OwnerAgentID *string
	// RequestMessageID is the transcript message the task was created
	// from.
	RequestMessageID string
	// Instruction is the work the owner is asked to do.
	Instruction string
	// ExpectedResult is the optional acceptance criterion.
	ExpectedResult string
	// State is one of the GroupTaskState* values.
	State string
	// StopReason carries the visible reason a task was paused; nil
	// otherwise.
	StopReason *string
	// Revision increments on every state-changing write; dispatches carry
	// the revision they started from.
	Revision int64
	// AssignmentCount counts (re-)dispatches for the budget guards.
	AssignmentCount int
	// Error carries the last failure's reason when State is failed; nil
	// otherwise.
	Error *string
}

// AgentGroupSummary is the group transcript's versioned summary
// (add-agent-groups design D1/D3): members incorporate it for history older
// than their packet window, keyed by SummaryVersion in their cursor. Since
// schema v26 (add-group-threads design D5) the summary is per thread — the
// store keys it to the group's live thread, so a started thread begins
// summary-less while the outgoing chapter retains its own.
type AgentGroupSummary struct {
	// GroupID names the group the summary belongs to; GetSummary/SaveSummary
	// address it by group and the store resolves the group's live thread.
	GroupID string
	// ThreadID is the owning thread row's id (the group's live thread for a
	// save); populated by reads.
	ThreadID string
	// Version increments on every save; 0 means no summary yet.
	Version int64
	// ThroughSeq is the transcript Seq the summary covers through.
	ThroughSeq int64
	Text       string
}

// AgentGroupThread is one chapter of a group's shared transcript
// (add-group-threads design D1): messages keep their per-group sequence and
// authorship; the thread is an assignment on each message. At most one live
// (non-archived) thread per group exists — schema v26's partial unique
// index — and archived threads are read-only chapters retained with their
// transcripts and summaries.
type AgentGroupThread struct {
	// ID is store-assigned when empty and immutable afterwards.
	ID string
	// GroupID locates the owning group; the foreign key cascades on group
	// delete.
	GroupID string
	// Title is the display title; a minted thread stays untitled ("") until
	// its first user message lands, then takes the message's truncated
	// leading text (design D9).
	Title string
	// CreatedAt is stamped by the store (UTC) when empty.
	CreatedAt time.Time
	// ArchivedAt marks the thread archived; the zero time reads a live
	// thread (the Session.ArchivedAt mapping precedent).
	ArchivedAt time.Time
}

// Vault item kinds — the VaultItem.Kind vocabulary
// (add-browser-login-handover design D5). v1 stores logins only; new kinds
// arrive as explicit migrations widening the CHECK vocabulary.
const (
	// VaultKindLogin marks a stored website login: an origin, a username,
	// and a sealed secret.
	VaultKindLogin = "login"
)

// VaultItem is one row of the vault (add-browser-login-handover design
// D5): metadata in the clear, the secret sealed. SecretBlob carries the
// AES-GCM ciphertext — write-only by convention, per the CredentialSet
// discipline: it never serializes (json:"-"), the only plaintext consumer
// being the reveal/fill path, and no surface ever reads it back.
type VaultItem struct {
	ID   string
	Kind string
	Name string
	// Origin is the normalized login origin (lowercased scheme+host).
	Origin   string
	Username string
	// AddedBy records who handed the secret over (the agent name, or the
	// user through settings).
	AddedBy string
	// SecretBlob is the sealed secret (AES-GCM ciphertext, nonce
	// prefixed). It must never serialize or be logged.
	SecretBlob []byte `json:"-"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
