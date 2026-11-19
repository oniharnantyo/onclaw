package sandbox

import (
	"context"
	"sync"
	"testing"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// Shared fakes for the sandbox tests (the computeruse stubDriver pattern):
// a stub Sandbox recording per-agent resolutions and lifecycle calls, and a
// fake Xvfb runner standing in for the real display child — the lifecycle
// tests never need a real Xvfb binary.

// stubSandbox is a Sandbox seam whose resolutions are distinguishable by
// socket path.
type stubSandbox struct {
	name string

	mu          sync.Mutex
	resolved    []string
	released    []string
	closed      bool
	resolveErr  error
	displayEnv  []string
	leaseScopes map[string]*computeruse.Lease
}

func newStubSandbox(name string) *stubSandbox {
	return &stubSandbox{name: name, leaseScopes: map[string]*computeruse.Lease{}}
}

func (s *stubSandbox) Resolve(_ context.Context, agentID string) (Resolution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolveErr != nil {
		return Resolution{}, s.resolveErr
	}
	s.resolved = append(s.resolved, agentID)
	lease, ok := s.leaseScopes[agentID]
	if !ok {
		lease = computeruse.NewLease()
		s.leaseScopes[agentID] = lease
	}
	return Resolution{
		DisplayEnv: s.displayEnv,
		SocketPath: "/tmp/" + s.name + "/" + agentID + ".sock",
		Lease:      lease,
	}, nil
}

func (s *stubSandbox) Release(_ context.Context, agentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released = append(s.released, agentID)
	return nil
}

func (s *stubSandbox) Close(_ context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (s *stubSandbox) recorded(agentID string) (resolves, releases int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.resolved {
		if id == agentID {
			resolves++
		}
	}
	for _, id := range s.released {
		if id == agentID {
			releases++
		}
	}
	return resolves, releases
}

// fakeXvfb is the xvfbProc seam: a display child that exists only in the
// test's memory, with a manual crash switch.
type fakeXvfb struct {
	mu       sync.Mutex
	tornDown bool
	exited   bool
}

func (f *fakeXvfb) Teardown() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tornDown = true
	f.exited = true
	return nil
}

func (f *fakeXvfb) HasExited() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.exited
}

func (f *fakeXvfb) crash() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exited = true
}

// fakeRunner is the startXvfbFn seam: it records every start, can be told
// to fail the next start, and hands back fake children.
type fakeRunner struct {
	mu       sync.Mutex
	starts   []int
	failNext error
	procs    map[int]*fakeXvfb
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{procs: map[int]*fakeXvfb{}}
}

func (r *fakeRunner) start(_ context.Context, _ string, num int) (xvfbProc, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failNext != nil {
		err := r.failNext
		r.failNext = nil
		return nil, err
	}
	r.starts = append(r.starts, num)
	proc := &fakeXvfb{}
	r.procs[num] = proc
	return proc, nil
}

func (r *fakeRunner) startCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.starts)
}

func (r *fakeRunner) startedNums() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int(nil), r.starts...)
}

func (r *fakeRunner) proc(num int) *fakeXvfb {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.procs[num]
}

// recordingDaemon is the startDaemonFn seam: it counts per-manager starts
// and never spawns anything.
type recordingDaemon struct {
	mu     sync.Mutex
	starts map[*computeruse.Manager]int
}

func newRecordingDaemon() *recordingDaemon {
	return &recordingDaemon{starts: map[*computeruse.Manager]int{}}
}

func (d *recordingDaemon) start(_ context.Context, m *computeruse.Manager) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.starts[m]++
	return nil
}

func (d *recordingDaemon) startCount(m *computeruse.Manager) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.starts[m]
}

// newDisplaySandbox builds a DisplaySandbox over scratch space with the
// fakes injected (the in-package field seams; production values are
// realStartXvfb and Manager.Start).
func newDisplaySandbox(t *testing.T, runner *fakeRunner, daemon *recordingDaemon) *DisplaySandbox {
	t.Helper()
	sb := NewDisplaySandbox(t.TempDir(), "")
	sb.startDisplay = runner.start
	sb.startDaemon = daemon.start
	return sb
}
