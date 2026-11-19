package sandbox

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// The registry tests (add-sandbox-seam tasks 1.1, 1.3, 1.4): resolution is
// stable per agent, the default implementation answers without a pin,
// unknown or unavailable pins fall back to the default, and Release
// forgets so a later resolve can re-select.

// TestRegistryStableResolution pins the stability rule (spec sandbox
// "Resolution is stable"): the same agent resolves to the same instance
// across turns — same implementation, same socket — while another agent
// resolves independently.
func TestRegistryStableResolution(t *testing.T) {
	host, display := newStubSandbox(ImplHost), newStubSandbox(ImplDisplay)
	registry := NewRegistry(host, display, func(string) (string, bool) { return ImplDisplay, true })

	ctx := context.Background()
	first, err := registry.Resolve(ctx, "ada")
	require.NoError(t, err)
	second, err := registry.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, first, second, "the same agent resolves to the same instance across turns")
	require.Equal(t, "/tmp/"+ImplDisplay+"/ada.sock", first.SocketPath)

	other, err := registry.Resolve(ctx, "grace")
	require.NoError(t, err)
	require.NotEqual(t, first.SocketPath, other.SocketPath)

	resolves, _ := display.recorded("ada")
	require.Equal(t, 2, resolves, "both turns hit the same implementation")
	_, releases := display.recorded("ada")
	require.Zero(t, releases)
}

// TestRegistryDefaultSelection: no pin (and a nil pin lookup) answers the
// default implementation.
func TestRegistryDefaultSelection(t *testing.T) {
	host, display := newStubSandbox(ImplHost), newStubSandbox(ImplDisplay)
	registry := NewRegistry(host, display, nil)

	res, err := registry.Resolve(context.Background(), "ada")
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+ImplHost+"/ada.sock", res.SocketPath)
	resolves, _ := host.recorded("ada")
	require.Equal(t, 1, resolves)
}

// TestRegistryUnknownPinFallsBack (design D2): a pin naming an unknown
// implementation falls back to the host default, never an error.
func TestRegistryUnknownPinFallsBack(t *testing.T) {
	host, display := newStubSandbox(ImplHost), newStubSandbox(ImplDisplay)
	registry := NewRegistry(host, display, func(string) (string, bool) { return "machine", true })

	res, err := registry.Resolve(context.Background(), "ada")
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+ImplHost+"/ada.sock", res.SocketPath)
	resolves, _ := host.recorded("ada")
	require.Equal(t, 1, resolves)
}

// TestRegistryPinWithoutDisplayFallsBack (design D2): a display pin on a
// host that cannot back the display implementation (nil display) falls back
// to the default.
func TestRegistryPinWithoutDisplayFallsBack(t *testing.T) {
	host := newStubSandbox(ImplHost)
	registry := NewRegistry(host, nil, func(string) (string, bool) { return ImplDisplay, true })

	res, err := registry.Resolve(context.Background(), "ada")
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+ImplHost+"/ada.sock", res.SocketPath)
}

// TestRegistryHostPin: a host pin answers the default implementation.
func TestRegistryHostPin(t *testing.T) {
	host, display := newStubSandbox(ImplHost), newStubSandbox(ImplDisplay)
	registry := NewRegistry(host, display, func(string) (string, bool) { return ImplHost, true })

	res, err := registry.Resolve(context.Background(), "ada")
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+ImplHost+"/ada.sock", res.SocketPath)
}

// TestRegistryStableAcrossPinChange: once an agent has resolved, its
// implementation choice is remembered — a mid-life pin change does not move
// the agent to a new instance until Release forgets it.
func TestRegistryStableAcrossPinChange(t *testing.T) {
	host, display := newStubSandbox(ImplHost), newStubSandbox(ImplDisplay)
	pinned := ImplHost
	registry := NewRegistry(host, display, func(string) (string, bool) {
		return pinned, true
	})

	ctx := context.Background()
	before, err := registry.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+ImplHost+"/ada.sock", before.SocketPath)

	pinned = ImplDisplay
	after, err := registry.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, before, after, "a resolved agent keeps its instance across a pin change")

	// Release forgets: the next resolve re-selects per the new pin.
	require.NoError(t, registry.Release(ctx, "ada"))
	moved, err := registry.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, "/tmp/"+ImplDisplay+"/ada.sock", moved.SocketPath)
	_, releases := host.recorded("ada")
	require.Equal(t, 1, releases)
}

// TestRegistryReleaseUnknownAgent: releasing an agent that never resolved
// is a no-op.
func TestRegistryReleaseUnknownAgent(t *testing.T) {
	registry := NewRegistry(newStubSandbox(ImplHost), nil, nil)
	require.NoError(t, registry.Release(context.Background(), "nobody"))
}

// TestRegistryResolveErrorWrapped: an implementation's failure carries the
// agent identity.
func TestRegistryResolveErrorWrapped(t *testing.T) {
	host := newStubSandbox(ImplHost)
	host.resolveErr = context.DeadlineExceeded
	registry := NewRegistry(host, nil, nil)

	_, err := registry.Resolve(context.Background(), "ada")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Contains(t, err.Error(), "ada")
}

// TestRegistryCloseClosesImplementations: Close tears every implementation
// down (host shutdown).
func TestRegistryCloseClosesImplementations(t *testing.T) {
	host, display := newStubSandbox(ImplHost), newStubSandbox(ImplDisplay)
	registry := NewRegistry(host, display, nil)
	_, err := registry.Resolve(context.Background(), "ada")
	require.NoError(t, err)

	require.NoError(t, registry.Close(context.Background()))
	require.True(t, host.closed)
	require.True(t, display.closed)
}
