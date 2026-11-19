# Proposal

## Why

The Grok Bot grammar research left the conversation surface as the last unreached piece: the specs already mandate the flat reading surface and the quiet one-line tool cards, but the composer still carries three separate pickers, the header is mute about what the buddy is doing, and the empty state greets without offering work. This is the alignment pass — small presentation moves, no new machinery.

## What Changes

- **Header speaks** — the chat header carries the agent's identity and a live status word derived from turn phase: `working…` while a turn runs, `waiting for you` while parked on an approval, quiet when idle. Today's spec forbids exactly this ("quiet title bar… nothing else"), so the header requirement is replaced.
- **Fused mode pill** — the composer's three session controls (agent, model, effort pickers) become one pill reading `model family · effort`, with a quiet default marker when both inherit agent defaults, a popover of MODEL and EFFORT sections plus a reset-to-defaults row, and model-first squeeze when narrow. Agent switching moves to the roster entirely (`adopt-single-thread-per-agent`); store actions and pick routing are untouched.
- **User messages join the flat surface** — user messages render in the shared column measure with a compact author cue, not as contrast bubbles.
- **Step-row glyphs** — tool-card headers gain a leading status glyph (done / running / paused / failed) and a right-aligned micro-stat (latency, or the counts toolDisplay already computes); folding, collapse persistence, and quiet-line anatomy are untouched.
- **Waiting pairing** — the paused step row and the approval card it spawned read as one region: the card indents under the step with a shared guide line, so "what is paused" and "what needs you" are visually bound.
- **Briefing chips** — the empty-state greeting gains 2–3 preset chips drawn from the agent's own material (description lines, its most-used skills); activating one FILLS the composer, it does not send.
- **Out of scope**: approval-card buttons and rules engine (`add-approval-rules`, uncaptured), the computer peek (`add-takeover-peek`), memory event rows, the FigCraft soot+lime restyle, the roster (covered by `adopt-single-thread-per-agent`).

## Capabilities

### New Capabilities

<!-- none -->

### Modified Capabilities

- `chat-view`: "Chat header" replaced — identity plus live status word instead of the mute title bar; "Composer affordances" replaced — three pickers fuse into one mode pill, agent switching moves to the roster; adds the user-message authoring cue and the empty-state preset chips.
- `chat-tool-cards`: adds the leading status glyph and right micro-stat to the card header grammar, and the paused-step pairing with its approval card.

## Impact

- **Frontend only**: `ChatHeader.tsx` (+ store turn-phase selector), `ComposerPickers.tsx` (fusion; pick routing unchanged), `ChatUserMessage.tsx`, `tool-timeline.tsx` + `tools/toolDisplay.ts` (glyph + micro-stat re-skin), approval gate region (pairing), `ThreadEmptyState.tsx` (chips).
- **Backend**: none — the turn phase is derivable from existing store state; approvals already key to interrupt IDs.
- **Tests**: header/store turn-phase tests, composer pill tests (pick routing asserted unchanged), tool-card glyph/micro-stat tests, pairing test, greeting-chip test; both themes and reduced motion on every move.
