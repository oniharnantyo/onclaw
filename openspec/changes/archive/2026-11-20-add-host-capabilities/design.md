# Design: add-host-capabilities

## Context

buddies ships one binary in two shapes (desktop `main.go`, server `main_server.go` — build-tag split) and one frontend bundle served by both. Server mode exists and works (`internal/cli/server_host.go`: BearerGate + reverse proxy over an internal Wails listener), but nothing tells a client what a host can do. The architecture research (OpenBot) validated the pattern this change installs: capability negotiation as the substitute for API-versioning pain, with the iron rule "hide the action while the host does not have it."

## Decisions

### D1 — One derivation, two gates

A single `internal/capabilities` package computes the set once at startup. Both gates read it:

- **Agent toolset gate** — registration sites consult the set; a toolset the host cannot back is simply not registered (no prompt fragment, no placeholder tool). This differs from a runtime refusal: the model must never see a tool that always fails.
- **Client UI gate** — the frontend reads the set via the AppInfo binding and gates rendering.

Rationale: two enforcement points, one truth. A refusal-based design would leak always-failing tools into prompts and show buttons that fail.

### D2 — Capability strings are plain versioned kebab tokens

Strings, not structured objects: `save-dialog`, `notifications`, `clipboard`, `theme`, `computer-use`, `takeover`, `files-v1`, `device-pairing`, `sandbox-displays`. Versioned names (`files-v1`) where behavior may evolve; unversioned names where the meaning is stable. The list is sorted and compared as opaque tokens; clients ignore unknown strings (forward compatibility costs nothing and is the whole reason the surface can grow additively).

### D3 — Derivation inputs: build tag, OS, display

- `server` build tag excludes native-host capabilities: `save-dialog`, `clipboard`, `theme` (native dialog/clipboard/theme services are bound only in the desktop entrypoint today).
- OS/display: `computer-use` and `takeover` require a usable display and OS support. On Linux servers this excludes both until the sandbox work lands displays (`sandbox-displays` will re-advertise computer use when a machine/display backend provides one); on macOS desktop it includes both subject to the existing TCC/warm-up checks.
- `notifications` stays advertised on server mode (settings surface works; sends are the host's no-op notifier) — the sends absence is communicated by a distinct `notifications-send` string the desktop advertises and the server does not, so the client can still show preferences while hiding send affordances that cannot fire.

### D4 — Gating at the call-site inventory, not a global switch

Known broken actions get explicit gates at their call sites (chat composer Save-As, settings notifications sends, clipboard, theme service calls in the frontend; toolset registration in the agent runtime). No global "remote mode" flag — the capability set is the only mode, which keeps the one-bundle rule honest and makes future hosts (machines, other OSes) express themselves through the same list.

### D5 — The frontend caches the set per app run

`Capabilities()` is read once at boot into a React context (`lib/capabilities.ts`) and treated as immutable for the session. Hosts do not change shape while running; a reconnect to a different host remounts the app shell (server-switcher) and re-reads. This avoids per-action async gating.

## Deployment recipe (docs, not code)

`docs/deploy-server.md` documents the operator path validated during exploration: cross-compiled pure-Go binary (`GOOS=linux GOARCH=amd64 task build:server` — modernc sqlite, CGO-free), systemd unit (`Restart=always`, `MemoryMax=90%`, `OOMScoreAdjust=-500`), loopback bind (`BUDDIES_ADDR=127.0.0.1:8080`), Caddy TLS reverse proxy or Tailscale, rate-limit at the proxy (the gate has none by design), the browser-auth interim note (frontend token entry arrives with device pairing; Tailscale or basic-auth-at-Caddy until then), nightly SQLite backup, and the known limits (restart interrupts in-flight turns). The recipe is ops documentation, deliberately not a spec: it prescribes machine setup, not product behavior.

## Risks / Trade-offs

- **Capability drift**: a new host feature that forgets a capability string reintroduces silent breakage. Mitigation: the two-gate rule lands in the workflow rules — every feature change adds its capability string, server route/binding, and client gate together.
- **Over-gating**: hiding too much on servers makes server mode feel crippled. Mitigation: only actions that genuinely fail are gated; everything else stays (the capability list is allow-by-default for shared surfaces).
- **Frozen-string discipline** has no enforcement mechanism in this change; it is documented here and in the spec requirement. A lint-style check is a follow-up if drift appears.
