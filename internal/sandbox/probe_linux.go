//go:build linux

package sandbox

import (
	"os/exec"
	"sync"
)

// The virtual-display availability probe (add-sandbox-seam task 2.4,
// feeding the sandbox-displays capability derivation): Linux with an Xvfb
// binary on PATH. Self-contained in this package — deliberately the same
// cheap env-probe style as internal/capabilities' display probes, with no
// dependency on that package. Cached after the first answer.
var (
	virtualDisplayOnce sync.Once
	virtualDisplay     bool
)

// CanVirtualDisplay reports whether the host can back the display
// implementation: Linux with an Xvfb binary on PATH. Cheap and cached; on
// the other platforms the GOOS-seamed answer is false.
func CanVirtualDisplay() bool {
	virtualDisplayOnce.Do(func() {
		_, err := exec.LookPath(xvfbBinName)
		virtualDisplay = err == nil
	})
	return virtualDisplay
}
