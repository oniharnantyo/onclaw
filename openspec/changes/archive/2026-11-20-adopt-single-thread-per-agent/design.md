# Design

## Context

Sessions are event-sourced (`internal/sessions`): an append-only log per session, seq-assigned, with compaction checkpoints that filter what the model sees without touching the log. Four surfaces mint sessions today: the UI send path and `/new` (`store.newSession` → `chat.createSession`), scheduled fires (`internal/cli/schedule_runs.go:63`), webhook deliveries (`internal/cli/webhook_runs.go:40`), and telegram DM chats (per-chat persistent session, `internal/channels/telegram`). Telegram already serializes per chat and stamps origin; the runner already guards work with `turns.Busy` (`internal/services/chat.go:143` refuses deletes mid-turn). The chat column renders the per-agent accordion defined by chat-view's current "Sessions organized per agent" requirement. See proposal.md for motivation.

## Goals / Non-Goals

**Goals:**
- One live thread per agent, enforced at the store level, with every entry surface routed through one seam.
- `/new` as archive: guarded, memory-flushing, reversible-feeling (nothing deleted).
- The chat column becomes the flat buddy roster the Grok-grammar work assumes.
- Pre-existing multi-session agents migrate without losing anything.

**Non-Goals:**
- Archived-history UI (deferred follow-up), manual `/compact` + divider rendering (`add-manual-compaction`), the Grok visual pass (`refine-main-chat-surface`), the buddy right-bar tab (`add-buddy-panel`), group session semantics, proactive check-ins.

## Decisions

**D1 — Archive marker: nullable `archived_at` timestamp column.** `NULL = live`. Alternative considered: a `status` enum string. The timestamp wins — it matches the table's existing `created_at`/`last_activity_at` idiom, makes "latest non-archived" a plain indexed query, and the migration backfill is idempotent by construction.

**D2 — One live session per agent enforced by a partial unique index.** SQLite partial unique index on `agent_id WHERE archived_at IS NULL`. This is the load-bearing choice: two surfaces racing for an agent with no thread (cron fire and a telegram message landing together) cannot both mint. The mint path inserts; on unique conflict it re-resolves the winner and submits there. Application-level "latest non-archived" queries remain the read path.

**D3 — One routing seam: `SessionForInbound(ctx, agentID)`.** Manager-level: resolve the live thread, mint-on-miss with the D2 race guard. All four minters re-point: schedule fire, webhook agent-target delivery, telegram message dispatch, desktop send path. The desktop send path keeps its session-less empty state for a brand-new agent (no thread until first send — the existing send-path-only minter invariant). Group member sessions do not pass through this seam.

**D4 — Guards reuse the delete precedent.** `turns.Busy` already covers a turn paused on a pending approval (chat-view's re-entry requirement treats them as in-flight). `ArchiveSession` refuses on `Busy`; for the distinct "waiting on you" reason it additionally queries the pending approval and names it. One guard mechanism, two messages.

**D5 — Tidy-then-archive calls `compaction.RunCompaction` directly.** It is already standalone (`internal/agents/compaction/compact.go`) — session id, model, events, boundary, service in, checkpoint out, memory flush carried by `SummarizeSystemPrompt`. Best-effort: summarizer failure (provider down, `HasCompactableView` false) → note, archive proceeds. Alternative considered: archive as-is with no flush; rejected because `/new` is exactly when continuity matters and the flush is one small call. Alternative considered: blocking on flush; rejected — a provider outage must not wedge the primary action.

**D6 — Telegram binds chat → effective agent → live thread.** The per-chat persistent session collapses into the agent's thread the chat's override (or the default agent) resolves to. Per-chat queueing, origin stamping, `/stop`, `/status`, and the initiator delivery rule are untouched; `/new` from telegram routes through the same `ArchiveSession` guards and reports refusal reasons as chat messages.

**D7 — The roster is a pure presentation rebuild of the rail's data.** The store already holds every agent row plus per-agent turn phase (the running dot exists; the working/waiting word is the same turn-phase selector). No session entries, no expander, no per-entry delete; search filters agent names. Group rows keep their existing grammar untouched.

## Risks / Trade-offs

- [Context mixing across surfaces] — a telegram DM and the desktop share the buddy's context; two DM chats of one agent see each other's context in the model's view. → Accepted: single-user product (both senders are the same human), and the initiator delivery rule already prevents cross-surface push. The mixed context is the Grok model working as intended.
- [Fire pile-up on tight recurrences] — fires now queue behind a long cron turn instead of minting parallel sessions. → The queue drains in arrival order and prompts cannot be lost; the scheduler's existing missed-fire tolerance bounds pathological recurrences. Documented behavior change, spec'd in the scheduler delta.
- [Long-thread summarizer cost on `/new`] — huge threads pay one summarizer call. → Bounded by the existing compaction transcript renderer; acceptable for an explicit action.
- [Archived threads accumulate] — no UI path and no retention policy in this change. → Logs and `sessions/<id>/` dirs are small relative to workspaces; a retention/history change is the natural follow-up.

## Migration Plan

Single SQLite migration (next schema version): add nullable `archived_at` to sessions; add the D2 partial unique index; backfill `archived_at = now` for every session except each agent's most recently active one, ordered so the index is satisfiable (backfill before index creation, or create index after backfill). Rollback is unnecessary — the migration is additive and the old per-conversation frontend is replaced in the same cut. Store schema test pins updated in the same change.

## Open Questions

None — the one earlier open call (tidy-then-archive vs archive-as-is) is resolved as D5 with the alternative recorded.
