package computeruse

import (
	"errors"
	"sync"
)

// The single-dispatcher arbitration (add-computer-use design D3, spec
// computer-use "Single-dispatcher arbitration"; per-sandbox-instance per
// add-sandbox-seam): the daemon enforces no cross-client serialization and
// the adapter is the only process that talks to it, so one dispatch mutex
// per instance IS that instance's controller lease. Every tool acquires it
// for the full duration of its driver call — mutating and read-only alike,
// because observation must not race an in-flight action's settle window. A
// second concurrent caller receives the fixed busy refusal; nothing queues
// and nothing interleaves. The lock is in-process only: an adapter crash
// drops it, and the respawn clears it (design risk note) while the
// daemon-side revoke at boot cleans stranded driver state. Leases are
// per-instance: one instance's in-flight action never refuses another
// instance's call.

// Lease is one sandbox instance's dispatch lease. A plain mutex-guarded flag
// (not a channel) keeps Acquire refusal-side: contention answers immediately
// with the fixed busy text instead of parking the caller. The zero value is
// a free lease; NewLease is the explicit constructor.
type Lease struct {
	mu   sync.Mutex
	held bool
}

// NewLease returns a free lease for one sandbox instance.
func NewLease() *Lease {
	return &Lease{}
}

// Acquire takes the instance's controller lease for one tool call.
// Contention returns the fixed busy refusal — the exact string the spec
// names — as a non-retryable error the handler renders verbatim.
func (l *Lease) Acquire() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held {
		return errors.New(BusyRefusal)
	}
	l.held = true
	return nil
}

// Release returns the lease. Safe against double release: an unlocked
// release is a no-op on the flag.
func (l *Lease) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = false
}
