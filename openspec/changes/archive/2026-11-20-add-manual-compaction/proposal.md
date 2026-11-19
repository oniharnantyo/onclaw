# Proposal

## Why

Compaction exists and works, but only fires automatically at 80% of the model's context limit, and the user cannot ask for it. Before handing an agent a large new task, or when the thread feels heavy, the user wants to compact now — on their terms — rather than waiting for the threshold.

## What Changes

- **`/compact` composer command** — typed at the start of the composer (same start-of-text grammar as `/new`), it compacts the current session immediately: loads the log, takes the boundary at the last turn edge, runs the existing summarizer (whose prompt already flushes durable facts to agent memory), and persists the checkpoint. The existing thread marker renders as usual.
- **Refusals are visible** — while a turn is in flight, `/compact` refuses with a reason (the boundary would slice a live turn); when nothing is compactable, it reports a quiet no-op rather than pretending to compact.
- **View-summary affordance** — the compaction marker in the transcript gains a control to read the summary text it stands for.
- **No new backend machinery** — this change only adds a service surface over the existing `RunCompaction`; the checkpoint model, threshold gate, memory flush, and marker pipeline already ship.

## Capabilities

### New Capabilities

<!-- none -->

### Modified Capabilities

- `agent-runtime`: adds manual compaction — the user can invoke compaction on demand, with the same persistence and transcript guarantees as the automatic gate.
- `chat-view`: adds the `/compact` composer command and a view-summary affordance on the compaction marker.

## Impact

- **Backend**: `internal/agents` (manager-level manual compaction entry with busy guard and model resolution over the existing `RunCompaction`), `internal/services` (chat service method), regenerated bindings.
- **Frontend**: `composerTriggers.tsx` (command catalogue), `ChatComposer.tsx` (interception seam — proven by `/new`), compaction entry component (view-summary control).
- **Tests**: manager compaction tests (busy refusal, no-op), chat composer tests, compaction entry component test.
