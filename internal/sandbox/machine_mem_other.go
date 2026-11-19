//go:build !linux

package sandbox

// The host-memory probe has no portable hook outside Linux (no /proc
// meminfo): the bound check skips it. macOS development hosts and Windows
// run machines through HVF/WSL2 where the spike validated the path; the
// running-machine bound still applies there.
func hostFreeMemMB() (mb int, ok bool) { return 0, false }
