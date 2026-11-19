//go:build windows

package sandbox

// CanVirtualDisplay reports whether the host can back the display
// implementation. Windows has no supported Xvfb path in this app
// (add-sandbox-seam design D2/D3): HostSandbox is the answer.
func CanVirtualDisplay() bool { return false }
