# remote-takeover-viewer Specification

## Purpose

Make browser takeover work on display-less hosts by streaming the held browser session to the client's takeover card — the person drives the real session from their screen — while preserving every protection and consent property takeover already has.

## Requirements

### Requirement: Streamed takeover on display-less hosts

On a host without a usable display, approving a takeover SHALL stream the held browser session to the requesting client's takeover card (screencast frames) and dispatch the person's pointer and key input back to the session. The stream SHALL carry the session's real page state — the person acts on the same browser the agent was using, not a copy. Hosts with a usable display SHALL keep headed relaunch unchanged.

#### Scenario: Takeover on a VPS

- **WHEN** an agent on a display-less server parks a takeover and the person approves it from their client
- **THEN** the takeover card renders the held session's live page and the person's clicks and keystrokes act on that session

#### Scenario: Desktop takeover unchanged

- **WHEN** a takeover resolves on a desktop gateway with a usable display
- **THEN** the headed relaunch happens exactly as before, with no stream involved

### Requirement: Frame/input framing and independence

Screencast frames and input events SHALL ride a single authenticated WebSocket lane bound to one takeover session. Frame delivery SHALL remain outside the browser's per-tab operation queue: starting, watching, and interacting via the stream MUST NOT delay agent tool calls on the same session. Input SHALL be dispatched with coordinates mapped from the card's canvas to the session's viewport, and SHALL be rejected when the sender's session is not the stream's session.

#### Scenario: Watching never delays tool calls

- **WHEN** a person watches and interacts with a streamed takeover while the agent's queue holds pending operations
- **THEN** those operations proceed on their own schedule and the stream neither blocks them nor waits for them

#### Scenario: Wrong-session input refused

- **WHEN** input arrives on a lane bound to a takeover session it was not opened for
- **THEN** the input is dropped and the lane is closed

### Requirement: Protection tears the stream down

While the session is under secret-protection hold, remote input SHALL be rejected and the live stream SHALL be torn down; the stream SHALL resume only after protection releases. Existing protection semantics (blocked inspection, protected fields) SHALL apply unchanged to the streamed lane.

#### Scenario: Secret entry suspends the viewer

- **WHEN** a secure-submission protection hold engages on the streamed session
- **THEN** the card's input is refused, the stream stops, and both resume only after protection releases

### Requirement: Session scoping and teardown

A stream SHALL be bound to exactly one takeover session and one authenticated client, SHALL end when the takeover resolves (any party), the client disconnects, or the session's browser exits, and SHALL leave no residual state (no detached debugger session, no open lane) after its end. Ending the stream MUST NOT alter the session's own takeover semantics.

#### Scenario: Stream ends with the takeover

- **WHEN** the person resolves the takeover or the client disconnects mid-stream
- **THEN** the lane closes, the screencast detaches, and the takeover resolves through its normal path with no residual stream state
