# Tasks: add-remote-takeover-viewer

## 1. Stream session (backend)

- [x] 1.1 Stream session lifecycle in `internal/browseruse`: issue session id at approval, bind screencast + input dispatch to the held session's CDP connection, deterministic teardown (resolve/disconnect/browser-exit), no residual debugger state
- [x] 1.2 Screencast pump: own goroutine, latest-frame buffer with stale-frame drop, JPEG frames with metadata (frame bounds for coordinate mapping)
- [x] 1.3 Input dispatch: pointer/key via cdproto input domain, canvas→viewport coordinate mapping, session-binding check on every input frame, rejection during protection hold
- [x] 1.4 Protection integration: hold engages → screencast stop + input refusal + state to card; release → resume
- [x] 1.5 Backend tests: lifecycle determinism, stale-frame drop, mapping math, wrong-session input drop, protection teardown, queue-independence (screencast does not delay queued operations)

## 2. WS lane

- [x] 2.1 Lane route on the public surface inside the BearerGate wrap; auth coverage test joins the gate test precedent
- [x] 2.2 Frame/input binary framing on the lane; close semantics (resolve, disconnect, error)
- [x] 2.3 Lane tests: auth, session binding, close races (resolve during active stream, disconnect during dispatch)

## 3. Takeover card canvas mode (frontend)

- [x] 3.1 Canvas renderer for frames (true bounds, device-pixel handling), view state (connecting / live / protected / ended)
- [x] 3.2 Input capture: pointer + keyboard from the canvas with coordinate mapping; suppressed when view-only states active
- [x] 3.3 Capability-gated mode: canvas only when the host advertises `takeover-remote`; desktop headed flow renders unchanged
- [x] 3.4 Frontend tests: mode gating, mapping, state transitions

## 4. Resolution + capabilities

- [x] 4.1 Takeover resolution: display host → headed relaunch (unchanged), display-less + capability → streamed, neither → tool unregistered
- [x] 4.2 `takeover-remote` capability derivation (display-less + streaming support)

## 5. Verification

- [x] 5.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 5.2 `vp check src` passes
- [ ] 5.3 Smoke: server build — agent parks a takeover (SSO test page), approve from a browser client, complete the login through the canvas, agent resumes with the authenticated session; confirm a queued tool call proceeds while streaming
