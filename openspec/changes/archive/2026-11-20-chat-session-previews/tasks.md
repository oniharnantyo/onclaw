# Tasks — chat-session-previews

## 1. Backend: preview on session rows

- [x] 1.1 Add `Preview` to `store.Session`; populate it in the sqlite
      `SessionsStore` reads (`List`, `ListByAgent`, `ByID`, `LiveByAgent`)
      via the events-table subquery per design D2 (latest
      user/assistant text, whitespace-collapsed, 200-rune truncation,
      SQL-side `substr` scan guard); no migration.
- [x] 1.2 Fake store parity: derive the preview over the fake's in-memory
      events; store-level sqlite tests pin the derivation matrix (latest
      wins, collapse, truncation, empty log, empty after DeleteAll).
- [x] 1.3 `gofmt -w .`, `go vet ./...`, `go test ./...` green; regenerate
      bindings (`task common:generate:bindings`) so `Session.Preview`
      lands in the FE models.

## 2. Frontend: two-line rows + freshness

- [x] 2.1 `SideRow` two-line variant (opt-in `description` prop per
      design D1): stacked truncated secondary line, taller row, trailing
      `right` slot already present; variant test.
- [x] 2.2 Chat rail agent rows adopt the variant: preview snippet as the
      description (from the agent's live session row's `Preview`),
      presence word overrides it, presence dot into the `right` slot,
      avatar 24; group rows and per-row controls untouched.
- [x] 2.3 Freshness: refresh the all-session listing when the folded
      running set's membership changes (store fold at `turns:changed`),
      through the existing `refreshSessions` path; store-level test.
- [x] 2.4 Extend the SessionRail suites (snippet, presence override,
      trailing dot, quiet rows) and keep the full existing named-row
      suite green; `npx tsc --noEmit` clean; `vp check src` at baseline.

## 3. Verification

- [x] 3.1 All gates green (Go + FE + bindings consistent); run the
      verifier.
- [x] 3.2 Live smoke: previews render for agents with history, a
      background agent's snippet follows its finished turn, presence
      words override snippets while working/waiting, both themes.
      (2026-11-19: live turn minted on a fresh Joni thread — working… +
      trailing dot captured, snippet "Halo, aku Joni — tanya apa…"
      appeared on the terminal fold; archived rows went quiet live
      (Scout); light + dark captured to .zcode/v2/visualizations/.)
