# Design — chat-session-previews

## D1 — Row grammar: two-line preview rows

The reference grammar (the user's screenshot): a taller two-line row —
bold title, muted one-line snippet — with the status dot at the row's
trailing corner and the active row tinted. Mapping onto the roster:

- `SideRow` gains a two-line variant: a `description?: ReactNode` prop
  that stacks a second, muted, single-line-truncated line under the label
  and grows the row (`h-[30px]` → py-based height, ~44px, min-h-0 kept).
  The existing single-line consumers (nav island rows, group rows,
  settings rails) are untouched — the variant is opt-in per row. The
  label/description stack lives in the same `min-w-0 flex-1` wrapper so
  both lines truncate; `title` keeps tooltip duty (label + snippet when
  present).
- The chat rail's agent rows opt in: `description` = the preview snippet
  (`text-[12px] text-muted`), presence word replaces the snippet while
  working/waiting (rank preserved from the restored roster grammar), and
  the presence dot moves into SideRow's `right` slot (trailing corner —
  the screenshot's grammar) instead of sitting inline in the secondary
  line. Idle rows carry no trailing node.
- The avatar grows with the row: 18 → 24 (`AgentAvatar size={24}`).
- The absolutely-positioned per-row controls (details `end-8`, new-chat
  `end-1`, both `top-1/2`) stay — vertical centering works unchanged on
  the taller row; the trailing presence dot sits at `end-2` INSIDE the
  row button (the `right` slot), so it cannot collide with the hover
  controls' reserved `pe-16`.
- Group rows stay single-line quiet rows (their `sub` busy dot unchanged).

## D2 — Preview data: additive, query-time, never persisted

- `store.Session` gains `Preview string` (bindings: `Session.Preview`).
  The SessionsStore contract's `List`, `ListByAgent`, `ByID`, and
  `LiveByAgent` all populate it — the rail reads the all-session listing,
  but per-agent reads stay consistent for free.
- SQLite impl: one correlated subquery per session against the events
  table — latest `seq` where `kind IN ('user_message','assistant_message')`
  and `text != ''`, take its text, collapse whitespace runs/newlines to
  single spaces, trim, truncate to 200 runes appending `…` (rune-safe in
  Go after the scan, not in SQL — SQL only bounds the scan with
  `substr(text, 1, 400)` as a payload guard). No migration: derived at
  read time, never written (spec: preview is derived, not stored).
- `internal/store/fake` parity: the fake derives the same way over its
  in-memory events so store-level tests cover the contract.
- Bindings regenerated (`task common:generate:bindings`, `--force`
  gotcha as usual) — `frontend/bindings/.../store/models.ts` picks up
  `Preview`.

## D3 — Freshness: ride `turns:changed`

The store already folds the app-wide running set from the backend's
`turns:changed` event (the `runningSessions` fold at store.ts:851) and
re-queries it at boot/focus. Previews hang off the same seam: when the
folded running set's identity changes (the existing `sameMembers`
comparison), the store refreshes the all-session listing through the
existing `refreshSessions` path. One extra listing query per running-set
flip — the same cadence the roster's phase flips already ride — not per
delta. The active agent's transcript ingest stays active-only; previews
never read entries.

## D4 — Snippet text rules

Latest message wins regardless of author (user or assistant) — no "You:"
prefix, matching the reference's neutral snippets. Tool/reasoning events
never surface. Empty/whitespace-only text yields no snippet (the row goes
quiet rather than showing an empty line).

## D5 — Tests and gates

- Store: sqlite tests pin the preview derivation (latest wins, whitespace
  collapse, truncation bound, empty log, derived-not-stored after
  DeleteAll); fake parity test.
- FE: SideRow two-line variant test; SessionRail suites extended —
  snippet renders under the name, presence word replaces the snippet,
  trailing dot position, quiet rows (no thread / empty text), freshness
  refresh on running-set flip (store-level test on the fold).
- Gates: `npx tsc --noEmit` clean, vitest per-suite with
  `--isolate=false`, `vp check src` at the pre-existing baseline
  (188 errors / 101 warnings), `gofmt`/`go vet`/`go test ./...` for the
  Go change, `task common:generate:bindings` before FE work consumes the
  field.
