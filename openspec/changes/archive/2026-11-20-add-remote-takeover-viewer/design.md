# Design: add-remote-takeover-viewer

## Context

Verified: takeover is a headed relaunch on the host (`internal/browseruse/takeover.go` — `__begin_takeover` relaunches the parked profile browser "headed and focused"; `launch.go` drops `--headless`, execs Chromium directly, watches for the DevTools endpoint, owns a process group). The browser session is already a chromedp/CDP session, and cdproto is already a dependency. OpenBot's shipped `browser-view-gateway.ts` validates the exact mechanism this change adapts: "BrowserHost streams the tab through CDP, and the gateway sends each frame as bytes and dispatches the pointer and key input that comes back, in fractions of the last frame, through the same access checks. Frames stay outside the per-tab operation queue." The two design nuggets adopted verbatim from that validation: frames outside the op queue, and protection rejecting remote input + tearing down live streams.

## Decisions

### D1 — Stream the held session, don't launch a viewer browser

The takeover card drives the *already-held* session's CDP connection. No second browser, no new profile, no display needed. This differs from OpenBot (which streams native tabs for viewing) because buddies' takeover moment already holds a session — the stream is the takeover surface itself, and the person's actions act on the real login flow directly.

### D2 — Screencast specifics

`Page.startScreencast` with JPEG frames, damage-driven (frames arrive on change), `everyNthFrame` capped for a 10–20 fps ceiling — login and captcha flows have a generous latency budget; smoothness is not the goal. Frames may be scaled by the browser, so the card maps canvas coordinates back through the frame's metadata (`deviceWidth/Height` vs displayed size) before dispatching input.

### D3 — One WS lane, one session, inside the gate

The lane rides the public server wrapped by BearerGate (the proxy passes any path; the gate covers every WS — the spike-server-mode finding that made this design trivially safe). Lane binding: open with a takeover session id issued by the approval flow; input frames carry the session binding and are dropped on mismatch. Frame delivery is decoupled from the per-tab operation queue by dispatching screencast events on their own goroutine with a small latest-frame buffer (drop stale frames under backpressure — a viewer wants the newest frame, not a queue of old ones).

### D4 — Protection extends to the lane

Secret-protection hold already blocks inspection and rejects remote input for the session; the stream joins that set: hold engages → screencast stops, lane input refused, card shows the protection state. Resume after release. This is OpenBot's "protection … invalidates existing live-view streams" rule, applied to buddies' protection hold (`attention.go` strong-protection semantics).

### D5 — Selection by capability, headed path untouched

Desktop gateways (usable display) keep headed relaunch byte-identical. Selection reads the sandbox/capability resolution: display-less host advertising `takeover-remote` → streamed; display host → headed; neither → tool unregistered (two-gate rule). The takeover card renders the canvas mode only when the host advertises the capability.

### D6 — Approval flow unchanged

The attention card remains the consent gate — approval issues the stream session id; decline/cancel closes nothing that was never opened. Resolve (success/failure/cancel) ends the lane deterministically.

## Risks / Trade-offs

- **Frame latency on bad links**: screencast over a long RTT is usable for logins but not pleasant; this change deliberately does not chase video-streaming quality (H.264/WebRTC are the escalation path, deferred — the machine-sandbox display panel covers the "watch a whole desktop" case better anyway).
- **Scaled-frame mapping bugs**: coordinate mismatch is the classic screencast failure; tests pin the mapping math and the card renders the frame's true bounds.
- **Debugger contention**: the held session's debugger is owned by the engine; the screencast attaches through the same CDP connection (no second debugger attach), so no contention — but any future second-attach feature must sequence behind this.
