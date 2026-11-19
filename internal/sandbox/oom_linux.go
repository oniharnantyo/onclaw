//go:build linux

package sandbox

import (
	"os"
	"strconv"
)

// The OOM-score inversion (add-sandbox-seam design D3, from OpenBot's
// display unit): the Xvfb child runs with a raised oom_score_adj so, under
// memory pressure, the kernel's OOM killer prefers the display children to
// the host — children die before the gateway does.

// oomScoreAdj is the adjustment applied to every Xvfb child: high enough to
// be a preferred OOM victim, low enough to stay well above the kernel's
// sacrificial extremes.
const oomScoreAdj = 500

// applyOOMInversion raises the child's oom_score_adj right after spawn.
// Best-effort by contract: a host that refuses the write (some containers)
// keeps the child's default score.
func applyOOMInversion(pid int) error {
	path := "/proc/" + strconv.Itoa(pid) + "/oom_score_adj"
	return os.WriteFile(path, []byte(strconv.Itoa(oomScoreAdj)), 0o600)
}
