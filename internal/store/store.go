package store

import "context"

// Store is the root persistence port: one accessor per aggregate plus
// transaction management. Configuration changes that span aggregates are
// made atomic by running them inside WithTx.
type Store interface {
	Agents() AgentStore
	Sessions() SessionsStore
	Providers() ProviderStore
	MCPServers() MCPServerStore
	MCPOAuthTokens() MCPOAuthTokenStore
	Schedules() ScheduleStore
	Channels() ChannelStore
	Hooks() HookStore
	GatewaySettings() GatewaySettingsStore
	// NotificationSettings returns the singleton desktop-notification
	// configuration store (add-desktop-notifications design D4).
	NotificationSettings() NotificationSettingsStore
	SessionEvents() SessionEventStore
	Checkpoints() CheckpointStore
	Skills() SkillRegistry
	ToolStates() ToolStateStore
	AgentHooks() AgentHookStore
	HookExecutions() HookExecutionStore
	ToolSettings() ToolSettingStore
	Attachments() AttachmentStore
	Documents() DocumentStore
	DocumentPresets() DocumentPresetStore
	// DocumentTemplates returns the on-disk template store holding the
	// uploaded skeletons of template-document presets
	// (add-document-editing design D6). It is filesystem-backed — it needs
	// the data directory, not the database — so implementations root it at
	// the aggregate's data directory and it takes no part in WithTx.
	DocumentTemplates() DocumentTemplateStore
	ProviderModels() ProviderModelStore
	ProviderModelStore
	Memory() MemoryStore
	// Groups returns the agent-group aggregate store
	// (add-agent-groups design D1).
	Groups() AgentGroupStore
	// VaultItems returns the vault item store
	// (add-browser-login-handover design D5): metadata in the clear,
	// secrets as opaque sealed blobs.
	VaultItems() VaultItemStore
	// Webhooks returns the webhook trigger aggregate store
	// (add-webhook-triggers design D7): endpoints, ordered verifiers, and
	// the bounded per-endpoint delivery log. The listener address rides
	// GatewaySettings.
	Webhooks() WebhookStore
	// Devices returns the device-pairing aggregate store
	// (add-device-pairing design D1–D3): the server identity key, enrolled
	// client devices, hash-only pairing codes, and per-device session
	// tokens.
	Devices() DeviceStore
	// WithTx runs fn atomically: every write fn makes through the Store it
	// receives commits together, or — when fn returns an error — rolls
	// back, leaving no partial rows.
	WithTx(ctx context.Context, fn func(Store) error) error
	Close() error
}
