//go:build server

package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/capabilities"
	"github.com/oniharnantyo/buddies/internal/sandbox"
)

// The server build's machine branches (add-machine-sandbox tasks 2.4/2.5):
// the server sandboxBinding answers the machine two-gate BEFORE the boot
// default, the display and host pins answer their own shapes, and the
// machine-pinned ensure boots on demand while the display env stays nil
// without a boot (the guest display is not a host DISPLAY).

// TestServerSandboxBindingMachinePinnedTwoGate pins the server-side
// two-gate: the driver-less pinned image unregisters every machine-pinned
// agent with no prompt trace, and a driver-capable image registers the
// screen-level surface — the same shapes the desktop answers, resolved by
// the pin ahead of the boot default.
func TestServerSandboxBindingMachinePinnedTwoGate(t *testing.T) {
	ctx := context.Background()
	laneStub := &stubMachineSandbox{}
	lane := machineLaneForTest(t, true, laneStub, pinAll(sandbox.ImplMachine))

	binding, ok := lane.Binding(ctx, "agent-1")
	require.False(t, ok, "the pinned image ships no computer-use driver: unregistered, no prompt trace")
	require.False(t, binding.ScreenOnly)

	lane.machineDriverInImage = true
	binding, ok = lane.Binding(ctx, "agent-1")
	require.True(t, ok)
	require.True(t, binding.ScreenOnly)
	require.False(t, binding.Shared)
	require.Empty(t, laneStub.got, "registration never boots a machine")
}

// TestServerSandboxBindingPinsAnswerTheirShapes pins the pin honor roll:
// a host-pinned agent registers the full shared surface, an unknown-impl
// pin (and a display pin on a host without virtual displays) falls back to
// the boot default — the registry's own selection rule, mirrored.
func TestServerSandboxBindingPinsAnswerTheirShapes(t *testing.T) {
	ctx := context.Background()

	// Host pin: the supervised shared child, byte-identical to the
	// pre-machine server default on a display-backed host.
	hostLane := machineLaneForTest(t, true, &stubMachineSandbox{}, pinAll(sandbox.ImplHost))
	binding, ok := hostLane.Binding(ctx, "agent-1")
	if capabilities.HasDisplay() {
		require.True(t, ok)
		require.True(t, binding.Shared)
		require.False(t, binding.ScreenOnly)
	}

	// A pin naming an unknown implementation: the boot default decides, as
	// the registry's selection rule answers.
	bogusLane := machineLaneForTest(t, true, &stubMachineSandbox{}, pinAll("nonsense"))
	binding2, ok2 := bogusLane.Binding(ctx, "agent-1")
	binding3, ok3 := hostLane.Binding(ctx, "agent-1")
	require.Equal(t, ok3, ok2, "an unknown pin answers like no pin")
	require.Equal(t, binding3, binding2)

	// The display pin on a host that cannot create virtual displays: the
	// registry falls back, so the binding answers the boot default too.
	displayLane := machineLaneForTest(t, true, &stubMachineSandbox{}, pinAll(sandbox.ImplDisplay))
	if !sandbox.CanVirtualDisplay() {
		binding4, ok4 := displayLane.Binding(ctx, "agent-1")
		require.Equal(t, ok3, ok4, "an unservable display pin answers like the boot default")
		require.Equal(t, binding3, binding4)
	}
}

// TestServerSandboxEnsureAndDisplayEnvMachinePinned pins the server-side
// lazy start and the env contract (task 2.5): ensure boots the machine on
// demand, and the display env answers nil WITHOUT a boot — resolving the
// machine just to read a nil env would spend a boot for nothing.
func TestServerSandboxEnsureAndDisplayEnvMachinePinned(t *testing.T) {
	ctx := context.Background()
	laneStub := &stubMachineSandbox{}
	lane := machineLaneForTest(t, true, laneStub, pinAll(sandbox.ImplMachine))

	require.NoError(t, lane.Ensure(ctx, "agent-1"))
	require.Equal(t, []string{"agent-1"}, laneStub.got, "the machine booted on the ensure boundary")

	// The env path never boots: nil for the machine-pinned agent, and the
	// stub records nothing new.
	before := len(laneStub.got)
	require.Nil(t, lane.DisplayEnv(ctx, "agent-1"))
	require.Len(t, laneStub.got, before, "the display env path must not boot a machine")
}
