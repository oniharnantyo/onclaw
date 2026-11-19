//go:build !linux

package sandbox

// The OOM-score inversion has no portable hook outside Linux: there is
// nothing to apply (the display child's process group and parent-liveness
// watchdog remain its full ownership hygiene).
func applyOOMInversion(_ int) error { return nil }
