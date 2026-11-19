//go:build server

package cli

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/httpapi"
	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/oniharnantyo/buddies/internal/store"
)

// ServerHostOptions configures the public front of server mode.
type ServerHostOptions struct {
	// Addr is the public listen address. Empty means 127.0.0.1:8080 (the
	// spec's loopback default; remote access must be explicitly configured).
	Addr string
	// Token is the optional bearer token. Empty disables the gate.
	Token string
}

// wailsEmitter adapts services.Emitter onto the Wails event bus in server
// mode (mirror of the desktop main.go adapter; the app handle is installed
// by RunServerHost right after application.New).
type wailsEmitter struct {
	app atomic.Pointer[application.App]
}

func (e *wailsEmitter) Emit(name string, data ...any) {
	if a := e.app.Load(); a != nil {
		a.Event.Emit(name, data...)
	}
}

// NewWailsEmitter returns the server-mode services.Emitter backed by the
// Wails event bus (events reach browsers over /wails/events).
func NewWailsEmitter() services.Emitter {
	return &wailsEmitter{}
}

// ParseServerOptions resolves the public address and bearer token in the
// fixed precedence the spec pins (add-server-env-file, "Serve options
// resolve in a fixed precedence"): the dotenv file, then the OS
// environment, then flags.
//
//   - dotenv: the file named by --env-file or BUDDIES_ENV_FILE, or the
//     optional default ".env" in the working directory; loadEnvFile only
//     adds variables the process did not inherit, so this layer sits behind
//     the environment no matter what the file contains;
//   - env BUDDIES_ADDR / BUDDIES_TOKEN;
//   - then --addr/--token flags. urfave/cli owns flag parsing and the serve
//     subcommand defines no flags, so the entrypoint accepts them after the
//     standard "--" separator: buddies serve -- --addr 127.0.0.1:9000
//     --token secret (both "--k v" and "--k=v" forms).
//
// An explicitly named env file that cannot be read or parsed is a startup
// error (never a silent fall-through to the default file).
func ParseServerOptions() (ServerHostOptions, error) {
	// The dotenv layer first — but the --env-file flag overrides the
	// BUDDIES_ENV_FILE form, so the argv scan runs before the load. Flags
	// with an explicit value record themselves (haveAddr/haveToken) so an
	// empty "--addr" still overrides the layers below it, as before.
	envFile := os.Getenv("BUDDIES_ENV_FILE")
	var opts ServerHostOptions
	var haveAddr, haveToken bool
	rest := os.Args
	for i, a := range rest {
		if a != "--" {
			continue
		}
		flags := rest[i+1:]
		for j := 0; j < len(flags); j++ {
			name, val, hasVal := flags[j], "", false
			if idx := strings.Index(name, "="); idx >= 0 {
				name, val, hasVal = name[:idx], name[idx+1:], true
			} else if j+1 < len(flags) && (name == "--addr" || name == "--token" || name == "--env-file") {
				j++
				val, hasVal = flags[j], true
			}
			switch name {
			case "--addr":
				if hasVal {
					opts.Addr, haveAddr = val, true
				}
			case "--token":
				if hasVal {
					opts.Token, haveToken = val, true
				}
			case "--env-file":
				if hasVal {
					envFile = val
				}
			}
		}
		break
	}
	if err := loadEnvFile(envFile, log.Printf); err != nil {
		return ServerHostOptions{}, err
	}
	if !haveAddr {
		opts.Addr = os.Getenv("BUDDIES_ADDR")
	}
	if !haveToken {
		opts.Token = os.Getenv("BUDDIES_TOKEN")
	}
	return opts, nil
}

// takeoverStreamBackend adapts the browser-mcp CHILD's takeover-stream relay
// socket onto httpapi.TakeoverStreamBackend (add-remote-takeover-viewer
// design D3, tasks 2.1/2.2): the concrete stream session lives in the child
// process — the begin, the screencast pump outside the per-tab operation
// queue, and the input dispatch with session-binding checks all run there —
// while this HOST process's own browseruse manager is empty, so a lane
// binding cannot resolve in-process. Per Stream call the adapter dials the
// child's private unix socket (<browserDir>/takeover-stream.sock, the path
// both sides import from browseruse), performs the ATTACH handshake, and
// then bridges the pinned lane contract onto the connection: length-prefixed
// relay frames → the frames channel (payloads byte-identical, the pinned
// [0x01][w][h][JPEG] lane format the lane relays untouched), the input
// channel → newline-delimited JSON on the connection (into the child's SAME
// input gates). The relay's generation semantics map straight onto the lane
// contract: the child closing the connection (protection suspend, teardown)
// closes the adapter's frames channel — the lane's protected/teardown signal
// — and a re-bind re-dials, with an attach during a hold answering OK and
// frames pending until the release. Dial failure, a refused handshake, or an
// unknown session answer ok=false with no error — the lane's fixed-404
// shape, so an idle host (no child socket yet) keeps the route inert.
type takeoverStreamBackend struct {
	// browserDir is the browser root the child was spawned with (the layout's
	// browser directory): the relay socket lives under it.
	browserDir string
}

// takeoverHandshakeTimeout bounds the ATTACH handshake.
const takeoverHandshakeTimeout = 5 * time.Second

// takeoverMaxRelayFrame bounds one relayed frame's declared length. The
// payload is a JPEG screencast frame — orders of magnitude smaller; a larger
// declared length is a corrupt or hostile peer and ends the connection
// instead of allocating for it.
const takeoverMaxRelayFrame = 32 << 20

// takeoverInputQueue bounds the lane's input feed into the adapter, matching
// the browseruse stream session's own input queue depth.
const takeoverInputQueue = 16

// Stream implements httpapi.TakeoverStreamBackend.
func (b takeoverStreamBackend) Stream(ctx context.Context, sessionID string) (<-chan []byte, chan<- []byte, bool, error) {
	conn, err := net.Dial("unix", browseruse.TakeoverStreamSocketPath(b.browserDir))
	if err != nil {
		// No socket (the child never began a stream), a dead child, or a
		// stale path: the fixed 404, never an error — session state must not
		// leak through the answer shape.
		return nil, nil, false, nil
	}
	if err := b.attach(ctx, conn, sessionID); err != nil {
		_ = conn.Close()
		return nil, nil, false, nil
	}

	frames := make(chan []byte, 1)
	input := make(chan []byte, takeoverInputQueue)
	dead := make(chan struct{})
	var deadOnce sync.Once
	shutdown := func() {
		deadOnce.Do(func() {
			close(dead)
			_ = conn.Close()
		})
	}

	// Frames in: length-prefixed transport messages off the connection, the
	// payloads byte-identical onto the channel. The connection closing —
	// generation end (protection suspend), teardown, or child death — closes
	// the frames channel, the lane's teardown signal; the lane re-binds with
	// a fresh Stream call, which re-dials.
	go func() {
		defer close(frames)
		defer shutdown()
		for {
			var lenBuf [4]byte
			if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
				return
			}
			n := binary.BigEndian.Uint32(lenBuf[:])
			if n == 0 || n > takeoverMaxRelayFrame {
				return // protocol corruption: end the connection
			}
			msg := make([]byte, n)
			if _, err := io.ReadFull(conn, msg); err != nil {
				return
			}
			select {
			case frames <- msg:
			case <-ctx.Done():
				return
			case <-dead:
				return
			}
		}
	}()

	// Input out: each channel message is one newline-delimited JSON line on
	// the connection — into the child's input gates untouched. The writer
	// never closes the input channel (the lane contract: the backend never
	// closes it); a dead connection just drops what the lane feeds until the
	// lane's own ctx cancellation ends it.
	go func() {
		defer shutdown()
		for {
			select {
			case msg := <-input:
				if _, err := conn.Write(append(msg, '\n')); err != nil {
					return
				}
			case <-ctx.Done():
				return
			case <-dead:
				return
			}
		}
	}()

	// Lane death: the lane ctx cancelling (the WS dropped, handler Stop) ends
	// the connection, which unblocks both pumps.
	go func() {
		select {
		case <-ctx.Done():
			shutdown()
		case <-dead:
		}
	}()

	return frames, input, true, nil
}

// attach performs the pinned handshake: one ATTACH line out, one reply line
// in (read byte-by-byte — no read ahead that could swallow frame bytes
// following the reply). OK binds; anything else (ERR, EOF) refuses.
func (b takeoverStreamBackend) attach(ctx context.Context, conn net.Conn, sessionID string) error {
	_ = conn.SetDeadline(time.Now().Add(takeoverHandshakeTimeout))
	defer conn.SetDeadline(time.Time{})
	if _, err := fmt.Fprintf(conn, "ATTACH %s\n", sessionID); err != nil {
		return err
	}
	var line []byte
	var one [1]byte
	for {
		if _, err := conn.Read(one[:]); err != nil {
			return err
		}
		if one[0] == '\n' {
			break
		}
		line = append(line, one[0])
		if len(line) > 256 {
			return errors.New("browser: takeover relay reply exceeds the handshake bound")
		}
	}
	if string(line) != "OK" {
		return fmt.Errorf("browser: takeover relay refused the attach: %s", string(line))
	}
	return nil
}

// The adapter satisfies the lane's backend seam by construction.
var _ httpapi.TakeoverStreamBackend = takeoverStreamBackend{}

// newPublicMux wires the public front's route table: the three
// self-authenticating pairing routes outside the gate (they authenticate
// themselves — the code or the signature IS the credential), then the native
// routes — chunked file transfer (/v1/files/, add-remote-file-transfer),
// the machine display proxy (/v1/machines/, add-machine-sandbox), and the
// takeover stream lane (/v1/takeover/, add-remote-takeover-viewer task 2.1,
// design D3) — each behind the SAME BearerGate wrap, registered ahead of the
// "/" catch-all so ServeMux's most-specific-wins has the explicit shape.
// Everything else falls through to the gated Wails-proxy branch.
func newPublicMux(gate func(http.Handler) http.Handler, devices store.DeviceStore, files http.Handler, gatedFallback http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	registerPairingRoutes(mux, newPairingHandlers(devices))
	mux.Handle("/v1/files/", gate(files))
	mux.Handle("/v1/machines/", gate(files))
	mux.Handle("/v1/takeover/", gate(files))
	mux.Handle("/", gate(gatedFallback))
	return mux
}

// RunServerHost is the server-mode host (design D1/D4): it starts the Wails
// application bound to a loopback-internal port and fronts it with our own
// authenticating HTTP server on the public address. The front server mounts
// the three self-authenticating pairing routes (POST /v1/pair, /v1/challenge,
// /v1/sessions — add-device-pairing tasks 2.2/2.3) outside the credential
// gate, the native /v1/files/ routes (add-remote-file-transfer tasks 1.1–1.5,
// design D1: the public front's FIRST native routes — chunked upload and
// jailed download served by this process instead of the proxy) inside the
// gate, and gates every other request — plain HTTP and both WebSocket
// endpoints (/wails/events, /wails/stream/ws) — through the credential gate,
// which accepts the static bearer token and device session tokens alike, and
// exempts GET /wails/custom.js (the runtime bootstrap the browser loads
// before it can hold a session). It then reverse-proxies to the Wails
// handler, closing the auth gap noted in spike-server-mode.md
// (AssetOptions.Middleware does not cover the WS endpoints). After the
// listener is up, the first-boot pairing-code mint runs (task 2.1): with no
// devices enrolled, a code is minted and its plaintext lands in the journal —
// the deploy recipe's delivery channel. Extras are host-provided services
// appended to the bound set: types only the entrypoint can construct
// (main-package types) that the shared frontend's binding surface needs the
// generator to discover under the server tag set. It returns when the public
// server shuts down (signal or error); the caller's defer closes the
// assembled app.
func RunServerHost(ctx context.Context, host *App, emitter services.Emitter, assets http.Handler, opts ServerHostOptions, extras ...application.Service) error {
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:8080"
	}

	// Grab an ephemeral loopback port for the internal Wails server. Wails
	// reads WAILS_SERVER_HOST/PORT with priority over Options.Server, so pin
	// them: the Wails listener must never be the public surface.
	internal, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("serve: pick internal port: %w", err)
	}
	internalPort := internal.Addr().(*net.TCPAddr).Port
	internal.Close()
	os.Setenv("WAILS_SERVER_HOST", "127.0.0.1")
	os.Setenv("WAILS_SERVER_PORT", strconv.Itoa(internalPort))

	// The bound service set, closed by the host-provided extras (services
	// the shared frontend's binding surface needs the generator to discover
	// under this tag set, but that only the entrypoint can construct —
	// main-package types; bound inert in server mode).
	bound := []application.Service{
		application.NewService(host.Services.AppInfo),
		application.NewService(host.Services.Agents),
		application.NewService(host.Services.Chat),
		application.NewService(host.Services.Groups),
		application.NewService(host.Services.Settings),
		application.NewService(host.Services.Gateway),
		application.NewService(host.Services.Schedule),
		application.NewService(host.Services.Knowledge),
		application.NewService(host.Services.Channels),
		// The webhook trigger service serves endpoint management, the
		// deliveries log, the self-test, and the listener state in server
		// mode (add-webhook-triggers tasks 7.1, spec host-parity).
		application.NewService(host.Services.Webhooks),
		// The notifications service serves get/save settings and focus
		// reports in server mode (add-desktop-notifications design D5, spec
		// host-parity): sends themselves are the host's no-op notifier.
		application.NewService(host.Services.Notifications),
		// The device-management service serves the Devices pane's enrolled-
		// device listing and revoke action in server mode (add-device-pairing
		// tasks 3.1, spec host-parity).
		application.NewService(host.Services.Devices),
		// The gateway-registry service serves the picker's list/add/remove,
		// probe, and pending-connect slot in server mode (add-server-switcher
		// tasks 1.1, spec host-parity). The shared frontend statically imports
		// the generated servers bindings, so the service must sit in this tag
		// set's binding surface or the server build fails to compile against
		// the generated frontend (verifier blocker B1) — the Devices binding
		// above is the host-parity precedent. Binding it here is inert: the
		// registry holds only {id, name, url} behind the bearer gate, the
		// picker UI is runtime desktop-gated, and Open fails without an
		// injected navigator.
		application.NewService(host.Services.Servers),
		application.NewService(services.NewClipboardService()),
		// The client presence service (add-client-takeover task 4.1) is
		// server-tag bound only: the frontend never calls its bindings — it
		// listens to the client:presence event — while the shell's heartbeat
		// and jar routes (mounted inside the gate below) drive the instance.
		application.NewService(host.Services.ClientBridge),
	}
	bound = append(bound, extras...)
	wailsApp := application.New(application.Options{
		Name:        services.AppName,
		Description: "A local agent gateway that keeps running in the background",
		Assets: application.AssetOptions{
			Handler: assets,
		},
		Services: bound,
		Server: application.ServerOptions{
			Host: "127.0.0.1",
			Port: internalPort,
		},
	})
	if we, ok := emitter.(*wailsEmitter); ok {
		we.app.Store(wailsApp)
	}

	// The gateway starts with the app and serves over both hosts (spec:
	// service parity across hosts).
	if err := host.Services.Gateway.Start(ctx); err != nil {
		log.Printf("serve: start gateway: %v", err)
	}

	target := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(internalPort))}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("serve: proxy %s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "backend unavailable", http.StatusBadGateway)
	}
	// The client bridge's delivery entry (add-client-takeover): the jar route
	// reaches the attention runtime — the same manager the chat service
	// drives — through a structural assertion, keeping the delivery off the
	// Manager interface and out of every binding. The id the route carries is
	// the card's interrupt id. A runtime without the seam fails closed at
	// request time.
	deliverJar := func(ctx context.Context, interruptID string, jar browseruse.CookieJarFile) error {
		d, ok := host.Runtime.(clientJarDeliverer)
		if !ok {
			return fmt.Errorf("client bridge: the runtime cannot deliver takeover jars")
		}
		return d.DeliverClientTakeoverJar(ctx, interruptID, jar)
	}
	// The presence sweep keeps expiry transitions emitting for open takeover
	// cards while the public server is up; lazy expiry covers the rest.
	host.Services.ClientBridge.Start(ctx)
	defer host.Services.ClientBridge.Stop()

	// The public front: the pairing routes are mounted outside the gate
	// (they authenticate themselves — the code or the signature IS the
	// credential); everything else falls through to the gated proxy branch,
	// which stays the single middleware in front of the Wails handler — the
	// client routes (add-client-takeover) sit inside that gate, since the
	// device-session credential IS the client identity. The gate learns the
	// device-session validator (design D3), so a presented session token
	// authorizes a request exactly where the static token would; with no
	// token configured the gate stays a passthrough (spec: optional server
	// bearer token).
	// The file-transfer routes (add-remote-file-transfer tasks 1.1–1.5,
	// design D1/D2): the public front's first native routes — chunked upload
	// and jailed download served by this process, committing through the
	// same bound services the binding path uses so downstream state is
	// identical. Gated by the same BearerGate as the proxy branch (the
	// files-v1 capability advertisement reads from this mount's existence),
	// and registered ahead of the "/" catch-all so ServeMux's
	// most-specific-wins has the explicit shape. The handler owns its
	// partials root and retention janitor; Stop runs on this function's
	// exit path. The Display seam (add-machine-sandbox design D3, task 3.1)
	// is the lane's machine-display resolver: a /v1/machines/ route
	// resolution boots the agent's machine on demand and reads its display
	// upstream fresh per connection — never cached (spike.md risk 3) — and
	// the route stays behind the same BearerGate (the display port has no
	// auth of its own; D3's hard rule). nil on a lane without the machine
	// implementation would keep the routes inert, but the resolver answers
	// ok=false for non-machine agents itself, so the wiring is total. The
	// Takeover seam (add-remote-takeover-viewer design D3, task 2.1) is the
	// takeover stream backend: the /v1/takeover/ lane relays one stream
	// session's frames and input, behind the same BearerGate — the gate
	// covers every WS upgrade (design D3's "one lane, inside the gate").
	files := httpapi.New(httpapi.Deps{
		Chat:      host.Services.Chat,
		Knowledge: host.Services.Knowledge,
		Display:   host.computer,
		// The takeover stream lane (add-remote-takeover-viewer task 2.1,
		// design D3): the adapter dials the browser-mcp child's relay socket
		// — the browser dir the child was spawned with is this layout's —
		// per lane binding, so a lane reaches the stream session that lives
		// in the child. No socket (nothing ever streamed) answers ok=false,
		// keeping the route on the fixed 404.
		Takeover: takeoverStreamBackend{browserDir: host.Layout.Browser},
	})
	defer files.Stop()
	mux := newPublicMux(BearerGate(opts.Token, host.Store.Devices()), host.Store.Devices(), files,
		newClientBridgeHandler(host.Services.ClientBridge, deliverJar, proxy))
	public := &http.Server{
		Addr:              opts.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	listener, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return fmt.Errorf("serve: listen on %s: %w", opts.Addr, err)
	}
	if opts.Token != "" {
		log.Printf("buddies serving %s (bearer token or device session required)", opts.Addr)
	} else {
		log.Printf("buddies serving %s (no token: unauthenticated local access)", opts.Addr)
	}

	// The first-boot pairing-code mint (add-device-pairing task 2.1, spec
	// "First boot mints a code"): the journal is the deploy recipe's delivery
	// channel, so the mint runs right after the listener is up. The store's
	// HasLivePairingCode is the spec's exact unconsumed-code probe, so the
	// mint runs only with no devices enrolled AND no live code outstanding.
	// Cosmetic to startup — a failure is logged, never fatal.
	if _, err := mintFirstBootPairingCode(ctx, host.Store.Devices(), host.Store.Devices().HasLivePairingCode, time.Now(), log.Printf); err != nil {
		log.Printf("serve: first-boot pairing code: %v", err)
	}

	// The Wails server mode blocks in Run until shutdown; run it alongside
	// the public server. It handles SIGINT/SIGTERM itself; on a signal we
	// drain the public server too.
	go func() {
		if err := wailsApp.Run(); err != nil {
			log.Printf("serve: wails host: %v", err)
		}
	}()

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = public.Shutdown(shutdownCtx)
		wailsApp.Quit()
	}()

	if err := public.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
