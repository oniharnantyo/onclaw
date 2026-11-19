package capabilities

// HasDisplay reports whether a usable display exists. On macOS the desktop
// build implies a WindowServer session, so the answer is always true. An
// SSH-launched desktop process still reports true here — the fine-grained
// arbiter remains the runtime checks (the computer-use permission warm-up
// gate), per design D3.
func HasDisplay() bool { return true }

// CanVirtualDisplay reports whether the host can create per-agent virtual
// displays. macOS has no virtual-display story by design (add-sandbox-seam:
// HostSandbox remains the desktop gateway's answer), so the answer is always
// false.
func CanVirtualDisplay() bool { return false }
