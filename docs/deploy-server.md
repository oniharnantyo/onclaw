# buddies server deployment

Server mode is the headless build of the same app (`-tags server`): no GUI,
the identical frontend served over HTTP/WebSocket, the same gateway, agents,
schedules, webhooks, and channels behind it. The binary (`buddies-server`)
defaults to a loopback bind (`127.0.0.1:8080`) by design — remote access must
be configured explicitly. Facts match `internal/cli/server_host.go` and the
Taskfiles.

## Build and cross-compile

The server binary is pure Go — SQLite comes from `modernc.org/sqlite`, no
CGO — so it cross-compiles to a static Linux binary from any dev machine:

```sh
GOOS=linux GOARCH=amd64 task build:server
# output: bin/buddies-server
```

`task build:server` builds with `-tags server,production -trimpath
-ldflags="-w -s"` (see `build/Taskfile.yml`). Copy it to the host:
`scp bin/buddies-server user@host:/usr/local/bin/`. For a quick local test:
`task run:server` (dev build, default loopback address).

**Restore desktop bindings after a server build.** `task build:server`
regenerates `frontend/bindings` under the server tag set (`-clean=true`), so
committing right after a server build leaves server-shaped bindings behind
and desktop work breaks. Finish frontend work with `task build` (desktop,
different tags) before committing.

## systemd unit

Run it as a dedicated user; the data directory is `$HOME/.buddies`
(`buddies.db`, `workspaces/`, `attachments/`, `knowledge/`, `skills/`,
`logs/`), resolved from `HOME`.

```ini
# /etc/systemd/system/buddies.service
[Unit]
Description=buddies agent gateway (server mode)
After=network-online.target
Wants=network-online.target

[Service]
User=buddies
Group=buddies
Environment=HOME=/home/buddies
Environment=BUDDIES_ADDR=127.0.0.1:8080
# Token in a root-owned, 0600 dotenv file rather than inline here
# (the app loads it itself — see "dotenv file" below):
#   /etc/buddies/buddies.env:  BUDDIES_TOKEN=...
#ExecStart=... --env-file=/etc/buddies/buddies.env
ExecStart=/usr/local/bin/buddies-server
Restart=always
RestartSec=5
MemoryMax=90%
OOMScoreAdjust=-500

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now buddies   # then: journalctl -u buddies -f
```

Address and token come from `BUDDIES_ADDR` / `BUDDIES_TOKEN`, overridable by
`--addr` / `--token` flags after a bare `--` separator (`buddies-server
serve -- --addr 127.0.0.1:9000 --token secret`; `--k v` and `--k=v` both
work). The bare binary and `serve` run the same host. Keeping the loopback
bind explicit in the unit is deliberate: change it on purpose, never by
accident.

### dotenv file

The server also loads a dotenv file at startup, behind the real environment:
a variable already present in the OS environment keeps its value, the file
only fills gaps, and flags win over both. By default the file is `.env` in
the working directory — a missing default is a silent no-op, so the
zero-configuration flow is unchanged. `--env-file <path>` (env form
`BUDDIES_ENV_FILE`) points somewhere else and is strict: a path that cannot
be read or parsed fails startup with the path named. A successful load logs
the file path and variable count only — never values.

```sh
# .env next to where you launch the binary
BUDDIES_ADDR=127.0.0.1:8080
BUDDIES_TOKEN=change-me
```

Precedence, highest first: `--addr/--token/--env-file` flags → OS
environment → dotenv file → built-in defaults (loopback, gate off). For the
systemd unit above, prefer `--env-file=/etc/buddies/buddies.env` (0600,
root-owned) over `EnvironmentFile=` — same file format, so the unit can
drop the `Environment=` line entirely; the app resolves the path itself and
fails loudly if the file is missing.

## Exposing the server: Caddy (primary) or Tailscale

The app's own bearer gate is authentication only — it has **no rate limiting
by design** — and the internal Wails listener it proxies to stays on an
ephemeral loopback port. Put a proxy in front for TLS and rate limiting.

**Caddy** is the primary path: automatic HTTPS, and rate limiting via the
`caddy-ratelimit` plugin (`xcaddy build --with github.com/mholt/caddy-ratelimit`).
Caddy proxies the WebSocket endpoints the frontend uses, no extra config.

```caddyfile
# /etc/caddy/Caddyfile
buddies.example.com {
	rate_limit {
		zone buddies {
			key    {remote_host}
			events 100
			window 1m
		}
	}

	reverse_proxy 127.0.0.1:8080 {
		# Interim only — keep the app's bearer gate active while browsers
		# cannot supply a credential themselves (see "Auth boundary";
		# device pairing removes the need for this once clients enroll):
		header_up Authorization "Bearer <BUDDIES_TOKEN>"
	}
}
```

**Tailscale** is the alternative when the server should not be public at
all: the address stays loopback and traffic rides the tailnet, gated by
tailnet ACLs. No rate limiting exists on this path — that is part of what
the Caddy path buys.

```sh
tailscale serve --bg 8080   # HTTPS on the node's tailnet name → 127.0.0.1:8080
```

## Auth boundary

Device pairing is the client-facing auth (add-device-pairing). At first boot
the server mints a one-time pairing code and logs it to the journal;
`buddies pair` mints a fresh code any time. A client enters the domain plus
that code once: it enrolls its own device key, pins the server identity, and
from then on authenticates with short-lived device sessions — no long-lived
secret is stored on the device. Paired devices are listed and revoked in
Settings → Devices; revocation ends that device's sessions immediately and
leaves every other device untouched.

The static bearer token (`BUDDIES_TOKEN` / `--token`) keeps its role as the
administrator/scripting fallback: when configured, every request and
WebSocket connection must present the token or a valid device session; unset,
the gate is off entirely — acceptable only for loopback access by a trusted
user.

Interim options before clients are enrolled:

- **Tailscale**: the network is the boundary; tailnet ACLs decide who can
  reach the node.
- **Basic auth at Caddy**: users authenticate at the proxy, and Caddy injects
  the bearer token upstream so the app's own gate stays active. Guard the
  injection so it cannot clobber an enrolled client's own session credential:

```caddy
@hasauth header Authorization *
reverse_proxy @hasauth 127.0.0.1:8080

@noauth not header Authorization *
reverse_proxy @noauth 127.0.0.1:8080 {
	header_up Authorization "Bearer <BUDDIES_TOKEN>"
}
```

## Backups

The database is `~/.buddies/buddies.db` (SQLite). Back it up nightly from the
gateway user's crontab, e.g. at 03:00:

```cron
0 3 * * * sqlite3 "$HOME/.buddies/buddies.db" ".backup '$HOME/backups/buddies-$(date +\%F).db'"
```

(`%` must be escaped in crontabs.) `sqlite3 .backup` uses SQLite's online
backup API and is safe while the gateway is running. The alternative is a
plain file copy while the gateway is quiesced:

```sh
systemctl stop buddies
cp ~/.buddies/buddies.db /path/to/backups/buddies.db
systemctl start buddies
```

Agent file state lives outside the DB under the same root (`workspaces/`,
`attachments/`, `knowledge/`) — include it in the same job if needed.

## Machine sandbox (agent microVMs)

Agents pinned to the `machine` sandbox implementation each get an isolated
microVM running on the gateway host itself (add-machine-sandbox; the engine
is smolvm via its Go SDK, Apache-2.0 — the other new sandbox dependency,
`@novnc/novnc` in the display panel, is MPL-2.0). This section is the
operator-facing part of the change; facts match `internal/sandbox/machine.go`
and the spike record (`openspec/changes/add-machine-sandbox/spike.md`).

### Host prerequisite: KVM

- The gateway host must expose `/dev/kvm`: a **KVM-virt VPS (full
  virtualization), not an LXC/OpenVZ container** (containers have no
  `/dev/kvm`). If the VPS is itself a guest, the provider must expose
  **nested virt**.
- Distro requirement: **glibc ≥ 2.34**; architectures: **x86_64 or arm64,
  with host and guest architectures matching** (spike.md §1.1, per the
  upstream supported-platforms and SDK README).
- macOS Apple Silicon desktop gateways work through Hypervisor.framework —
  the same checks pass there, including the display port (spike.md
  "Deployment prerequisites").

The capability list answers this directly: the `machine-sandbox` capability
is advertised exactly when the engine's own host checks pass
(`smol.CheckLocal` — `/dev/kvm` on Linux, HVF on Apple Silicon); a host with
missing `/dev/kvm` reports no `machine-sandbox` capability at all
(`internal/capabilities`, add-machine-sandbox task 4.1).

### Image pinning

The machine image is pinned in `internal/sandbox`
(`chromedp/headless-shell:158.0.8127.37` — a version tag, never `:latest`,
which moved Chrome 158 mid-spike). Releases should pin the image **reference
+ digest** (`chromedp/headless-shell@sha256:…`) so every gateway of a release
boots byte-identical machines. The upgrade path is: stop the machine →
recreate from the new image — the overlay disk persists but the rootfs
layers change, and the spike did not exercise an image swap, so treat
cross-image upgrades as untested until re-verified (spike.md).

### Memory budget

Measured on the spike host (Apple Silicon, Mac numbers — re-measure on the
target VPS, spike.md §1.4):

- **Idle: ~1 GB host RSS per running browser machine** (repeated samples
  948–1003 MB).
- **Active: RSS tracks the guest's committed memory ~1:1** — driving the
  guest to commit +1 GB pushed host RSS to ~2 GB within a second; lazily
  allocated guest memory does not count until touched.
- **Per-machine cap: 2048 MiB by default** (guest-side, enforced via
  cgroup2). **Running-machine bound: 3** — creations beyond it are refused
  with a fixed capacity reason (both constants in `internal/sandbox/machine.go`).
- **Runtime cache: 105 MB on disk once** (downloaded on first use; honors
  the offline-refusal flag).

Planning rule of thumb for a small VPS: headroom ≈ 1 GB per *running*
machine plus active-page growth up to each machine's cap. Stopped machines
release their memory (warm restart measured 0.23 s), so the idle-stop below
is what keeps a small host viable.

### Lifecycle constraints

- **Idle-stop is buddies' job**: the SDK's AutoStop is cloud-only, so the
  gateway stops machines itself after **15 minutes idle by default**
  (`defaultIdleStop` in `internal/sandbox/machine.go`), restarting on demand.
- **Pause/checkpoint does not work for display machines** — it fails on
  GPU-backed machines (Vulkan state cannot be captured), so the idle
  lifecycle is stop/start: measured **0.10 s stop / 0.23 s warm start**
  (blocking until guest-ready), spike.md §1.4.
- **Machines persist across gateway restarts** — logins and in-guest files
  survive stop/start and host restarts (verified in the spike); a restart of
  the gateway never costs an agent its machine disk.
- The engine hosts every local machine inside one process; a crash of that
  process takes down all of the host's local machines at once — per-machine
  resilience comes from restart-on-demand plus persistent disks (spike.md
  risk 4).

### Guest CDP relay

The engine's published ports forward to the **guest network address**, so a
guest service bound to loopback is unreachable through them. buddies ships a
small guest-side TCP relay with the machine automatically (it exposes the
guest Chromium's CDP over a published port on host loopback) — no operator
action is required (spike.md §1.3).

### Machine display panel

The agent display panel is a server-front feature, like the file routes: it
rides the public front's bearer-gated `/v1/machines/<agentID>/display/websockify`
route (`internal/httpapi`), which only the server build mounts — the desktop
build serves no such route, so the panel works when the frontend talks to a
paired **server** gateway.

### Development affordance

`BUDDIES_SANDBOX_PIN=<host|display|machine>` pins **every** agent to the
named sandbox implementation for development and smoke runs. This is a
dev-only environment affordance, not a settings surface: no pane reads it,
nothing persists it, and unset means every agent rides the boot default
(`internal/cli/computer.go`).

## Known limits

- **A restart interrupts in-flight agent turns.** `Restart=always` brings the
  gateway back quickly, but any turn running when the process dies is lost —
  plan restarts for quiet periods.
- **The capability set is advertised per host** (`add-host-capabilities`):
  the server build advertises a reduced set — no native
  `save-dialog`/`clipboard`/`theme`/`notifications-send`, no
  `computer-use`/`takeover` on display-less hosts — so remote clients hide
  host-absent affordances instead of showing actions that would fail.
