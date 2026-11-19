package sandbox

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// The display allocation and probe tests (add-sandbox-seam tasks 2.1, 2.4).

// TestAllocateDisplayNumFromBase: with nothing taken and no X socket files
// on this host, allocation starts at the ephemeral base.
func TestAllocateDisplayNumFromBase(t *testing.T) {
	require.Equal(t, baseDisplayNum, allocateDisplayNum(map[int]bool{}))
}

// TestAllocateDisplayNumSkipsTaken: allocation walks past the numbers live
// instances hold — two agents never take the same display number.
func TestAllocateDisplayNumSkipsTaken(t *testing.T) {
	taken := map[int]bool{99: true, 100: true}
	require.Equal(t, 101, allocateDisplayNum(taken))

	taken = map[int]bool{99: true, 101: true}
	require.Equal(t, 100, allocateDisplayNum(taken), "a freed number below the walk is taken again")
}

// TestCanVirtualDisplayProbe: on the platforms where the probe is GOOS-seamed
// false, it answers false — nothing auto-starts there (on Linux the answer
// is the environment's: Xvfb on PATH).
func TestCanVirtualDisplayProbe(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("the Linux answer depends on the host's Xvfb install")
	}
	require.False(t, CanVirtualDisplay())
}
