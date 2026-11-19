# Tasks: add-machine-sandbox

## 1. Spike (gates everything below)

- [x] 1.1 Verify `/dev/kvm` on the target gateway host class (record VPS provider/kernel findings); document the deployment prerequisite *(documented from upstream docs — no VPS access in this session; see spike.md §1.1)*
- [x] 1.2 Boot a machine with `SMOLVM_DISPLAY`; connect the display WS and determine framing vs RFB 3.8 (noVNC as-is vs shim needed) *(booted on macOS HVF; raw RFB 3.8 over binary WS at `/websockify` — noVNC as-is; spike.md §1.2)*
- [x] 1.3 Attach chromedp to the guest Chromium's CDP through an authenticated loopback proxy; run one page action *(works via guest-side relay + auth proxy; 54.5 ms navigate+title; spike.md §1.3)*
- [x] 1.4 Measure idle and active RAM per machine; test idle stop + warm-branch restart *(idle ~1 GB; RSS tracks guest memory ~1:1; stop/start 0.1/0.2 s; branch 0.54 s; pause blocked on GPU machines; spike.md §1.4)*
- [x] 1.5 Record findings in this change; go/no-go decision before any task below proceeds *(GO-WITH-CAVEATS; spike.md)*

## 2. MachineSandbox implementation

- [x] 2.1 Add the smolvm Go SDK dependency (offline-refusal flag honored); pin the image reference per release
- [x] 2.2 `internal/sandbox/machine.go`: implement the resolution interface — machine create/reuse per agent, workspace bind-mount per policy, guest networking per egress policy
- [x] 2.3 Lifecycle: idle stop + restart on demand, per-machine memory cap, running-machine bound, fixed refusals at exhaustion, machine deletion on agent delete (with confirm)
- [x] 2.4 Browser resolution: chromedp engine attaches to guest CDP over host loopback; profile state inside machine disk
- [x] 2.5 Computer-use resolution: driver inside the guest against the machine display (image ships it), screen-level tool surface, two-gate registration check
- [x] 2.6 Tests: resolution, lifecycle bounds, guest network off/on, CDP attach, restart persistence of machine disk state

## 3. Display proxy + panel

- [x] 3.1 `internal/httpapi` display route: agent → machine → port registry, BearerGate-covered forwarding, fixed 404s, no raw port exposure
- [x] 3.2 Route tests: auth coverage, unauthenticated refusal, registry isolation between agents
- [x] 3.3 Machine-screen panel kind in `features/panel`: noVNC client, view-only default, interactive after the approval flow, mode indicator
- [x] 3.4 Panel tests: view-only default, gated interactive switch, multi-viewer watch with exclusive input

## 4. Capabilities + docs

- [x] 4.1 `machine-sandbox` capability string advertised when the implementation is available and the spike passed
- [x] 4.2 Deploy docs: KVM prerequisite, image pinning, memory budget guidance

## 5. Verification

- [x] 5.1 `gofmt -w .`, `go vet ./...`, `go test ./...` pass
- [x] 5.2 `vp check src` passes
- [ ] 5.3 Smoke: on the spike host — machine-backed agent browses (guest page state returned), display panel streams view-only, approved interactive input moves the guest pointer, restart gateway → machine state intact
