package capabilities

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// Tests for add-host-capabilities group 1: the capability derivation
// (Derive) and its host-shape rules (design D2/D3), covering the spec
// scenarios "Desktop host reports full set", "Server host reports reduced
// set", "Stability across calls", and "Unknown capabilities are ignored".
// The add-sandbox-seam tests (task 4.1, design D5) extend Derive with the
// virtual-display input below, covering the spec scenario
// "Display-capable server advertises both strings". The
// add-remote-takeover-viewer tests (task 4.2) extend Derive with the
// takeover-remote input: advertised wherever the caller says the host
// streams, on either build (design D5's resolution rule reads the pair).

// TestDeriveHostShapes walks the host shapes: the full desktop set, the
// desktop set without a display, the reduced headless-server set, the
// virtual-display shapes from add-sandbox-seam, the machine-engine
// shapes from add-machine-sandbox (advertised on either build, display
// availability notwithstanding), and the streamed-takeover shapes from
// add-remote-takeover-viewer (takeover-remote on either build, headed
// takeover untouched by it).
func TestDeriveHostShapes(t *testing.T) {
	tests := []struct {
		name              string
		build             string
		goos              string
		hasDisplay        bool
		canVirtualDisplay bool
		machineAvailable  bool
		takeoverRemote    bool
		wantHas           []string
		wantMiss          []string
	}{
		{
			name:              "desktop with a display reports the full set",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        true,
			canVirtualDisplay: false,
			machineAvailable:  false,
			takeoverRemote:    false,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend, ComputerUse, Takeover,
			},
			wantMiss: []string{DevicePairing, FilesV1, SandboxDisplays, MachineSandbox, TakeoverRemote},
		},
		{
			name:              "desktop without a display drops the display-bound strings",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        false,
			canVirtualDisplay: false,
			machineAvailable:  false,
			takeoverRemote:    false,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend,
			},
			wantMiss: []string{
				ComputerUse, Takeover, DevicePairing, FilesV1,
				SandboxDisplays, MachineSandbox, TakeoverRemote,
			},
		},
		{
			name:              "headless server reports the reduced set plus pairing",
			build:             BuildServer,
			goos:              "linux",
			hasDisplay:        false,
			canVirtualDisplay: false,
			machineAvailable:  false,
			takeoverRemote:    false,
			wantHas:           []string{FilesV1, Notifications, DevicePairing},
			wantMiss: []string{
				SaveDialog, Clipboard, Theme, ComputerUse, Takeover,
				NotificationsSend, SandboxDisplays, MachineSandbox,
				TakeoverRemote,
			},
		},
		{
			name:              "display-capable server advertises computer-use and sandbox-displays",
			build:             BuildServer,
			goos:              "linux",
			hasDisplay:        false,
			canVirtualDisplay: true,
			machineAvailable:  false,
			takeoverRemote:    false,
			wantHas: []string{
				FilesV1, Notifications, DevicePairing, ComputerUse,
				SandboxDisplays,
			},
			wantMiss: []string{
				SaveDialog, Clipboard, Theme, NotificationsSend, Takeover,
				MachineSandbox, TakeoverRemote,
			},
		},
		{
			name:              "desktop with virtual displays adds sandbox-displays beside the full set",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        true,
			canVirtualDisplay: true,
			machineAvailable:  false,
			takeoverRemote:    false,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend, ComputerUse, Takeover, SandboxDisplays,
			},
			wantMiss: []string{DevicePairing, FilesV1, MachineSandbox, TakeoverRemote},
		},
		{
			name:              "desktop with only a virtual display never advertises takeover",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        false,
			canVirtualDisplay: true,
			machineAvailable:  false,
			takeoverRemote:    false,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend, ComputerUse, SandboxDisplays,
			},
			wantMiss: []string{Takeover, DevicePairing, FilesV1, MachineSandbox, TakeoverRemote},
		},
		{
			name:              "machine-capable desktop advertises machine-sandbox",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        true,
			canVirtualDisplay: false,
			machineAvailable:  true,
			takeoverRemote:    false,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend, ComputerUse, Takeover, MachineSandbox,
			},
			wantMiss: []string{DevicePairing, FilesV1, SandboxDisplays, TakeoverRemote},
		},
		{
			name:              "machine-capable headless server advertises machine-sandbox without any display string",
			build:             BuildServer,
			goos:              "linux",
			hasDisplay:        false,
			canVirtualDisplay: false,
			machineAvailable:  true,
			takeoverRemote:    false,
			wantHas: []string{
				FilesV1, Notifications, DevicePairing, MachineSandbox,
			},
			wantMiss: []string{
				SaveDialog, Clipboard, Theme, ComputerUse, Takeover,
				NotificationsSend, SandboxDisplays, TakeoverRemote,
			},
		},
		{
			name:              "machine-capable display-less desktop still never advertises takeover",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        false,
			canVirtualDisplay: false,
			machineAvailable:  true,
			takeoverRemote:    false,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend, MachineSandbox,
			},
			wantMiss: []string{
				ComputerUse, Takeover, DevicePairing, FilesV1,
				SandboxDisplays, TakeoverRemote,
			},
		},
		{
			name:              "display-less streaming server advertises takeover-remote without headed takeover",
			build:             BuildServer,
			goos:              "linux",
			hasDisplay:        false,
			canVirtualDisplay: false,
			machineAvailable:  false,
			takeoverRemote:    true,
			wantHas: []string{
				FilesV1, Notifications, DevicePairing, TakeoverRemote,
			},
			wantMiss: []string{
				SaveDialog, Clipboard, Theme, ComputerUse, Takeover,
				NotificationsSend, SandboxDisplays, MachineSandbox,
			},
		},
		{
			name:              "display-less streaming desktop advertises takeover-remote too (the rule is display-less + streaming, not the build)",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        false,
			canVirtualDisplay: false,
			machineAvailable:  false,
			takeoverRemote:    true,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend, TakeoverRemote,
			},
			wantMiss: []string{
				ComputerUse, Takeover, DevicePairing, FilesV1,
				SandboxDisplays, MachineSandbox,
			},
		},
		{
			name:              "a display host with the streaming input keeps headed takeover beside takeover-remote",
			build:             BuildDesktop,
			goos:              "darwin",
			hasDisplay:        true,
			canVirtualDisplay: false,
			machineAvailable:  false,
			takeoverRemote:    true,
			wantHas: []string{
				Notifications, SaveDialog, Clipboard, Theme,
				NotificationsSend, ComputerUse, Takeover, TakeoverRemote,
			},
			wantMiss: []string{DevicePairing, FilesV1, SandboxDisplays, MachineSandbox},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := Derive(tt.build, tt.goos, tt.hasDisplay, tt.canVirtualDisplay, tt.machineAvailable, tt.takeoverRemote)
			for _, c := range tt.wantHas {
				require.Truef(t, set.Has(c), "expected the set to include %q, got %v", c, set.Strings())
			}
			for _, c := range tt.wantMiss {
				require.Falsef(t, set.Has(c), "expected the set to exclude %q, got %v", c, set.Strings())
			}
		})
	}
}

// TestDeriveSortedAndStable pins the lexicographic order of the full desktop
// set, the server set, the add-sandbox-seam display-capable sets, the
// add-machine-sandbox machine-capable sets, and the add-remote-takeover-
// viewer streamed-takeover sets, plus the "Stability across calls" scenario:
// identical inputs return the identical order on every call.
func TestDeriveSortedAndStable(t *testing.T) {
	first := Derive(BuildDesktop, "darwin", true, false, false, false)
	require.Equal(t, []string{
		Clipboard, ComputerUse, Notifications, NotificationsSend,
		SaveDialog, Takeover, Theme,
	}, first.Strings())
	require.True(t, slices.IsSorted(first.Strings()))

	server := Derive(BuildServer, "linux", false, false, false, false)
	require.Equal(t, []string{
		DevicePairing, FilesV1, Notifications,
	}, server.Strings())
	require.True(t, slices.IsSorted(server.Strings()))

	serverDisplays := Derive(BuildServer, "linux", false, true, false, false)
	require.Equal(t, []string{
		ComputerUse, DevicePairing, FilesV1, Notifications, SandboxDisplays,
	}, serverDisplays.Strings())
	require.True(t, slices.IsSorted(serverDisplays.Strings()))

	desktopVirtual := Derive(BuildDesktop, "darwin", true, true, false, false)
	require.Equal(t, []string{
		Clipboard, ComputerUse, Notifications, NotificationsSend,
		SandboxDisplays, SaveDialog, Takeover, Theme,
	}, desktopVirtual.Strings())
	require.True(t, slices.IsSorted(desktopVirtual.Strings()))

	// The machine-capable sets slot machine-sandbox between computer-use and
	// notifications on the desktop, and between files-v1 and notifications
	// on the server (either build advertises it).
	desktopMachine := Derive(BuildDesktop, "darwin", true, false, true, false)
	require.Equal(t, []string{
		Clipboard, ComputerUse, MachineSandbox, Notifications,
		NotificationsSend, SaveDialog, Takeover, Theme,
	}, desktopMachine.Strings())
	require.True(t, slices.IsSorted(desktopMachine.Strings()))

	serverMachine := Derive(BuildServer, "linux", false, false, true, false)
	require.Equal(t, []string{
		DevicePairing, FilesV1, MachineSandbox, Notifications,
	}, serverMachine.Strings())
	require.True(t, slices.IsSorted(serverMachine.Strings()))

	// The streamed-takeover sets slot takeover-remote after takeover and
	// before theme on a display desktop (the both-present shape), and after
	// notifications on a headless server (the design D5 streamed shape).
	desktopStream := Derive(BuildDesktop, "darwin", true, false, false, true)
	require.Equal(t, []string{
		Clipboard, ComputerUse, Notifications, NotificationsSend,
		SaveDialog, Takeover, TakeoverRemote, Theme,
	}, desktopStream.Strings())
	require.True(t, slices.IsSorted(desktopStream.Strings()))

	serverStream := Derive(BuildServer, "linux", false, false, false, true)
	require.Equal(t, []string{
		DevicePairing, FilesV1, Notifications, TakeoverRemote,
	}, serverStream.Strings())
	require.True(t, slices.IsSorted(serverStream.Strings()))

	for range 10 {
		require.Equal(t, first.Strings(), Derive(BuildDesktop, "darwin", true, false, false, false).Strings())
		require.Equal(t, server.Strings(), Derive(BuildServer, "linux", false, false, false, false).Strings())
		require.Equal(t, serverDisplays.Strings(), Derive(BuildServer, "linux", false, true, false, false).Strings())
		require.Equal(t, desktopVirtual.Strings(), Derive(BuildDesktop, "darwin", true, true, false, false).Strings())
		require.Equal(t, desktopMachine.Strings(), Derive(BuildDesktop, "darwin", true, false, true, false).Strings())
		require.Equal(t, serverMachine.Strings(), Derive(BuildServer, "linux", false, false, true, false).Strings())
		require.Equal(t, desktopStream.Strings(), Derive(BuildDesktop, "darwin", true, false, false, true).Strings())
		require.Equal(t, serverStream.Strings(), Derive(BuildServer, "linux", false, false, false, true).Strings())
	}
}

// TestSetToleratesUnknownStrings covers "Unknown capabilities are ignored":
// a set may carry strings this build does not emit (a host from the future);
// reading answers membership booleans only — unknown tokens ride along
// without error, absent tokens (known names and gibberish alike) answer
// false.
func TestSetToleratesUnknownStrings(t *testing.T) {
	mixed := Set{FilesV1, Notifications, DevicePairing, "hologram-v9"}

	require.True(t, mixed.Has(FilesV1))
	require.True(t, mixed.Has(Notifications))
	require.True(t, mixed.Has(DevicePairing))
	require.True(t, mixed.Has("hologram-v9"))

	require.False(t, mixed.Has(ComputerUse))
	require.False(t, mixed.Has("warp-drive-v2"))
	require.False(t, Set{}.Has(FilesV1))
}

// TestHostMatchesDerive checks the process-side seam wiring: Host reports
// exactly what Derive answers for this build's own shape inputs, in both
// build shapes (the test file compiles per build tag). The machine verdict
// rides the caller (capabilities never probes the engine), and so does the
// streaming-support verdict — the production derivation is the composition's
// display decision, mirrored here so both answers thread through
// identically. Never asserting which verdict this host actually produces
// (the untagged tests derive nothing from the engine).
func TestHostMatchesDerive(t *testing.T) {
	for _, machineAvailable := range []bool{false, true} {
		want := Derive(buildTag(), runtime.GOOS, HasDisplay(), CanVirtualDisplay(), machineAvailable, !HasDisplay())
		require.Equalf(t, want.Strings(), Host(machineAvailable, !HasDisplay()).Strings(),
			"machineAvailable=%v", machineAvailable)
	}
}

// TestHasDisplayLinuxProbe exercises the linux display-environment probe;
// skipped elsewhere (the darwin/windows probes are constants by design).
func TestHasDisplayLinuxProbe(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only probe logic")
	}

	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	require.False(t, HasDisplay())

	t.Setenv("DISPLAY", ":0")
	require.True(t, HasDisplay())

	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	require.True(t, HasDisplay())
}

// TestCanVirtualDisplayLinuxProbe exercises the linux virtual-display probe
// (Xvfb on PATH); skipped elsewhere (the darwin/windows probes are constants
// by design).
func TestCanVirtualDisplayLinuxProbe(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only probe logic")
	}

	t.Setenv("PATH", t.TempDir())
	require.False(t, CanVirtualDisplay())

	dir := t.TempDir()
	script := filepath.Join(dir, "Xvfb")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("PATH", dir)
	require.True(t, CanVirtualDisplay())
}

// TestCanVirtualDisplayConstantProbes pins the constant answers on the
// platforms without a virtual-display story (add-sandbox-seam: HostSandbox
// remains the desktop gateways' answer); linux probes LookPath instead.
func TestCanVirtualDisplayConstantProbes(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("linux answers LookPath(\"Xvfb\"), not a constant")
	}
	require.False(t, CanVirtualDisplay())
}
