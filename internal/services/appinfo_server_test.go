//go:build server

package services

import (
	"testing"

	"github.com/oniharnantyo/buddies/internal/capabilities"
	"github.com/oniharnantyo/buddies/internal/sandbox"
	"github.com/stretchr/testify/require"
)

// TestAppInfo_Capabilities_ServerHostReportsServerSet pins the server
// scenario (add-host-capabilities): the server build advertises the
// server-only surfaces. add-sandbox-seam moved computer-use availability
// to sandbox resolution, so a server build advertises computer-use
// whenever any sandbox implementation can back it — the same display
// probes the production code uses (mirrors TestHostMatchesDerive).
// add-machine-sandbox (task 4.1) extends the same posture to the machine
// verdict: the constructor's injection is the engine's own probe — the
// same one the composition root passes — so the expectation derives from
// it instead of claiming this host's real availability.
// add-remote-takeover-viewer (task 4.2) extends the posture to the
// streaming verdict: the constructor's injection is the composition root's
// display decision, so the takeover-remote expectation derives from the
// same probe production answers from.
func TestAppInfo_Capabilities_ServerHostReportsServerSet(t *testing.T) {
	machineAvailable := sandbox.ProbeMachineAvailability().Available
	takeoverRemote := !capabilities.HasDisplay()
	svc := NewAppInfo(machineAvailable, takeoverRemote)

	caps, err := svc.Capabilities()
	require.NoError(t, err)

	set := capabilities.Set(caps)
	require.True(t, set.Has(capabilities.FilesV1))
	require.True(t, set.Has(capabilities.DevicePairing))
	require.True(t, set.Has(capabilities.Notifications))

	hasDisplay := capabilities.HasDisplay()
	canVirtualDisplay := capabilities.CanVirtualDisplay()

	// computer-use is present iff any sandbox implementation can back it.
	if hasDisplay || canVirtualDisplay {
		require.Truef(t, set.Has(capabilities.ComputerUse),
			"expected computer-use with hasDisplay=%v canVirtualDisplay=%v, got %v",
			hasDisplay, canVirtualDisplay, set.Strings())
	} else {
		require.Falsef(t, set.Has(capabilities.ComputerUse),
			"expected no computer-use without any display support, got %v", set.Strings())
	}

	// sandbox-displays is present iff a virtual display is possible.
	if canVirtualDisplay {
		require.Truef(t, set.Has(capabilities.SandboxDisplays),
			"expected sandbox-displays with canVirtualDisplay=%v, got %v",
			canVirtualDisplay, set.Strings())
	} else {
		require.Falsef(t, set.Has(capabilities.SandboxDisplays),
			"expected no sandbox-displays without a virtual display, got %v", set.Strings())
	}

	// machine-sandbox is present iff the engine's host checks passed —
	// advertised on the server build too (add-machine-sandbox design D6's
	// both-builds rule), derived from the same probe production injects.
	if machineAvailable {
		require.Truef(t, set.Has(capabilities.MachineSandbox),
			"expected machine-sandbox with an available engine, got %v", set.Strings())
	} else {
		require.Falsef(t, set.Has(capabilities.MachineSandbox),
			"expected no machine-sandbox without the engine's checks passing, got %v", set.Strings())
	}

	// takeover-remote is present iff the host has no usable display — the
	// production streaming derivation (add-remote-takeover-viewer task 4.2,
	// design D5's display-less rule), derived from the same probe
	// production answers from; headed takeover stays display-desktop-only
	// and never appears on the server build either way.
	if takeoverRemote {
		require.Truef(t, set.Has(capabilities.TakeoverRemote),
			"expected takeover-remote on a display-less host, got %v", set.Strings())
	} else {
		require.Falsef(t, set.Has(capabilities.TakeoverRemote),
			"expected no takeover-remote on a display host, got %v", set.Strings())
	}
	require.Falsef(t, set.Has(capabilities.Takeover),
		"headed takeover stays desktop-display-only, got %v", set.Strings())

	// The desktop-bound dialog capability never appears on the server build.
	require.False(t, set.Has(capabilities.SaveDialog))
}
