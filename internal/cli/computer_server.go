//go:build server

package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/agents/mcp"
	"github.com/oniharnantyo/buddies/internal/capabilities"
	"github.com/oniharnantyo/buddies/internal/sandbox"
	"github.com/oniharnantyo/buddies/internal/services"
)

// The server build's Computer Use composition (add-sandbox-seam tasks 3.1 +
// 4.2, design D2/D5/D6): the lane is wired to the sandbox registry — the
// host implementation as the default where a display backs it, the per-agent
// display implementation on hosts that can create virtual displays — so
// computer-use availability follows the sandbox RESOLUTION instead of the
// build tag. The server entrypoint owns the children: the warm-up loop
// keeps the pinned driver acquired and reconciles the shared daemon where a
// display backs the default, and the close hook (stopAtClose, untagged)
// stops the daemon and tears the registry — every per-agent display and
// daemon — down.
//
// The stored Computer Use toggle stays a desktop-lane concept: the settings
// service's server seam refuses the pane's writes (design D9 — the pane
// presents the capability rather than toggles that cannot work), so this
// build's lane availability is decided by the sandbox resolution alone and
// the per-agent allowlist rule stays the agent gate.

// managerOption registers the computer-use system server's supervision spec
// when the lane is enabled — the same seam the desktop composes. The spec's
// provider (spawnConfig) holds wherever the shared-daemon lane cannot run,
// so a registered spec never spawns a child it cannot back.
func (l *computerLane) managerOption() mcp.ManagerOption {
	if !l.enabled {
		return func(*mcp.MCPManager) {}
	}
	return mcp.WithSystemComputerUse(l.spawnConfig)
}

// spawnConfig is the shared child's warm-up gate (the coordination
// contract's C3): the shared-daemon lane runs only where a display backs the
// host default — a headless server's agents resolve to display sandboxes
// served by per-agent children, and the shared child stays held (no spawn,
// zero tools, no failure-count movement) — and the pinned driver must be
// acquired. No OS permission ceremony exists on this build's platforms, so
// the gate is display + pin.
func (l *computerLane) spawnConfig(ctx context.Context) (mcp.ComputerServerConfig, error) {
	if !capabilities.HasDisplay() {
		return mcp.ComputerServerConfig{}, fmt.Errorf("%w: no host display: agents resolve to per-agent display sandboxes",
			mcp.ErrSystemServerHold)
	}
	pin, ready := l.driverPin(ctx)
	if !ready {
		return mcp.ComputerServerConfig{}, fmt.Errorf("%w: driver: %s", mcp.ErrSystemServerHold, computerPinReason(pin))
	}
	return mcp.ComputerServerConfig{
		SocketPath:  l.socketPath(),
		ComputerDir: l.computerDir(),
		Ready:       true,
	}, nil
}

// settingsHooks wires nothing: the settings service's server seam refuses
// before the hooks are consulted (design D9), so the composition never
// wires them — the pane presents the capability as unavailable.
func (l *computerLane) settingsHooks(_ *mcp.MCPManager) services.SettingsOption {
	return func(*services.SettingsService) {}
}

// composeSandboxRegistry composes the server sandbox registry
// (add-sandbox-seam task 4.2, design D2; add-machine-sandbox tasks
// 2.4/2.5): the boot default is the host implementation where a display
// backs it, the display implementation otherwise — on a headless server
// there is no host display, so the display implementation is the only one
// that can back computer use. The display implementation joins wherever the
// host can create virtual displays, and the machine implementation joins
// wherever the host can run machines (add-machine-sandbox design D6 keeps
// the DEFAULT host/display — machines are opt-in per agent through the
// registry's pin rule). No per-agent pin schema is wired (change 1's
// documented posture): the lane's env-affordance PinLookup is the only pin
// source, so the boot default decides for every unpinned agent.
func (l *computerLane) composeSandboxRegistry(_ context.Context) *sandbox.Registry {
	var def, display sandbox.Sandbox
	if capabilities.HasDisplay() {
		def = sandbox.NewHost(l.currentDaemonManager())
	}
	if sandbox.CanVirtualDisplay() {
		display = &laneDisplay{lane: l}
		if def == nil {
			// The headless default (design D2's boot choice): the display
			// implementation is the only one that can back a resolution.
			def = display
		}
	}
	if def == nil {
		// Neither implementation exists (no display, no Xvfb): the lane gate
		// disabled the lane before this — a host registry keeps the
		// composition total without making anything available.
		def = sandbox.NewHost(l.currentDaemonManager())
	}
	return sandbox.NewRegistry(def, display, l.pinEnv, l.machineRegistryOptions()...)
}

// sandboxBinding answers the server registration shape (add-sandbox-seam
// design D5/D6; add-machine-sandbox task 2.5): a machine-pinned agent
// answers the machine resolution's two-gate shape (the machineBinding
// helper — driver-less images unregister, driver images register
// ScreenOnly), a display-pinned agent the per-agent display surface, a
// host-pinned agent today's full surface — and the unpinned boot default
// decides as it always has. Registration never starts displays, daemons, or
// machines — the lazy start rides Ensure (spec sandbox "Displays SHALL be
// created lazily on first use").
func (l *computerLane) sandboxBinding(_ context.Context, agentID string) (agents.ComputerUseBinding, bool) {
	switch l.pinnedImplementation(agentID) {
	case sandbox.ImplMachine:
		return l.machineBinding(agentID)
	case sandbox.ImplDisplay:
		if sandbox.CanVirtualDisplay() {
			return l.displayBinding(agentID)
		}
		// The pin names an unavailable implementation: the registry falls
		// back to the boot default, and the reads below answer for it.
	case sandbox.ImplHost:
		return agents.ComputerUseBinding{Shared: true}, true
	}
	if capabilities.HasDisplay() {
		return agents.ComputerUseBinding{Shared: true}, true
	}
	if !sandbox.CanVirtualDisplay() {
		// Unreachable through composition (the lane gate requires a
		// display-backed capability), but the honest answer for a host with
		// no implementation is: unregister everyone.
		return agents.ComputerUseBinding{}, false
	}
	return l.displayBinding(agentID)
}

// displayBinding registers the screen-level surface over the agent's
// per-agent adapter child on the agent's own socket (add-sandbox-seam task
// 3.1) — the display and machine-with-driver resolutions' shared shape.
func (l *computerLane) displayBinding(agentID string) (agents.ComputerUseBinding, bool) {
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

// sandboxEnsure brings the agent's sandbox instance up (add-sandbox-seam:
// the display implementation's lazy per-agent display and daemon start, the
// spec's "first computer-use action" boundary — the call runs inside the
// tool call, so a bounded driver acquisition here follows the same posture
// as the adapter child's own first-call fetch; add-machine-sandbox task
// 2.5: the machine's lazy boot rides the same boundary). Host-backed
// resolutions need no ensure: the shared daemon's lifecycle is the
// warm-up's.
func (l *computerLane) sandboxEnsure(ctx context.Context, agentID string) error {
	if l.machinePinned(agentID) {
		return l.machineEnsure(ctx, agentID)
	}
	if capabilities.HasDisplay() || !sandbox.CanVirtualDisplay() {
		return nil
	}
	_, err := l.sandboxRegistry(ctx).Resolve(ctx, agentID)
	return err
}

// sandboxDisplayEnv answers the agent's display environment (task 2.3):
// only display-backed resolutions carry one, and only once the pinned
// driver is acquired — the env path never starts an acquisition, so a turn
// that races the warm-up's fetch answers nil and picks the env up on the
// next turn. The resolve is idempotent: the display and daemon start on the
// agent's first active turn after the acquisition lands and are reused
// after. Machine resolutions answer nil without a resolve (add-machine-
// sandbox task 2.5): the guest display is not a host DISPLAY, so the
// machine agents' shell environments stay byte-identical — and a resolve
// here would boot a machine only to read a nil env.
func (l *computerLane) sandboxDisplayEnv(ctx context.Context, agentID string) []string {
	if l.machinePinned(agentID) {
		return nil
	}
	if capabilities.HasDisplay() || !sandbox.CanVirtualDisplay() {
		return nil
	}
	if _, ready := l.memoPin(); !ready {
		return nil
	}
	res, err := l.sandboxRegistry(ctx).Resolve(ctx, agentID)
	if err != nil {
		slog.Warn("computer: sandbox resolve for display env failed",
			"agent", agentID, "error", err)
		return nil
	}
	return res.DisplayEnv
}

// laneDisplay adapts the display implementation onto the lane
// (add-sandbox-seam task 4.2): the sandbox package's DisplaySandbox owns
// the per-agent Xvfb + per-agent daemon instances; the lane adds the pinned
// driver binary the daemons run — the acquisition lands through the lane's
// machinery (single-flight, stat-memoized), and the first Resolve after a
// pin change rebuilds the sandbox, tearing the previous instances down
// first so no daemon survives on a stale binary path.
type laneDisplay struct {
	lane    *computerLane
	mu      sync.Mutex
	impl    *sandbox.DisplaySandbox
	binPath string
}

// Resolve returns the agent's display resolution, acquiring the driver and
// starting the agent's display and daemon as needed (the sandbox's lazy
// start; Manager.Start is idempotent and replaces a dead generation).
func (d *laneDisplay) Resolve(ctx context.Context, agentID string) (sandbox.Resolution, error) {
	impl, err := d.displayImpl(ctx)
	if err != nil {
		return sandbox.Resolution{}, err
	}
	return impl.Resolve(ctx, agentID)
}

// Release stops the agent's instance (the agent-deletion path — the
// agents service's deletion hook reaches it through the lane's
// releaseSandbox and the registry: spec sandbox "Agent deletion tears down
// its display").
func (d *laneDisplay) Release(ctx context.Context, agentID string) error {
	d.mu.Lock()
	impl := d.impl
	d.mu.Unlock()
	if impl == nil {
		return nil
	}
	return impl.Release(ctx, agentID)
}

// Close tears every instance down (host shutdown, via the registry close).
func (d *laneDisplay) Close(ctx context.Context) error {
	d.mu.Lock()
	impl := d.impl
	d.impl, d.binPath = nil, ""
	d.mu.Unlock()
	if impl == nil {
		return nil
	}
	return impl.Close(ctx)
}

// displayImpl returns the display sandbox for the currently verified pin,
// rebuilding after a teardown when the binary changed.
func (d *laneDisplay) displayImpl(ctx context.Context) (*sandbox.DisplaySandbox, error) {
	pin, ready := d.lane.driverPin(ctx)
	if !ready {
		return nil, fmt.Errorf("computer driver: %s", computerPinReason(pin))
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.impl == nil {
		d.impl = sandbox.NewDisplaySandbox(d.lane.layout.Root, pin.BinaryPath)
		d.binPath = pin.BinaryPath
		return d.impl, nil
	}
	if d.binPath == pin.BinaryPath {
		return d.impl, nil
	}
	// A pin change is a deliberate, rare event (re-download or version
	// bump): the old instances' children die with the teardown, and the
	// agents re-resolve onto fresh displays on their next use.
	if err := d.impl.Close(ctx); err != nil {
		slog.Warn("computer: display sandbox teardown on pin change", "error", err)
	}
	d.impl = sandbox.NewDisplaySandbox(d.lane.layout.Root, pin.BinaryPath)
	d.binPath = pin.BinaryPath
	return d.impl, nil
}
