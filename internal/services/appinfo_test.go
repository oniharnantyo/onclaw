package services

import (
	"context"
	"slices"
	"testing"

	"github.com/oniharnantyo/buddies/internal/capabilities"
	"github.com/stretchr/testify/require"
)

func TestAppInfo_Get_ReturnsNameAndVersion(t *testing.T) {
	// The machine and streaming verdicts are irrelevant here — nothing below
	// reads machine-sandbox or takeover-remote (the injected-false posture
	// keeps the set deterministic).
	svc := NewAppInfo(false, false)

	meta, err := svc.Get(context.Background())
	require.NoError(t, err)
	require.Equal(t, AppName, meta.Name)
	require.Equal(t, AppVersion, meta.Version)
}

// TestAppInfo_Get_ReportsNativeDialogs pins the capability flag
// (add-artifact-save-as task 2.2): the metadata reports the build seam's
// answer — the desktop build can open native dialogs (Save As is offered),
// the server build cannot. The expectation derives from the same
// nativeDialogsAvailable seam the production code answers from, so both
// build shapes stay green (the untagged-desktop-assertion rule).
func TestAppInfo_Get_ReportsNativeDialogs(t *testing.T) {
	svc := NewAppInfo(false, false)

	meta, err := svc.Get(context.Background())
	require.NoError(t, err)
	require.Equal(t, nativeDialogsAvailable(), meta.NativeDialogs,
		"the metadata's flag is the build seam's answer")
}

// TestAppInfo_Capabilities_SortedAndStableAcrossCalls pins the discovery
// contract (add-host-capabilities "Capability discovery method" and
// "Stability across calls"): the list is sorted, and because the set is
// computed once at construction and never re-derived, two consecutive calls
// return the identical list in the same order.
func TestAppInfo_Capabilities_SortedAndStableAcrossCalls(t *testing.T) {
	svc := NewAppInfo(false, false)

	first, err := svc.Capabilities()
	require.NoError(t, err)
	require.True(t, slices.IsSorted(first), "the capability list is sorted")

	second, err := svc.Capabilities()
	require.NoError(t, err)
	require.Equal(t, first, second, "every call returns the identical list in the same order")
}

// TestAppInfo_Capabilities_MachineSandboxFollowsInjection pins the
// machine-sandbox advertisement (add-machine-sandbox task 4.1): the
// constructor's machine verdict flows into the advertised set — present
// when the engine's host checks pass, absent otherwise — on either build
// (design D6 allows desktop machines too). The verdict is injected by the
// composition root from sandbox.ProbeMachineAvailability() at boot; the
// service itself never probes, so both injections are asserted directly
// and no untagged assertion claims this host's real machine availability.
func TestAppInfo_Capabilities_MachineSandboxFollowsInjection(t *testing.T) {
	available := NewAppInfo(true, false)
	caps, err := available.Capabilities()
	require.NoError(t, err)
	require.Truef(t, capabilities.Set(caps).Has(capabilities.MachineSandbox),
		"an available machine engine must advertise machine-sandbox, got %v", caps)

	unavailable := NewAppInfo(false, false)
	caps, err = unavailable.Capabilities()
	require.NoError(t, err)
	require.Falsef(t, capabilities.Set(caps).Has(capabilities.MachineSandbox),
		"an unavailable machine engine must not advertise machine-sandbox, got %v", caps)
}

// TestAppInfo_Capabilities_TakeoverRemoteFollowsInjection pins the
// streamed-takeover advertisement (add-remote-takeover-viewer task 4.2):
// the constructor's streaming-support verdict flows into the advertised set
// — present when the composition root says the host streams (a display-less
// host with the streaming backend), absent otherwise — on either build
// (the Derive rule is display-less + streaming support, never the build
// tag). Like the machine verdict, the verdict is injected by the
// composition root and the service itself never probes, so both injections
// are asserted directly and no untagged assertion claims this host's real
// display state.
func TestAppInfo_Capabilities_TakeoverRemoteFollowsInjection(t *testing.T) {
	streaming := NewAppInfo(false, true)
	caps, err := streaming.Capabilities()
	require.NoError(t, err)
	require.Truef(t, capabilities.Set(caps).Has(capabilities.TakeoverRemote),
		"a streaming-capable host must advertise takeover-remote, got %v", caps)

	nonStreaming := NewAppInfo(false, false)
	caps, err = nonStreaming.Capabilities()
	require.NoError(t, err)
	require.Falsef(t, capabilities.Set(caps).Has(capabilities.TakeoverRemote),
		"a host without streaming support must not advertise takeover-remote, got %v", caps)
}
