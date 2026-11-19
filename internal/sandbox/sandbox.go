package sandbox

import (
	"context"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// Implementation names for the per-agent pin (design D2): the values an
// agent setting stores to pin an implementation; unknown names fall back to
// the host's default.
const (
	// ImplHost is the shared-host implementation: the shared display, the
	// lane's single driver daemon, one lease across all agents.
	ImplHost = "host"
	// ImplDisplay is the display-backed implementation: a per-agent Xvfb
	// display plus a per-agent driver daemon.
	ImplDisplay = "display"
	// ImplMachine is the machine-backed implementation (add-machine-sandbox
	// design D2): a per-agent microVM on the gateway host with its own
	// filesystem, network namespace, browser, and display. Opt-in per
	// agent — the DEFAULT stays host/display (design D6), because machines
	// are the premium tier (~1 GB idle per machine, spike.md §1.4).
	ImplMachine = "machine"
)

// Resolution is one agent's screen-bound execution targets (design D1): the
// sandbox instance a Resolve answers with. A comparable struct of scalars
// plus the lease handle by contract.
type Resolution struct {
	// DisplayEnv is the environment entries injected into the agent's
	// screen-bound processes — the per-agent DISPLAY=... on a display
	// instance. Empty on the shared host display, where nothing is
	// injected (byte-identical to today).
	DisplayEnv []string
	// SocketPath is the instance's driver daemon socket (the adapter's
	// --socket value). Empty on a machine resolution whose image ships no
	// computer-use driver — the two-gate registration then leaves
	// computer-use unregistered (spec machine-sandbox "Tool without guest
	// support is unregistered").
	SocketPath string
	// Lease is the instance's dispatch lease: contention within the
	// instance answers computeruse's fixed busy refusal; leases on
	// different instances never contend (spec sandbox "Sandbox
	// resolution"). Nil on a machine resolution without a driver-capable
	// image (same two-gate rule).
	Lease *computeruse.Lease
	// CDPURL is the machine's guest Chromium CDP WebSocket endpoint on
	// host loopback (ws://127.0.0.1:<published relay port>), reachable
	// only from the host process (spec machine "reachable only from the
	// host process"). Empty on host/display sandboxes, where the browser
	// engine finds its own local Chromium.
	CDPURL string
	// DisplayUpstream is the host 127.0.0.1:<port> address of the
	// machine's VNC/RFB stream (raw RFB 3.8, spike.md §1.2) for the
	// authenticated panel proxy (task 3.x). Empty on host/display
	// sandboxes and on machine resolutions whose display was not booted
	// by this process.
	DisplayUpstream string
	// Machine is true only for machine resolutions: consumers branch on
	// the execution site (browser-use attaches over CDPURL; the display
	// panel proxies DisplayUpstream) without type-switching the sandbox.
	Machine bool
}

// Sandbox is the seam (design D1): resolve an agent to the sandbox instance
// that owns its screen-bound execution targets. Resolution is stable for
// the agent's process lifetime — the same agent id resolves to the same
// instance across turns. Release tears one agent's instance down (the
// agent-deletion hook); Close tears every instance down (host shutdown).
type Sandbox interface {
	// Resolve returns the agent's instance, creating it on first call.
	Resolve(ctx context.Context, agentID string) (Resolution, error)
	// Release stops and removes the agent's instance. Releasing an agent
	// that has no instance is a no-op.
	Release(ctx context.Context, agentID string) error
	// Close stops and removes every instance.
	Close(ctx context.Context) error
}

// PinLookup is the per-agent implementation-pin seam (design D2): it
// reports the implementation name an agent pinned (ok true) or that no pin
// is stored (ok false). Wiring backs it with the persisted agent setting; a
// pin naming an unknown or unavailable implementation falls back to the
// host's default. A nil PinLookup means no agent pins anything.
type PinLookup func(agentID string) (impl string, ok bool)
