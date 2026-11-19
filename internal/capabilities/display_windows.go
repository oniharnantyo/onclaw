package capabilities

// HasDisplay reports whether a usable display exists. The app ships as an
// interactive desktop-session app on Windows, so the answer is always true.
// An SSH-launched or service-hosted process still reports true here — the
// fine-grained arbiter remains the runtime checks (the computer-use
// permission warm-up gate), per design D3.
func HasDisplay() bool { return true }

// CanVirtualDisplay reports whether the host can create per-agent virtual
// displays. The app ships as an interactive desktop-session app on Windows
// with no virtual-display story, so the answer is always false.
func CanVirtualDisplay() bool { return false }
