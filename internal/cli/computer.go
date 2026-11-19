package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/agents/mcp"
	"github.com/oniharnantyo/buddies/internal/computeruse"
	"github.com/oniharnantyo/buddies/internal/config"
	"github.com/oniharnantyo/buddies/internal/sandbox"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/workspaces"
)

// The Computer Use lane's composition-root state (add-computer-use design
// D6/D9, tasks 2.6 + 3.1's wiring half): the composition owns the parent-side
// driver machinery — the pinned driver's acquisition state and the daemon
// child — and supervises the adapter through the MCP manager's computer-use
// spec. The build-tag seam (computer_desktop.go / computer_server.go, the
// clipboard service's seam pattern) decides which implementations compose:
// the desktop build keeps the host implementation as the default, the server
// build joins the per-agent display implementation where the host can create
// virtual displays (add-sandbox-seam task 4.2, design D2). The machine
// implementation joins on BOTH builds wherever the host can run machines
// (add-machine-sandbox tasks 2.4/2.5, design D6) — machines back browsing
// and the display panel, which are not the computer-use lane's business, so
// their composition is NOT gated on the lane switch.
type computerLane struct {
	st     store.Store
	layout config.Layout
	// enabled is the composition's lane switch: WithoutSystemComputerUse
	// (tests) and a host with no display-backed implementation both compose
	// with it off — every COMPUTER-USE composition method (Binding, Ensure,
	// DisplayEnv) then answers a no-op without touching the driver, and the
	// sandbox seam unregisters every agent (no prompt trace — add-sandbox-
	// seam design D5). The machine-backed browser/display targets
	// (BrowserCDP, DisplayTarget) are not the computer-use surface and stay
	// answerable on a disabled lane.
	enabled bool

	// ensureMu single-flights the pinned driver's acquisition: the
	// supervisor's spawn ticks, the settings hooks, and the boot warm-up all
	// funnel through one fetch, and a boundary that finds one in flight
	// answers not-ready instead of waiting (driverGate's TryLock).
	ensureMu sync.Mutex
	// ensuring reports an acquisition in flight — the pane's "downloading"
	// driver state (read without the pin mutex so status reads never block
	// on a fetch).
	ensuring atomic.Bool
	// pinMu guards the last acquisition snapshot and its stat signature.
	pinMu  sync.Mutex
	pin    computeruse.PinStatus
	pinSig string

	// daemonMu guards the parent-side daemon manager; a pin change (re-
	// download, version bump) replaces it outright.
	daemonMu sync.Mutex
	daemon   *computeruse.Manager
	binPath  string

	// warmStop cancels the daemon reconciliation loop (warmUp's); stopAtClose
	// cancels it so the loop never respawns a daemon into a closing app.
	warmMu   sync.Mutex
	warmStop context.CancelFunc
	// closing flags the app's graceful close for a reconcile tick already in
	// flight when warmStop lands (the loop must not respawn past teardown).
	closing atomic.Bool

	// sandboxMu guards the sandbox composition (add-sandbox-seam task 4.2):
	// the registry is composed once at first sandbox use by the build-seamed
	// composeSandboxRegistry — the display side resolves its driver binary
	// per Resolve through the lane's acquisition machinery, so composition
	// never fetches, and the host side reads the lane's daemon manager.
	sandboxMu sync.Mutex
	registry  *sandbox.Registry
	// machineImpl is the lane's retained machine implementation — the same
	// instance the registry serves (add-machine-sandbox task 2.3): the
	// confirmed-deletion path (deleteMachine) reaches its DeleteMachine
	// without a Resolve, so a machine this process never booted still
	// deletes by name. Guarded by sandboxMu; composed on first need (both
	// composition and deletion route through machineImplementation).
	machineImpl sandbox.Sandbox

	// machineAvailable records the boot-time machine verdict
	// (add-machine-sandbox task 2.4, spike.md §1.1): ProbeMachineAvailability
	// at construction — the engine's own pure local checks, never a download
	// or an engine load — plus a non-empty layout root. It mirrors the
	// registry's availability rule so the registration-time reads
	// (pinnedImplementation) can answer WITHOUT composing the registry or
	// resolving an instance: machines are opt-in per agent, and a
	// machine-pinned agent on a machine-less host silently rides the boot
	// default, never a failed boot at every turn assembly.
	machineAvailable bool
	// machineDriverInImage mirrors the composed MachineConfig.DriverInImage
	// (the two-gate's guest-support gate, spec machine-sandbox "Tool without
	// guest support is unregistered"): the pinned image ships no
	// computer-use driver this wave, so the constant is false and every
	// machine resolution leaves computer-use unregistered. A driver-capable
	// image (cfg.Image override) flips both this field and the composed
	// config together.
	machineDriverInImage bool
	// pinEnv is the per-agent implementation pin the registry was composed
	// with (design D2's PinLookup): this wave it is the env override below —
	// no per-agent pin schema exists (change 1's documented posture), so the
	// same lookup feeds the registry's selection AND the lane's registration
	// reads, keeping the two views of an agent's implementation identical.
	pinEnv sandbox.PinLookup
	// newMachineSandbox is the machine constructor seam: NewMachineSandbox
	// in production, a recording stub in the composition tests (the tests
	// must never boot a real engine).
	newMachineSandbox func(sandbox.MachineConfig) sandbox.Sandbox
	// ws is the workspace manager over the layout's per-slug workspace root:
	// it backs the machine tier's WorkspaceMount seam (add-machine-sandbox
	// task 2.2) — the agent-slug join the sandbox cannot do itself.
	ws *workspaces.Manager
}

// workspaceMount resolves the machine tier's per-agent workspace bind mount
// (add-machine-sandbox task 2.2, design D2): agentID → the agent's slug →
// <Workspaces>/<slug>, the same directory the workspace-backed host tools
// serve. The mount is read-write — the workspace is the agent's own working
// directory (the jailed tools mount it writable host-side, gate.go), and the
// spec's mount exists so the guest works on the same files. The honest
// failure mode: an unknown agent (ErrNotFound) or a row not yet backfilled
// (empty slug — store/types' documented posture) mounts nothing — the
// machine boots without a workspace; the spec's mount applies to agents
// whose workspaces exist. An invalid slug (workspaces.Dir's validation)
// answers the same miss, never a half-resolved path.
func (l *computerLane) workspaceMount() sandbox.WorkspaceMount {
	return func(agentID string) (string, bool, bool) {
		agent, err := l.st.Agents().ByID(context.Background(), agentID)
		if err != nil || agent.Slug == "" {
			return "", false, false
		}
		dir, err := l.ws.Dir(agent.Slug)
		if err != nil {
			return "", false, false
		}
		return dir, true, true
	}
}

// newComputerLane builds the lane over the resolved layout and store.
func newComputerLane(st store.Store, layout config.Layout, enabled bool) *computerLane {
	return &computerLane{
		st:     st,
		layout: layout,
		// enabled gates the COMPUTER-USE surface only (the build seam's
		// spawnConfig and the registration paths): the machine-backed
		// sandbox below is a browser-tier capability, not a computer-use
		// one — a headless server with no driver-backed lane still serves
		// machine-backed browsing through BrowserCDP.
		enabled: enabled,
		// The machine verdict (add-machine-sandbox task 2.4): the engine's
		// pure local checks (spike.md §1.1) once at boot, plus the layout
		// root the machine runtime directories live under. Cosmetic to
		// startup: a probe failure composes nothing and machine pins fall
		// back to the boot default.
		machineAvailable: sandbox.ProbeMachineAvailability().Available && layout.Root != "",
		pinEnv:           sandboxPinFromEnv(),
		newMachineSandbox: func(cfg sandbox.MachineConfig) sandbox.Sandbox {
			return sandbox.NewMachineSandbox(cfg)
		},
		// The agent-slug join (add-machine-sandbox task 2.2, design D2):
		// the workspace manager over the layout's per-slug workspace root —
		// the same lookup every workspace-backed surface uses (app.go's
		// workspaces.NewManager), so the machine's bind mount lands on the
		// exact directory the jailed tools read and write.
		ws: workspaces.NewManager(layout.Workspaces),
	}
}

// sandboxPinFromEnv is the implementation-pin affordance for this wave
// (add-machine-sandbox tasks 2.4/2.5): pins are otherwise nil — no per-agent
// pin schema exists (change 1's documented posture) — so BUDDIES_SANDBOX_PIN
// pins EVERY agent to the named implementation (host|display|machine) for
// development and smoke runs. This is a dev/smoke affordance, NOT a settings
// surface: no pane reads it, no store row persists it, and the value rides
// the process environment only. Unset means no pin — every agent resolves to
// the boot default (design D6's opt-in rule needs a pin to opt in).
func sandboxPinFromEnv() sandbox.PinLookup {
	impl := strings.TrimSpace(os.Getenv("BUDDIES_SANDBOX_PIN"))
	if impl == "" {
		return nil
	}
	return func(string) (string, bool) { return impl, true }
}

// storedConfig reads the persisted tool_settings "computer" document — the
// same row the settings pane writes, decoded through computeruse (the single
// decode site). A missing row decodes to the default (disabled): Computer
// Use is opt-in end to end (add-computer-use design D2).
func (l *computerLane) storedConfig(ctx context.Context) (computeruse.Config, error) {
	raw, _, err := l.st.ToolSettings().Get(ctx, computeruse.ComputerSettingsKey)
	if err != nil {
		return computeruse.Config{}, fmt.Errorf("resolve computer-use config: %w", err)
	}
	return computeruse.DecodeStoredConfig(raw)
}

// computerDir is the computer-use data directory (add-computer-use design
// D1): under the layout root beside browser/ — the daemon socket lives
// inside it and the child's fallback screenshots root is screenshots/ under
// it. Per-session screenshot targets ride the call's _meta parent-side (the
// browser-use pattern's per-call session context); this directory is only
// the fallback the child owns.
func (l *computerLane) computerDir() string {
	return filepath.Join(l.layout.Root, "computer")
}

// socketPath is the daemon's private local socket (the driver package's
// convention: inside the computer-use data directory) — the adapter child's
// --socket value.
func (l *computerLane) socketPath() string {
	return filepath.Join(l.computerDir(), computeruse.SocketFileName)
}

// computerDriverFetchTimeout bounds one pinned-driver acquisition: a stalled
// release fetch must never pin a supervision tick or a settings call
// indefinitely (the acquire answers a readable hold, and the next boundary
// re-checks).
const computerDriverFetchTimeout = 5 * time.Minute

// driverPin answers the driver-readiness gate (spec computer-use "Driver
// acquisition and integrity": a digest mismatch refuses to run). A verified
// install is memoized and re-checked by stat (size + mtime) — the supervisor
// ticks twice a second and a full SHA-256 re-verification per tick is not
// tick-cheap; any change (or a vanished binary) falls through to the full
// idempotent ensure, so an enabled lane self-heals onto the pinned release.
// The acquisition is single-flight: a boundary that finds one in flight
// answers not-ready and lets the next tick re-check, never queueing behind
// the fetch.
func (l *computerLane) driverPin(ctx context.Context) (computeruse.PinStatus, bool) {
	l.pinMu.Lock()
	pin, sig := l.pin, l.pinSig
	l.pinMu.Unlock()
	if pin.Ready && sig != "" {
		if info, err := os.Stat(pin.BinaryPath); err == nil && statSignature(info) == sig {
			return pin, true
		}
	}
	if !l.ensureMu.TryLock() {
		return computeruse.PinStatus{Reason: "a pinned-driver fetch is already in flight"}, false
	}
	defer l.ensureMu.Unlock()
	fetchCtx, cancel := context.WithTimeout(ctx, computerDriverFetchTimeout)
	defer cancel()
	l.ensuring.Store(true)
	defer l.ensuring.Store(false)
	pin = computeruse.EnsureDriverDownloaded(fetchCtx, computeruse.DriversRoot())
	l.setPin(pin)
	return pin, pin.Ready
}

// memoPin answers the last acquisition snapshot without starting one: the
// sandbox display-env path (DisplayEnv) reads it so a turn assembly never
// blocks on a download — the warm-up fetch fills it, and the env arrives on
// a later turn once it lands.
func (l *computerLane) memoPin() (computeruse.PinStatus, bool) {
	l.pinMu.Lock()
	pin, sig := l.pin, l.pinSig
	l.pinMu.Unlock()
	if pin.Ready && sig != "" {
		if info, err := os.Stat(pin.BinaryPath); err == nil && statSignature(info) == sig {
			return pin, true
		}
	}
	return pin, false
}

// setPin records an acquisition snapshot; the stat signature memoizes the
// verified binary between boundaries (the digest itself was verified by the
// ensure — the memo re-checks that the very same file is still on disk).
func (l *computerLane) setPin(pin computeruse.PinStatus) {
	sig := ""
	if pin.Ready && pin.BinaryPath != "" {
		if info, err := os.Stat(pin.BinaryPath); err == nil {
			sig = statSignature(info)
		}
	}
	l.pinMu.Lock()
	l.pin, l.pinSig = pin, sig
	l.pinMu.Unlock()
}

// statSignature identifies a file by its size and mtime: the cheap
// change-detection behind the memoized verified pin.
func statSignature(info os.FileInfo) string {
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}

// computerPinReason renders a not-ready pin for a readable hold or error:
// the acquisition's failure class when it carries one, a neutral pending
// text otherwise.
func computerPinReason(pin computeruse.PinStatus) string {
	if pin.Reason != "" {
		return pin.Reason
	}
	return "the pinned driver is not acquired yet"
}

// ensure acquires the pinned driver if needed and starts the daemon (the
// enable hook's kick and the boot warm-up's path; spec computer-use "Driver
// daemon lifecycle": a direct child of the app on a private socket, started
// only when the warm-up gate allows). The daemon start is idempotent.
func (l *computerLane) ensure(ctx context.Context) error {
	pin, ready := l.driverPin(ctx)
	if !ready {
		return fmt.Errorf("computer driver: %s", computerPinReason(pin))
	}
	l.daemonMu.Lock()
	defer l.daemonMu.Unlock()
	return l.daemonManager(pin.BinaryPath).Start(ctx)
}

// restart is the grant-change path (spec computer-use "Grant change
// restarts the daemon": permission answers are cached per process): stop and
// start the daemon at what is by definition an idle boundary, re-resolving
// the driver first so a pin bump rides along.
func (l *computerLane) restart(ctx context.Context) error {
	pin, ready := l.driverPin(ctx)
	if !ready {
		return fmt.Errorf("computer driver: %s", computerPinReason(pin))
	}
	l.daemonMu.Lock()
	defer l.daemonMu.Unlock()
	return l.daemonManager(pin.BinaryPath).Restart(ctx)
}

// stop tears the daemon down (the disable path, spec computer-use
// "Configuration and spawn boundaries": no tools are offered from the next
// turn on). Stopping a never-started lane is a no-op.
func (l *computerLane) stop(_ context.Context) error {
	l.daemonMu.Lock()
	defer l.daemonMu.Unlock()
	if l.daemon == nil {
		return nil
	}
	return l.daemon.Stop()
}

// daemonManager returns the lane's daemon manager, rebuilt for the verified
// binary when the pin changed (a re-download or version bump replaces it
// outright). The caller holds daemonMu.
func (l *computerLane) daemonManager(binPath string) *computeruse.Manager {
	if l.daemon != nil && l.binPath == binPath {
		return l.daemon
	}
	l.daemon = computeruse.NewManager(binPath, l.computerDir(),
		filepath.Join(l.computerDir(), computeruse.SocketFileName), nil)
	l.binPath = binPath
	return l.daemon
}

// currentDaemonManager returns the lane's daemon manager for the last-known
// pin without starting an acquisition: the sandbox composition's host
// implementation reads it, so a turn-time sandbox read never fetches (the
// warm-up fetch fills the memo).
func (l *computerLane) currentDaemonManager() *computeruse.Manager {
	l.pinMu.Lock()
	pin := l.pin
	l.pinMu.Unlock()
	l.daemonMu.Lock()
	defer l.daemonMu.Unlock()
	return l.daemonManager(pin.BinaryPath)
}

// daemonRunning reports whether the lane's daemon child is up — a dead
// generation counts as down (computeruse.Manager.Running reads the process,
// not the memory of one).
func (l *computerLane) daemonRunning() bool {
	l.daemonMu.Lock()
	defer l.daemonMu.Unlock()
	return l.daemon != nil && l.daemon.Running()
}

// computerWarmTick is the daemon reconciliation interval: a boot probe that
// raced the launch and a daemon that died later in the session are both
// healed within one tick. The supervisor heals the ADAPTER on crash; before
// this loop, nothing healed the DAEMON — a stale boot probe left the lane
// adapter-up but daemon-less, and every tool call failed with a transport
// handshake error until the app restarted.
const computerWarmTick = 5 * time.Second

// warmUp runs the lane's daemon reconciliation loop (spec computer-use
// "Driver daemon lifecycle"): while the app lives, every tick brings the
// daemon up when the warm-up gate answers ready but none is running, and
// otherwise waits — the boot race and a mid-session daemon crash both
// self-heal. Cosmetic by construction: an idle lane's tick short-circuits
// on the daemon's liveness before any store read, and a hold is logged
// never fatal (the spawn provider's hold covers the adapter meanwhile).
// The gate itself is the build seam's spawnConfig, so the server build's
// headless shape holds here without ever fetching.
func (l *computerLane) warmUp(_ context.Context) {
	if !l.enabled {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.warmMu.Lock()
	if l.warmStop != nil {
		l.warmStop()
	}
	l.warmStop = cancel
	l.warmMu.Unlock()
	defer cancel()
	ticker := time.NewTicker(computerWarmTick)
	defer ticker.Stop()
	for {
		if !l.closing.Load() {
			l.reconcile(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// reconcile brings the daemon up exactly when the warm-up gate (spawnConfig,
// the single gate definition — contract C3) answers ready and no daemon is
// running. A running daemon short-circuits before any read; a hold falls
// through silently — the next tick re-checks.
func (l *computerLane) reconcile(ctx context.Context) {
	if l.daemonRunning() {
		return
	}
	if _, err := l.spawnConfig(ctx); err != nil {
		return // the hold is the gate's answer; the next tick re-checks
	}
	if err := l.ensure(ctx); err != nil {
		slog.Warn("computer: daemon reconcile skipped", "error", err)
	}
}

// stopAtClose tears the daemon and the sandbox registry down on the app's
// graceful close (spec computer-use "Driver daemon lifecycle": the daemon
// never outlives the app — the crash paths are the daemon's own stdin
// liveness and the parent-liveness watchdog; this is the graceful one). The
// reconciliation loop stops first and is flagged, so a tick in flight cannot
// respawn a daemon into the teardown. The registry close is the server
// entrypoint's child-lifecycle ownership (add-sandbox-seam task 4.2): every
// per-agent display and daemon stops here; the host implementation's close
// is a no-op by contract (the stop above owns the shared daemon).
func (l *computerLane) stopAtClose() {
	l.closing.Store(true)
	l.warmMu.Lock()
	cancel := l.warmStop
	l.warmMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if err := l.stop(context.Background()); err != nil {
		slog.Warn("close: stop computer driver daemon", "error", err)
	}
	l.closeSandbox(context.Background())
}

// The sandbox seam (add-sandbox-seam tasks 3.1 + 2.3): the lane implements
// agents.ComputerUseSandbox so the runtime's computer-use registration
// consults the agent's sandbox resolution instead of the build tag. The
// lane-off posture unregisters everyone — no prompt trace.

// Binding implements agents.ComputerUseSandbox: the build-seamed
// sandboxBinding answers the registration shape the agent's resolution
// backs (the shared supervised child on host resolutions, the per-agent
// child on display resolutions — screen-level surface only, design D6).
func (l *computerLane) Binding(ctx context.Context, agentID string) (agents.ComputerUseBinding, bool) {
	if !l.enabled {
		return agents.ComputerUseBinding{}, false
	}
	return l.sandboxBinding(ctx, agentID)
}

// Ensure implements agents.ComputerUseSandbox: the lazy per-agent display
// and daemon start rides the first computer-use action (spec sandbox
// "Displays SHALL be created lazily on first use") — never at registration.
func (l *computerLane) Ensure(ctx context.Context, agentID string) error {
	if !l.enabled {
		return nil
	}
	return l.sandboxEnsure(ctx, agentID)
}

// DisplayEnv implements agents.ComputerUseSandbox (task 2.3): only agents
// whose resolution carries a display get entries; host-sandbox agents'
// process environments stay byte-identical.
func (l *computerLane) DisplayEnv(ctx context.Context, agentID string) []string {
	if !l.enabled {
		return nil
	}
	return l.sandboxDisplayEnv(ctx, agentID)
}

// sandboxRegistry returns the lane's sandbox registry, composing it on
// first use under the mutex (composeSandboxRegistry — the build seam —
// decides the implementations and the boot default per design D2).
func (l *computerLane) sandboxRegistry(ctx context.Context) *sandbox.Registry {
	l.sandboxMu.Lock()
	defer l.sandboxMu.Unlock()
	if l.registry == nil {
		l.registry = l.composeSandboxRegistry(ctx)
	}
	return l.registry
}

// closeSandbox tears the sandbox registry down (host shutdown) and forgets
// it and the retained machine implementation, so a post-close sandbox call
// composes nothing. A never-composed registry is a no-op.
func (l *computerLane) closeSandbox(ctx context.Context) {
	l.sandboxMu.Lock()
	reg := l.registry
	l.registry = nil
	l.machineImpl = nil
	l.sandboxMu.Unlock()
	if reg == nil {
		return
	}
	if err := reg.Close(ctx); err != nil {
		slog.Warn("close: tear the sandbox registry down", "error", err)
	}
}

// releaseSandbox tears one agent's sandbox instance down (the agents
// service's deletion hook, spec sandbox "Agent deletion tears down its
// display"): the implementation that served the agent stops its per-agent
// driver daemon and display and removes its runtime directory — the host
// implementation's Release is a no-op by contract, so the desktop build's
// hook is harmless (deleting one agent never stops the shared daemon). A
// never-composed registry is a no-op — a disabled lane never composes one,
// and an agent that never resolved an instance has nothing to tear down.
// Best-effort by contract: the caller logs a failure, the delete proceeds.
func (l *computerLane) releaseSandbox(ctx context.Context, agentID string) error {
	l.sandboxMu.Lock()
	reg := l.registry
	l.sandboxMu.Unlock()
	if reg == nil {
		return nil
	}
	return reg.Release(ctx, agentID)
}

// machineDeleter is the machine implementation's confirmed-deletion surface
// (sandbox.MachineSandbox.DeleteMachine, add-machine-sandbox task 2.3, spec
// machine-sandbox "Machine lifecycle bounds"): declared narrowly — the
// GroupCleaner posture — so the deletion reaches the implementation through
// the same constructor seam the composition tests stub, and the production
// implementation always carries it.
type machineDeleter interface {
	DeleteMachine(ctx context.Context, agentID string) error
}

// deleteMachine destroys the agent's machine AND its disk — the confirmed
// deletion step the agents service's DeleteAgentMachine binding reaches
// (spec machine-sandbox "Machine lifecycle bounds": deleting an agent SHALL
// offer machine deletion). The caller has already confirmed with the user:
// unlike releaseSandbox this is NOT best-effort — the frontend surfaces the
// failure and aborts the agent delete. The deletion goes through the lane's
// retained machine implementation, composed on demand here (composition
// never boots a machine), so a machine created by an earlier host process
// deletes by name and a nonexistent one is a no-op — the same call Release
// deliberately refuses to make. A machine-less host answers the unavailable
// error: the dialog's option never arms there.
func (l *computerLane) deleteMachine(ctx context.Context, agentID string) error {
	l.sandboxMu.Lock()
	defer l.sandboxMu.Unlock()
	ms := l.machineImplementation()
	if md, ok := ms.(machineDeleter); ok {
		return md.DeleteMachine(ctx, agentID)
	}
	return fmt.Errorf("machine deletion is not available: this host cannot run machines")
}

// The machine-backed implementation (add-machine-sandbox tasks 2.4/2.5,
// design D2/D5/D6): the lane composes the machine tier into the sandbox
// registry wherever the host can run machines, on BOTH builds (D6: desktop
// MAY, and here it does when available — the registry's default-selection
// rule keeps machines opt-in per agent, so composing never changes an
// unpinned agent's resolution). Machines are NOT gated on the lane's
// computer-use switch: they back BROWSING (the guest CDP endpoint) and the
// display panel, which are not the driver's business — a headless server
// with no computer-use lane still serves machine-backed agents.

// machineImplementation builds the machine-backed sandbox over the lane's
// layout when the host can run machines; nil composes nothing. The built
// implementation is retained on the lane (machineImpl) and reused — the
// registry's machine tier and the confirmed-deletion path (deleteMachine)
// share one instance. The config this wave: the release-pinned image (no
// computer-use driver — machineDriverInImage mirrors it), the display
// enabled (the panel proxy's upstream, task 3.x), the per-agent workspace
// bind mount (task 2.2, the agent-slug join above), and guest networking off
// by default (the EgressPolicy seam nil — design D5's "off by default,
// enabled per agent" waits for the per-agent policy wiring). The caller
// holds sandboxMu.
func (l *computerLane) machineImplementation() sandbox.Sandbox {
	if !l.machineAvailable {
		return nil
	}
	if l.machineImpl == nil {
		l.machineImpl = l.newMachineSandbox(sandbox.MachineConfig{
			Root:           l.layout.Root,
			DisplayEnabled: true,
			DriverInImage:  l.machineDriverInImage,
			WorkspaceMount: l.workspaceMount(),
		})
	}
	return l.machineImpl
}

// machineRegistryOptions is the WithMachine composition shared by both
// builds' composeSandboxRegistry: the machine implementation when the host
// can run machines, nothing (an empty option list) otherwise.
func (l *computerLane) machineRegistryOptions() []sandbox.RegistryOption {
	if ms := l.machineImplementation(); ms != nil {
		return []sandbox.RegistryOption{sandbox.WithMachine(ms)}
	}
	return nil
}

// pinnedImplementation mirrors the registry's selection rule for the
// registration-time reads that must stay turn-cheap (the two-gate answers
// from composition constants, never from a Resolve — a machine resolve
// boots a machine). It returns the implementation the registry will serve
// the agent through, or "" when no pin names an available implementation:
// then the boot default decides, exactly as the registry does.
func (l *computerLane) pinnedImplementation(agentID string) string {
	if l.pinEnv == nil {
		return ""
	}
	name, ok := l.pinEnv(agentID)
	if !ok {
		return ""
	}
	switch name {
	case sandbox.ImplMachine:
		if l.machineAvailable {
			return sandbox.ImplMachine
		}
	case sandbox.ImplHost:
		return sandbox.ImplHost
	case sandbox.ImplDisplay:
		// The display implementation's availability is the build seam's
		// (desktop has none): the caller decides whether the pin is servable.
		return sandbox.ImplDisplay
	}
	// Unknown names and unavailable implementations fall through to the
	// default — the registry's own rule.
	return ""
}

// machinePinned reports whether the registry serves the agent through the
// machine implementation (the two-gate and the browser resolution's shared
// precondition).
func (l *computerLane) machinePinned(agentID string) bool {
	return l.pinnedImplementation(agentID) == sandbox.ImplMachine
}

// machineBinding answers the machine resolution's computer-use registration
// (add-machine-sandbox task 2.5, the two-gate rule). A machine resolution
// WITH a driver image registers the screen-level surface over the per-agent
// adapter child on the machine's bridged driver socket (design D6); a
// driver-less machine (the pinned image this wave) unregisters computer-use
// with no prompt trace — spec machine-sandbox "Tool without guest support
// is unregistered". Both answers come from composition constants, so
// registration never boots a machine; the machine's lazy start rides Ensure.
func (l *computerLane) machineBinding(agentID string) (agents.ComputerUseBinding, bool) {
	if !l.machineDriverInImage {
		return agents.ComputerUseBinding{}, false
	}
	if !validSandboxAgentID(agentID) {
		return agents.ComputerUseBinding{}, false
	}
	exe, err := os.Executable()
	if err != nil {
		slog.Warn("computer: resolve own binary failed; unregistering",
			"agent", agentID, "error", err)
		return agents.ComputerUseBinding{}, false
	}
	return agents.ComputerUseBinding{
		Ref: mcp.Ref{
			ServerID: mcp.ComputerUseServerID,
			Name:     mcp.ComputerUseServerID,
			Conn: mcp.Connection{
				Transport: mcp.TransportStdio,
				Command:   exe,
				Args: []string{
					mcp.ComputerUseSubcommand,
					"--socket", l.agentSocketPath(agentID),
					"--computer-dir", l.agentComputerDir(agentID),
					"--ready=true",
				},
			},
		},
		ScreenOnly: true,
	}, true
}

// machineEnsure brings the agent's machine up (the registry Resolve boots it
// lazily on first use, restarts an idle-stopped one, and re-reads the
// endpoint URLs — spec machine "Idle machine stops"): the call runs inside
// the tool call, never at registration.
func (l *computerLane) machineEnsure(ctx context.Context, agentID string) error {
	_, err := l.sandboxRegistry(ctx).Resolve(ctx, agentID)
	return err
}

// BrowserCDP implements agents.BrowserSandbox (add-machine-sandbox task 2.4):
// the agent's machine-backed guest CDP endpoint — ws://127.0.0.1:<published
// relay port>, reachable only from the host process (spec machine-sandbox).
// ok=false for every non-machine resolution, so their browser calls stay on
// the local paths byte-identical. The Resolve may boot the machine on first
// use: the method is invoked per browser tool call (the meta stamping),
// never at turn assembly.
func (l *computerLane) BrowserCDP(ctx context.Context, agentID string) (string, bool) {
	res, err := l.sandboxRegistry(ctx).Resolve(ctx, agentID)
	if err != nil {
		slog.Warn("browser: sandbox resolve for cdp failed",
			"agent", agentID, "error", err)
		return "", false
	}
	if !res.Machine || res.CDPURL == "" {
		return "", false
	}
	return res.CDPURL, true
}

// DisplayTarget resolves the agent's machine display upstream for the
// authenticated panel proxy (add-machine-sandbox task 3.x, design D3):
// resolve the machine on demand (the panel request boots an idle-stopped
// machine) and report the host-loopback VNC address. ok=false for non-
// machine agents and for machines whose display was not booted by this
// process — the route then answers its fixed miss, never a raw port.
func (l *computerLane) DisplayTarget(ctx context.Context, agentID string) (upstream string, ok bool, err error) {
	res, err := l.sandboxRegistry(ctx).Resolve(ctx, agentID)
	if err != nil {
		return "", false, err
	}
	if !res.Machine || res.DisplayUpstream == "" {
		return "", false, nil
	}
	return res.DisplayUpstream, true, nil
}

// agentSandboxDir is the agent's sandbox runtime directory — the sandbox
// package's documented convention (<Layout.Root>/sandbox/<agentID>/, see
// its doc.go): it holds the agent's driver socket and serves as the
// per-agent daemon's computer-use data directory. The registration path
// needs the socket without starting the instance (the lazy start rides
// Ensure), so the convention is applied here against the same documented
// layout the display and machine implementations own — the machine
// resolution's SocketPath (machine.go) lands on exactly this path.
func (l *computerLane) agentSandboxDir(agentID string) string {
	return filepath.Join(l.layout.Root, "sandbox", agentID)
}

// agentSocketPath is the agent's per-agent driver socket — the per-agent
// adapter child's --socket value.
func (l *computerLane) agentSocketPath(agentID string) string {
	return filepath.Join(l.agentSandboxDir(agentID), computeruse.SocketFileName)
}

// agentComputerDir is the per-agent adapter child's --computer-dir: the
// agent's runtime directory, the same fallback screenshots root its daemon
// runs with.
func (l *computerLane) agentComputerDir(agentID string) string {
	return l.agentSandboxDir(agentID)
}

// validSandboxAgentID refuses ids that would escape the runtime-dir layout
// (the sandbox implementations' own validation, mirrored at registration so
// an invalid id unregisters instead of registering tools on a socket no
// instance will ever create).
func validSandboxAgentID(agentID string) bool {
	return agentID != "" && agentID != "." && agentID != ".." &&
		!containsPathSeparator(agentID)
}

func containsPathSeparator(s string) bool {
	for _, r := range s {
		if r == '/' || r == '\\' {
			return true
		}
	}
	return false
}
