# Tasks: add-group-threads

## 1. Schema v26

- [x] 1.1 Write migration `000026_group_threads.sql`: `group_threads` table (`id`, `group_id`, `created_at`, `archived_at`), genesis live-thread mint per group (titled from the first historical user message), `thread_id` column on `agent_group_messages` stamped to the genesis thread, `agent_group_summaries` re-keyed to `thread_id`, partial unique index `UNIQUE (group_id) WHERE archived_at IS NULL`. Verify: sqlite schema-pin tests extended per repo convention; a fixture DB with pre-existing groups migrates with message counts, sequences, and authorship preserved.
- [x] 1.2 Add the store-level thread queries: `ThreadsByGroup` (archived included, most-recent first), `LiveThreadByGroup`, `InsertThread`, `ArchiveThread` + `InsertThread` inside one transaction (the start), and thread-scoped message reads/append. Verify: store unit tests cover each query, the transactional start, and the unique-index `ErrDuplicate` on a lost live mint.

## 2. Groups service: resolution, start, reads

- [x] 2.1 Implement live-thread resolution at the transcript append choke point: resolve-or-mint with `ErrDuplicate` re-resolution (the `SessionForInbound` pattern), plus auto-titling on the first user message. Verify: groups-service unit tests cover append-to-live, mint-on-miss, race re-resolution, and titling; existing transcript tests stay green.
- [x] 2.2 Implement `StartThread(groupID)`: the group busy guard (turn or task in flight) with named refusals, the transactional archive+mint, and member-context re-baseline (`through_seq` 0, `summary_version` 0; member sessions untouched). Verify: unit tests cover success, each refusal, and the re-baseline; `go test ./internal/groups/...` passes.
- [x] 2.3 Scope transcript reads per thread (live default; archived paged read-only) and expose `Threads(groupID)` + `StartThread` on the chat service surface. Verify: service-level tests assert per-thread page isolation (no cross-thread leakage); `gofmt -w .`, `go vet ./...`, `go test ./...` pass.
- [x] 2.4 Regenerate wire bindings for the new bound methods. Verify: `task common:generate:bindings` clean; `go build ./...` passes.

## 3. Store: group threads in the frontend

- [x] 3.1 Add the group-thread slice: threads listing per group, start action with guarded refusal surfacing, and per-thread transcript paging wired into the group open path (live) and archived browse. Verify: `frontend/src/features/chat/__test__/store.test.ts` cases cover listing, start success/refusal, page isolation, and reload restoration.
- [x] 3.2 Route `/new` by open conversation: group open starts a group thread; agent open keeps today's behavior; refusals surface through the error slot with the named reason. Verify: store tests cover both routings and the refusal path.

## 4. Rail: group branch grammar

- [x] 4.1 Extract the branch grammar from `refine-roster-session-history` into a shared component and re-own it for group rows: trailing chevron + busy dot, pinned live child (pulse while a group turn runs), archived children with relative times, window-4/load-more-8, hover delete, one-at-a-time anchoring, shared motion contract. Verify: `SessionRail.test.tsx` cases cover group expansion, anchoring against agent branches, windowing, and delete confirm/cancel.
- [x] 4.2 Archived-thread browse and banner: activating an archived child opens its transcript read-only with the archived banner (single start-thread action, no input); deleting the viewed archived thread lands on the live thread. Verify: `ChatView.test.tsx` covers open, banner-absent-input, start-from-banner, and the delete landing.

## 5. Webhooks

- [x] 5.1 Verify group-targeted deliveries append through the resolved live thread (no dispatch-logic change expected) and record a regression test asserting a post-start delivery lands in the new live thread. Verify: webhook dispatch test passes; existing delivery tests stay green.

## 6. Verification

- [x] 6.1 Full gates: `gofmt -w .`, `go vet ./...`, `go test ./...`, frontend test suite, `openspec validate --change add-group-threads` (post-roster-archive for the stacked MODIFIED). Verify: all green, no rule weakened.
- [x] 6.2 Live smoke: start a chapter on a quiet group (old thread archives, auto-titling on first send), confirm the refusal while a group turn runs, browse an archived chapter read-only, fire a group-targeted webhook into the new chapter, restart and confirm restoration. Verify: observations recorded against the spec scenarios in a smoke note. — DONE live 2026-11-20: `.team/smoke/add-group-threads/live-evidence/notes.md` (v26 backfill at boot, 3 chapter starts with auto-titling, mid-turn refusal held, webhook 202 into live ch3, viewed-chapter delete landing on live, restart restoration).
