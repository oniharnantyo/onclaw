# buddies

A local, single-user AI agent gateway. buddies runs as a background desktop app
(system tray) or a headless server, hosts configurable agents on the
[eino](https://github.com/cloudwego/eino) runtime, and persists everything in a
local SQLite database — no external services required.

- **Desktop**: window + system tray. Closing the window hides it; the gateway
  keeps running. Quit from the tray is the only full exit.
- **Server mode**: the same app served as a web app over HTTP/WebSocket,
  bound to loopback by default. Connect from any browser or phone: pair once
  with a one-time code, then the session authenticates itself. Bearer-token
  and proxy-fronted setups are the administrator fallbacks.
- **Menus**: Chat (every agent's sessions grouped in a collapsible rail —
  avatar, name, and session count per group, with the active agent's group
  expanded — plus streaming transcript, context usage, compaction), Agents
  (cards + full configuration), Settings (providers, skills, tools, hooks,
  MCP servers).

## Requirements

- Go 1.26+ and [Task](https://taskfile.dev) (`go install github.com/go-task/task/v3/cmd/task@latest`)
- The [wails3](https://v3.wails.io/) CLI (`go install github.com/wailsapp/wails/v3/cmd/wails3@latest`)
- Node.js 20+ with npm 11+ (frontend build)

## Development

```sh
task dev          # desktop app with hot reload (frontend + Go)
```

## Desktop build & run

```sh
task build        # production desktop binary → bin/buddies
task run          # build and launch the desktop app
```

On macOS the desktop binary is `bin/buddies` (wrapped in `bin/buddies.app` by
the packaging task). The tray menu offers Open, gateway pause/resume, and Quit.

## Server mode

```sh
task build:server         # headless binary → bin/buddies-server
bin/buddies-server        # serves on 127.0.0.1:8080, gate off (local single-user default)
```

Open `http://127.0.0.1:8080` in a browser — that tab is now a full remote
client (same agents, sessions, and settings; browser notifications from the
tab itself; agent takeover and machine screens stream into the page when the
host supports them). With a bind address:

```sh
bin/buddies-server serve -- --addr 127.0.0.1:8080
# equivalent env form:
BUDDIES_ADDR=127.0.0.1:8080 bin/buddies-server
# or a dotenv file in the working directory (see below)
```

### Server and desktop as separate processes

The server and the desktop app are two independent programs. Run the server
as the gateway host, then point the desktop app at it: the desktop window
becomes a remote client of that server's agents and sessions through the
workspace switcher, while its own embedded Local gateway stays one click
away.

**Terminal 1 — the server (headless gateway):**

```sh
go run -tags server . serve -- --addr 127.0.0.1:8080
# Taskfile equivalent: task run:server
```

First boot logs a one-time pairing code; `go run -tags server . pair` (or
`bin/buddies-server pair`) mints a fresh one any time.

**Terminal 2 — the desktop app (window + tray):**

```sh
go run .
# Taskfile equivalent: task run   (or task dev for hot reload)
```

**Connect the desktop to the server:** open the workspace switcher at the
top of the left rail (the row reading *Local · This machine*), click
**Add gateway…**, enter the server's address
(`http://127.0.0.1:8080`) and an optional name, and the app navigates to
that origin. The in-page connect gate asks for the one-time pairing code
once — after pairing, the window is a remote client of that server (same
agents, sessions, settings; takeover and machine screens stream into the
page when the host supports them). Saved gateways live in
`~/.buddies/gateways.json`; switching between them and Local is a picker
click away.

Running both on one machine is fine: each process opens the same
`~/.buddies` home, and the SQLite store is WAL-journaled with a busy timeout
exactly so desktop calls and a server can share it. If you want the server
to hold completely separate state (its own agents, its own DB), give it its
own home by overriding `HOME`:

```sh
HOME=~/.buddies-server-home go run -tags server . serve -- --addr 127.0.0.1:8080
```

> Heads-up: while the desktop window shows a remote gateway, the desktop
> process still runs its own Local gateway in the background (the tray
> controls *it*, not the server). Two gateways on one shared home each run
> their own schedulers — for a single-user machine that is the normal setup;
> isolate with `HOME` if you want exactly one active gateway.

### Running from source (`go run`)

Skip the Taskfile build and run straight from source. One-time prerequisite:
the frontend must be built once so `frontend/dist` exists for the Go embed —

```sh
task build:frontend       # installs deps, regenerates bindings, bundles frontend/dist
```

Then run the server with the `server` build tag. Use the **package form** —
`go run main.go` will not work, because the desktop entry (`main.go`) and the
server entry (`main_server.go`) are separate files behind build tags, and the
file form compiles only the one file you name:

```sh
go run -tags server .                          # default action: serves 127.0.0.1:8080, gate off
go run -tags server . serve -- --addr 127.0.0.1:8080
go run -tags server . serve -- --addr 0.0.0.0:8080 --token s3cret   # gate on (pair or Bearer)
go run -tags server . pair                     # mint a one-time device pairing code
```

Everything after the first `--` is parsed as server-host flags
(`--addr`, `--token`, `--env-file`; `--flag=value` also works), so the
`serve --` separator is what carries them past the CLI parser. The env forms
and the dotenv precedence (`--addr`/`--token`/`--env-file` → `BUDDIES_ADDR` /
`BUDDIES_TOKEN` / `BUDDIES_ENV_FILE` → `.env` → defaults) behave exactly as
with the built binary — see the sections below.

The desktop app runs from source the same way, minus the tag:

```sh
go run .                  # window + system tray (closing hides it; tray Quit exits)
```

Two notes:

- `go run -tags server .` compiles the DEV profile (`-tags server`, no
  trimming) — the `go run` equivalent of `task build:server DEV=true`. For a
  production-parity build (`server,production`, `-trimpath`, stripped), use
  `task build:server` rather than hand-rolling the flags.
- Bindings are tag-specific: rebuilding the frontend for the server target
  (`task build:frontend BUILD_FLAGS='-tags server'`) strips desktop-only
  bindings. After a server-tag frontend build, run `task build` (or
  `task dev`) once before desktop mode so the bindings match again.

> macOS note: the server binary links Cocoa/WebKit due to a Wails beta.29
> build-tag gap, but runs fully headless. The Linux build (and the Docker
> image) are genuinely GUI-free.

### Pairing a device (the client-facing auth)

With the gate on, a client authenticates by pairing once instead of holding a
long-lived secret. At first boot the server mints a one-time pairing code and
logs it (`bin/buddies-server pair` mints a fresh code any time). In the
browser, enter the server's address plus that code: the client enrolls its own
device key, pins the server identity, and from then on authenticates with
short-lived device sessions. Paired devices are listed and revoked in
Settings → Devices; revocation ends that device's sessions immediately.

### Bearer token (administrator/scripting fallback)

```sh
bin/buddies-server serve -- --addr 127.0.0.1:8080 --token s3cret
# equivalent env form:
BUDDIES_ADDR=127.0.0.1:8080 BUDDIES_TOKEN=s3cret bin/buddies-server
```

When a token is configured, every API request and WebSocket connection must
present `Authorization: Bearer <token>` **or a valid device session**
(browsers/EventSource may use `?token=<token>`, which is stripped before
proxying). Tokens are for curl/scripting and proxy injection — a plain
browser tab cannot self-supply the header, so pair devices for interactive
use, or inject the token at a proxy (see below). Without a token, no auth is
required; the server binds loopback unless explicitly told otherwise.

### dotenv file

At startup the server loads a dotenv file **behind** the real environment:
a variable the process already inherited keeps its value, the file only
fills gaps, and flags win over both — highest first: the
`--addr`/`--token`/`--env-file` flags → OS environment → dotenv file →
built-in defaults. The
default file is `.env` in the working directory and a missing default is a
silent no-op; `--env-file <path>` (env form `BUDDIES_ENV_FILE`) points
elsewhere and fails startup if that path cannot be read or parsed. Loads
log the file path only, never values:

```sh
# .env next to where you launch the binary
BUDDIES_ADDR=127.0.0.1:8080
BUDDIES_TOKEN=change-me
```

### Exposing it beyond loopback

Put a proxy in front — the app's gate is authentication only, with no rate
limiting by design. **Caddy** (automatic HTTPS + `caddy-ratelimit`) is the
primary path; **Tailscale** keeps the server off the public internet
entirely (`tailscale serve --bg 8080`). Full units, Caddyfiles (including
token injection for not-yet-paired browsers), and the auth-boundary notes
live in [docs/deploy-server.md](docs/deploy-server.md).

### What servers serve

- **Notifications**: the server's own notifier is a no-op by design — the
  connected browser raises its own notifications from the events it already
  receives (turn completion, schedules, group activity), honoring the synced
  category settings and a per-browser toggle in Settings → Notifications.
  Session-attention alerts stay a desktop-host feature in v1.
- **Computer use**: display-less hosts get computer use through sandbox
  resolution — each agent gets its own virtual display (Xvfb), or a whole
  microVM when the machine sandbox is enabled. Takeover streams the held
  browser session into the approval card (canvas mode) instead of relaunching
  headed. The machine display panel (view-only live screen, interactive after
  approval) rides the same authenticated surface.
- **Machine sandbox** (opt-in microVMs per agent): requires a KVM-virt host
  (`/dev/kvm`; not LXC/OpenVZ) or an Apple-Silicon Mac (Hypervisor.framework).
  Machines are created on first use, persist logins across restarts, idle-stop
  after 15 minutes, and are capped in memory and count. Setup, memory budget,
  and image pinning: [docs/deploy-server.md](docs/deploy-server.md).
  Development affordance: `BUDDIES_SANDBOX_PIN=host|display|machine` pins
  every agent to one implementation (not a settings surface).

## Webhooks

Webhooks are the third inbound trigger surface, next to cron schedules and
Telegram chat: external systems (GitLab, GitHub, Stripe, CI, automation
tools) start agent or group work by POSTing an HTTP webhook to the running
gateway. Endpoints are managed in Settings > Channels > Webhooks; each
endpoint pairs a unique name with a target — an agent or an agent group — a
prompt template, an enabled flag, and at least one credential, and gets a
delivery URL on the webhook listener (`POST /webhooks/<endpoint id>`,
loopback `127.0.0.1:8787` by default).

The listener follows the gateway lifecycle: while the gateway is Running it
serves deliveries; while Paused it answers `503` with a `Retry-After` hint
(the sender's retry policy is the queue); when stopped, or on app close, it
shuts down with a bounded teardown. The listen address is configurable in
the same section and applies without a restart, and the listener behaves
identically on desktop and server hosts.

A delivery to an agent target fires a fresh titled session per delivery
(`<endpoint name> — <delivery time>`), submitting the prompt template with
the request body appended as a fenced payload block (`json`-fenced when the
body parses as JSON, plain-fenced otherwise). The turn is stamped with the
webhook origin so hooks treat it as an autonomous run, and its completion
raises a desktop notification that routes to the session. A delivery to a
group target appends the rendered text as an ordinary user message in the
group's transcript — mentions route to named members, untargeted text to
the lead.

Credentials use five verifier engines — URL path token, static header
equality, raw-body HMAC, Standard Webhooks HMAC-SHA256 (with a
`webhook-timestamp` replay window), and timestamp-composite HMAC (the
Stripe and Slack/Zoom compositions) — with one-secret-field presets for
GitLab, GitHub, Stripe, Slack, Zoom, Shopify, Linear, and plain header
senders, plus a manual builder over the raw engines. Any verifier pass
authenticates a delivery; a request carrying an expected signature header
that fails verification is refused `401` with no fall-through to weaker
credentials. Secrets are write-only: shown once at creation or
regeneration, never returned by reads, and a blank secret save keeps the
stored one.

Every delivery attempt lands in a bounded per-endpoint log (last 50):
HTTP status, outcome, the session or transcript message it produced, the
verifier that authenticated it, and the sender's `webhook-id` when present
— a repeat delivery with the same `webhook-id` answers `200 duplicate`
without firing twice. Accepted deliveries answer `202`; bodies beyond
1 MiB answer `413`; unknown or disabled routes answer `404`. The Test
button composes and self-signs a delivery through the real listener, so
address binding, credentials, and dispatch are proven in one step (logged
as `self-test`).

## Data layout

All app data lives under `~/.buddies` (created on first run, permissions 0700):

| Path | Purpose |
|---|---|
| `~/.buddies/buddies.db` | SQLite (WAL): agents, providers, MCP servers, hooks, gateway settings, event-sourced session history, checkpoints, skill/tool registries |
| `~/.buddies/skills/` | Skill directories (each a folder with a `SKILL.md`), indexed into the DB registry |
| `~/.buddies/workspaces/<slug>/memory/` | Per-agent memory: curated index `MEMORY.md`, fact notes `<name>.md`, daily notes `YYYY-MM-DD.md`, and `archive/` |
| `~/.buddies/sandbox/<agent id>/` | Per-agent sandbox runtime: virtual-display/driver sockets (display sandbox) and machine guest mounts (machine sandbox); agent deletion tears it down |
| `~/.buddies/logs/` | Application logs |

Set `HOME` to a scratch directory to run against an isolated data dir.

## Memory

Each agent keeps durable memory as plain Markdown in its workspace at
`memory/`, created on demand: a curated index (`MEMORY.md`, a free section
plus a sweep-managed section), atomic fact notes (`memory/<name>.md`), daily
working notes (`memory/YYYY-MM-DD.md`), and an `archive/` subdirectory. Fact
notes carry a frontmatter block: `name` (the filename slug), `description`,
`type` (one of `user`, `feedback`, `project`, `reference`), optional
`concepts`, `relations` (`has_property`, `prefers`, `related_to`,
`contradicts`, `causes`, `part_of`), `supersedes` (the note name it
replaces), and `[[wiki-links]]` in the body. Agents curate memory during
their own turns with the workspace file tools; a seeded global `memory` skill
(invocable as `$memory`, shadowable per agent) carries the read-first recall
playbook: consult the index, run `memory_search`, read the note.

The `memory_search` tool runs lexical search over fact-note frontmatter and
bodies, daily notes, and the index, returning ranked results with name,
description, path, score, and matched excerpt. It makes no model call; every
invocation records a recall trace, and only user-origin traces feed
consolidation.

A consolidation sweep runs per agent once an hour while the gateway is
Running (skipped while Paused) and makes no model call: it scores candidates
from recall signals, promotes qualifying daily-note lines into the index
append-only, updates note retention, and moves stale notes to
`memory/archive/` — archived, never deleted; moving a note back restores it.
Every turn composes a budgeted memory block (the index plus top notes) after
the operating contract and before the compaction summary.

## Project layout

- `main.go` / `main_server.go` — desktop and server hosts (build tags `!server` / `server`)
- `internal/cli` — composition root (urfave/cli); assembles config → store → runtime → services for both hosts
- `internal/config` — `~/.buddies` path resolution and first-run layout
- `internal/store` (+ `store/sqlite`, `store/fake`) — persistence ports, SQLite adapter (embedded migrations), in-memory fakes
- `internal/agents` — eino agent runtime (turn execution, streaming, context accounting, compaction, provider registry, built-in tools); eino types stay inside
- `internal/browseruse` — chromedp-backed browser tools (per-agent profiles, login handover/takeover, streamed remote takeover)
- `internal/sandbox` — per-agent sandbox seam: shared-host, per-agent virtual display, and smolvm microVM implementations with lifecycle + capability probing
- `internal/httpapi` — the server build's public gated routes (chunked file transfer, machine display relay, takeover stream relay) behind the BearerGate
- `internal/memory` — file-backed agent memory: workspace layout, frontmatter notes, lexical index, recall traces, and the hourly consolidation sweep
- `internal/sessions` — event-sourced session model
- `internal/gateway` — background lifecycle seam (state, pause/resume)
- `internal/services` — thin Wails-bound services (the only API surface)
- `internal/skills` — skills directory scanner
- `frontend/` — React + Tailwind v4 on the onclaw-v2 token contract (`design.md`; light/dark themes) + zustand; generated Wails bindings in `frontend/bindings/`

## Verification

```sh
gofmt -w . && go vet ./... && go test -race ./...
cd frontend && npm run test && npm run build
```
