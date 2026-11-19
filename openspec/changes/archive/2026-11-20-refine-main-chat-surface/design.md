# Design

## Context

The surface is closer to the Grok grammar than the original research assumed: chat-view's transcript requirement already mandates "one flat reading surface" (reasoning as a quiet disclosure, tool rows inline, one shared left edge), and chat-tool-cards' anatomy already specifies the quiet one-line header with intent/outcome sentences. Two requirements actively contradict the target — the header ("quiet title bar… nothing else") and the composer's three mandated pickers — and four moves are additive. The Grok reference drawing and the UXUI-audit fixes live in the FigCraft sketch `design/grok-chat-adoption.figcraft`. See proposal.md for motivation.

## Goals / Non-Goals

**Goals:** the header reads the buddy's state; one pill owns "how this buddy thinks"; user messages join the flat measure; tool rows carry glyph + micro-stat; paused steps bind to their cards; the empty state offers work.

**Non-Goals:** approval-card buttons / rules engine (uncaptured sibling `add-approval-rules`), computer peek, memory event rows, FigCraft restyle, roster grammar (covered by `adopt-single-thread-per-agent`), any store action or pick-routing change.

## Decisions

**D1 — One derived turn-phase selector.** The store gains a single selector: `idle | working | waiting-approval`, computed from existing turn state plus pending-approval keys (approvals already key to interrupt IDs). The header word consumes it; the roster's working/waiting words from `adopt-single-thread-per-agent` derive from the same selector, so the two surfaces cannot disagree. Alternative considered: header-local derivation — rejected, two sources of truth.

**D2 — Pill fusion is presentation-only.** `ComposerPickers`' three pickers collapse into one pill component; the store actions, pick routing, persistence semantics, and ContextMeter are untouched. The pill's default marker shows only when both overrides are unset (the UXUI audit's "pill needs the inherited default-dot"). Squeeze ellipsizes the model segment first (audit fix).

**D3 — The user cue is additive, not a bubble removal fight.** No existing requirement mandates user bubbles; the new requirement pins the flat measure and author cue ("You · time"), and the implementation restyles `ChatUserMessage` to match. Verify with a ten-turn-thread read in both themes before sign-off (audit follow-up).

**D4 — Glyphs extend the quiet line; micro-stat prefers latency, then counts.** `toolDisplay.ts` already computes per-tool intent/outcome sentences and counts; the micro-stat renders latency when present, else the derived count. Leading glyph states: done / running / paused / failed — the paused state is the C3 hook.

**D5 — Paired region via guide line, keyed on interrupt identity.** The approval card indents beneath the paused step with a shared left guide line (the UXUI audit's required visible linkage). Pairing matches step-to-card by the approval's existing interrupt ID; no new store state; reload-stable because both sides re-derive from persisted events.

**D6 — Chips come from the agent's own material.** Up to three chips: description-derived prompts plus the two most-used skills, generated locally from data the view already has — no model call, no new backend. Click fills, never sends (audit-checked behavior).

## Risks / Trade-offs

- [Header word and roster word could drift] → Both consume the D1 selector.
- [Glyph noise on long tool runs] → Glyphs replace, not add, state markers the cards already carry; folding behavior is unchanged, and heavy turns still collapse per the existing requirement.
- [Chips suggest stale skills] → Drawn from the agent's most-used set at render time; empty when no material exists rather than guessing.

## Migration Plan

None — frontend presentation only, no data or wire changes.

## Open Questions

None.
