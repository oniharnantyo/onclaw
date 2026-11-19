//go:build darwin

package sandbox

// CanVirtualDisplay reports whether the host can back the display
// implementation. On macOS there is no virtual-display story for the desktop
// gateway (add-sandbox-seam design D2/D3): HostSandbox is the answer, and
// nothing auto-starts.
func CanVirtualDisplay() bool { return false }
