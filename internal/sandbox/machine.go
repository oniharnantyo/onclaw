package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// The machine implementation (add-machine-sandbox design D2/D5, spike.md):
// a per-agent smolvm microVM on the gateway host — the agent's own
// filesystem, network namespace, browser, and display. Created on first
// use, reused by name after (Connect finds it across host restarts; the
// Detached machine record and its disk persist), keyed like every instance
// by the agent id under <Layout.Root>/sandbox/<agentID>/. Machines are
// opt-in per agent (the registry's ImplMachine pin; the DEFAULT stays
// host/display — design D6), because the machine is the premium tier:
// ~1 GB idle host RSS per browser machine (spike.md §1.4), bounded by the
// idle stop, the running-machine bound, and the per-machine memory cap
// (machine_lifecycle.go).
//
// Resolutions carry the machine's screen-bound targets as host-loopback
// URLs: the guest Chromium's CDP endpoint through the guest-side relay
// (CDPURL — the relay exists because smolvm published ports only reach
// guest-network-bound services while headless-shell hard-binds DevTools to
// 127.0.0.1, spike.md §1.3), the machine display's VNC upstream for the
// panel proxy (DisplayUpstream), and the bridged driver socket when the
// image ships a computer-use driver (SocketPath/Lease; machine_bridge.go).
// Tools' semantics are unchanged: only the execution site differs (D2).

// The release-pinned machine image (task 2.1): a versioned tag, never
// :latest — the spike saw :latest move Chrome 158 mid-spike. This is the
// exact image the spike validated (digest
// sha256:8c574e39f0db5c1d9efe7c472c6e0fcfc1d91ac0be70eb1dead0f2d52cf104cc,
// amd64+arm64). Upgrades swap this constant per release and recreate the
// machines (stop → delete → create; overlay disk state persists only if
// the image family supports the swap — spike.md, deployment prerequisites,
// still an open 2.3 risk).
const pinnedMachineImage = "chromedp/headless-shell:158.0.8127.37"

// Guest-side layout and ports (single place; machine_relay and the pinned
// image agree on the CDP port):
const (
	// guestCDPPort is where chromedp/headless-shell binds DevTools — to
	// 127.0.0.1 in the guest, unreachable through published ports (spike.md
	// §1.3), hence the relay.
	guestCDPPort = 9222
	// guestRelayPort is where the guest relay listens (0.0.0.0, so the
	// published port reaches it) and forwards to guestCDPPort.
	guestRelayPort = 9223
	// guestDriverPort is where a driver-capable image would run its
	// computer-use driver. The pinned image ships no driver
	// (DriverInImage false): the port stays unpublished and computer-use
	// stays unregistered — the two-gate rule's "tool without guest support
	// is unregistered" scenario.
	guestDriverPort = 9332
	// guestBinDir is the guest mount point of the instance's guest
	// directory (the read-only virtio-fs mount carrying the relay binary).
	guestBinDir = "/opt/buddies"
	// guestWorkspaceDir is the guest mount point of the agent's workspace.
	guestWorkspaceDir = "/workspace"
	// machineDisplayGeometry is the machine display's bounded screen (the
	// display sandbox's 1280x800 geometry, design D3 of add-sandbox-seam;
	// the engine's SMOLVM_DISPLAY env takes WxH, no depth).
	machineDisplayGeometry = "1280x800"
)

// Engine-level lifecycle bounds and defaults (design D5, task 2.3):
const (
	// defaultMemoryMB is the per-machine guest memory cap. The host RSS
	// tracks guest committed memory ~1:1 and idles at ~1 GB for a 2 GiB
	// guest (spike.md §1.4) — the cap bounds the guest; the running bound
	// and idle stop bound how many such guests exist.
	defaultMemoryMB = 2048
	// defaultMaxRunning is the running-machine bound: creations beyond it
	// answer the fixed capacity refusal (spec "Resource exhaustion refuses
	// creation").
	defaultMaxRunning = 3
	// defaultIdleStop is the idle bound after which the reaper stops a
	// machine (the OpenBot 15-minute precedent, design D5). A stopped
	// machine restarts on demand — warm start 0.23 s, blocking until
	// guest-ready (spike.md §1.4).
	defaultIdleStop = 15 * time.Minute
	// machineStateRunning is the engine's lifecycle state string for a
	// booted machine.
	machineStateRunning = "running"
	// machineReapInterval is how often the reaper scans for idle machines.
	machineReapInterval = time.Minute
)

// The engine's display configuration is read from the BOOTING PROCESS's
// environment, not per-machine settings and not guest env (spike.md §1.2).
// The sandbox sets these around every boot call, under its boot lock, and
// restores them afterwards.
const (
	smolvmDisplayEnv = "SMOLVM_DISPLAY"
	smolvmVNCEnv     = "SMOLVM_VNC"
)

// EgressPolicy is the per-agent guest-networking seam (design D5, the
// PinLookup pattern): it reports whether the agent's machine may reach the
// network. A nil policy keeps every machine offline — the default.
type EgressPolicy func(agentID string) (allowed bool)

// WorkspaceMount is the per-agent workspace bind-mount seam (task 2.2): it
// resolves the host directory mounted at the guest's /workspace and its
// policy — read-only unless the wiring grants rw (spec "read-only-or-rw per
// policy"), ok false mounting nothing. It is a seam because the join is the
// wiring's: the seam's agent id is agent.ID while workspace directories are
// keyed by the agent slug (internal/store Agent.Slug, workspaces.Dir), so
// the sandbox cannot resolve the right directory itself. A nil seam mounts
// no workspace.
type WorkspaceMount func(agentID string) (dir string, rw bool, ok bool)

// MachineConfig configures the machine implementation: host-level settings
// shared by every machine it creates (per-agent policy flows through the
// seams, not the config).
type MachineConfig struct {
	// Root is the layout root: instance runtime directories live under
	// <Root>/sandbox/<agentID>/ (the package's convention).
	Root string
	// DisplayEnabled turns on the machine display (SMOLVM_DISPLAY and
	// --gpu at create, spike.md §1.2) so the panel (task 3.x) can stream
	// it; DisplayUpstream is then live in resolutions. Display machines
	// are GPU-backed, which is exactly why this lifecycle never pauses
	// (spike.md §1.4: checkpoint × Vulkan fails).
	DisplayEnabled bool
	// DriverInImage marks the image as shipping a guest computer-use
	// driver on guestDriverPort. False for the pinned image (the default):
	// resolutions then leave SocketPath empty and the two-gate
	// registration leaves computer-use unregistered.
	DriverInImage bool
	// Image overrides pinnedMachineImage (driver-capable images, tests).
	// Empty means the pin.
	Image string
	// MemoryMB is the per-machine guest memory cap; 0 means
	// defaultMemoryMB.
	MemoryMB int
	// MaxRunning is the running-machine bound; 0 means defaultMaxRunning.
	MaxRunning int
	// IdleStop is the idle bound before the reaper stops a machine;
	// 0 means defaultIdleStop.
	IdleStop time.Duration
	// EgressPolicy is the guest-networking seam; nil keeps every machine
	// offline.
	EgressPolicy EgressPolicy
	// WorkspaceMount is the workspace bind-mount seam; nil mounts no
	// workspace.
	WorkspaceMount WorkspaceMount
}

// MachineSandbox is the machine-backed Sandbox: per-agent microVMs keyed by
// agent id, created on first use, stopped when idle, restarted on demand,
// and persistent across host restarts (the Detached machine record and its
// disk; a later process Connects by name).
type MachineSandbox struct {
	cfg    MachineConfig
	engine machineEngine
	// now is the clock seam (the reaper's idle comparisons); time.Now in
	// production.
	now func() time.Time
	// freeMem is the host-memory probe seam (the creation bound);
	// hostFreeMemMB in production.
	freeMem func() (mb int, ok bool)
	// buildRelay is the guest-relay cross-compile seam; buildRelayBinary
	// in production.
	buildRelay func(dst string) error
	// startBridge is the driver-bridge seam; startDriverBridge in
	// production. The seam keeps the resolution tests off real unix
	// sockets (whose binds fail under test-temp-dir path lengths on
	// macOS); the bridge itself is unit-tested in machine_bridge_test.go.
	startBridge func(sockPath, tcpAddr string) (*driverBridge, error)

	// mu guards the instance map and the bounds counters.
	mu        sync.Mutex
	instances map[string]*machineInstance
	// bootMu serializes boot calls (engine Create/Start): the display env
	// is process-wide (spike.md §1.2), so two machines must not boot
	// concurrently or they would read each other's ports.
	bootMu sync.Mutex
	// reaperStarted gates the lazy idle reaper (nothing to reap until the
	// first machine exists); done is closed by Close to stop it.
	reaperStarted bool
	done          chan struct{}
	closeOnce     sync.Once
}

// NewMachineSandbox builds the machine implementation over the config.
// Availability is the caller's decision (ProbeMachineAvailability); the
// implementation itself always runs, its engine injectable for tests.
func NewMachineSandbox(cfg MachineConfig) *MachineSandbox {
	return &MachineSandbox{
		cfg:         cfg,
		engine:      realEngine{},
		now:         time.Now,
		freeMem:     hostFreeMemMB,
		buildRelay:  buildRelayBinary,
		startBridge: startDriverBridge,
		instances:   map[string]*machineInstance{},
		done:        make(chan struct{}),
	}
}

// Resolve returns the agent's machine, creating it on first use and
// starting it when idle-stopped (restart on demand, spec "Idle machine
// stops"). Resolution is stable per agent; endpoint URLs are re-read live
// on every call (branch remaps published ports — spike.md risk 3).
func (s *MachineSandbox) Resolve(ctx context.Context, agentID string) (Resolution, error) {
	if err := validateAgentID(agentID); err != nil {
		return Resolution{}, err
	}
	inst := s.instance(agentID)
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if err := s.ensureRunning(ctx, inst); err != nil {
		return Resolution{}, fmt.Errorf("sandbox: resolve agent %q: %w", agentID, err)
	}
	inst.lastActivity = s.now()
	res, err := s.resolution(ctx, inst)
	if err != nil {
		return Resolution{}, fmt.Errorf("sandbox: resolve agent %q: %w", agentID, err)
	}
	return res, nil
}

// Release stops the agent's machine and tears its host-side state down —
// and deliberately does NOT delete it: the machine record and its disk
// persist (logins survive), so agent deletion OFFERS machine deletion as a
// separate confirmed step (spec machine-sandbox; DeleteMachine is that
// step's API). Releasing an agent with no instance is a no-op.
func (s *MachineSandbox) Release(ctx context.Context, agentID string) error {
	inst := s.takeInstance(agentID)
	if inst == nil {
		return nil
	}
	return s.stopInstance(ctx, inst)
}

// Close stops every machine (host shutdown; disks persist, logins survive
// a gateway restart — the spec's restart scenario resolves through
// Connect-on-demand) and tears every instance down.
func (s *MachineSandbox) Close(ctx context.Context) error {
	s.closeOnce.Do(func() { close(s.done) })

	s.mu.Lock()
	insts := make([]*machineInstance, 0, len(s.instances))
	for id, inst := range s.instances {
		insts = append(insts, inst)
		delete(s.instances, id)
	}
	s.mu.Unlock()

	var errs []error
	for _, inst := range insts {
		if err := s.stopInstance(ctx, inst); err != nil {
			errs = append(errs, fmt.Errorf("sandbox: agent %q: %w", inst.agentID, err))
		}
	}
	return errors.Join(errs...)
}

// DeleteMachine destroys the agent's machine AND its disk (the SDK's
// Delete): the explicit confirmed-deletion path for agent deletion (spec
// "Deleting an agent SHALL offer machine deletion"). A machine whose disk
// was never created in this process but exists from an earlier host
// process is still deleted — the record is Detached, so Connect finds it.
// Deleting a machine that does not exist is a no-op.
func (s *MachineSandbox) DeleteMachine(ctx context.Context, agentID string) error {
	if err := validateAgentID(agentID); err != nil {
		return err
	}
	inst := s.takeInstance(agentID)
	if inst == nil {
		if err := s.deleteByName(ctx, machineName(agentID)); err != nil {
			return fmt.Errorf("sandbox: delete machine %q: %w", agentID, err)
		}
		return nil
	}

	inst.mu.Lock()
	defer inst.mu.Unlock()
	h := inst.handle
	if h == nil {
		// A row without a live handle (a failed earlier resolve) can still
		// name an existing machine record: connect before deciding it is
		// gone, so the confirmed deletion never leaves a disk behind.
		connected, err := s.engine.Connect(ctx, inst.name)
		switch {
		case err == nil:
			h = connected
		case !errors.Is(err, errMachineNotFound):
			return fmt.Errorf("sandbox: delete machine %q: %w", agentID, err)
		}
	}
	if inst.bridge != nil {
		inst.bridge.Close()
		inst.bridge = nil
	}
	var errs []error
	if h != nil {
		// Delete implies stop: the machine record and its disk are
		// destroyed regardless of whether it was running.
		if err := h.Delete(ctx); err != nil {
			errs = append(errs, fmt.Errorf("delete machine: %w", err))
		}
	}
	inst.handle = nil
	inst.running = false
	if err := os.RemoveAll(inst.dir); err != nil {
		errs = append(errs, fmt.Errorf("remove runtime dir: %w", err))
	}
	return errors.Join(errs...)
}

// deleteByName deletes a machine the sandbox has no instance row for (an
// agent deleted in an earlier host process): connect, delete, and treat
// not-found as done.
func (s *MachineSandbox) deleteByName(ctx context.Context, name string) error {
	h, err := s.engine.Connect(ctx, name)
	if errors.Is(err, errMachineNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := h.Delete(ctx); err != nil {
		return err
	}
	return nil
}

// instance returns the agent's instance row, creating it (with the lease,
// when the image is driver-capable) on first call, and starts the idle
// reaper lazily — nothing to reap before the first machine exists.
func (s *MachineSandbox) instance(agentID string) *machineInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inst, ok := s.instances[agentID]; ok {
		return inst
	}
	dir := filepath.Join(s.root(), sandboxDirName, agentID)
	inst := &machineInstance{
		agentID:  agentID,
		name:     machineName(agentID),
		dir:      dir,
		guestDir: filepath.Join(dir, "guest"),
	}
	if s.cfg.DriverInImage {
		inst.lease = computeruse.NewLease()
	}
	s.instances[agentID] = inst
	if !s.reaperStarted {
		s.reaperStarted = true
		go s.reapLoop()
	}
	return inst
}

// takeInstance pops the agent's instance for teardown. The caller holds no
// other lock.
func (s *MachineSandbox) takeInstance(agentID string) *machineInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.instances[agentID]
	if ok {
		delete(s.instances, agentID)
	}
	return inst
}

// root is the config's layout root.
func (s *MachineSandbox) root() string { return s.cfg.Root }

// image is the machine image reference: the configured override or the
// release pin (task 2.1).
func (s *MachineSandbox) image() string {
	if s.cfg.Image != "" {
		return s.cfg.Image
	}
	return pinnedMachineImage
}

// memoryMB is the per-machine guest memory cap with its default.
func (s *MachineSandbox) memoryMB() int {
	if s.cfg.MemoryMB > 0 {
		return s.cfg.MemoryMB
	}
	return defaultMemoryMB
}

// maxRunning is the running-machine bound with its default.
func (s *MachineSandbox) maxRunning() int {
	if s.cfg.MaxRunning > 0 {
		return s.cfg.MaxRunning
	}
	return defaultMaxRunning
}

// idleStop is the idle bound with its default.
func (s *MachineSandbox) idleStop() time.Duration {
	if s.cfg.IdleStop > 0 {
		return s.cfg.IdleStop
	}
	return defaultIdleStop
}

// egressAllowed answers the agent's guest-networking policy; nil means off.
func (s *MachineSandbox) egressAllowed(agentID string) bool {
	if s.cfg.EgressPolicy == nil {
		return false
	}
	return s.cfg.EgressPolicy(agentID)
}

// machineName is the persistent machine name for an agent id: keyed by the
// traversal-guarded agent id, stable across host restarts (Connect finds
// it by name).
func machineName(agentID string) string {
	return "agent-" + agentID
}

// resolution assembles the agent's Resolution from the machine's live
// state. The caller holds inst.mu.
func (s *MachineSandbox) resolution(ctx context.Context, inst *machineInstance) (Resolution, error) {
	res := Resolution{Machine: true}
	if s.cfg.DisplayEnabled {
		res.DisplayUpstream = inst.displayUpstream
	}
	cdp, err := s.cdpURL(ctx, inst)
	if err != nil {
		return Resolution{}, err
	}
	res.CDPURL = cdp
	if s.cfg.DriverInImage {
		res.SocketPath = filepath.Join(inst.dir, computeruse.SocketFileName)
		res.Lease = inst.lease
	}
	return res, nil
}

// cdpURL reads the machine's live port mappings for the relay's published
// port and returns the guest Chromium's CDP WebSocket URL on host loopback.
// Never cached: branches remap published ports to free host ports (spike.md
// risk 3), so every resolution re-reads. A missing mapping (a fresh boot's
// publication raced, a branch's remap) is re-published here.
func (s *MachineSandbox) cdpURL(ctx context.Context, inst *machineInstance) (string, error) {
	port, ok, err := publishedHostPort(ctx, inst.handle, guestRelayPort)
	if err != nil {
		return "", fmt.Errorf("read published ports: %w", err)
	}
	if !ok {
		p, err := inst.handle.Publish(ctx, guestRelayPort)
		if err != nil {
			return "", fmt.Errorf("publish relay port: %w", err)
		}
		port = p.Host
	}
	return fmt.Sprintf("ws://127.0.0.1:%d", port), nil
}

// publishedHostPort finds the live host port forwarding to guest, reporting
// ok false when the mapping does not exist. The caller holds inst.mu.
func publishedHostPort(ctx context.Context, h machineHandle, guest int) (host int, ok bool, err error) {
	ports, err := h.Ports(ctx)
	if err != nil {
		return 0, false, err
	}
	for _, p := range ports {
		if p.Guest == guest {
			return p.Host, true, nil
		}
	}
	return 0, false, nil
}

// freeHostPort asks the kernel for a free loopback port (the display port
// allocation; the engine binds it during boot). The usual allocation race
// (release then reuse) is the same one every free-port helper accepts.
func freeHostPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// machineInstance is one agent's machine: its persistent name, its runtime
// directory (the guest-side mount root and the bridged driver socket), and
// its live state.
type machineInstance struct {
	agentID  string
	name     string
	dir      string
	guestDir string

	// mu serializes this instance's boot, resolution, and teardown (the
	// displayInstance pattern): two concurrent Resolves boot exactly one
	// machine.
	mu sync.Mutex

	// handle is the engine handle once connected or created; running is
	// the last known lifecycle state (the reaper and the warm path both
	// consult it).
	handle  machineHandle
	running bool
	// displayUpstream is the host loopback address the engine binds the
	// machine's VNC/RFB port on, recorded at the boot WE performed (we set
	// the port ourselves — spike.md §1.2). A machine found already running
	// by a new host process reports an empty upstream until its next boot.
	displayUpstream string
	// bridge is the driver socket forwarder when the image is
	// driver-capable and the machine is running.
	bridge *driverBridge
	// lease arbitrates computer-use dispatch within this machine (nil
	// unless DriverInImage).
	lease *computeruse.Lease
	// lastActivity is the last Resolve's clock reading; the reaper's idle
	// comparison runs against it.
	lastActivity time.Time
}
