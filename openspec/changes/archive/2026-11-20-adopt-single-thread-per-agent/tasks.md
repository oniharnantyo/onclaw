# Tasks

## 1. Store schema and live-thread queries

- [x] 1.1 Add migration: nullable `archived_at` column on sessions, backfill every session except each agent's most-recently-active to now, then create the partial unique index on `agent_id WHERE archived_at IS NULL`; verify by running the store sqlite tests with updated schema pins (`go test ./internal/store/...`)
- [x] 1.2 Add `archived_at` to the session row mapping and `Session` type; verify by updating and running the sessions service tests (`go test ./internal/sessions/...`)
- [x] 1.3 Add the live-thread read: latest non-archived session per agent; archived sessions excluded from `SessionsByAgent` results used by the chat surface; verify with a service test covering zero/one/many archived sessions (`go test ./internal/sessions/...`)

## 2. Routing seam for every entry surface

- [x] 2.1 Add the manager-level `SessionForInbound(ctx, agentID)` — resolve the live thread, mint-on-miss, retry-on-unique-conflict by re-resolving the winner; verify with a manager test racing two concurrent resolves for an agent with no thread (exactly one session results) (`go test ./internal/agents/...`)
- [x] 2.2 Re-point scheduled fires: `internal/cli/schedule_runs.go` submits the prompt through the normal send path on `SessionForInbound`; verify the scheduler run tests assert a turn lands in the live thread and an overlapping fire queues (`go test ./internal/cli/... ./internal/scheduler/...`)
- [x] 2.3 Re-point agent-targeted webhook deliveries: `internal/cli/webhook_runs.go` uses `SessionForInbound`; verify webhook run tests assert no new session per delivery and the delivery log records the thread's session id (`go test ./internal/cli/...`)
- [x] 2.4 Re-point telegram message dispatch to bind chat → effective agent → live thread, keeping per-chat queueing, origin stamping, and the initiator delivery rule; verify telegram service tests (`go test ./internal/channels/...`)

## 3. Archive path with guards and tidy flush

- [x] 3.1 Add the archive operation: refuse on `turns.Busy` (naming a pending approval when one is parked), run `compaction.RunCompaction` best-effort with failure surfaced as a note, then write `archived_at`; verify with agent tests covering the busy refusal, the approval refusal, the flush path, and the flush-failure path (`go test ./internal/agents/...`)
- [x] 3.2 Expose the archive operation on the chat service surface and regenerate bindings (`task common:generate:bindings`); verify the generated binding exists and `go build ./...` passes
- [x] 3.3 Route telegram `/new` through the archive operation, reporting refusals as chat messages; verify with a telegram control-command test (`go test ./internal/channels/...`)

## 4. Chat store: one thread per agent

- [x] 4.1 Rework `selectAgent` to resolve the agent's live thread on selection and keep the session-less empty state only for brand-new agents and post-archive; verify with store tests for agent switch, post-archive state, and the first-send mint (`cd frontend && npx vitest run src/features/chat/__test__/store.test.tsx --isolate=false`)
- [x] 4.2 Replace the `newSession` store action with the archive flow — call the archive binding, surface refusal reasons, land on the session-less empty state; verify with store tests covering the success, busy refusal, and approval refusal paths (same vitest target)
- [x] 4.3 Verify transcript windowing, live subscription, and turn-phase state survive the switch to one thread per agent; run the chat store suite (`cd frontend && npx vitest run src/features/chat/__test__/ --isolate=false`)

## 5. Roster replaces the session rail

- [x] 5.1 Rebuild `SessionRail.tsx` as the flat buddy roster: one row per agent (avatar, name, presence dot with working/waiting word from the turn-phase state), no session entries, no expander, no per-entry delete; group rows keep their existing grammar; verify with component tests asserting row grammar and the retired affordances (`cd frontend && npx vitest run src/features/chat/__test__/` — update `storeGroups` expectations)
- [x] 5.2 Rework the column search to filter roster rows by agent name with clear restoring the full roster; verify with a component test for filter and clear (same target)
- [x] 5.3 Wire the row new-chat control to the store archive flow with refusal announcements; verify with a component test covering an idle agent (archives) and a busy agent (refuses) (same target)
- [ ] 5.4 Confirm both themes and reduced motion for the new row states (working word, waiting state, refusal announcement); verify by a visual pass in the running app (`task dev`) in dark and light

## 6. Integration checks

- [x] 6.1 Full gate: `gofmt -w .`, `go vet ./...`, `go test ./...`, and `vp check src` in `frontend/`; fix fallout from the schema and store changes
- [ ] 6.2 Live smoke in `task dev`: two agents each with pre-existing sessions → migration keeps latest live; send from desktop, fire a schedule, send from telegram; all land in one thread; trigger `/new` → tidy flush note, empty state, next send mints fresh; `/new` mid-turn refuses
