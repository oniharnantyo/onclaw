# Spike Findings: add-machine-sandbox

Date: 2026-11-17. Gate for tasks 2.x–4.x per design D1.

## Verdict: GO-WITH-CAVEATS

All local feasibility criteria passed on the macOS HVF proxy (boot, display framing, CDP-through-auth-proxy, RAM, warm restart/branch). Caveats: (1) VPS `/dev/kvm` remains an unverified deployment prerequisite (expected — no VPS access in this session); (2) smolvm published ports cannot reach a loopback-bound guest service, so guest CDP needs a guest-side relay (or the smolvm-CLI-only `--auto-ports`, which the Go SDK does not expose); (3) pause/checkpoint is incompatible with GPU-backed (display) machines — lifecycle must use stop/start, which measured fast enough. Re-run the display + CDP smoke on the target KVM VPS before production (task 5.3).

## Environment

- Host: macOS 27.0.1, Apple M5, 16 GB RAM. This is a **proxy** for the Linux/KVM gateway VPS: libkrun uses Hypervisor.framework on Apple Silicon (a documented, supported release path), but the VPS will use `/dev/kvm`. Numbers here are Mac numbers; re-measure on the VPS.
- smol CLI 1.35.0 (engine smolvm 1.35.0), installed via the official install script to `~/.smol` (outside the repo).
- All spike artifacts in `/tmp/smolvm-spike/` (scratch). No repo changes except this file and tasks.md ticks.
- Docs used: https://smolmachines.com/docs/guides/headless-browser-computer-use, .../introduction/concepts/supported-platforms, .../docs/local/*, https://github.com/smol-machines/smol (SDK README `sdk/go/README.md`).
- Naming note: the Go SDK + CLI repo is `smol-machines/smol`; the engine is `smol-machines/smolvm`. The design's assumptions about the SDK API (`Machine.create`, in-process engine, no daemon) verified against `sdk/go/README.md` and source: `Create/Connect/Exec/WriteFile/ReadFile/Publish/Branch/Delete`, engine loaded via purego (no cgo, `CGO_ENABLED=0` works), runtime downloaded on first use and cached.

## Task 1.1 — `/dev/kvm` prerequisite (documented; NO local check possible)

Could not be verified on this Mac (no VPS access in this session). Documented deployment prerequisite, per upstream docs:

- Linux requires KVM and access to `/dev/kvm`; x86_64 and aarch64 both supported, host and guest architectures must match ([supported platforms](https://smolmachines.com/docs/introduction/concepts/supported-platforms)).
- Nested KVM must be available when the host itself is virtualized (stated for WSL2; applies equally to virtualized VPSes).
- Go SDK README: "Local machines need macOS on Apple Silicon, or Linux x86_64/arm64 with KVM and glibc 2.34 or newer."
- VPS implication for the deploy docs (task 4.2): gateway VPS must be KVM-virt (full virtualization), **not** LXC/OpenVZ containers (no `/dev/kvm`), and if the VPS itself is a guest, the provider must expose nested virt. Distro requirement: glibc ≥ 2.34.
- The SDK exposes `smol.CheckLocal() → LocalAvailability{Available, Code, Reason}` ("the engine's host checks pass (/dev/kvm on Linux, …)") — the implementation should call this to decide whether the `machine-sandbox` capability is advertised (task 4.1) instead of probing `/dev/kvm` by hand.

## Task 1.2 — Boot + display framing

**HVF boot works on this Mac.** Boot latencies (measured):

- Ephemeral `smol run -I alpine -- cat /etc/os-release`: first run (image pull) 5.6 s; warm 1.57 s end-to-end (boot + exec + teardown).
- Persistent machine `smol machine create -I chromedp/headless-shell:latest` (image pull host-side, guest net off): first `start` 26.6 s (pull + unpack); subsequent first-start 4.6–5.2 s; **warm start 0.23 s and it blocks until the guest is ready** (CDP answered 18 ms after `start` returned).
- The Go SDK (implementation path): `Create` alpine 1.42 s including runtime; `Exec` 94.6 ms. Guest reports `aarch64` on this arm64 host.
- Image pulls are host-side: machines created with guest networking **off** pull fine.

**Display** (`SMOLVM_DISPLAY=1280x800 SMOLVM_VNC=127.0.0.1:5900` set on the host process that boots the machine, with `--gpu` at create):

- Works on macOS HVF: engine listens on `127.0.0.1:5900` only. Without the env vars no display port appears (guest env at boot showed none of them — they are read by the booting host process, not passable as guest `-e` env).
- No guest compositor is needed to get the port up; a real desktop image is only needed for an actual GUI (docs: guest needs a KMS compositor for a usable desktop).

**Framing verdict (the task's question): raw RFB 3.8 passthrough — noVNC as-is, no shim needed.**

- Raw TCP connect to 5900 → first bytes exactly `RFB 003.008\n` (12 bytes).
- `GET /` on the same port serves smolvm's own browser client (single HTML page, no install).
- WebSocket endpoint: **`/websockify`** (the noVNC/websockify-standard path), negotiated subprotocol `binary`. First WS frame: `FIN=1 opcode=2 (binary) len=12 payload="RFB 003.008\n"` — the RFB handshake is carried unframed inside binary WS messages, which is exactly the wire format noVNC expects. The design's "framing mismatch" risk (D-risk 4) does not materialize; the panel proxy just forwards `/websockify` (plus optionally `/` if we want upstream's page, which we won't — buddies serves its own panel).
- Same port also carries an H.264 mode (`SMOLVM_VIDEO=1`) — out of scope, noted for the future.
- Docs confirm RFB 3.8 with **no auth** — the D3 hard rule (never face the network except through BearerGate) is mandatory, not optional.

## Task 1.3 — CDP through an authenticated proxy

**Critical mechanism finding:** smolvm's published ports (`-p HOST:GUEST`, SDK `PortSpec`/`Publish`) forward to the **guest network address**, so the guest server **must bind `0.0.0.0`** — a guest service bound to `127.0.0.1` gets connections reset (confirmed empirically and in [upstream docs](https://raw.githubusercontent.com/smol-machines/smolvm/main/docs/throwaway-machine/README.md)). Two complications:

1. `chromedp/headless-shell` (Chrome 158) hard-binds DevTools to `127.0.0.1` and ignores `--remote-debugging-address` (modern Chrome removed it; [chrome-for-testing#203](https://github.com/GoogleChromeLabs/chrome-for-testing/issues/203), [vitest#9710](https://github.com/vitest-dev/vitest/issues/9710)).
2. The smolvm CLI's `--auto-ports` DOES reach the guest's loopback ("a server bound to `127.0.0.1` inside works as well as `0.0.0.0`") — but it is **not exposed in the smol CLI or the Go SDK** (checked CLI help and `sdk/go` source: `PortSpec` is a plain host↔guest forward).

**Workaround (validated): a ~30-line guest-side TCP relay** — static Go binary (`GOOS=linux GOARCH=arm64 CGO_ENABLED=0`), mounted via `-v host:dir:ro` (virtio-fs), started by the workload: listens `0.0.0.0:9223` → forwards `127.0.0.1:9222`. Published `-p 9223:9223` then exposes guest CDP on host loopback. Implementation tasks 2.2/2.4 must ship this relay (or bake a `socat`-style forwarder into the pinned image).

**Attach through an authenticated proxy (validated with chromedp v0.23.1):**

- Minimal authenticated reverse proxy (Go `httputil` + token check on every request incl. WS upgrade, Bearer header or `?token=`): unauthenticated `/json/version` → **HTTP 403**; authed requests proxied fine.
- Discovery via proxy: 2.34 ms. Attach: `remote.NewAllocator(ctx, wsURL, remote.NoModifyURL, remote.WithDialHTTPHeader(...))` after rewriting the `webSocketDebuggerUrl` host:port to the proxy address (chromedp otherwise dials the URL chromium advertises, bypassing the proxy).
- Page action: navigate `data:` URL + read title → **54.5 ms total**; second action (`Location`) → 4.0 ms. Title round-tripped correctly (`spike-ok`).
- Verdict: **works; auth-middleware compatible** — the same pattern rides BearerGate in `internal/httpapi`. Profile state lives in the machine disk (`--user-data-dir`), persisting across restarts (verified below), matching D2.

## Task 1.4 — RAM + lifecycle

RAM (host RSS of the single engine process `smol-bin`, which hosts the VM; machine configured 2 vCPU / 2048 MiB; workload headless Chromium + display scanout):

- **Idle: ~950–1000 MB** (repeated samples 948–1003 MB across restarts).
- **Active: tracks guest committed memory ~1:1.** Guest `MemTotal` 2038100 kB; driving the guest to commit +1 GB (JS ArrayBuffers filled in-guest via CDP) pushed host RSS to **2032 MB** within ~1 s; after the workload context was torn down RSS decayed back (~1100 MB and falling). Careful: lazily-committed allocations (`new ArrayBuffer(...)` unfilled, `"x".repeat(...)`) do **not** show up in RSS — only touched pages count.
- Budget implication for D5: idle ~1 GB per browser machine matches the design's 1–2 GB estimate; the per-machine `--mem` cap is enforced guest-side (cgroup2 controllers delegated: memory among them); the running-machine bound and idle-stop remain buddies' responsibility (SDK `AutoStop` is **cloud-only** — verified in `sdk/go/types.go`).

Lifecycle (all measured):

- `stop`: 0.10 s. `start` (warm, layers cached): 0.23 s and blocks until guest-ready.
- **Restart persistence verified**: files written in-guest (`/workspace/marker.txt`, `/root/marker2.txt`, Chromium profile `/tmp/cd`) all survived stop/start; `/tmp` is not tmpfs. D2's "logins persist in machine disk" holds across restarts. (Correction, 2026-11-17: the implementation's live test later proved the pinned image's guest init CLEARS `/tmp` at every boot — the `/workspace` and `/root` claims above hold, but `/tmp` does not survive a restart on this image; the persistence contract is pinned on `/root` in `machine_live_test.go`.) (Note for task 2.3: image swaps — the overlay disk persists, but the spike did not test an image change; keep the D-risk documentation.)
- `pause` (durable RAM checkpoint): **FAILS on GPU machines** — `the initial portable checkpoint profile does not support Vulkan GPU state; stop or detach these resources before capture`. Display machines (which need `--gpu`) therefore cannot warm-pause; idle stop must be `stop`/`start` (fast enough per measurements). Non-GPU machines can presumably pause (untested — no display).
- `branch` (warm CoW): **works even on a GPU machine**: 0.54 s, child inherited the warm disk state (marker file present) and running Chromium; published ports are remapped to a free host port (`31921->9223`); child CDP reachable within ~2 s; RSS source 523 MB / child 248 MB (CoW-shared). This is the browser-worker pattern from the docs, usable for fast agent hand-offs.
- SDK smoke test (separate module, `go get github.com/smol-machines/smol/sdk/go@v1.35.0`): `CheckLocal()` OK on HVF; **offline refusal honored** (`SMOLMACHINES_NO_DOWNLOAD=1` + empty cache → `[HYPERVISOR_UNAVAILABLE] … downloads are disabled`, instant) — the task 2.1 offline-refusal premise holds; create 1.42 s; exec 94.6 ms; `WriteFile`/`ReadFile` roundtrip OK; `Delete` OK. Runtime cache measured **105 MB** on disk (docs claim ~50 MB download) — use 105 MB for disk-budget planning.

## Deployment prerequisites (for task 4.2 docs)

- KVM-virt gateway host with `/dev/kvm` (not LXC/OpenVZ; nested KVM if the VPS is itself virtualized); glibc ≥ 2.34; x86_64 or arm64 with host==guest arch.
- Image pinning: pin the image **reference + digest** per release (e.g. `chromedp/headless-shell@sha256:…` or a versioned tag, not `:latest` — latest moved Chrome 158 during the spike). Upgrade path: stop machine → recreate from new image; overlay disk persists but rootfs layers change (spike did not exercise an image swap — keep it on the 2.3 test list).
- Memory budget: ~1 GB idle RSS per browser machine + headroom for active pages (RSS tracks guest memory ~1:1); cap per machine via `--mem`; runtime cache 105 MB on disk once.
- macOS desktop gateways: HVF works (D6 confirmed feasible), including the display port; Vulkan/Venus GPU acceleration is the Linux path.

## Risks discovered (beyond the design's list)

1. **CDP loopback binding** (above): the implementation must ship a guest-side relay for CDP; do not assume `Publish` reaches a loopback-bound Chromium. Pin the relay binary in the image or mount it.
2. **Pause/checkpoint × GPU incompatibility** (above): idle lifecycle for display machines = stop/start.
3. **Ports on branches are remapped** to free host ports — the proxy registry (agent → machine → port) must re-read ports after any branch/restore, not cache them.
4. **The engine hosts the VM inside one process** (`smol-bin`): a crash of the engine process kills all local machines of that process; per-machine resilience comes from restart-on-demand and persistent disks, not process isolation. Acceptable for the gateway model; note in ops docs.
5. Upstream states **no production-readiness claim**; the seam keeps Host/Display sandboxes as defaults and machines opt-in per agent, which contains blast radius.

## Evidence index

- Scratch layout: `/tmp/smolvm-spike/{dl,work,code}` — `code/relay` (guest relay), `code/framing_test.py` (WS/RFB probe), `code/cdpspike` (auth proxy + chromedp), `code/cdpspike/load` (RSS load driver), `code/sdkspike` (SDK smoke).
- Key outputs are quoted inline above; boot/exec/branch timings are from `time` around the respective CLI/SDK calls on the record in this session.
- Spike machines were deleted after the run (`smol machine ls` → none). The smol CLI remains installed at `~/.smol` with a shared runtime cache at `~/Library/Caches/smolmachines` (105 MB).
