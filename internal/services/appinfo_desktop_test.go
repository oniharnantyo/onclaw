//go:build !server

package services

import (
	"testing"

	"github.com/oniharnantyo/buddies/internal/capabilities"
	"github.com/stretchr/testify/require"
)

// TestAppInfo_Capabilities_DesktopHostReportsFullSet pins the desktop
// scenario (add-host-capabilities "Desktop host reports full set"): on this
// desktop build the host advertises the native services and, with a usable
// display present, the display-bound toolsets.
func TestAppInfo_Capabilities_DesktopHostReportsFullSet(t *testing.T) {
	// The injected-false machine verdict keeps the set deterministic: this
	// test pins the desktop shape, not this host's machine availability
	// (the injection-driven machine coverage lives in appinfo_test.go).
	// The streaming verdict is the production derivation (add-remote-
	// takeover-viewer task 4.2): the composition root passes its display
	// decision, so the expectation derives from the same probe production
	// answers from — never an untagged-style desktop claim about this host.
	takeoverRemote := !capabilities.HasDisplay()
	svc := NewAppInfo(false, takeoverRemote)

	caps, err := svc.Capabilities()
	require.NoError(t, err)

	set := capabilities.Set(caps)
	require.True(t, set.Has(capabilities.SaveDialog))
	require.True(t, set.Has(capabilities.Notifications))
	require.True(t, set.Has(capabilities.NotificationsSend))
	require.True(t, set.Has(capabilities.Clipboard))
	require.True(t, set.Has(capabilities.Theme))
	require.True(t, set.Has(capabilities.ComputerUse))
	require.True(t, set.Has(capabilities.Takeover))
	// takeover-remote follows the production streaming derivation
	// (add-remote-takeover-viewer task 4.2): advertised exactly when the
	// composition root's display decision says the host streams.
	if takeoverRemote {
		require.Truef(t, set.Has(capabilities.TakeoverRemote),
			"expected takeover-remote with the display-less derivation, got %v", set.Strings())
	} else {
		require.Falsef(t, set.Has(capabilities.TakeoverRemote),
			"expected no takeover-remote on a display host, got %v", set.Strings())
	}
	// files-v1 fronts only the server build's public chunked file routes
	// (add-remote-file-transfer); the desktop build never emits it.
	require.False(t, set.Has(capabilities.FilesV1))
	// machine-sandbox follows the injected verdict, not the build tag:
	// with the engine unavailable it is absent even on the desktop
	// (add-machine-sandbox task 4.1).
	require.False(t, set.Has(capabilities.MachineSandbox))
}
