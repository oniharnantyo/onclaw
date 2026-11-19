package computeruse

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// The dispatch lease tests (add-computer-use tasks 2.2, design D3, spec
// computer-use "Single-dispatcher arbitration"; per-sandbox-instance per
// add-sandbox-seam): contention within one instance answers the fixed busy
// refusal verbatim, a released lease admits the next caller, two instances'
// leases never contend, and concurrent contenders produce exactly one
// winner per generation.

// TestLeaseContentionRefusesBusy pins the fixed busy refusal: while an
// instance's lease is held, a second caller on THAT instance receives
// exactly the spec's text — no holder identity, no queue — and the released
// lease admits the next caller.
func TestLeaseContentionRefusesBusy(t *testing.T) {
	lease := NewLease()
	require.NoError(t, lease.Acquire())
	t.Cleanup(lease.Release)

	err := lease.Acquire()
	require.Error(t, err)
	require.Equal(t, BusyRefusal, err.Error(), "the busy refusal is fixed verbatim (design D3)")

	// Release admits the next caller, and the lease is exclusive again.
	lease.Release()
	require.NoError(t, lease.Acquire())
	err = lease.Acquire()
	require.Error(t, err)
	require.Equal(t, BusyRefusal, err.Error())
	lease.Release()

	// Double release is safe and leaves the lease free.
	lease.Release()
	lease.Release()
	require.NoError(t, lease.Acquire())
	lease.Release()
}

// TestLeaseInstancesIndependent pins the per-instance arbitration
// (add-sandbox-seam spec "Concurrent agents on different sandboxes do not
// contend"): two instances' leases are separate — one held never refuses
// the other, so two agents on different sandbox instances act concurrently.
func TestLeaseInstancesIndependent(t *testing.T) {
	first, second := NewLease(), NewLease()

	require.NoError(t, first.Acquire())
	require.NoError(t, second.Acquire(), "another instance's held lease must never refuse this one")

	// Each releases independently, and contention stays per-instance.
	require.Error(t, first.Acquire(), "same-instance contention still refuses")
	require.Error(t, second.Acquire())
	second.Release()
	require.NoError(t, second.Acquire())
	second.Release()
	first.Release()

	// A released instance's lease admits again while the other still holds.
	require.NoError(t, first.Acquire())
	require.NoError(t, second.Acquire())
	first.Release()
	second.Release()
}

// TestManagerLeasePerInstance: each Manager owns its own lease — two
// managers never share arbitration.
func TestManagerLeasePerInstance(t *testing.T) {
	dir := t.TempDir()
	first := NewManager("", dir, "", nil)
	second := NewManager("", dir, filepath.Join(dir, "other.sock"), nil)

	require.NotSame(t, first.Lease(), second.Lease(), "each manager owns its lease")
	require.Equal(t, filepath.Join(dir, SocketFileName), first.SocketPath(),
		"an empty socket path falls back to the historical location")
	require.Equal(t, filepath.Join(dir, "other.sock"), second.SocketPath())
}

// TestLeaseConcurrentContentionOneWinner drives real goroutines at one
// instance's lease: the generation's winner holds it until every contender
// has tried, so exactly one caller wins per generation, every loser sees the
// fixed text, and the release admits the next generation.
func TestLeaseConcurrentContentionOneWinner(t *testing.T) {
	const contenders = 16
	lease := NewLease()
	for generation := 0; generation < 3; generation++ {
		var mu sync.Mutex
		won, refusals := 0, 0
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < contenders; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := lease.Acquire(); err != nil {
					require.Equal(t, BusyRefusal, err.Error())
					mu.Lock()
					refusals++
					mu.Unlock()
					return
				}
				mu.Lock()
				won++
				mu.Unlock()
				// The winner holds the lease until the generation ends.
			}()
		}
		close(start)
		wg.Wait()
		require.Equal(t, 1, won, "exactly one contender holds the lease per generation")
		require.Equal(t, contenders-1, refusals)
		lease.Release()
	}
}
