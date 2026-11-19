# Design: add-server-switcher

## Context

The frontend assumes exactly one host: `wailsTransport` is a module-level singleton (`transport.ts`), `client.ts` exports a module-level `client` consumed by 17 modules, and the desktop webview has nowhere to go but its own backend. Two delivery options exist for multi-gateway support. Option B (embedded UI + per-host transport instances) requires host-scoping the client singleton through all 17 modules — a large refactor with per-host event sockets and CORS on every remote front. Option A (shell + navigation) renders the remote's own bundle in the webview: zero refactor, per-origin isolation for free. This change implements Option A, decided during exploration.

## Decisions

### D1 — Navigation over re-plumbing

Remote gateways are reached by navigating the webview to the gateway URL. The remote serves the same bundle buddies ships, with its own per-origin storage (device credential, preferences) and its own event sockets. The local workspace is the embedded in-process view, unchanged. Rationale: the 17-module client surface stays untouched; Option B remains possible later (the picker abstraction does not preclude per-host transports) without this change paying for it.

### D2 — Local entry is just the existing app

The Local entry does not navigate — it is the app as it exists today. The shell gains a picker layer above it; nothing about the local backend, tray, or window lifecycle changes. This keeps the OpenBot rule adopted during exploration: the desktop is always gateway #1 for its own machine, and a viewer for every other gateway — never a second mode.

### D3 — Connect flow delegates to device pairing

The connect form is the enrollment UI from `add-device-pairing`: domain → one-time code → WebCrypto keypair → enroll → pin fingerprint. The switcher stores `{name, url}` and treats the credential as the pairing change's property (per-origin in the web context). The connection test reads the remote's `HostCapabilities` and shows them before saving — the capability handshake doubles as the health check.

### D4 — Deep link carries no secrets

`buddies://connect?url=…&name=…` prefills the form. Credentials never ride links — a token or code inside a clickable link is one accidental paste into a chat window away from leaking. The pairing code is typed by the user from the server's journal/CLI output.

### D5 — Removal is local-only

Removing a picker entry deletes the local enrollment and entry. The remote gateway keeps running and serving its other devices; a member-level removal from the gateway's Devices pane is the server-side counterpart (device-pairing change).

### D6 — Tray invariant made explicit

The local gateway's independence from the visible workspace is a spec requirement here, not an implementation detail: switching views and closing the window must never touch local services. This is the property that makes "gateway at home, viewer abroad" true.

### D7 — Implementation resolution: registry home, pairing site, probe, menu (captured during implementation planning)

Grounded in the shipped pairing/capabilities code, four tensions resolve as follows:

1. **The gateway registry lives in Go, not localStorage.** While the webview shows a remote
   workspace, its JavaScript can only reach that remote's backend — bindings always call the
   current origin's `/wails/runtime`, so the remote bundle can never read or update a desktop-side
   list. The registry must live where navigation cannot erase it: a bound `Servers` service over a
   small JSON file in the app layout root (`gateways.json`, 0600, desktop build). The web picker
   reads/writes it through the service bindings; the native menu reads it directly. `Local` is
   synthesized at read time — never stored, never removable.
2. **Pairing for a remote happens in-page on the remote origin.** The device credential's store is
   per-origin localStorage (add-device-pairing D6), and the pairing server deliberately sets no CORS
   headers — so enrollment executed from the local bundle would both fail the fetch and (were it to
   succeed) write the credential into the wrong origin's storage. The desktop connect form therefore
   collects only name + domain, and the one-time pairing code is entered on the remote origin's own
   `ConnectGate` (already shipped): navigate → gate offers enrollment → credential lands in the
   remote origin's localStorage. Switching back returns to the local bundle, whose own per-origin
   device record is untouched.
3. **The pre-save connection test is a Go-side reachability probe.** Cross-origin capability reads
   are gated (`BearerGate`), so the probe targets the one unauthenticated surface the pairing
   contract provides: `POST /v1/challenge` with a well-formed random key. Any HTTP answer — 401 is
   the contract's normal reply — proves a live buddies pairing surface; a transport failure is
   "unreachable", and per spec the entry is not saved and the failure surfaces in the form. The
   capability read itself renders after in-page pairing succeeds: the shared `ConnectGate` reads
   `HostCapabilities` and shows the set before continuing (a failed read renders "unknown" and does
   not block — pairing already established usability).
4. **The picker stays reachable on a remote through the native menu.** Navigation replaces the web
   page, so the web picker (local bundle) cannot be on screen while a remote is shown; the app
   menu's Servers submenu (Local + entries + Add Gateway…) is native chrome and survives any
   navigation — it is the spec's "reachable from the shell chrome" during remote work. Navigation
   itself is `WebviewWindow.SetURL` injected as a navigator seam (server mode injects nothing;
   `Open` fails there, and the web picker is desktop-gated anyway).

Deep-link mechanics: Wails 3.1.0 already delivers custom-scheme URLs in `SecondInstanceData.Args`
on every platform (macOS captures `kAEGetURL` in the second instance; Windows/Linux carry the URL
in argv) — intake is `CFBundleURLTypes` registration plus an `OnSecondInstanceLaunch` scan, not new
platform plumbing. The handler parses `buddies://connect?url=&name=`, reads ONLY those two params
(anything else is dropped, so a secret can never ride a link into a form), stores a pending-connect
the picker fetches on init, reveals the window, and navigates home first if a remote is on screen.

## Risks / Trade-offs

- **Navigation reload cost**: switching workspaces reloads the webview per remote (no cached workspace frame in this change). Acceptable for v1; OpenBot's cached read-only "workspace frame" is the known future optimization.
- **No side-by-side**: one workspace at a time. Deliberate — Option A's scope; multi-host transport remains the later path if concurrent workspaces are ever wanted.
- **Remote bundle trust**: the webview renders whatever the gateway serves. Mitigated by TLS + fingerprint pinning from pairing; the shell adds no unauthenticated remote content.
