// Package capabilities derives the host's capability set: the single sorted,
// versioned list of what this build of buddies can do, read by both gates —
// agent toolset registration and the client UI (design D1 of
// add-host-capabilities). Stdlib-only so any internal package can import it.
package capabilities

import (
	"runtime"
	"slices"
)

// Frozen capability strings (design D2: plain versioned kebab tokens; once a
// string ships its name and meaning are frozen — the surface is additive-only,
// existing strings are never renamed or re-meaned).
const (
	// FilesV1 advertises the public chunked file-transfer routes
	// (add-remote-file-transfer): the routes mount only on the server
	// build's front server, and the desktop build has no public server, so
	// only the server build emits it.
	FilesV1 = "files-v1"
	// Notifications advertises the notification settings surface; the ability
	// to actually send is advertised separately by NotificationsSend.
	Notifications = "notifications"
	// NotificationsSend advertises a notifier that can deliver notifications
	// (the desktop's native notifier; the server's is a no-op).
	NotificationsSend = "notifications-send"
	// SaveDialog advertises the native save dialog.
	SaveDialog = "save-dialog"
	// Clipboard advertises the native clipboard service.
	Clipboard = "clipboard"
	// Theme advertises the native theme service.
	Theme = "theme"
	// ComputerUse advertises the display-bound computer-use toolset.
	ComputerUse = "computer-use"
	// Takeover advertises the browser takeover request toolset (the headed
	// resolution: the display host relaunches the parked profile browser
	// headed and focused).
	Takeover = "takeover"
	// TakeoverRemote advertises the streamed browser takeover resolution
	// (add-remote-takeover-viewer task 4.2): a display-less host streams the
	// held browser session to the client's takeover card instead of
	// relaunching it headed — the person drives the real session from the
	// card's canvas over the host's /v1/takeover/ WS lane. It is independent
	// of the build: the RULE is display-less + streaming support, the caller
	// deciding what "streaming support" means for its composition (the cli
	// root derives it from the same display probe the sandbox composition
	// uses). The takeover resolution rule (add-remote-takeover-viewer
	// design D5, task 4.1): a display host keeps headed relaunch (Takeover),
	// a display-less host advertising this string streams (TakeoverRemote),
	// and a host with neither stays with neither — the takeover toolset then
	// never registers, leaving no prompt trace.
	TakeoverRemote = "takeover-remote"

	// SandboxDisplays advertises per-agent virtual displays
	// (add-sandbox-seam): emitted by Derive when the display implementation
	// is available — the host can create a private virtual display per agent
	// (CanVirtualDisplay).
	SandboxDisplays = "sandbox-displays"
	// MachineSandbox advertises the machine-backed sandbox implementation
	// (add-machine-sandbox): emitted by Derive when the machine engine's own
	// host checks pass (smol.CheckLocal — /dev/kvm on Linux,
	// Hypervisor.framework on Apple Silicon), on either build — desktop
	// machines are allowed though HostSandbox stays the desktop default
	// (design D6). The spike recorded GO-WITH-CAVEATS (spike.md), so the
	// semantics are "implementation available" (engine checks pass), NOT
	// "VPS verified": the spike passed its local gates, so advertisement
	// follows availability; missing /dev/kvm leaves the capability absent.
	MachineSandbox = "machine-sandbox"
	// DevicePairing advertises the device-pairing surface (add-device-
	// pairing): the one-time-code enrollment routes exist only in the server
	// build, so only that build emits it.
	DevicePairing = "device-pairing"
	// ClientTakeover names the client-side takeover action a connected client
	// (the buddies desktop shell) may advertise to a gateway
	// (add-client-takeover): it is never emitted by Derive — it is not a host
	// capability — and reaches the gateway dynamically through the client's
	// presence announcements instead.
	ClientTakeover = "client-takeover"
)

// Build-tag tokens carried by Derive's build input, answered by the
// build-tagged seam files in this package.
const (
	// BuildDesktop is the desktop build's token (no server build tag).
	BuildDesktop = "desktop"
	// BuildServer is the server build's token (//go:build server).
	BuildServer = "server"
)

// Set is a sorted, deduplicated list of capability strings. Readers treat the
// entries as opaque tokens and ignore strings they do not recognize.
type Set []string

// Has reports whether the set contains cap. Strings the reader does not
// recognize answer false; there is no error path.
func (s Set) Has(cap string) bool {
	for _, c := range s {
		if c == cap {
			return true
		}
	}
	return false
}

// Strings returns a sorted copy of the capability strings as a plain slice,
// safe for the caller to retain or mutate.
func (s Set) Strings() []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

// Derive computes the capability set for a host shape. Pure and deterministic:
// identical inputs always yield the identical set, sorted lexicographically.
//
// build is the build-tag token (BuildDesktop or BuildServer); the host-shape
// rules below are the whole contract. The second parameter is the host GOOS,
// accepted unnamed because no rule in this derivation is OS-bound yet (the
// per-GOOS display probes carry the OS signal into hasDisplay and
// canVirtualDisplay; OS-bound rules arrive with later changes). hasDisplay
// reports whether a usable display exists (HasDisplay); canVirtualDisplay
// reports whether the host can create per-agent virtual displays
// (CanVirtualDisplay); machineAvailable reports whether the machine engine's
// host checks pass (the caller passes sandbox.ProbeMachineAvailability().Available
// — the bool is injected because this package stays stdlib-only and never
// imports internal/sandbox); takeoverRemote reports whether the host can
// stream a held browser session to the takeover card (add-remote-takeover-
// viewer task 4.2 — the caller derives it from the same display decision it
// makes for the sandbox composition; the bool is injected because the
// streaming backend and its lane are the composition's, not this package's).
//
// computer-use is advertised when any display implementation can back some
// resolution (add-sandbox-seam design D5); sandbox-displays when the
// virtual-display implementation is available; takeover stays bound to a
// real desktop-host display (add-sandbox-seam design D6); machine-sandbox
// when the machine implementation is available, on either build — desktop
// machines are allowed even though HostSandbox stays the desktop default
// (add-machine-sandbox design D6); takeover-remote is advertised when the
// caller says the host streams, on either build (add-remote-takeover-viewer
// task 4.2) — the resolution rule (design D5, task 4.1) reads the pair:
// display host → headed (Takeover), display-less + takeoverRemote →
// takeover-remote, both absent → neither.
func Derive(build, _ string, hasDisplay, canVirtualDisplay, machineAvailable, takeoverRemote bool) Set {
	caps := []string{Notifications}
	if build == BuildServer {
		// The device-pairing surface fronts the server build only
		// (add-device-pairing tasks 2.2/2.3): the pairing routes exist in
		// server mode, so only that build advertises the capability the
		// client keys its connect flow on.
		caps = append(caps, DevicePairing)
		// The chunked file-transfer routes mount only on the server
		// build's public front (add-remote-file-transfer): the desktop
		// build has no public server, so only the server build advertises
		// the capability the client keys its upload route on.
		caps = append(caps, FilesV1)
	}
	if build == BuildDesktop {
		// The desktop entrypoint binds the native dialog/clipboard/theme
		// services and the sending notifier; the server build binds none of
		// them (mirrors the services package's nativeDialogsAvailable seam).
		caps = append(caps, SaveDialog, Clipboard, Theme, NotificationsSend)
		if hasDisplay {
			// Takeover targets the real shared desktop-host display —
			// window-level macOS targeting is desktop-host territory
			// (add-sandbox-seam design D6), so a virtual display never
			// backs it.
			caps = append(caps, Takeover)
		}
	}
	if hasDisplay || canVirtualDisplay {
		// Computer use follows any display implementation that can back
		// some resolution — a real display or a creatable virtual one
		// (add-sandbox-seam design D5); toolset registration consults the
		// sandbox resolution rather than the build tag.
		caps = append(caps, ComputerUse)
	}
	if canVirtualDisplay {
		// The display implementation provides per-agent virtual displays;
		// advertise them wherever it is available, on either build.
		caps = append(caps, SandboxDisplays)
	}
	if machineAvailable {
		// The machine implementation is available where the engine's own
		// host checks pass (smol.CheckLocal), on either build — desktop
		// machines are allowed (add-machine-sandbox design D6); a host
		// without /dev/kvm (or HVF) leaves the capability absent.
		caps = append(caps, MachineSandbox)
	}
	if takeoverRemote {
		// The host streams held browser sessions to the takeover card
		// (add-remote-takeover-viewer task 4.2): advertised wherever the
		// caller says streaming is supported, on either build — the rule is
		// display-less + streaming support, never the build tag. The pair
		// with Takeover carries design D5's resolution rule (task 4.1): a
		// display host relaunches headed, a display-less host streams, a
		// host with neither registers no takeover toolset at all.
		caps = append(caps, TakeoverRemote)
	}
	return newSet(caps)
}

// Host derives this process's capability set from its own build tag,
// runtime.GOOS, and the display probes. machineAvailable is the caller's
// boot-time machine verdict (sandbox.ProbeMachineAvailability().Available)
// and takeoverRemote the caller's streaming-support verdict — both
// positional like the probes they join: this package cannot probe the
// engine or the composition's streaming backend itself without breaking its
// stdlib-only rule.
func Host(machineAvailable, takeoverRemote bool) Set {
	return Derive(buildTag(), runtime.GOOS, HasDisplay(), CanVirtualDisplay(), machineAvailable, takeoverRemote)
}

// newSet builds a Set from caps, sorting lexicographically and dropping
// duplicates. caps is always freshly constructed by the caller, so sorting in
// place is safe.
func newSet(caps []string) Set {
	slices.Sort(caps)
	return Set(slices.Compact(caps))
}
