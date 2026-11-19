package sandbox

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// The host implementation tests (add-sandbox-seam task 1.2): every agent
// resolves to the same shared targets — the lane daemon's socket and lease,
// no display injection — byte-identical to today's desktop semantics.

// TestHostResolvesSharedTargets: two agents on a HostSandbox get the same
// socket path and the SAME lease pointer (one arbitration across all
// agents), with an empty display environment.
func TestHostResolvesSharedTargets(t *testing.T) {
	dir := t.TempDir()
	manager := computeruse.NewManager("", dir, "", nil)
	host := NewHost(manager)

	ctx := context.Background()
	first, err := host.Resolve(ctx, "ada")
	require.NoError(t, err)
	second, err := host.Resolve(ctx, "grace")
	require.NoError(t, err)

	require.Empty(t, first.DisplayEnv, "the shared host display injects nothing")
	require.Equal(t, first.SocketPath, second.SocketPath)
	require.Same(t, first.Lease, second.Lease, "every agent shares the instance lease")
	require.Equal(t, manager.Lease(), first.Lease)
}

// TestHostSameInstanceContentionRefusesBusy: two agents resolved to the
// host sandbox contend on the shared lease — the second receives the fixed
// busy refusal verbatim (spec sandbox "Desktop gateway keeps shared
// semantics").
func TestHostSameInstanceContentionRefusesBusy(t *testing.T) {
	manager := computeruse.NewManager("", t.TempDir(), "", nil)
	host := NewHost(manager)

	ctx := context.Background()
	first, err := host.Resolve(ctx, "ada")
	require.NoError(t, err)
	second, err := host.Resolve(ctx, "grace")
	require.NoError(t, err)

	require.NoError(t, first.Lease.Acquire(), "the first agent takes the shared lease")
	err = second.Lease.Acquire()
	require.Error(t, err)
	require.Equal(t, computeruse.BusyRefusal, err.Error(),
		"contention on the shared instance answers the fixed busy refusal")
}

// TestHostReleaseAndCloseAreNoOps: the shared daemon's lifecycle stays with
// the lane wiring — deleting an agent or shutting the registry down never
// stops the desktop daemon (byte-identical semantics).
func TestHostReleaseAndCloseAreNoOps(t *testing.T) {
	dir := t.TempDir()
	manager := computeruse.NewManager("", dir, "", nil)
	host := NewHost(manager)

	ctx := context.Background()
	_, err := host.Resolve(ctx, "ada")
	require.NoError(t, err)

	require.NoError(t, host.Release(ctx, "ada"))
	require.NoError(t, host.Close(ctx))
	require.False(t, manager.Running())
}
