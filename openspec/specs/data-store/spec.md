# data-store Specification

## Purpose

Persist all application configuration and session history in a single-user SQLite database under `~/.buddies`, so both hosts and background services read and write consistent, durable state with no external database dependency.

## Requirements

### Requirement: Home directory layout

All app data SHALL live under `~/.buddies`: the SQLite database at `~/.buddies/buddies.db`, global skill files under `~/.buddies/skills/`, agent workspace directories under `~/.buddies/workspaces/<agent-slug>/`, stored attachment files under `~/.buddies/attachments/`, knowledge documents under `~/.buddies/knowledge/` (global documents at `~/.buddies/knowledge/global/`, agent-scoped documents at `~/.buddies/knowledge/agents/<agent-slug>/`), and logs under `~/.buddies/logs/`. An agent's workspace SHALL hold its prompt documents at its root, optional per-agent skills under `skills/`, subagent run transcripts under `.tasks/`, user-facing deliverables under `artifacts/` — not dot-prefixed, because the user is meant to find them — and its memory under `memory/` (the `MEMORY.md` index, fact notes, daily notes, and an `archive/` subdirectory), not dot-prefixed either, because the memory is meant to be readable and editable by the user. The directory structure SHALL be created on first run if missing; an agent's `artifacts/` and `memory/` directories SHALL be created on demand the first time a turn runs or a document is generated for that agent, so workspaces created before the directories existed need no migration.

#### Scenario: First run creates layout

- **WHEN** the app starts with no `~/.buddies` directory
- **THEN** the directory, database, skills directory, workspaces directory, attachments directory, knowledge directory, and logs directory are created

#### Scenario: Agent workspace directory lives under workspaces

- **WHEN** an agent with slug "scout" is created
- **THEN** its prompt documents live at `~/.buddies/workspaces/scout/`

#### Scenario: Subagent transcripts live under .tasks

- **WHEN** a subagent run of the agent "scout" completes
- **THEN** its transcript is stored under `~/.buddies/workspaces/scout/.tasks/`

#### Scenario: Deliverables live under artifacts

- **WHEN** a turn of the agent "scout" produces a file for the user
- **THEN** it lives under `~/.buddies/workspaces/scout/artifacts/`, and the directory exists even when the workspace predates it

#### Scenario: Attachment stored under home layout

- **WHEN** the user attaches a file to a chat message
- **THEN** the stored file lives under `~/.buddies/attachments/` under its capability key

#### Scenario: Knowledge documents live under their scope subtrees

- **WHEN** a global document and an agent-scoped document for slug "scout" exist
- **THEN** their files live at `~/.buddies/knowledge/global/` and `~/.buddies/knowledge/agents/scout/` respectively

#### Scenario: Memory lives under memory

- **WHEN** a turn runs for the agent "scout" whose workspace predates the memory layout
- **THEN** `~/.buddies/workspaces/scout/memory/` and `~/.buddies/workspaces/scout/memory/archive/` exist afterwards and the agent's notes are written there

### Requirement: Configuration persisted in the database

Agent definitions, provider settings, MCP server settings, hooks, gateway settings, and notification settings SHALL be stored in the SQLite database. An agent's prompt documents are the exception: they SHALL live as files in the agent's workspace directory, with the database row holding the slug, brief, prompt status, and the agent's stored procedural-avatar config (opaque JSON, empty when the avatar is derived from the id) but no document content. Every configuration change MUST be applied atomically and durably: a change is either fully persisted or not at all, and a crash between steps never leaves partial configuration.

#### Scenario: Config survives restart

- **WHEN** the user edits an agent's model and quits the app, then starts it again
- **THEN** the agent shows the edited model

#### Scenario: Document edit survives restart

- **WHEN** the user edits an agent's SOUL document and quits the app, then starts it again
- **THEN** the document file still holds the edited content

#### Scenario: Notification settings survive restart

- **WHEN** the user disables the Schedules notification category, quits the app, and starts it again
- **THEN** the Notifications pane shows the Schedules category still disabled

### Requirement: Agent workspace lifecycle

Each agent SHALL have exactly one workspace directory named by its slug. The directory SHALL be created when the agent is created and removed when the agent is deleted; deleting an agent MUST NOT remove its session history, which stays in the database. Deleting an agent MUST also clean up its group memberships: the agent is removed from every group's roster, a group whose lead it was falls the lead to the first remaining member, and its open group tasks are paused with a visible reason while the groups, their transcripts, and other members' work remain.

#### Scenario: Workspace removed on delete

- **WHEN** the user deletes an agent after generating its documents
- **THEN** the agent's workspace directory is gone while its past sessions remain listed in the data store

#### Scenario: Group membership cleaned on delete

- **WHEN** the user deletes an agent that belongs to groups
- **THEN** the agent is no longer a member of any group, groups it led have fallen back to their first remaining member, and those groups' transcripts remain intact

### Requirement: Event-sourced session history

Chat sessions SHALL be persisted as an ordered sequence of events (messages, tool calls, reasoning, approvals, cancellations, errors) with one session per conversation, and each session row SHALL carry its optional model and reasoning-effort overrides — empty values meaning the session inherits its agent's configuration. Reads of a session MUST reconstruct the transcript by replaying its events, including regenerated branch variants. Compaction checkpoints SHALL be stored with the session so a compacted context can be rebuilt, and interrupt/approval checkpoints SHALL be stored alongside them so a paused turn can resume after a restart.

#### Scenario: Transcript survives restart

- **WHEN** a user exchanges messages in a session and restarts the app
- **THEN** the full transcript of that session is shown again

#### Scenario: Session list per agent

- **WHEN** the user opens the chat menu and selects an agent
- **THEN** the sessions previously created for that agent are listed with their latest activity

#### Scenario: Session overrides survive restart

- **WHEN** a user picks a session-level model and effort, restarts the app, and sends a message
- **THEN** the overrides are still stored on the session and apply to that turn

#### Scenario: Regenerated variants replay

- **WHEN** a session with regenerated branch variants is reloaded
- **THEN** replaying the event sequence reconstructs the same variants the picker offered before the restart

### Requirement: Forward-only schema migrations

The database schema SHALL be versioned and migrated automatically at startup. Migration MUST run before services accept calls, and a failed migration MUST prevent startup with a clear error rather than running with a stale schema.

#### Scenario: Migration runs before services

- **WHEN** the app starts against a database older than the current schema
- **THEN** pending migrations are applied before the UI can interact with stored data

### Requirement: Concurrent access safety

The database SHALL allow concurrent reads and writes from UI-driven calls and background services without corruption or lost writes, using SQLite's write-ahead logging and bounded wait time for lock contention.

#### Scenario: Write during background activity

- **WHEN** the gateway or an agent turn is writing session events and the user simultaneously saves a settings change
- **THEN** both writes complete successfully

### Requirement: Per-agent hook assignments

The database SHALL store per-agent hook assignments as ordered rows scoped to the agent, separate from global hooks. Assignments SHALL survive restarts and SHALL be removed when the agent or the assigned hook is deleted.

#### Scenario: Assignment survives restart

- **WHEN** the user assigns a hook to an agent and restarts the app
- **THEN** the assignment is still present and applies to the agent's turns

#### Scenario: Deleting the hook removes assignments

- **WHEN** a hook assigned to agents is deleted
- **THEN** its assignments disappear from every agent

### Requirement: Per-tool settings

The database SHALL store per-tool configuration as key–JSON rows, used for the web_search provider chain (provider order and credentials). Tool settings SHALL survive restarts and MUST be applied atomically.

#### Scenario: Search chain survives restart

- **WHEN** the user saves a web_search provider chain and restarts the app
- **THEN** the chain is still configured and used by web_search

### Requirement: Provider model rows

The store SHALL persist each provider's model list as model rows: a model id
unique per provider, the model's context window in tokens, its image-input,
PDF-input, and video-input capability flags, an ordered reasoning-effort
list of free-form values (empty when undeclared), and an enabled flag. Row
identity SHALL be store-assigned and immutable; enabling, capability fields,
the effort list, and the model id's row are user-editable configuration.
Deleting a provider MUST remove its model rows. Forward-only migrations
SHALL create the table and seed existing canonical-type providers' rows from
the built-in catalog, and SHALL add the effort list and video-input fields
to existing rows without data loss.

#### Scenario: Model ids are unique per provider

- **WHEN** a model row is created with a model id the provider already has
- **THEN** the store rejects it as a duplicate

#### Scenario: Deleting a provider removes its models

- **WHEN** a provider is deleted
- **THEN** none of its model rows remain

#### Scenario: Migration seeds canonical providers

- **WHEN** the migration runs on a database with existing canonical-type
  providers
- **THEN** each of those providers has the built-in catalog's models as
  enabled rows with their capability data

#### Scenario: Effort list round-trips in order

- **WHEN** a model row is saved with the effort values `none`, `low`, `high`
- **THEN** reading the row returns exactly those values in that order, and
  an undeclared row reads back as empty

### Requirement: Document preset rows

The database SHALL store document presets as rows carrying a store-assigned id, a user-visible name unique per format, the format the preset applies to (only `pdf` in v1), and the preset's presentation configuration as opaque JSON. Presets SHALL survive restarts, and every change MUST be applied atomically. Deleting a preset MUST remove its row only and MUST NOT touch any generated file.

#### Scenario: Preset survives restart

- **WHEN** a preset is saved and the app restarts
- **THEN** the row still exists with the same configuration

#### Scenario: Preset names are unique per format

- **WHEN** a preset is created with a name another `pdf` preset already uses
- **THEN** the store rejects it as a duplicate

#### Scenario: Delete removes only the row

- **WHEN** a preset is deleted
- **THEN** its row is gone and generated documents in agent workspaces are untouched

### Requirement: Document catalog

The database SHALL catalog every knowledge document as a row carrying the filename, MIME type, size, scope (global or agent), the owning agent when scoped, an optional description, the ingestion source (user upload or agent save), and creation time. Rows SHALL survive restarts. A scope change SHALL update the row and move the stored file atomically — a cataloged document always has its file at its scope's location. Rows for agent-scoped documents SHALL be removed when their agent is deleted, together with their files.

#### Scenario: Catalog survives restart

- **WHEN** documents are uploaded and the app restarts
- **THEN** every document is still listed with its scope, description, and source

#### Scenario: Scope change moves row and file together

- **WHEN** an agent-scoped document is promoted to global
- **THEN** the catalog row reflects the global scope and the file exists only under the global subtree

#### Scenario: Agent deletion removes scoped rows

- **WHEN** an agent with scoped knowledge documents is deleted after confirmation
- **THEN** their catalog rows and files are gone while global documents and other agents' documents remain

### Requirement: Memory state rows

The database SHALL store derived memory state per agent — recall traces (session, turn, origin, query, hit paths with scores, time), per-note retention state (note name, retention score, recall counts, last recall time, first-seen time), staging state for promotion candidates (source reference, signals, first-staged time, promoted flag), and sweep state (watermark, last start, last finish, outcome, counts). These rows SHALL survive restarts, SHALL be rebuildable from the workspace memory files and traces, SHALL hold no note content, and SHALL be removed when their agent is deleted. Writes from a sweep and writes from a turn's `memory_search` SHALL both complete under concurrent access.

#### Scenario: Traces survive restart

- **WHEN** a turn records recall traces and the app restarts
- **THEN** the traces are still present and the next sweep uses them

#### Scenario: Rows hold no note content

- **WHEN** a note's retention state is read
- **THEN** it carries the note name and scores only, and the note's text comes from the workspace file

#### Scenario: Agent deletion removes memory rows

- **WHEN** an agent with recall traces, retention state, staging state, and sweep state is deleted
- **THEN** none of those rows remain while other agents' rows are untouched

#### Scenario: Sweep and turn write concurrently

- **WHEN** a sweep is updating retention state while a turn's `memory_search` records a trace
- **THEN** both writes complete successfully

### Requirement: Agent group persistence

Agent groups SHALL be persisted in the SQLite database: each group's name,
title, instructions, lead, archived flag, and revision; its membership
rows; its threads — one live thread per group enforced by a partial unique
index, archived threads retained with their archive stamps — and its
shared transcripts as ordered, authored message logs with stable
identifiers, a per-group sequence continuous across threads, and a thread
assignment on every message; each member's read position and summary
version for packet delivery; its tasks with owner, chain, state, and
revision; and a versioned transcript summary per thread. Group state
changes SHALL be applied atomically and durably, and a task's state SHALL
be persisted before it is dispatched so a crash never double-dispatches
it.

#### Scenario: Group survives restart

- **WHEN** the user creates a group, exchanges messages in it, starts a new thread, and restarts the app
- **THEN** the group, its members, its live and archived threads with their transcripts and authorship, and its task states are all restored

#### Scenario: Crash between persist and dispatch

- **WHEN** the app crashes after a task was persisted as queued but before its member turn started
- **THEN** the task is not running twice after restart, and the queued dispatch drains once

#### Scenario: Migration mints genesis threads

- **WHEN** the schema migrates a database holding groups with existing messages
- **THEN** each group gains one live genesis thread titled from its first historical user message, holding all of its messages with sequence and authorship preserved

### Requirement: Webhook trigger configuration and deliveries SHALL be persisted

The database SHALL store webhook endpoints as rows carrying a store-assigned id, a user-visible name unique among endpoints, the target (an agent id or a group id, one required), the prompt template, the enabled flag, and creation/update timestamps; each endpoint's credentials as ordered verifier rows carrying the engine kind, the preset label (when configured from a preset), the engine's non-secret config, and the secret material; and each endpoint's delivery log as bounded rows carrying the attempt timestamp, the HTTP status answered, the outcome, the produced session id or transcript message id, the authenticating verifier reference, and the sender delivery id when present. The listener address SHALL be stored with the gateway's trigger configuration. The schema version SHALL increment and migrate at startup per the existing migration rules, and per-endpoint delivery retention SHALL evict oldest-first.

#### Scenario: Fresh database migrates

- **WHEN** the app starts on an existing pre-webhooks database
- **THEN** migration creates the webhook tables, the schema version advances, services start, and pre-existing data is untouched

#### Scenario: Log retention

- **WHEN** an endpoint accrues more deliveries than the retention bound
- **THEN** the oldest rows are evicted and the log stays bounded

### Requirement: Session rows carry a message preview

Every session row returned by the session listing SHALL carry a `Preview`
string computed at query time from the session event log: the text of the
session's latest `user_message` or `assistant_message` event (whichever
has the higher sequence), with line breaks collapsed to single spaces and
leading/trailing whitespace trimmed. The preview SHALL be truncated to a
fixed rune-safe bound by the store so listings stay light regardless of
message length. A session whose log holds no such event SHALL carry an
empty preview. The field is additive and derived — the sessions table
gains no column and the preview is never persisted; deleting the session's
events removes the preview on the next read.

#### Scenario: Preview reflects the latest message

- **WHEN** a session's log ends with a user message followed by an assistant reply
- **THEN** the session row's preview is the assistant reply's text, collapsed and truncated to the store's bound

#### Scenario: Empty log yields an empty preview

- **WHEN** a session exists whose event log holds no user or assistant message text
- **THEN** the session row's preview is empty

#### Scenario: Preview is derived, not stored

- **WHEN** the session's events are deleted and the listing is read again
- **THEN** the session row's preview is empty — no migration or persisted column exists to retain it

