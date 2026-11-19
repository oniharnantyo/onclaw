//go:build linux

package sandbox

import (
	"os"
	"strconv"
	"strings"
)

// The host-memory check before machine creation (add-machine-sandbox task
// 2.3, design D5): MemAvailable is what the kernel can hand out without
// swapping — the right basis for refusing a ~1-GB-idle guest (spike.md
// §1.4), not MemFree, which ignores page cache. Linux is where machines
// actually run in production (the KVM gateway); the check is best-effort
// by contract — a platform without the probe skips it.

// hostFreeMemMB reports the host's available memory in MiB. ok false means
// the platform has no probe (the bound check is then skipped).
func hostFreeMemMB() (mb int, ok bool) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "MemAvailable:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		kb, err := strconv.Atoi(fields[1])
		if err != nil {
			return 0, false
		}
		return kb / 1024, true
	}
	return 0, false
}
