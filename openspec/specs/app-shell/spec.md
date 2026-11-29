# app-shell Specification

## Purpose

Provide the single application shell that runs buddies in two hosts — a desktop host (window + system tray) and a headless server host (the same frontend served as a web app) — so the gateway and all services keep running regardless of window visibility or host.

## Requirements

### Requirement: Desktop background lifecycle

The desktop host SHALL keep the application running when the main window is closed; closing the window MUST hide it, not terminate the process. Background services (gateway, schedulers) MUST continue running while the window is hidden.

#### Scenario: User closes the window

- **WHEN** the user closes the main window on the desktop host
- **THEN** the window disappears, the process keeps running, and background services continue operating

#### Scenario: Reopening after close

- **WHEN** the user activates the tray menu item "Open" while the window is hidden
- **THEN** the main window becomes visible again with its previous state

### Requirement: System tray presence

The desktop host SHALL display a system tray icon whenever the app is running. The tray menu SHALL offer, at minimum: open the main window, show gateway running state, pause/resume the gateway, and quit the application. Quitting from the tray MUST be the only way to fully exit the app after the window has been closed.

#### Scenario: Tray menu contents

- **WHEN** the user opens the system tray menu
- **THEN** the menu shows an item to open the window, the current gateway state with a pause/resume toggle, and a quit item

#### Scenario: Quit from tray terminates the app

- **WHEN** the user selects Quit in the tray menu
- **THEN** the process terminates cleanly, stopping background services first

### Requirement: Server host serves the same app as web

The application SHALL build in a headless server mode (separate binary) that serves the same frontend and exposes the same bound services over HTTP/WebSocket as the desktop host. Server mode MUST NOT require native GUI libraries. The server SHALL bind to a loopback address by default and SHALL NOT accept remote connections unless explicitly configured.

#### Scenario: Web access to the same app

- **WHEN** the server-mode binary is running and a browser opens the configured address
- **THEN** the same frontend loads and the user can chat with agents with the same data as the desktop host

#### Scenario: Default binding is loopback

- **WHEN** the server-mode binary starts without an explicit bind address
- **THEN** it listens only on a loopback interface

### Requirement: Optional server bearer token

Server mode SHALL support an optional bearer token; when configured, requests and WebSocket connections without the token MUST be rejected. When not configured, no authentication is required (local single-user assumption).

#### Scenario: Token required when configured

- **WHEN** a token is configured and a client connects without presenting it
- **THEN** the request or connection is rejected

#### Scenario: Token absent from config

- **WHEN** no token is configured
- **THEN** clients connect without authentication

### Requirement: Service parity across hosts

All application services (agents, sessions, configuration, settings) SHALL be callable from both hosts through the same service API surface. Behavior MUST NOT differ between desktop and server hosts except for host-specific concerns (window, tray).

#### Scenario: Same operations in both hosts

- **WHEN** the user creates an agent and sends a chat message on the desktop host, then opens the server host's web UI against the same data directory
- **THEN** the agent exists and the session history is identical

### Requirement: Application menu with settings entry

The desktop host (macOS) SHALL install a custom application menu whose app submenu contains, in order: "About buddies", "Settings…" (accelerator ⌘,), Services, Hide, Hide Others, Show All, and Quit — with "Settings…" placed directly below the About entry. The rest of the menu bar SHALL retain the standard Edit and Window menus so clipboard and window shortcuts keep working. Activating "Settings…" SHALL make the main window visible if hidden and SHALL navigate the frontend to the settings menu. The server host MUST NOT depend on this menu (headless, no menu bar).

#### Scenario: Menu structure

- **WHEN** the user opens the application menu (the app's name menu in the macOS menu bar)
- **THEN** "Settings…" appears directly below "About buddies" and shows the ⌘, accelerator

#### Scenario: Open settings from the menu while hidden

- **WHEN** the user activates "Settings…" while the main window is hidden (closed to the tray)
- **THEN** the main window becomes visible and the settings menu is displayed

#### Scenario: Open settings from the menu while visible

- **WHEN** the user activates "Settings…" while the main window is visible on another menu
- **THEN** the frontend switches to the settings menu without creating a second window

#### Scenario: Settings keyboard shortcut

- **WHEN** the user presses ⌘, anywhere in the app
- **THEN** the main window is shown (if hidden) and the settings menu is displayed

### Requirement: Single-instance launch

The desktop host SHALL enforce single-instance launch: when a second copy of
the app starts, it SHALL NOT create a second process-visible instance
(second tray icon, second gateway, second store handle); instead the
existing instance's main window SHALL become visible (shown, unminimized)
and the second launch SHALL exit. The server host MUST NOT depend on this
behavior (multiple server processes are a deployment concern, not the
desktop launch path).

#### Scenario: Second launch focuses the running app

- **WHEN** the app is already running (window visible or hidden to the tray)
  and the user launches it again
- **THEN** no second tray icon appears, and the existing instance's main
  window becomes visible

#### Scenario: Second launch while window is hidden

- **WHEN** the running instance's window is hidden (closed to the tray) and
  a second launch occurs
- **THEN** the existing instance shows its main window and the second
  process exits without touching the store

### Requirement: Truthful bundle identity

The packaged desktop app SHALL present the buddies identity, not placeholder
values: the dock icon and the `.icns` in the app bundle SHALL be built from
the buddies app icon; the tray SHALL use a monochrome template glyph
appropriate for the macOS menu bar (platform-appropriate variant on other
OSes); and the bundle metadata (bundle name, copyright/get-info strings,
version) SHALL carry the buddies values — the same values the macOS About
panel displays. Development builds MAY keep placeholder strings, but the
About panel SHALL NOT show template text such as "My Product".

#### Scenario: About panel shows buddies identity

- **WHEN** the user opens the About panel from the app menu
- **THEN** the app name and version shown are the buddies values, with no
  template placeholder strings

#### Scenario: Dock and tray icons

- **WHEN** the app runs from the packaged bundle
- **THEN** the dock shows the buddies app icon and the tray shows the
  buddies template glyph (monochrome on macOS), not the framework
  placeholder

### Requirement: No default web context menu

The desktop window SHALL NOT present the system WebView's default context
menu (Reload, Inspect, web text actions) on right-click or long-press. The
app MAY introduce its own context affordances later; the requirement is the
absence of the browser menu. The server-mode web frontend is not constrained
by this requirement (a browser supplies its own menu there).

#### Scenario: Right-click in the desktop window

- **WHEN** the user right-clicks anywhere in the desktop app window
- **THEN** no web context menu (Reload / Inspect / Look Up) appears

### Requirement: Window frame persistence

The desktop host SHALL remember the main window's size and position across
app restarts: on relaunch the window SHALL open with the frame it had when
it was last closed or when the app last quit. The frame SHALL be restored
per the saved values even across display changes, clamped to remain visible
on currently connected displays. Multi-monitor exact placement is a
best-effort concern; the saved frame MUST NOT strand the window off-screen.
The window SHALL also enforce a minimum size, measured to keep the chat
view's composer control rail usable: the user MUST NOT be able to resize
below the minimum, and the persisted frame MUST NOT record a size below it.

#### Scenario: Frame survives restart

- **WHEN** the user moves/resizes the window, quits the app, and relaunches
- **THEN** the window opens with the same size and position

#### Scenario: Saved frame is off-screen

- **WHEN** the saved frame lies outside all currently connected displays
  (e.g. a monitor was unplugged)
- **THEN** the window opens at a visible position instead of the raw saved
  frame

#### Scenario: Resize stops at the minimum

- **WHEN** the user drags the window edge below the minimum size
- **THEN** the window stops at the minimum size, and a subsequent restart
  restores that size rather than anything smaller

### Requirement: Title-only window strip

The desktop window strip SHALL show only the active view's name and one
context line as non-interactive text ("Chat" / session and running counts;
"Settings" / active-pane summary), with no buttons and no island container.
No interactive control SHALL be placed inside the window's invisible-titlebar
drag region (top 50px). Web (non-desktop) rendering of the strip MAY include
the wordmark, matching the existing shell split.

#### Scenario: Strip reflects the active view

- **WHEN** the user switches between Chat and Settings
- **THEN** the strip's title and context line update to describe the active
  view and no interactive controls appear in the strip

#### Scenario: Window still drags by the strip

- **WHEN** the user drags from the empty strip area
- **THEN** the window moves, because the strip contains only text and the
  native drag band is unchanged

### Requirement: Collapsible navigation rail

The navigation rail's permanent grammar SHALL be the icon rail: every rail
action — the workspace picker, the menu destinations, the theme control, and
settings — SHALL render as an icon with an accessible name, with no labeled
expanded variant. The rail SHALL offer a hide affordance that folds it to
zero inline size while it stays mounted — nothing it holds paints or
receives pointers — and the work area SHALL take the freed width; a restore
affordance — the content island's corner expand control, which on chat
DEFERS to the sessions rail's own expand host while the roster strip is
visible there, taking over when the roster is hidden too (the strip renders
null) and on every non-chat menu, so exactly one control renders at any
time — SHALL bring the icon rail back. The hidden state SHALL persist across reloads of the web frontend
under its own namespaced preference key beside the rail's other shell
preferences; the retired labeled-state preference SHALL NOT be read. While
hidden at desktop widths on the desktop app, the window's title strip SHALL
reserve the system traffic lights' zone so nothing renders beneath them.
Both states SHALL render legibly in both themes.

#### Scenario: Collapse to icons

- **WHEN** the user activates the rail's collapse affordance
- **THEN** the rail — whose resting grammar is already icon-only — folds
  away entirely and the work area widens to take its place

#### Scenario: Collapse state survives reload

- **WHEN** the user reloads the app after collapsing the rail
- **THEN** the rail reopens in the hidden state and the restore affordance
  brings it back

#### Scenario: Icon rail stays operable

- **WHEN** the rail shows in its icons state
- **THEN** every rail action is reachable by icon with an accessible name
  matching its destination, in both themes

#### Scenario: Restore returns the icon rail

- **WHEN** the user activates the restore affordance while the rail is
  hidden
- **THEN** the icon rail unfolds in place with the same state it had
### Requirement: Frontend navigation menu

The shell's persistent navigation island (desktop rail) SHALL present the
app's destinations — chat, schedules, knowledge, and settings — as a single
flat menu of icon controls: each destination renders as one compact icon
control with an accessible name matching its destination, with no group
headings and no text labels at any rail state. The active destination SHALL
be marked by a tinted selection pill on its icon control. The island SHALL
render as a flat column on the window canvas — with no bordered card,
surface background, or rounded chrome of its own — so the menu reads as part
of the window edge, while the content island remains the carded surface.
The island's bottom cluster (theme control, settings) SHALL use the same
compact icon geometry so the island reads as one menu. The
below-desktop-breakpoint horizontal top-bar navigation follows the same
destination list — an agent-configuration destination SHALL NOT appear in
the shell's navigation: agent creation lives in the chat column's roster
create control and per-agent configuration in the chat right bar's agent
home (see `agent-management`, `chat-view`).

#### Scenario: Flat icon rows in the expanded island

- **WHEN** the navigation island is shown at the desktop breakpoint
- **THEN** each destination renders as one compact icon control with an
  accessible name matching its destination, no group heading text appears
  between rows, and no text label appears in the island

#### Scenario: Selection pill marks the active destination

- **WHEN** a destination is the active menu
- **THEN** its icon control is highlighted with the accent-tint pill while
  inactive controls show a tint only on hover

#### Scenario: Bottom cluster shares the menu geometry

- **WHEN** the theme control and the settings destination are shown in the
  island's bottom cluster
- **THEN** they render at the same compact icon geometry as the menu rows,
  and activating the settings control displays the settings menu

#### Scenario: Collapsed rail stays operable

- **WHEN** the rail shows at the desktop breakpoint
- **THEN** every destination and control remains operable by icon with an
  accessible name matching its label

#### Scenario: Island is a flat canvas column

- **WHEN** the desktop navigation island is shown at the desktop breakpoint
- **THEN** it renders without its own bordered card or surface background
  while its selection pill and bottom cluster keep the flat-menu grammar,
  and the content island remains the carded surface

#### Scenario: Narrow layout unaffected

- **WHEN** the window is below the desktop breakpoint
- **THEN** the horizontal top-bar navigation renders as before, without the
  island's flat-menu row grammar

#### Scenario: No agents destination

- **WHEN** the user looks at the shell's navigation at any breakpoint
- **THEN** no agents destination is offered — chat, schedules, knowledge,
  and settings are the only destinations, and the configuration surfaces
  they retired are reachable from the chat column and the agent home
### Requirement: Settings renders inside the content island

Opening Settings (rail item, ⌘,, or the application menu) SHALL show the
settings view inside the content island with the navigation rail remaining
visible and its Settings row active. The chat session layer and any
chat-level toolbar SHALL NOT render while Settings is open. Leaving Settings
SHALL restore the chat layout exactly as it was. No interactive control SHALL
sit in the window's invisible-titlebar drag band; the settings island's
columns SHALL clear that band like the other island views. The window strip
SHALL identify Settings with its title text, as it does for the other island
views. The settings view SHALL NOT render a separate back affordance; the
rail is the navigation.

#### Scenario: Settings opens with the rail visible

- **WHEN** the user opens Settings from the rail, ⌘,, or the application menu
- **THEN** the content island shows the settings view (pane nav + pane
  content), the rail stays visible with its Settings row active, and no
  session column or chat toolbar is visible

#### Scenario: Returning to chat restores layout

- **WHEN** the user selects Chat after using Settings
- **THEN** the Sessions island and chat surface reappear with the previous
  session still selected

#### Scenario: Settings respects the drag band and the strip

- **WHEN** the user views or drags the window strip while Settings is open
- **THEN** the strip shows the Settings title as non-interactive text, no
  interactive control sits in the drag band, and dragging the strip moves the
  window

### Requirement: Renderers load on demand

Heavy message renderers — the syntax highlighter, the diagram (mermaid)
renderer, and the document-preview markdown stack — SHALL stay outside the
application's entry bundle: a fresh app boot SHALL NOT parse them eagerly,
and each loads on first use. Warming a renderer after first paint is
permitted as long as it is not part of the entry bundle and boot does not
wait on it. The diagram renderer in particular SHALL NOT load until a
message actually carries a diagram.

#### Scenario: Boot skips renderer bundles

- **WHEN** the app boots to an empty transcript
- **THEN** the entry bundle contains neither the syntax highlighter nor the
  diagram renderer, and neither chunk is fetched during boot

#### Scenario: First diagram loads its renderer

- **WHEN** a completed message contains a mermaid fence
- **THEN** the diagram renderer loads on demand and renders the diagram;
  sessions without diagrams never load it

#### Scenario: First code block loads its highlighter

- **WHEN** the transcript first renders a code block
- **THEN** highlighting comes from an on-demand chunk (a post-paint warm is
  permitted), not from the entry bundle

### Requirement: Server picker in the shell

The shell SHALL provide a server picker affordance that lists the Local workspace first (always present) followed by configured remote gateways, and that opens the add-gateway flow. The picker SHALL be reachable from the shell chrome without leaving the current workspace context.

#### Scenario: Picker reachable during remote work

- **WHEN** the user is viewing a remote gateway's workspace
- **THEN** the picker remains reachable from the shell chrome and switching does not require closing or reloading the app shell itself

### Requirement: Sandbox child lifecycle on the server host

When a sandbox implementation spawns child processes (virtual display servers, driver daemons), the host process SHALL own their lifecycle: children are started lazily, are killed with the host on shutdown, and are force-killed after a crash by a parent-liveness watchdog. Child OOM scores SHALL be raised above the host's so the kernel kills a runaway child before the gateway. Child failure SHALL NOT stop the host: a crashed display or daemon is restarted with its agent's sandbox on the next use.

#### Scenario: Host shutdown kills sandbox children

- **WHEN** the server host shuts down while agent displays are running
- **THEN** every display and daemon child is terminated before the process exits

#### Scenario: Runaway child dies first

- **WHEN** a display-backed agent's child process exhausts memory
- **THEN** the kernel selects the child, the host keeps running, and the agent's sandbox restarts on its next use

### Requirement: Client actions switch in the shell

The shell SHALL provide, per paired gateway, a client-actions switch (default off) controlling whether that gateway's workspace may invoke enumerated client actions. The switch SHALL be presented in the shell's server/gateway context and SHALL apply immediately: turning it off refuses in-flight and subsequent requests. Consent cards for client actions SHALL be presented by the shell above any workspace content, naming the gateway and the specific action, and SHALL require explicit acceptance per action.

#### Scenario: Switch applies immediately

- **WHEN** the user turns off client actions for a gateway while that gateway holds a takeover awaiting client resolution
- **THEN** the pending client path is refused at once and the takeover card stops offering it

#### Scenario: Consent names both parties

- **WHEN** a client action consent card is shown
- **THEN** it names the gateway making the request and the exact action, and requires explicit acceptance before any local effect
