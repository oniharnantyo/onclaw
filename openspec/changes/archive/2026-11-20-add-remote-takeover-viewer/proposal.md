# Proposal: add-remote-takeover-viewer

## Why

Browser takeover today relaunches the profile's Chromium headed on the host — perfect on a desktop gateway, impossible on a display-less server (no window a person can touch, and no way to see what to do). Yet takeover matters most on servers: agents hit SSO walls and captchas exactly when working unattended. The fix streams the *existing held browser session* to the client's takeover card over CDP — screencast frames out, pointer/key input back — so takeover works headless, from any client shape, with no virtual display, no VNC server, and no new ports. This is the design OpenBot ships for remote tab viewing (`browser-view-gateway.ts`), adapted to buddies' takeover moment. With machine sandboxes absent (or for agents that remain host-side), this is the takeover path.

## What Changes

- Takeover on a display-less host changes from headed-relaunch to **streamed takeover**: the held browser session (already launched by the manager, headless) is streamed to the requesting client's takeover card via CDP `Page.startScreencast` (JPEG frames, damage-driven), and the card dispatches pointer/key input back via CDP `Input.dispatchMouseEvent`/`dispatchKeyEvent` with coordinate mapping from canvas to viewport.
- New authenticated WebSocket lane on the public surface (inside the existing BearerGate wrap) carrying frames and input events for one takeover session; frames ride OUTSIDE the per-tab operation queue — watching and interacting never delay agent tool calls (OpenBot's design rule, adopted verbatim).
- Protected/secret entry interacts with the stream: while a session is under secret-protection hold, remote input is rejected and the live stream is torn down (existing protection semantics extend to the new lane).
- Takeover approval/consent unchanged: the attention card remains the gate; the card grows a canvas mode when the host advertises `takeover-remote`.
- Hosts WITH a usable display (desktop gateways) keep headed relaunch unchanged; the streamed path is selected by sandbox/capability resolution.
- Capability string `takeover-remote` advertised by display-less hosts that support the streamed path.

## Capabilities

### New Capabilities
- `remote-takeover-viewer`: the streamed takeover lane — session binding, frame/input framing, protection interaction, queue independence, and capability advertisement.

### Modified Capabilities
- `browser-use`: the User takeover requirement gains the streamed alternative for display-less hosts alongside headed relaunch.

## Impact

- `internal/browseruse` (takeover resolution: headed vs streamed; stream session lifecycle), `internal/cli`/`internal/httpapi` (WS lane route inside the gate), `frontend/src/features/chat` (takeover card canvas mode: frame render, input capture, coordinate mapping).
- cdproto is already a dependency (screencast + input domains).
- Tests: stream session lifecycle, frame/input framing, protection teardown, queue-independence, coordinate mapping, auth coverage on the lane.
- Depends on wave-1 capabilities; independent of the sandbox seam (works for host-side browsers).
