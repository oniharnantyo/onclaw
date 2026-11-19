//go:build !server

// buddies desktop entrypoint (design D4): assembles the application through
// internal/cli, binds every service to the Wails app, and hosts the window
// plus the system tray. Closing the window hides it; the tray's Quit is the
// only full exit (spec: desktop background lifecycle).
package main

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/cli"
	"github.com/oniharnantyo/buddies/internal/clientbridge"
	"github.com/oniharnantyo/buddies/internal/desktop"
	"github.com/oniharnantyo/buddies/internal/gateway"
	"github.com/oniharnantyo/buddies/internal/notifications"
	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	wailsnotifications "github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// Wails uses Go's `embed` package to embed the frontend files into the
// binary. Any files in the frontend/dist folder will be embedded into the
// binary and made available to the frontend.
//
//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

// The darwin tray wants a monochrome template glyph (it follows light/dark
// appearance); the colored app icon serves every other platform.
//
//go:embed build/appicon-tray.png
var trayIcon []byte

// init registers the typed custom events the services emit so the binding
// generator produces their frontend definitions. The per-session event names
// (SessionEventName) are dynamic and intentionally unregistered; the
// per-group event name (GroupEventName) is dynamic the same way, and its
// payload registers under the documented "<id>" placeholder so the generator
// emits the GroupEvent type for the frontend.
func init() {
	application.RegisterEvent[services.GatewayStateEvent](services.EventGatewayState)
	application.RegisterEvent[services.MCPOAuthCompletedEvent](services.EventMCPOAuthCompleted)
	application.RegisterEvent[services.SchedulesChangedEvent](services.EventSchedulesChanged)
	application.RegisterEvent[services.KnowledgeChangedEvent](services.EventKnowledgeChanged)
	application.RegisterEvent[services.TurnsChangedEvent](services.EventTurnsChanged)
	application.RegisterEvent[services.ChannelChangedEvent](services.EventChannelChanged)
	application.RegisterEvent[services.ChannelStateEvent](services.EventChannelState)
	application.RegisterEvent[services.GroupsChangedEvent](services.EventGroupsChanged)
	application.RegisterEvent[services.GroupEvent]("group:<id>:event")
	application.RegisterEvent[services.NotificationOpenEvent](services.EventNotificationOpen)
	application.RegisterEvent[services.WebhooksChangedEvent](services.EventWebhooksChanged)
	application.RegisterEvent[services.ConnectLinkEvent](services.EventServersConnect)
	application.RegisterEvent[services.ClientBridgeAnnounceEvent](services.EventClientBridgeAnnounce)
	application.RegisterEvent[services.ClientBridgeResultEvent](services.EventClientBridgeResult)
	application.RegisterEvent[services.ClientPresenceEvent](services.EventClientPresence)
}

// wailsEmitter adapts services.Emitter onto the Wails event bus. The app
// handle is installed right after application.New; events emitted before
// that are dropped (nothing subscribes before Run, and the frontend reads
// initial state through the services).
type wailsEmitter struct {
	app atomic.Pointer[application.App]
}

func (e *wailsEmitter) Emit(name string, data ...any) {
	if a := e.app.Load(); a != nil {
		a.Event.Emit(name, data...)
	}
}

// wailsURLOpener adapts services.URLOpener onto Wails' browser manager (the
// MCP OAuth authorization page; design D8). The app handle is installed
// right after application.New, mirroring wailsEmitter; opening before that
// fails the flow — nothing can open a browser without the application.
type wailsURLOpener struct {
	app atomic.Pointer[application.App]
}

func (o *wailsURLOpener) Open(url string) error {
	a := o.app.Load()
	if a == nil {
		return fmt.Errorf("open %s: application not started", url)
	}
	return a.Browser.OpenURL(url)
}

// The client-action bridge seams (add-client-takeover task 1.3): thin
// adapters closing the shell's concrete handles onto the bridge package's
// narrow interfaces, constructed in runDesktop where everything is in hand.

// serversRegistry adapts the gateway registry onto
// clientbridge.GatewayRegistry: the registry — never the message — decides
// who is a paired caller and where a jar may be delivered. Local never
// matches (it has no URL), so Local pages are unpaired by construction.
type serversRegistry struct {
	servers *services.ServersService
}

// ClientActionsEnabled reads the per-gateway master switch through the
// service (Local and unknown ids read false).
func (r serversRegistry) ClientActionsEnabled(id string) bool {
	return r.servers.ClientActionsEnabled(id)
}

// EntryByOrigin resolves a normalized origin against the stored entries.
// Add stores entries normalized and the normalization is idempotent, but
// both sides go through it here anyway, so a hand-edited gateways.json
// cannot fork the match.
func (r serversRegistry) EntryByOrigin(origin string) (string, string, string, bool) {
	entries, err := r.servers.List(context.Background())
	if err != nil {
		return "", "", "", false
	}
	for _, entry := range entries {
		if entry.ID == services.LocalID || entry.URL == "" {
			continue
		}
		normalized, err := services.NormalizeGatewayOrigin(entry.URL)
		if err != nil || normalized != origin {
			continue
		}
		return entry.ID, entry.Name, entry.URL, true
	}
	return "", "", "", false
}

// consentTimeout bounds one consent dialog wait: a dialog ignored forever
// must not hold the bridge's single takeover slot forever, so silence reads
// as a declined consent (the same answer as pressing Cancel).
const consentTimeout = 2 * time.Minute

// dialogConsenter implements clientbridge.Consenter over the native question
// dialog (design D2 — the consent card is shell chrome above any workspace
// UI, naming both parties). Consent is only requested after a page message
// arrived, so the application is running and the window exists; the handle
// is read per request so a pre-window request still shows as a modal.
type dialogConsenter struct {
	window *atomic.Pointer[application.WebviewWindow]
}

// RequestConsent shows the question dialog and blocks on the person's
// answer; true means approved. Both parties are named — which gateway, and
// that a sign-in window opens and its cookies will be sent to that gateway.
func (c dialogConsenter) RequestConsent(gatewayName, action string) bool {
	answer := make(chan bool, 1) // buffered: the button callback must not block
	dialog := application.Get().Dialog.Question()
	dialog.Title = "Allow client action?"
	dialog.Message = fmt.Sprintf("The gateway %q requests %q on this computer: a browser window will open for you to sign in, and its cookies for that site will be sent to the gateway. Allow?", gatewayName, action)
	// macOS shows the last-added button in the primary (right) position and
	// maps the pressed index back to the right Button, so Allow is added last
	// and Cancel first.
	cancel := dialog.AddButton("Cancel")
	allow := dialog.AddButton("Allow")
	cancel.SetAsCancel()
	allow.SetAsDefault()
	allow.OnClick(func() { answer <- true })
	cancel.OnClick(func() { answer <- false })
	if w := c.window.Load(); w != nil {
		dialog.AttachToWindow(w)
	}
	dialog.Show()
	select {
	case ok := <-answer:
		return ok
	case <-time.After(consentTimeout):
		slog.Debug("clientbridge: consent dialog timed out")
		return false
	}
}

// clientTakeoverLauncher adapts browseruse.LaunchClientTakeover onto
// clientbridge.Launcher. The stored browser settings decide nothing here:
// the window must be headed (the person signs in by hand) and the scratch
// profile ignores the browser root (the binary comes from CHROME_PATH or
// PATH, never from the directory), so the defaults with Headless off are
// the whole configuration.
type clientTakeoverLauncher struct{}

// Launch opens one headed scratch-profile Chromium and returns once its page
// has landed.
func (clientTakeoverLauncher) Launch(ctx context.Context, url string, onDone func(browseruse.CookieJarFile, error)) (clientbridge.ClientSession, error) {
	cfg := browseruse.DefaultConfig()
	cfg.Headless = false
	return browseruse.LaunchClientTakeover(ctx, cfg, url, onDone)
}

// deliverTimeout bounds one bridge POST (jar delivery or announce beat).
const deliverTimeout = 15 * time.Second

// httpDeliverer implements clientbridge.Deliverer over a per-call HTTP
// client with no cookie jar — the servers probe's discipline, so no state
// can leak between calls.
type httpDeliverer struct{}

// PostJSON posts one authenticated JSON body and returns the HTTP status.
func (httpDeliverer) PostJSON(ctx context.Context, url, token string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("clientbridge: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: deliverTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("clientbridge: post: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

// wailsNotifier implements cli.Notifier over Wails' notifications service
// (add-desktop-notifications design D1/D6): lazy one-time authorization
// immediately before the first send, delivery on the host's own goroutine
// (the macOS authorization request blocks on the OS prompt, and the seam
// contract requires prompt returns), and click-to-open through the
// notification response callback. The engine's route resolver and the main
// window handle are late-bound — the engine is built inside cli.Assemble and
// the window after it — mirroring the scheduleRuns fields-bound-after-
// construction precedent; both bind before the application runs, which is
// the earliest a send or a click can arrive.
type wailsNotifier struct {
	svc     *wailsnotifications.NotificationService
	emitter *wailsEmitter

	// authorized latches the one-time lazy authorization (design D6): the
	// first send requests it — no prompt at startup — and a denial or error
	// leaves it false, dropping every send at debug from then on (no
	// re-prompting; the OS remembers the answer anyway).
	authorized atomic.Bool
	authOnce   sync.Once

	// resolveRoute maps a delivered notification's deterministic id back to
	// its route (design D5); showWindow is the tray-click window reveal.
	// Nil until bound, which only drops clicks that cannot resolve anyway.
	resolveRoute atomic.Pointer[func(string) (notifications.Route, bool)]
	showWindow   atomic.Pointer[func()]

	// window is the main window handle behind the engine's visibility query
	// (design D3); nil until the window exists, which reads as hidden —
	// suppression requires positive knowledge, so nothing is silenced.
	window atomic.Pointer[application.WebviewWindow]
}

// newWailsNotifier constructs the desktop notifier over the Wails
// notifications service singleton and registers the click-response callback.
func newWailsNotifier(emitter *wailsEmitter) *wailsNotifier {
	n := &wailsNotifier{svc: wailsnotifications.New(), emitter: emitter}
	n.svc.OnNotificationResponse(n.handleResponse)
	return n
}

// Send hands one built payload to the native service. The seam contract
// requires prompt returns — the one-time authorization and the native send
// block on OS surfaces — so the delivery runs on its own goroutine and Send
// only rejects payloads the service would refuse outright.
func (n *wailsNotifier) Send(p notifications.Payload) error {
	if p.ID == "" || p.Title == "" {
		return fmt.Errorf("notification payload missing id or title")
	}
	go n.deliver(p)
	return nil
}

// deliver performs the native send off the trigger source's goroutine: the
// one-time lazy authorization (design D6), then the send with
// ThreadID = conversation id so bursts stack per conversation. Every
// failure — denial, error, panic — logs at debug and drops; delivery is
// never propagated as a turn failure.
func (n *wailsNotifier) deliver(p notifications.Payload) {
	defer func() {
		if r := recover(); r != nil {
			slog.Debug("notifications: delivery panicked", "id", p.ID, "panic", r)
		}
	}()
	n.authOnce.Do(func() {
		ok, err := n.svc.RequestNotificationAuthorization()
		switch {
		case err != nil:
			slog.Debug("notifications: authorization request failed", "error", err)
		case !ok:
			slog.Debug("notifications: authorization denied")
		default:
			n.authorized.Store(true)
		}
	})
	if !n.authorized.Load() {
		return
	}
	if err := n.svc.SendNotification(wailsnotifications.NotificationOptions{
		ID:       p.ID,
		Title:    p.Title,
		Body:     p.Body,
		ThreadID: p.ThreadID,
	}); err != nil {
		slog.Debug("notifications: send dropped", "id", p.ID, "error", err)
	}
}

// handleResponse resolves one notification click (design D5): an error
// response or an unknown id — pruned, suppressed, or a failed delivery —
// drops; a known one reveals the main window, the same call the tray's
// OnClick uses, and emits the open event the frontend navigates on. Kind is
// the route kind's string form ("session"/"group"), the event payload's json
// contract.
func (n *wailsNotifier) handleResponse(result wailsnotifications.NotificationResult) {
	defer func() {
		if r := recover(); r != nil {
			slog.Debug("notifications: click handling panicked", "panic", r)
		}
	}()
	if result.Error != nil {
		slog.Debug("notifications: click response error", "error", result.Error)
		return
	}
	id := result.Response.ID
	resolve := n.resolveRoute.Load()
	if resolve == nil || id == "" {
		return
	}
	route, ok := (*resolve)(id)
	if !ok {
		return
	}
	if show := n.showWindow.Load(); show != nil {
		(*show)()
	}
	n.emitter.Emit(services.EventNotificationOpen, services.NotificationOpenEvent{
		Kind: string(route.Kind),
		ID:   route.ID,
	})
}

// setRouteResolver late-binds the engine's route lookup (design D5); called
// once after cli.Assemble returns.
func (n *wailsNotifier) setRouteResolver(resolve func(string) (notifications.Route, bool)) {
	n.resolveRoute.Store(&resolve)
}

// bindWindow installs the main window handle for the click reveal and the
// engine's visibility query; called once after the window is created.
func (n *wailsNotifier) bindWindow(window *application.WebviewWindow) {
	n.window.Store(window)
	show := func() { window.Show() }
	n.showWindow.Store(&show)
}

// WindowVisible answers the engine's suppression query (design D3) with the
// main window's native visibility state, queried fresh per call — Wails'
// WebviewWindow.IsVisible dispatches to the window's live implementation on
// every call (no cached flag). A not-yet-created or destroyed window reads
// as hidden, which delivers.
func (n *wailsNotifier) WindowVisible() bool {
	w := n.window.Load()
	if w == nil {
		return false
	}
	return w.IsVisible()
}

func main() {
	emitter := &wailsEmitter{}
	opener := &wailsURLOpener{}
	notifier := newWailsNotifier(emitter)
	cmd := cli.NewRootCommand(emitter, opener, func(ctx context.Context, app *cli.App) error {
		return runDesktop(ctx, app, emitter, opener, notifier)
	}, notifier)
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		log.Fatal(err)
	}
}

// Measured window floor (design D5); the arithmetic lives with the window
// options below, where the floor is enforced, and applySavedFrame clamps
// restores to it.
const (
	minWindowWidth  = 1040
	minWindowHeight = 600
)

// The visible-workspace markers the navigator seam records (add-server-
// switcher task 4.1): "/" is the Local entry's home, anything else a remote
// gateway origin. The deep-link handler reads the recorded state to decide
// whether a navigate-home must precede the connect prefill.
var (
	workspaceLocal  = "local"
	workspaceRemote = "remote"

	// visibleWorkspace answers "is a remote workspace on screen?" for the
	// second-instance callback, which fires on an arbitrary goroutine —
	// hence the atomic pointer, like the other late-bound handles in this
	// file. Nil until the navigator first runs; nil reads as local (the
	// window boots at "/", so nothing has been navigated away from).
	visibleWorkspace atomic.Pointer[string]
)

// runDesktop builds the Wails app: bound services, the main window
// (hide-on-close), and the system tray. It returns when the application
// quits; the assembled app is closed by the CLI action's defer.
func runDesktop(ctx context.Context, app *cli.App, emitter *wailsEmitter, opener *wailsURLOpener, notifier *wailsNotifier) error {
	// The click-to-open resolver binds after Assemble returns (design D5):
	// the engine is built inside Assemble, so the notification id → route
	// lookup cannot exist earlier.
	if app.NotificationsEngine != nil {
		notifier.setRouteResolver(app.NotificationsEngine.ResolveRoute)
	}

	// The single-instance callback fires on the first instance when a second
	// launch arrives — possibly before the window exists. The handle is
	// filled once the window is created; the callback re-shows it (D1).
	var windowHandle atomic.Pointer[application.WebviewWindow]

	// The client-action bridge (add-client-takeover task 1.3): built after
	// the services it reads and before the application, whose RawMessageHandler
	// option closes over it. The consent dialog resolves the window handle per
	// request, which is filled once the window exists below.
	windowTheme := NewWindowThemeService()
	bridge := clientbridge.NewBridge(
		serversRegistry{servers: app.Services.Servers},
		dialogConsenter{window: &windowHandle},
		clientTakeoverLauncher{},
		httpDeliverer{},
		emitter,
	)
	// A switch flip must reach the bridge the moment it happens (design D2:
	// withdrawal is immediate — presence stops and even an in-flight takeover
	// is cancelled). Fired outside the service lock, so no deadlock.
	app.Services.Servers.SetOnClientActionsChanged(bridge.ClientActionsChanged)

	wailsApp := application.New(application.Options{
		Name:        services.AppName,
		Description: "A local agent gateway that keeps running in the background",
		// A second launch must surface the running window, not start a
		// second gateway against the same store (D1). A launch carrying a
		// buddies://connect deep link additionally prefills the connect form
		// (add-server-switcher task 3.1).
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "com.oniharnantyo.buddies",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if w := windowHandle.Load(); w != nil {
					w.Show()
				}
				// The deep-link intake (add-server-switcher design D4/D7):
				// Wails delivers the URL in Args on every platform (macOS
				// appends the kAEGetURL capture; Windows/Linux carry it in
				// argv). Only the first buddies:// argument is considered;
				// ParseConnectLink validates strictly, and a malformed link
				// never navigates or prefills — the launch stays a plain
				// window reveal.
				for _, arg := range data.Args {
					if !strings.Contains(strings.ToLower(arg), "buddies://") {
						continue
					}
					link, ok := desktop.ParseConnectLink(arg)
					if !ok {
						slog.Debug("second instance: malformed connect link dropped", "arg", arg)
						return
					}
					// The pending slot is the authoritative handoff: the
					// frontend fetches it on init, so the prefill survives
					// the navigation below.
					app.Services.Servers.SetPendingConnect(services.ConnectLink{URL: link.URL, Name: link.Name})
					// A remote workspace on screen must go home first — the
					// connect form lives in the local bundle (design D7.4).
					// Open routes through the navigator seam so arriving home
					// also records the visible workspace as local; a direct
					// SetURL here would leave the marker stuck on "remote".
					if cur := visibleWorkspace.Load(); cur != nil && *cur == workspaceRemote {
						if err := app.Services.Servers.Open(context.Background(), services.LocalID); err != nil {
							log.Printf("open local workspace: %v", err)
						}
					}
					// Fast path: emit for instant prefill when the local
					// bundle is already on screen. Emission routes through
					// the emitter's atomic app handle because this closure
					// is an argument to the very call that creates
					// wailsApp. Race: when a navigate-home was issued, the
					// event may reach a reloading webview and be lost — the
					// pending-connect fetch on init above is the reliable
					// path; the event is the fast path.
					emitter.Emit(services.EventServersConnect, services.ConnectLinkEvent{URL: link.URL, Name: link.Name})
					return
				}
			},
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		// The client-action bridge's raw-message intake (add-client-takeover
		// task 1.3): messages not starting with "wails:" reach it together
		// with the posting origin — the only caller identity the bridge
		// trusts. The handler itself never blocks the message pump.
		RawMessageHandler: bridge.HandleRawMessage,
		Services: []application.Service{
			application.NewService(app.Services.AppInfo),
			application.NewService(app.Services.Agents),
			application.NewService(app.Services.Chat),
			application.NewService(app.Services.Groups),
			application.NewService(app.Services.Settings),
			application.NewService(app.Services.Gateway),
			application.NewService(app.Services.Schedule),
			application.NewService(app.Services.Knowledge),
			application.NewService(app.Services.Channels),
			// The webhook trigger service (add-webhook-triggers tasks 7.1):
			// endpoint management, deliveries log, self-test, listener state.
			application.NewService(app.Services.Webhooks),
			// The notifications preferences service (add-desktop-notifications
			// design D5) and the Wails notifications service itself (its
			// platform startup installs the UNUserNotificationCenter delegate
			// and the click-response plumbing).
			application.NewService(app.Services.Notifications),
			// The device-management service (add-device-pairing tasks 3.1):
			// the Devices pane's enrolled-device listing and revoke action.
			application.NewService(app.Services.Devices),
			// The gateway-registry service (add-server-switcher tasks 1.3,
			// design D7.1): the workspace picker's list/add/remove, probe,
			// and deep-link pending-connect slot, bound in Go because a
			// remote workspace's bundle can reach only its own origin's
			// bindings — the registry must survive navigation.
			application.NewService(app.Services.Servers),
			application.NewService(notifier.svc),
			application.NewService(services.NewClipboardService()),
			application.NewService(windowTheme),
		},
		Mac: application.MacOptions{
			// Closing the window must not terminate the process: the
			// gateway keeps running in the tray.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})
	emitter.app.Store(wailsApp)
	opener.app.Store(wailsApp)

	// Quit (tray, dock, or signal) is the only full exit: stop the gateway
	// and close the store while the application shuts down. The bridge dies
	// first so an in-flight takeover window is torn down (nothing exported,
	// nothing delivered) and the presence heartbeat stops before the
	// services close.
	wailsApp.OnShutdown(func() {
		bridge.Shutdown()
		if err := app.Close(); err != nil {
			log.Printf("shutdown: %v", err)
		}
	})

	windowOptions := application.WebviewWindowOptions{
		Name:  "main",
		Title: services.AppName,
		// The webview is an app shell, not a browser: no right-click
		// context menu (D4).
		DefaultContextMenuDisabled: true,
		// Window floor (design D5), measured rather than guessed. The
		// narrowest supported layout is the nav rail collapsed (80px, w-20)
		// + the sessions column at its minimum drag width (176px,
		// MIN_RAIL_WIDTH in SessionRail.tsx) + the right bar at its minimum
		// (220px, MIN_SIDEBAR_WIDTH in RightBar.tsx, plus its m-2 margins
		// and border, 238px) + a usable composer: the pre-distill composer
		// rail already wrapped at a ~1440px window (default columns
		// 224+224+280 leave ~667px of conversation column) and the distill
		// removes ~150px of resting chrome (design D4), so the distilled
		// rail bottoms out at ~517px. The remaining shell chrome (p-2
		// padding, gap-2, island border) adds ~26px:
		// 80 + 177 + 238 + 517 + 26 ≈ 1038 → 1040. Below xl (1280px) the
		// right bar overlays instead of docking, which only frees width, so
		// the floor holds there too. Height has no measured wrap point;
		// 600 keeps the header + thread + composer stack usable.
		MinWidth:  minWindowWidth,
		MinHeight: minWindowHeight,
		// A cold launch has nothing to restore, and the platform default
		// (Wails' 800x600) sits below the floor — MinWidth/MinHeight only
		// constrain later resizes, they do not resize the window at birth.
		// Start at the floor; applySavedFrame overrides this when a frame
		// was stored.
		Width:  minWindowWidth,
		Height: minWindowHeight,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			// Window-level Liquid Glass (native NSGlassEffectView on macOS
			// 26+; behind-window NSVisualEffectView vibrancy fallback below
			// that). Its material draws a permanent specular edge highlight
			// around the window — accepted, it is part of the Apple look.
			// The glass follows the system appearance, so the page layers
			// theme-aware -apple-system-glass-material surfaces on top of it
			// (styles.css html[data-glass]) to stay correct in both app
			// themes. The webview must be transparent for any of it to show,
			// which Wails gates behind the private_mac_apis build tag — the
			// default public-API build compiles that call as a no-op
			// (build/darwin/Taskfile.yml sets the tag on every darwin desktop
			// build). See stores/platform.ts and design.md.
			Backdrop:   application.MacBackdropLiquidGlass,
			CornerType: application.MacWindowCornerTypeSquare,
			LiquidGlass: application.MacLiquidGlass{
				Style:    application.LiquidGlassStyleAutomatic,
				Material: application.NSVisualEffectMaterialUnderWindowBackground,
			},
			TitleBar: application.MacTitleBarHiddenInset,
		},
		URL: "/",
	}
	applySavedFrame(app, wailsApp, &windowOptions)
	window := wailsApp.Window.NewWithOptions(windowOptions)
	windowHandle.Store(window)
	// The main window handle feeds the click-to-open reveal and the engine's
	// visibility query (add-desktop-notifications design D3/D5).
	notifier.bindWindow(window)

	// The navigator seam (add-server-switcher design D7.4, task 1.3): Open
	// hands its target to the webview; every navigation also records the
	// visible workspace for the deep-link handler. Navigation never touches
	// the gateway lifecycle — switching the visible workspace never pauses,
	// resumes, or restarts local services (spec: "Tray lifetime is
	// independent of the visible workspace", task 4.1).
	visibleWorkspace.Store(&workspaceLocal)
	app.Services.Servers.SetNavigator(func(target string) {
		if target == "/" {
			visibleWorkspace.Store(&workspaceLocal)
			// Leaving a remote workspace withdraws the client bridge's
			// presence heartbeat and its announce (add-client-takeover
			// task 1.3).
			bridge.SetActiveOrigin("")
		} else {
			visibleWorkspace.Store(&workspaceRemote)
			// The workspace on screen is the bridge's only heartbeat target
			// and the only caller origin it accepts as active.
			bridge.SetActiveOrigin(target)
		}
		window.SetURL(target)
	})

	// Closing the window hides it; the process keeps running.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		window.Hide()
		e.Cancel()
	})
	// Frame persistence (D5): move/resize rewrite ~/.buddies/window.json.
	// The file is ~50 bytes, so the writes stay synchronous; a destroyed
	// window reports a zero size, which must not clobber the stored frame.
	persistFrame := func() {
		width, height := window.Size()
		if width <= 0 || height <= 0 {
			return
		}
		x, y := window.Position()
		if err := desktop.Save(windowFramePath(app), desktop.Frame{
			X: x, Y: y, Width: width, Height: height,
		}); err != nil {
			log.Printf("save window frame: %v", err)
		}
	}
	window.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) {
		persistFrame()
	})
	window.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
		persistFrame()
	})
	// The appearance service drives the native glass from the app theme.
	windowTheme.setHandle(window.NativeWindow())

	setupTray(wailsApp, window, app)

	buildMenu(wailsApp, window, app)
	// Adds and removes from the web picker rebuild the native Servers
	// submenu (add-server-switcher design D7.4): subscribers fire on the
	// service caller's goroutine, and Menu.Set marshals the replacement to
	// the main thread.
	app.Services.Servers.Subscribe(func() { buildMenu(wailsApp, window, app) })

	// The gateway starts with the app and keeps running regardless of
	// window visibility (spec: background lifecycle).
	if err := app.Services.Gateway.Start(ctx); err != nil {
		log.Printf("start gateway: %v", err)
	}

	return wailsApp.Run()
}

// applySavedFrame restores the persisted window frame (D5) so the window is
// born in place instead of show-then-moved. Screens are enumerated once the
// platform run loop starts, so the list may be empty here; Clamp passes the
// frame through unchanged then. Best-effort by contract: no stored frame,
// no restore, the platform default placement stands.
func applySavedFrame(app *cli.App, wailsApp *application.App, options *application.WebviewWindowOptions) {
	frame, ok := desktop.Load(windowFramePath(app))
	if !ok {
		return
	}
	screens := wailsApp.Screen.GetAll()
	bounds := make([]desktop.Screen, len(screens))
	for i, s := range screens {
		bounds[i] = desktop.Screen{Bounds: desktop.Rect{
			X:      s.Bounds.X,
			Y:      s.Bounds.Y,
			Width:  s.Bounds.Width,
			Height: s.Bounds.Height,
		}}
	}
	frame = desktop.Clamp(frame, bounds)
	// The floor (D5) bounds restores as well: frames persisted before the
	// floor existed must come back at the floor, never smaller — otherwise a
	// relaunch after an upgrade could reopen an unusably narrow window.
	frame.Width = max(frame.Width, minWindowWidth)
	frame.Height = max(frame.Height, minWindowHeight)
	options.Width, options.Height = frame.Width, frame.Height
	options.X, options.Y = frame.X, frame.Y
	// X/Y are only honored with WindowXY; the default (zero) value centers.
	options.InitialPosition = application.WindowXY
}

// windowFramePath keeps the window frame next to the rest of the app state
// (D5); the layout root already exists by the time the desktop runs.
func windowFramePath(app *cli.App) string {
	return filepath.Join(app.Layout.Root, "window.json")
}

// buildMenu constructs the full application menu and installs it (design
// D5): the app submenu gains a "Settings…" entry (⌘,) directly below About,
// the Servers submenu lists the workspace picker's entries (add-server-
// switcher design D7.4 — native chrome survives any navigation, so the
// picker stays reachable while a remote workspace is on screen), and the
// standard File, Edit, and Window menus keep the native shortcuts; the
// default Help and View menus are dropped. "Settings…" reveals the window
// and signals the frontend shell to navigate to settings.
//
// Safe to call again after startup: Wails' Menu.Set replaces the native
// menu wholesale (the darwin implementation marshals [NSApp setMainMenu:]
// to the main thread), and the registry Subscribe hook in runDesktop
// re-calls it so adds and removes from the web picker are reflected.
func buildMenu(wailsApp *application.App, window *application.WebviewWindow, app *cli.App) {
	menu := wailsApp.NewMenu()
	appSubmenu := menu.AddSubmenu(services.AppName)
	appSubmenu.AddRole(application.About)
	appSubmenu.Add("Settings…").SetAccelerator("cmdorctrl+,").OnClick(func(*application.Context) {
		window.Show()
		// Untyped signal matching the frontend's SETTINGS_OPEN_EVENT; with
		// no payload it needs no RegisterEvent (contrast init above).
		wailsApp.Event.Emit("settings:open")
	})
	appSubmenu.AddSeparator()
	appSubmenu.AddRole(application.ServicesMenu)
	appSubmenu.AddSeparator()
	appSubmenu.AddRole(application.Hide)
	appSubmenu.AddRole(application.HideOthers)
	appSubmenu.AddRole(application.UnHide)
	appSubmenu.AddSeparator()
	appSubmenu.AddRole(application.Quit)

	// The Servers submenu (add-server-switcher design D7.4): Local first and
	// always, one item per registered gateway, then the blank connect form.
	// A List failure degrades to Local + Add — a broken read must not take
	// the whole menu down.
	serversSubmenu := menu.AddSubmenu("Servers")
	serversSubmenu.Add("Local").OnClick(func(*application.Context) {
		window.Show()
		if err := app.Services.Servers.Open(context.Background(), services.LocalID); err != nil {
			log.Printf("open local workspace: %v", err)
		}
	})
	entries, err := app.Services.Servers.List(context.Background())
	if err != nil {
		log.Printf("list gateways for menu: %v", err)
	}
	for _, entry := range entries {
		if entry.ID == services.LocalID {
			continue // synthesized first by List; already added above
		}
		serversSubmenu.Add(entry.Name).OnClick(func(*application.Context) {
			window.Show()
			if err := app.Services.Servers.Open(context.Background(), entry.ID); err != nil {
				log.Printf("open gateway %s: %v", entry.ID, err)
			}
		})
	}
	serversSubmenu.AddSeparator()
	serversSubmenu.Add("Add Gateway…").OnClick(func(*application.Context) {
		window.Show()
		// Navigate home, then open the connect form blank: an empty
		// ConnectLinkEvent URL is the "blank form" convention the frontend
		// picker builds against (add-server-switcher tasks 3.1).
		if err := app.Services.Servers.Open(context.Background(), services.LocalID); err != nil {
			log.Printf("open local workspace: %v", err)
		}
		wailsApp.Event.Emit(services.EventServersConnect, services.ConnectLinkEvent{})
	})

	// File's Close item calls window.Close(), which the WindowClosing hook
	// above turns into hide-on-close; Edit keeps clipboard/undo alive in
	// inputs.
	menu.AddRole(application.FileMenu)
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)
	wailsApp.Menu.Set(menu)
}

// setupTray builds the system tray: a template glyph on macOS (appearance
// aware), the app icon elsewhere, an Open item, a dynamic gateway state +
// pause/resume item, and Quit.
func setupTray(wailsApp *application.App, window *application.WebviewWindow, app *cli.App) {
	tray := wailsApp.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(trayIcon)
	} else {
		tray.SetIcon(appIcon)
	}

	menu := wailsApp.NewMenu()
	menu.Add("Open " + services.AppName).OnClick(func(*application.Context) {
		window.Show()
	})

	gatewayItem := menu.Add(gatewayMenuItemLabel(app.Gateway.State()))
	gatewayItem.OnClick(func(*application.Context) {
		toggleGateway(wailsApp.Context(), app)
	})

	menu.AddSeparator()
	menu.Add("Quit " + services.AppName).OnClick(func(*application.Context) {
		wailsApp.Quit()
	})
	tray.SetMenu(menu)
	tray.OnClick(func() { window.Show() })

	// Reflect gateway transitions in the tray label. The gateway invokes
	// listeners from arbitrary goroutines; the menu item implementation
	// marshals label updates to the main thread.
	app.Gateway.Subscribe(func(_, to gateway.State) {
		gatewayItem.SetLabel(gatewayMenuItemLabel(to))
	})
}

// toggleGateway flips the gateway between running and paused. The stopped
// state has no toggle (the gateway starts with the app and only Quit stops
// it); errors are logged, never fatal.
func toggleGateway(ctx context.Context, app *cli.App) {
	var err error
	switch app.Gateway.State() {
	case gateway.StateRunning:
		err = app.Services.Gateway.Pause(ctx)
	case gateway.StatePaused:
		err = app.Services.Gateway.Resume(ctx)
	}
	if err != nil {
		log.Printf("toggle gateway: %v", err)
	}
}

// gatewayMenuItemLabel renders the tray's gateway entry for the state: the
// label names the action the item performs.
func gatewayMenuItemLabel(state gateway.State) string {
	switch state {
	case gateway.StateRunning:
		return "Gateway: running — pause"
	case gateway.StatePaused:
		return "Gateway: paused — resume"
	default:
		return "Gateway: stopped"
	}
}
