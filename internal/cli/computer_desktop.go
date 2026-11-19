//go:build !server

package cli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/agents/mcp"
	"github.com/oniharnantyo/buddies/internal/sandbox"
	"github.com/oniharnantyo/buddies/internal/services"
)

// The desktop Computer Use composition (add-computer-use design D6/D9,
// tasks 2.6 + 3.1's wiring half; add-sandbox-seam task 4.2): the lane is
// wired whole — the supervised computer-use spec with its warm-up-gated
// config provider, the settings service's hooks, and the boot warm-up —
// and the sandbox composition keeps the HOST implementation as the default
// (design D2: the shared display, the lane's single daemon, one lease
// across every agent — byte-identical semantics incl. busy refusal). The
// machine implementation joins where the host can run machines
// (add-machine-sandbox design D6: desktop MAY, and here it does when
// available — the registry's default-selection rule keeps the default
// host, so composing changes nothing for an unpinned agent). The server
// build compiles the computer_server.go stubs instead.

// managerOption returns the computer-use system server's supervision option
// (design D6: WithSystemComputerUse mirrors WithSystemBrowserUse — the app
// spawns and supervises its own `computer-mcp` subcommand). The lane off
// (WithoutSystemComputerUse) composes a no-op: the manager behaves exactly
// as before.
func (l *computerLane) managerOption() mcp.ManagerOption {
	if !l.enabled {
		return func(*mcp.MCPManager) {}
	}
	return mcp.WithSystemComputerUse(l.spawnConfig)
}

// spawnConfig is the config provider the supervisor calls fresh at every
// spawn boundary and supervision tick (the coordination contract's C3). It
// is the permission warm-up gate (add-computer-use design D6, spec
// computer-use "Permission warm-up gate"): while the stored lane is
// disabled, any OS permission is ungranted, or the pinned driver is not
// downloaded and verified, it wraps mcp.ErrSystemServerHold — the supervisor
// holds without spawning (status "held", zero tools, no failure-count
// movement) and re-checks on the next tick. A ready answer carries the
// daemon socket and the computer data directory.
func (l *computerLane) spawnConfig(ctx context.Context) (mcp.ComputerServerConfig, error) {
	cfg, err := l.storedConfig(ctx)
	if err != nil {
		return mcp.ComputerServerConfig{}, err
	}
	if !cfg.Enabled {
		return mcp.ComputerServerConfig{}, fmt.Errorf("%w: computer use is disabled", mcp.ErrSystemServerHold)
	}
	// The probe never raises a prompt (design D6: the app owns prompting;
	// the driver never prompts) — an ungranted permission holds the lane
	// with zero tools until the grant lands.
	for _, p := range services.ComputerPermissionProbe() {
		if !p.Granted {
			return mcp.ComputerServerConfig{}, fmt.Errorf("%w: %s permission is not granted", mcp.ErrSystemServerHold, p.Name)
		}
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

// driverState adapts the lane's acquisition snapshot into the pane's driver
// state (design D6: download state + verification outcome — the pin's
// reason names only the failure class, never a digest).
func (l *computerLane) driverState() services.ComputerDriverState {
	if l.ensuring.Load() {
		return services.ComputerDriverState{State: services.ComputerDriverDownloading}
	}
	l.pinMu.Lock()
	pin := l.pin
	l.pinMu.Unlock()
	switch {
	case pin.Ready:
		return services.ComputerDriverState{State: services.ComputerDriverReady}
	case pin.Reason != "":
		return services.ComputerDriverState{State: services.ComputerDriverFailed, Detail: pin.Reason}
	default:
		return services.ComputerDriverState{State: services.ComputerDriverPending}
	}
}

// settingsHooks binds the settings service's Computer Use hooks onto the
// lane's machinery (design D6's WithComputerHooks seam): the pane's status
// aggregation and the enable/disable/grant-change kicks all resolve here.
// SupervisionState reads the supervised computer-use adapter's live state
// keyed by its registry id (design D2).
func (l *computerLane) settingsHooks(mgr *mcp.MCPManager) services.SettingsOption {
	if !l.enabled {
		return func(*services.SettingsService) {}
	}
	return services.WithComputerHooks(services.ComputerHooks{
		PinStatus: l.driverState,
		ProbePermissions: func() ([]services.ComputerPermission, error) {
			return services.ComputerPermissionProbe(), nil
		},
		PromptPermissions: services.ComputerPermissionPrompt,
		EnsureDriver:      l.ensure,
		RestartDriver:     l.restart,
		StopDriver:        l.stop,
		SupervisionState: func() mcp.ServerState {
			state, _ := mgr.SystemServerState(mcp.ComputerUseServerID)
			return state
		},
		DaemonRunning: l.daemonRunning,
	})
}

// composeSandboxRegistry composes the desktop sandbox registry
// (add-sandbox-seam task 4.2, design D2; add-machine-sandbox tasks
// 2.4/2.5): the host implementation is the default — it resolves every
// unpinned agent to the lane's shared daemon instance (the shared socket,
// the shared lease, nothing injected). No display implementation exists on
// desktop hosts (CanVirtualDisplay is false by platform). The machine
// implementation joins where the host can run machines (add-machine-sandbox
// design D6: desktop MAY, and here it does when available — the registry's
// default-selection rule keeps the DEFAULT host, so machines are opt-in per
// agent and composing changes nothing by default). No per-agent pin schema
// is wired (change 1's documented posture): the lane's env-affordance
// PinLookup is the only pin source, so the boot default decides for every
// unpinned agent. The host wrapper is composed once at first sandbox use:
// the socket path and data directory it resolves are layout constants, so
// the wrapper stays valid for the process's lifetime even as the lane
// rebuilds its daemon manager around a changed pin (the resolution's lease
// handle has no parent-side consumer — the adapter child's own lease is the
// live arbitration).
func (l *computerLane) composeSandboxRegistry(_ context.Context) *sandbox.Registry {
	return sandbox.NewRegistry(sandbox.NewHost(l.currentDaemonManager()), nil, l.pinEnv,
		l.machineRegistryOptions()...)
}

// sandboxBinding answers the desktop registration shape (add-sandbox-seam
// design D5/D6; add-machine-sandbox task 2.5): a machine-pinned agent
// answers the machine resolution's two-gate shape (the machineBinding
// helper — the pinned image ships no driver, so computer-use unregisters
// with no prompt trace), every other agent resolves to the host
// implementation, so the registered surface is today's full surface over
// the supervised shared child — byte-identical to the pre-seam desktop. The
// Resolve consult keeps the registration on the resolution (a resolution
// failure unregisters with no prompt trace); the resolution's other fields
// are the supervised spawn's business, not the registration's. The machine
// branch reads composition constants instead of a Resolve, so registering a
// machine-pinned agent never boots its machine.
func (l *computerLane) sandboxBinding(ctx context.Context, agentID string) (agents.ComputerUseBinding, bool) {
	if l.machinePinned(agentID) {
		return l.machineBinding(agentID)
	}
	if _, err := l.sandboxRegistry(ctx).Resolve(ctx, agentID); err != nil {
		slog.Warn("computer: sandbox resolve failed; unregistering",
			"agent", agentID, "error", err)
		return agents.ComputerUseBinding{}, false
	}
	return agents.ComputerUseBinding{Shared: true}, true
}

// sandboxEnsure is a no-op on the host resolution: the shared daemon's
// lifecycle is the warm-up loop's, and shared bindings carry no ensure wrap.
// A machine-pinned agent brings its machine up here instead — the lazy boot
// rides the first computer-use action like the display sandboxes' does
// (add-machine-sandbox task 2.5).
func (l *computerLane) sandboxEnsure(ctx context.Context, agentID string) error {
	if l.machinePinned(agentID) {
		return l.machineEnsure(ctx, agentID)
	}
	return nil
}

// sandboxDisplayEnv answers nil on the desktop: the host resolution injects
// nothing — the shared display needs no DISPLAY entry (task 2.3's
// byte-identical env contract).
func (l *computerLane) sandboxDisplayEnv(_ context.Context, _ string) []string { return nil }
