// Package fake implements an in-memory store.Store for unit tests. Entities
// are held as values behind one mutex; every read returns a copy so callers
// can never alias the fake's internal state. WithTx provides no isolation:
// it simply runs fn against the same store — atomicity semantics are
// exercised against the sqlite adapter, not here.
package fake

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

// Store is the in-memory implementation of store.Store.
type Store struct {
	mu sync.Mutex

	agents          map[string]store.Agent
	sessions        map[string]store.Session
	providers       map[string]store.Provider
	mcpServers      map[string]store.MCPServer
	mcpOAuthTokens  map[string]store.MCPOAuthToken // key: serverID
	schedules       map[string]store.Schedule
	channels        map[string]store.Channel       // key: slug id ("telegram" today)
	channelUsers    map[int64]store.ChannelUser    // key: telegram user id
	channelChats    map[int64]store.ChannelChat    // key: telegram chat id
	channelPairings map[int64]store.ChannelPairing // key: telegram user id
	channelReceipts map[channelReceiptKey]store.ChannelUpdateReceipt
	hooks           map[string]store.Hook
	gatewaySettings *store.GatewaySettings
	// notificationSettings is the singleton desktop-notification
	// configuration row (add-desktop-notifications design D4); nil until the
	// first save, mirroring the defaults-when-absent convention.
	notificationSettings *store.NotificationSettings
	sessionEvents        map[string][]store.SessionEvent // key: sessionID, kept in Seq order
	checkpoints          map[string][]byte
	skills               map[string]store.Skill          // key: name
	toolStates           map[string]store.ToolState      // key: name
	agentHooks           map[agentHookKey]int            // key: (agentID, hookID), value: position
	hookExecutions       []store.HookExecution           // append-only audit trail
	toolSettings         map[string]string               // key: tool, value: opaque JSON
	attachments          map[string]store.Attachment     // key: capability key
	documents            map[string]store.Document       // key: document id
	documentPresets      map[string]store.DocumentPreset // key: preset id
	providerModels       map[int64]store.ProviderModel
	nextModelID          int64
	memoryTraces         map[string]store.MemoryTrace // key: trace id, append-only
	memoryNotes          map[memoryNoteKey]store.MemoryNoteState
	memoryStaging        map[memoryStagingKey]store.MemoryStaging
	memorySweeps         map[string]store.MemorySweep // key: agent id
	agentGroups          map[string]store.AgentGroup  // key: group id
	// agentGroupMembers and agentGroupContexts share the (groupID,
	// agentID) pair key; the messages are keyed by group and kept in Seq
	// order; the threads are keyed by thread id; since the per-thread
	// summaries (add-group-threads design D5) the summary map is keyed by
	// the owning thread id, mirroring schema v26.
	agentGroupMembers   map[agentGroupPair]store.AgentGroupMember
	agentGroupMessages  map[string][]store.AgentGroupMessage // key: groupID, kept in Seq order
	agentGroupContexts  map[agentGroupPair]store.AgentGroupContext
	agentGroupTasks     map[string]store.AgentGroupTask    // key: task id
	agentGroupSummaries map[string]store.AgentGroupSummary // key: owning thread id
	agentGroupThreads   map[string]store.AgentGroupThread  // key: thread id
	vaultItems          map[string]store.VaultItem         // key: item id
	webhookEndpoints    map[string]store.WebhookEndpoint   // key: endpoint id
	webhookVerifiers    map[string][]store.WebhookVerifier // key: endpoint id, kept in Position order
	webhookDeliveries   map[string][]store.WebhookDelivery // key: endpoint id, kept newest-first
	// identityPEM is the lazily generated server identity key
	// (add-device-pairing design D2); empty until first ensured.
	identityPEM    string
	pairingCodes   map[string]fakePairingCode // key: code hash (plaintext never held)
	devices        map[int64]store.Device     // key: device id
	nextDeviceID   int64
	deviceSessions map[string]fakeDeviceSession // key: session token hash
	// templateDir is the lazily created directory the filesystem-backed
	// template store roots at (see documenttemplates.go); empty until a
	// template is first stored or looked up through the aggregate.
	templateDir string
}

// New returns an empty in-memory store.
func New() *Store {
	return &Store{
		agents:              make(map[string]store.Agent),
		sessions:            make(map[string]store.Session),
		providers:           make(map[string]store.Provider),
		mcpServers:          make(map[string]store.MCPServer),
		mcpOAuthTokens:      make(map[string]store.MCPOAuthToken),
		schedules:           make(map[string]store.Schedule),
		channels:            make(map[string]store.Channel),
		channelUsers:        make(map[int64]store.ChannelUser),
		channelChats:        make(map[int64]store.ChannelChat),
		channelPairings:     make(map[int64]store.ChannelPairing),
		channelReceipts:     make(map[channelReceiptKey]store.ChannelUpdateReceipt),
		hooks:               make(map[string]store.Hook),
		sessionEvents:       make(map[string][]store.SessionEvent),
		checkpoints:         make(map[string][]byte),
		skills:              make(map[string]store.Skill),
		toolStates:          make(map[string]store.ToolState),
		agentHooks:          make(map[agentHookKey]int),
		toolSettings:        make(map[string]string),
		attachments:         make(map[string]store.Attachment),
		documents:           make(map[string]store.Document),
		documentPresets:     make(map[string]store.DocumentPreset),
		providerModels:      make(map[int64]store.ProviderModel),
		nextModelID:         1,
		memoryTraces:        make(map[string]store.MemoryTrace),
		memoryNotes:         make(map[memoryNoteKey]store.MemoryNoteState),
		memoryStaging:       make(map[memoryStagingKey]store.MemoryStaging),
		memorySweeps:        make(map[string]store.MemorySweep),
		agentGroups:         make(map[string]store.AgentGroup),
		agentGroupMembers:   make(map[agentGroupPair]store.AgentGroupMember),
		agentGroupMessages:  make(map[string][]store.AgentGroupMessage),
		agentGroupContexts:  make(map[agentGroupPair]store.AgentGroupContext),
		agentGroupTasks:     make(map[string]store.AgentGroupTask),
		agentGroupSummaries: make(map[string]store.AgentGroupSummary),
		agentGroupThreads:   make(map[string]store.AgentGroupThread),
		vaultItems:          make(map[string]store.VaultItem),
		webhookEndpoints:    make(map[string]store.WebhookEndpoint),
		webhookVerifiers:    make(map[string][]store.WebhookVerifier),
		webhookDeliveries:   make(map[string][]store.WebhookDelivery),
		pairingCodes:        make(map[string]fakePairingCode),
		devices:             make(map[int64]store.Device),
		nextDeviceID:        1,
		deviceSessions:      make(map[string]fakeDeviceSession),
	}
}

func (s *Store) Agents() store.AgentStore                    { return &agentStore{s} }
func (s *Store) Sessions() store.SessionsStore               { return &sessionsStore{s} }
func (s *Store) Providers() store.ProviderStore              { return &providerStore{s} }
func (s *Store) MCPServers() store.MCPServerStore            { return &mcpServerStore{s} }
func (s *Store) MCPOAuthTokens() store.MCPOAuthTokenStore    { return &mcpOAuthTokenStore{s} }
func (s *Store) Schedules() store.ScheduleStore              { return &scheduleStore{s} }
func (s *Store) Channels() store.ChannelStore                { return &channelStore{s} }
func (s *Store) Hooks() store.HookStore                      { return &hookStore{s} }
func (s *Store) GatewaySettings() store.GatewaySettingsStore { return &gatewaySettingsStore{s} }
func (s *Store) NotificationSettings() store.NotificationSettingsStore {
	return &notificationSettingsStore{s}
}
func (s *Store) SessionEvents() store.SessionEventStore     { return &sessionEventStore{s} }
func (s *Store) Checkpoints() store.CheckpointStore         { return &checkpointStore{s} }
func (s *Store) Skills() store.SkillRegistry                { return &skillRegistry{s} }
func (s *Store) ToolStates() store.ToolStateStore           { return &toolStateStore{s} }
func (s *Store) AgentHooks() store.AgentHookStore           { return &agentHookStore{s} }
func (s *Store) HookExecutions() store.HookExecutionStore   { return &hookExecutionStore{s} }
func (s *Store) ToolSettings() store.ToolSettingStore       { return &toolSettingStore{s} }
func (s *Store) Attachments() store.AttachmentStore         { return &attachmentStore{s} }
func (s *Store) Documents() store.DocumentStore             { return &documentStore{s} }
func (s *Store) DocumentPresets() store.DocumentPresetStore { return &documentPresetStore{s} }
func (s *Store) ProviderModels() store.ProviderModelStore   { return &providerModelStore{s} }
func (s *Store) Memory() store.MemoryStore                  { return &memoryStore{s} }
func (s *Store) Groups() store.AgentGroupStore              { return &agentGroupStore{s} }
func (s *Store) VaultItems() store.VaultItemStore           { return &vaultItemStore{s} }
func (s *Store) Webhooks() store.WebhookStore               { return &webhookStore{s} }
func (s *Store) Devices() store.DeviceStore                 { return &deviceStore{s} }

func (s *Store) Create(ctx context.Context, model *store.ProviderModel) error {
	return (&providerModelStore{s}).Create(ctx, model)
}

func (s *Store) ByID(ctx context.Context, id int64) (*store.ProviderModel, error) {
	return (&providerModelStore{s}).ByID(ctx, id)
}

func (s *Store) ByProvider(ctx context.Context, providerID string) ([]*store.ProviderModel, error) {
	return (&providerModelStore{s}).ByProvider(ctx, providerID)
}

func (s *Store) Update(ctx context.Context, model *store.ProviderModel) error {
	return (&providerModelStore{s}).Update(ctx, model)
}

func (s *Store) Delete(ctx context.Context, id int64) error {
	return (&providerModelStore{s}).Delete(ctx, id)
}

func (s *Store) DeleteByProvider(ctx context.Context, providerID string) error {
	return (&providerModelStore{s}).DeleteByProvider(ctx, providerID)
}

func (s *Store) UpsertMissing(ctx context.Context, models []*store.ProviderModel) (int, error) {
	return (&providerModelStore{s}).UpsertMissing(ctx, models)
}

func (s *Store) deleteProviderModelsLocked(providerID string) {
	for id, m := range s.providerModels {
		if m.ProviderID == providerID {
			delete(s.providerModels, id)
		}
	}
}

// WithTx runs fn against the same in-memory store; there is no transaction
// isolation to simulate.
func (s *Store) WithTx(_ context.Context, fn func(store.Store) error) error {
	return fn(s)
}

// Close is a no-op for the in-memory store.
func (s *Store) Close() error { return nil }

// nextID returns a random hex ID, mirroring the store-assigned identity of
// the real adapters.
func nextID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("fake: generate id: %v", err))
	}
	return hex.EncodeToString(b[:])
}

// stamp fills zero timestamps app-side, mirroring the app-managed timestamp
// invariant.
func stamp(createdAt, updatedAt *time.Time) {
	now := time.Now().UTC()
	if createdAt.IsZero() {
		*createdAt = now
	}
	if updatedAt.IsZero() {
		*updatedAt = now
	}
}
