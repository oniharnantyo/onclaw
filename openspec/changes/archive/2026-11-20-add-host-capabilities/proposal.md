# Proposal: add-host-capabilities

## Why

Server mode is becoming a first-class host (VPS gateway accessed from desktop, phone, and browser clients), but the frontend has no way to know what a given host can do — remote clients discover missing features by runtime failure: Save Generated Document opens a native dialog on the server where nobody sees it, notification sends are a deliberate no-op, clipboard and theme bindings touch the wrong machine. The agent runtime has the same gap: display-bound toolsets (computer use, browser takeover) register on hosts that cannot serve them. The rule this change installs is the one the architecture research validated against OpenBot: **hide the action while the host does not have it** — enforced at two separate gates (agent toolsets and client UI) reading one source of truth.

## What Changes

- New `Capabilities()` method on the AppInfo service binding returning a sorted list of versioned capability strings, computed at boot from the build tag, OS, and display presence.
- New `internal/capabilities` package owning the derivation logic with its own tests.
- Frontend capability context (`frontend/src/lib/capabilities.ts`); known host-absent actions become gated: Save Generated Document As, desktop-notification settings/sends surface, clipboard actions, theme service calls.
- Agent toolset gating: display-bound toolsets (computer use, browser takeover request) are not registered when the host lacks a usable display or the OS support they require — the two-gate rule.
- Deploy recipe documentation (`docs/deploy-server.md`): systemd unit, Caddy/Tailscale TLS options, auth boundary notes, known limits — the operator half of the VPS story.

## Capabilities

### New Capabilities
- `host-capabilities`: the host advertises its capability set; clients and the agent runtime gate features on it; the surface is additive-only once shipped.

### Modified Capabilities
- `computer-use`: toolset registration is gated on host display/OS capability instead of registering unconditionally per build tag.
- `browser-use`: the takeover request tool is offered only when the host can present a human-visible display.

## Impact

- `internal/capabilities` (new package), `internal/services` (AppInfo binding method), `internal/cli` (wiring in both build-tag entrypoints), toolset registration sites in `internal/agents`/`internal/computeruse`/`internal/browseruse`.
- `frontend/src/lib/capabilities.ts` (new), `frontend/src/lib/client.ts` + transport (new method), gating call sites (chat composer Save-As, settings notifications pane, clipboard, theming).
- Generated bindings regenerate (`task common:generate:bindings`).
- `docs/deploy-server.md` (new ops document).
- Tests: capabilities derivation unit tests, toolset-gate tests per host shape, frontend gating tests.
