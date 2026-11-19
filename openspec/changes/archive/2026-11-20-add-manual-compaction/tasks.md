# Tasks

## 1. Manual compaction entry

- [x] 1.1 Add the manager-level manual compaction entry: refuse on `turns.Busy`, quiet no-op when `HasCompactableView` is false, resolve the session's effective model through the existing path, then `RunCompaction`; verify with manager tests for success, busy refusal, no-op, and summarizer-failure-leaves-no-trace (`go test ./internal/agents/...`)
- [x] 1.2 Expose the chat service method over the entry and regenerate bindings (`task common:generate:bindings`); verify the binding exists and `go build ./...` passes

## 2. Composer command

- [x] 2.1 Add `/compact` to the slash catalogue and the submit-time interception (skipped in group send contexts, mirroring `/new`), surfacing refusals and the no-op as inline notices and clearing the composer on success; verify with composer tests (`cd frontend && npx vitest run src/features/chat/__test__/ --isolate=false`)
- [ ] 2.2 Confirm both themes for the inline notices; verify by a visual pass in the running app (`task dev`)

## 3. Marker summary affordance

- [x] 3.1 Add the summary-reveal control to the compaction marker entry, reading the entry's own payload; verify with a component test for reveal and that the transcript entry set is unchanged (`cd frontend && npx vitest run src/features/chat/__test__/ --isolate=false`)

## 4. Integration checks

- [x] 4.1 Full gate: `gofmt -w .`, `go vet ./...`, `go test ./...`, `vp check src` in `frontend/`
- [ ] 4.2 Live smoke in `task dev`: `/compact` on a heavy thread → marker appears, summary reveals, durable facts land in agent memory; `/compact` mid-turn refuses with the reason
