package sandbox

import (
	"context"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// The host implementation (add-sandbox-seam design D2): today's behavior,
// unchanged. One shared display, one driver daemon (the desktop lane's
// existing computeruse.Manager), one dispatch lease across every agent
// resolved here — busy refusal within, shared display, nothing injected.

// HostSandbox resolves every agent to the shared-host instance.
type HostSandbox struct {
	// manager is the desktop lane's daemon manager. Its lifecycle stays
	// with the lane's wiring (the warm-up reconcile and the close hook) —
	// the sandbox resolves targets only, so desktop semantics are
	// byte-identical.
	manager *computeruse.Manager
}

// NewHost builds the host implementation around the lane's daemon manager.
func NewHost(manager *computeruse.Manager) *HostSandbox {
	return &HostSandbox{manager: manager}
}

// Resolve returns the shared targets for any agent: the lane daemon's
// socket and lease, and an empty display environment (the shared host
// display needs no injection).
func (h *HostSandbox) Resolve(_ context.Context, _ string) (Resolution, error) {
	return Resolution{
		DisplayEnv: nil,
		SocketPath: h.manager.SocketPath(),
		Lease:      h.manager.Lease(),
	}, nil
}

// Release is a no-op: the shared instance serves every agent and its
// lifecycle is the lane's, not the registry's (byte-identical semantics —
// deleting one agent never stops the desktop daemon).
func (h *HostSandbox) Release(_ context.Context, _ string) error {
	return nil
}

// Close is a no-op for the same reason: the desktop lane's close hook owns
// the shared daemon's teardown.
func (h *HostSandbox) Close(_ context.Context) error {
	return nil
}
