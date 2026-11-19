# Spec Delta

## ADDED Requirements

### Requirement: Status glyph and micro-stat

A tool-card header SHALL carry a leading status glyph — a done mark, a
running chevron, a paused mark, or a failed mark — reflecting the call's
state, alongside the existing icon, display name, one-line sentence, and
disclosure control. The header SHALL also carry a right-aligned micro-stat:
the call's latency when a duration is known, otherwise a compact count the
tool's display mapping derives (rows read, files touched, hits found) when
one exists. The glyph and micro-stat MUST honor both themes, and activity
motion on the glyph MUST flatten under reduced motion. The existing folding,
collapse persistence, and quiet-line anatomy are unchanged.

#### Scenario: Glyph tracks the call state

- **WHEN** a tool call moves from running to completed in the transcript
- **THEN** its header's leading glyph changes from the running chevron to the done mark without the card being duplicated

#### Scenario: Micro-stat prefers latency then counts

- **WHEN** a completed call has a known duration
- **THEN** the header's right micro-stat shows the latency; a completed call without a duration but with a derived count shows the count instead

### Requirement: Paused step pairing with its approval card

When a tool call parks the turn on a pending approval, its card's paused
glyph and the approval card rendered for that interruption SHALL read as one
region: the approval card SHALL indent beneath the paused step's position in
the transcript flow with a shared guide line binding them, so the paused
action and the card awaiting the user are visually bound. The pairing SHALL
key on the approval's existing interrupt identity — no new approval state is
introduced — and MUST hold across transcript reloads. When the approval
resolves, the card retires per its own rules and the step's glyph advances
with the resumed call.

#### Scenario: Paused step and card read as one

- **WHEN** a tool call parks the turn on an approval in the transcript
- **THEN** the card shows the paused glyph and the approval card renders indented beneath it on a shared guide line

#### Scenario: Pairing survives reload

- **WHEN** the user reloads the transcript while the approval is still pending
- **THEN** the paused step and its approval card re-render as the same bound region

#### Scenario: Resolution unbinds the region

- **WHEN** the user resolves the approval
- **THEN** the approval card retires and the step's glyph advances to the resumed state without leaving a stray bound region
