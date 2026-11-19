# Design

## Context

Compaction is fully built: `compaction.RunCompaction` (session id, model, events, boundary, sessions service in → checkpoint out) runs from the automatic 80% gate at `internal/agents/runner.go:208`; its summarizer prompt flushes durable facts to agent memory; the `KindCompaction` event it persists carries the summary text and token estimates and already renders in the thread as a marker entry. The composer's slash catalogue (`composerTriggers.tsx:40`) and its local interception seam (`ChatComposer.tsx:382`, `/new`) are the proven trigger path. See proposal.md for motivation.

## Goals / Non-Goals

**Goals:** a user-invoked compaction with visible refusals, riding every existing mechanism; a way to read what a marker stands for.

**Non-Goals:** changing the threshold, checkpoint model, or auto gate; auto/scheduled compaction of archived threads; editing a summary by hand.

## Decisions

**D1 — Manager-level entry, service surface over it.** The manager owns model resolution and the compaction adapters, so the manual entry lives there: resolve the session's effective model through the same path the turn gate uses, refuse on `turns.Busy`, check `HasCompactableView`, then `RunCompaction`. The chat service method is a thin pass-through (same shape as `DeleteSession`'s guard-then-delegate). Alternative considered: re-running the gate's logic in the service layer — rejected, it would duplicate model resolution.

**D2 — No new event kind; no checkpoint-fetch binding.** The `KindCompaction` marker event already carries `Summary`, `TokensBefore`, `TokensAfter` (`internal/sessions/types.go:286`), so the view-summary affordance reads the marker entry's own payload. Alternative considered: fetching the checkpoint record by id — rejected, unneeded payload plumbing.

**D3 — `/compact` intercepts like `/new`.** Same start-of-text catalogue entry, same submit-time interception in the composer; group-send contexts skip the command (they have no single session — mirroring the existing `/new` group guard).

## Risks / Trade-offs

- [Manual compaction of a huge thread costs a summarizer call] → Explicit user action; bounded by the existing transcript renderer; refusals keep it off live turns.
- [Users may expect compaction to free transcript space visually] → The marker states it affects the model's context, not the transcript (existing copy contract).

## Migration Plan

None — additive surface over shipped machinery.

## Open Questions

None.
