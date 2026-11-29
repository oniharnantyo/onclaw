# Tasks: refine-roster-session-history

## 1. Backend: archived turn guard

- [x] 1.1 Add an archived check to the sessions service (`IsArchived`/`Archived` read helper over the existing row load) and wire refusals into `ChatService.Send` and `ChatService.Regenerate` that return a named "session is archived" error before any turn dispatch. Verify: new unit tests in `internal/services` assert the refusal for an archived id and a pass-through for a live id; `go test ./internal/services/... ./internal/sessions/...` passes.
- [x] 1.2 Map the archived refusal through the frontend error surface (the same failure-toast/error-slot path other send refusals take). Verify: store-level unit test asserts the error message renders for a mocked archived refusal; existing store tests stay green.

## 2. Backend: resume swap seam

- [x] 2.1 Add the store-level unarchive primitive (`Unarchive(ctx, id)` clearing `archived_at` — `ErrNotFound` on absent rows, no-op success on an already-live row; the manager validates archived-first with `ErrResumeLive`) plus a swap transaction (`SwapLive(ctx, agentID, archiveID, unarchiveID)`) that stamps one row and clears the other atomically — the partial unique index must hold inside the transaction. Verify: sqlite unit tests cover the happy swap, the not-found cases, and the busy interleave refusal; the two-live-rows invariant is asserted to be impossible post-swap.
- [x] 2.2 Implement `ResumeSession(ctx, agentID, sessionID)` on the manager: target-archived validation, the `ArchiveSession` busy guard reused (running turn, parked approval), the best-effort tidy-then-archive flush on the outgoing thread, then the swap transaction. Verify: manager unit tests cover success, each refusal, flush-failure-continues; `go test ./internal/agents/... ./internal/sessions/...` passes.
- [x] 2.3 Bind `ChatService.ResumeSession` (request carries agentID + sessionID; result names the newly live session) and regenerate the wire bindings. Verify: `task common:generate:bindings` regenerates cleanly; `gofmt -w .`, `go vet ./...`, `go build ./...` pass.

## 3. Store: archived-open selection

- [x] 3.1 Correct the stale LIVE-ONLY store comment at the `selectAgent` listing (the listing includes archived rows; the preview join and default live resolution filter them). Verify: comment reads the real contract; no behavior change, `go`/frontend suites unaffected.
- [x] 3.2 Add store tests proving `selectAgent(agentID, archivedSessionID)` resolves the explicit archived row through the existing filter, subscribes, and pages its transcript, and that the preview join still matches live rows only. Verify: new `frontend/src/features/chat/__test__/store.test.ts` cases pass.

## 4. Rail: expansion grammar

- [x] 4.1 Re-introduce the branch grammar in `SessionRail.tsx`: trailing chevron beside the presence dot, one-expanded-at-a-time anchored to `activeAgentID`, grid-rows reveal + chevron rotation on the shared motion tokens (static under reduced motion), children rendered from the store's `sessions` slice. Verify: new `SessionRail.test.tsx` cases — chevron toggles in place without store writes, anchor effect on context move, aria-expanded reflects state.
- [x] 4.2 Children: live thread pinned first with accent dot (running pulse while streaming, `now` marker), archived rows in store order with truncated titles + relative times, initial window 4 with load-more batches of 8. Verify: component tests cover ordering, the window, load-more append, and control retirement at exhaustion.
- [x] 4.3 Hover delete on archived children (cross-fade over the time, confirmation dialog, danger toast on backend refusal). Verify: component tests cover confirm/cancel paths and the refusal toast; a11y labels present.
- [x] 4.4 Search neutrality: the needle filters rows exactly as today and never toggles expansion. Verify: component test asserts expansion state survives a search round-trip.

## 5. Conversation surface: archived browsing + resume

- [x] 5.1 Archived view: activating an archived child opens the transcript read-only — header shows the session title under an Archived chip with no presence word, composer area replaced by the banner (no input), transcript windowing intact. Verify: `ChatView.test.tsx` cases cover open, header treatment, banner-absent-input, and windowing reuse.
- [x] 5.2 Banner resume action: activates the swap through the new binding, lands the resumed session live with the active row treatment, surfaces refusals (mid-turn, pending approval, flush note) visibly without mutating either thread. Verify: store-level tests mock the binding for success + each refusal; `ChatView.test.tsx` covers the landing.
- [x] 5.3 Deleting the viewed archived session lands on the agent's live thread. Verify: store test asserts the landing path.

## 6. Verification

- [x] 6.1 Full gates: `gofmt -w .`, `go vet ./...`, `go test ./...`, frontend `task test` (or the repo's vitest entry), `openspec validate --change refine-roster-session-history` (post-wave archive for the MODIFIED-blind-spot). Verify: all green, no rule weakened.
- [x] 6.2 Live smoke: expand an agent, browse an archived transcript read-only, resume the swap (watch the outgoing thread archive with its flush note), confirm the refusal while a turn streams, delete an archived row. Verify: observations recorded against the spec scenarios in a smoke note. — DONE live 2026-11-20: `.team/smoke/refine-roster-session-history/live-evidence/notes.md` (swaps ×3 both directions with outgoing stamps; refusal held ×2 mid-stream; delete driven via the shared group-branch dialog, see notes finding 1). — SUPERSEDED by the section-7 revision (the swap grammar these scenarios drove is retired).

## 7. Multi-live revision (2026-11-21: allow more than one session live)

- [x] 7.1 Migration `000027_multi_live_sessions.sql` dropping `idx_sessions_agent_live`; extend the schema-pin tests. Verify: an agent can hold several live rows; the v25 backfill rows stay archived; `go test ./internal/store/...` passes.
- [x] 7.2 Resume as plain unarchive: `ResumeSession` validates target-archived + agent-owned (`ErrResumeLive` on live), calls `Unarchive`, returns the resumed session — no swap, no outgoing busy guard, no tidy flush; `SwapLive`, `ArchiveSession`, `ArchiveResult`, `ResumeResult`, `ErrArchiveBusy`, `ErrArchiveApprovalPending` removed with their tests. Verify: rewritten manager/store/service/fake tests; `go test ./internal/...` passes.
- [x] 7.3 `StartSession(ctx, agentID)` mint on the manager + bound on the chat service; `SessionForInbound` simplified to most-recent-live resolve-or-mint (the `ErrDuplicate` re-resolution dies with the index). Verify: unit tests cover the mint and the most-recent-live routing; `go test ./internal/agents/... ./internal/services/...` passes.
- [x] 7.4 Telegram `/new` repointed to mint-and-pin (no archive, no refusal); deps seam updated. Verify: `go test ./internal/channels/telegram/...` passes.
- [x] 7.5 Frontend: `newChat` mints through `client.chat.startSession` and lands on the minted row (no archive sentinels); `resumeSession` returns void (no flush note); `RosterBranch` takes live children as an array (per-child pulse, newest reads `now`, live delete on agent rows); archived banner copy + resume without a note toast. Verify: store/SessionRail/ChatView tests updated; `task test` green; bindings regenerated.
- [x] 7.6 Full gates: `gofmt -w .`, `go vet ./...`, `go test ./...`, frontend suite, `openspec validate --change refine-roster-session-history`. Verify: all green, no rule weakened.
- [x] 7.7 Live smoke: boot the fresh bundle (v27 applies), /new mints parallel live threads, mid-turn /new allowed with the stream untouched, resume unarchives alongside the live set, live-child delete with landing on the next live row. Verify: observations recorded against the section-7 spec scenarios in a smoke note. — DONE live 2026-11-21: appended to `.team/smoke/refine-roster-session-history/live-evidence/notes.md` (mints ×2 with landing, mid-turn /new minted while count-to-400 streamed to completion, resume unarchived the accidentally-archived 07ca, three live deletes with landing; final DB identical to boot).
