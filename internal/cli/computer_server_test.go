//go:build server

package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents/mcp"
	"github.com/oniharnantyo/buddies/internal/capabilities"
	"github.com/oniharnantyo/buddies/internal/config"
	"github.com/oniharnantyo/buddies/internal/services"
)

// The server build's Computer Use composition tests (add-computer-use design
// D9; add-sandbox-seam tasks 3.1 + 4.2): the lane's availability follows the
// sandbox resolution instead of the build tag — a host with no
// display-backed implementation (spec computer-use "Server mode hides the
// lane") registers nothing, a display-capable host registers the supervised
// spec. The hermetic posture below composes the absent shape explicitly; the
// display-capable shape's availability is decided by the same capability
// gate the desktop lane reads, asserted here against explicit Derive shapes
// (never this process's own build shape — see the AGENTS testing rule).

func TestServerAssemble_OmitsComputerUse(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()

	// WithoutSystemBrowserUse keeps the test binary from being spawned as the
	// browser-use child (the server composition itself registers it — the
	// live server smoke exercises that against the real binary).
	// WithoutSystemComputerUse composes the absent lane shape: a headless
	// host — no display, no virtual displays (spec computer-use "Server mode
	// hides the lane") — registers no computer-use spec, so nothing else is
	// supervised. A display-capable server registers the spec instead (the
	// resolution-driven posture of add-sandbox-seam), and this process's own
	// display probes decide which shape it is — which is why the absent
	// shape is composed explicitly here rather than assumed from the
	// environment.
	app, err := Assemble(ctx, &recordingEmitter{}, services.NoBrowser{}, nil,
		WithoutSystemBrowserUse(), WithoutSystemComputerUse())
	require.NoError(t, err)
	defer func() { require.NoError(t, app.Close()) }()

	require.Empty(t, app.mcpMgr.SystemServers())
	_, ok := app.mcpMgr.SystemServerState(mcp.ComputerUseServerID)
	require.False(t, ok)

	status, err := app.Services.Settings.ComputerStatus(ctx)
	require.NoError(t, err)
	require.False(t, status.Available)
	require.Equal(t, services.ComputerStatusUnavailable, status.Status)
}

// TestServerLaneGate_FollowsResolutionAvailability pins the lane gate
// (add-sandbox-seam design D5): the composition enables the lane exactly
// when the capability set carries computer-use — derived from explicit
// host-shape inputs, never from this process's build shape. A headless host
// (no display, no virtual displays) disables the lane: the sandbox seam
// then unregisters every agent, no computer-use processes run, and no agent
// is offered computer-use tools.
func TestServerLaneGate_FollowsResolutionAvailability(t *testing.T) {
	headless := capabilities.Derive(capabilities.BuildServer, "linux", false, false, false, false)
	require.False(t, headless.Has(capabilities.ComputerUse),
		"premise: a headless host without virtual displays advertises no computer use")
	require.False(t, newComputerLane(nil, config.Layout{}, headless.Has(capabilities.ComputerUse)).enabled,
		"the headless server's lane is off — the seam unregisters everyone")

	displayBacked := capabilities.Derive(capabilities.BuildServer, "linux", false, true, false, false)
	require.True(t, displayBacked.Has(capabilities.ComputerUse))
	require.True(t, displayBacked.Has(capabilities.SandboxDisplays))
	require.True(t, newComputerLane(nil, config.Layout{}, displayBacked.Has(capabilities.ComputerUse)).enabled,
		"a display-capable server's lane is on — the display implementation backs the resolution")

	hostDisplay := capabilities.Derive(capabilities.BuildServer, "linux", true, false, false, false)
	require.True(t, hostDisplay.Has(capabilities.ComputerUse))
	require.False(t, hostDisplay.Has(capabilities.SandboxDisplays))
	require.True(t, newComputerLane(nil, config.Layout{}, hostDisplay.Has(capabilities.ComputerUse)).enabled,
		"a server with a real display's lane is on — the host implementation backs the resolution")
}
