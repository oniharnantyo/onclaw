package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// The display implementation (add-sandbox-seam design D3/D4): a per-agent
// Xvfb display plus a per-agent driver daemon on the agent's own socket in
// its runtime directory (<Layout.Root>/sandbox/<agentID>/), with the
// DISPLAY environment carried in the resolution for the agent's processes.
// Displays and daemons start lazily on first use — an idle agent costs
// nothing beyond registry rows — and are torn down on agent release and
// host shutdown. A display or daemon child that already exited is restarted
// by the next Resolve (the next-use heal).

// sandboxDirName is the per-agent runtime-directory subtree under the
// layout root (doc.go's convention).
const sandboxDirName = "sandbox"

// startDaemonFn starts the instance's driver daemon; the seam keeps the
// lifecycle tests off a real driver binary (the production value calls
// Manager.Start, whose dead-generation replacement is the daemon's
// crash-restart path).
type startDaemonFn func(ctx context.Context, m *computeruse.Manager) error

// DisplaySandbox is the display-backed Sandbox: per-agent instances keyed
// by agent id.
type DisplaySandbox struct {
	mu            sync.Mutex
	root          string
	driverBinPath string
	instances     map[string]*displayInstance
	// startDisplay and startDaemon are the test seams (xvfb.go and above);
	// production values are realStartXvfb and Manager.Start.
	startDisplay startXvfbFn
	startDaemon  startDaemonFn
}

// NewDisplaySandbox builds the display implementation over the layout root:
// instances live under <root>/sandbox/<agentID>/. driverBinPath is the
// verified pinned driver binary the per-agent daemons run (an empty or
// missing path makes the daemon start fail with computeruse's readable
// reason — wiring resolves the pin). Availability is the caller's decision
// (CanVirtualDisplay); the implementation itself always runs, its runner
// injectable for tests.
func NewDisplaySandbox(root, driverBinPath string) *DisplaySandbox {
	return &DisplaySandbox{
		root:          root,
		driverBinPath: driverBinPath,
		instances:     map[string]*displayInstance{},
		startDisplay:  realStartXvfb,
		startDaemon: func(ctx context.Context, m *computeruse.Manager) error {
			return m.Start(ctx)
		},
	}
}

// Resolve returns the agent's display instance, creating it on first call
// (registry row plus display-number allocation only) and starting its Xvfb
// display and driver daemon lazily — and restarting either if it already
// exited. Resolution is stable: the same agent id always answers with the
// same display, socket, and lease.
func (s *DisplaySandbox) Resolve(ctx context.Context, agentID string) (Resolution, error) {
	inst, err := s.instance(agentID)
	if err != nil {
		return Resolution{}, fmt.Errorf("sandbox: resolve agent %q: %w", agentID, err)
	}
	if err := s.ensureDisplay(ctx, inst); err != nil {
		return Resolution{}, fmt.Errorf("sandbox: resolve agent %q: %w", agentID, err)
	}
	if err := s.startDaemon(ctx, inst.manager); err != nil {
		return Resolution{}, fmt.Errorf("sandbox: resolve agent %q: %w", agentID, err)
	}
	return Resolution{
		DisplayEnv: inst.displayEnv,
		SocketPath: inst.manager.SocketPath(),
		Lease:      inst.manager.Lease(),
	}, nil
}

// Release stops the agent's driver daemon and display and removes its
// runtime directory (spec sandbox "Agent deletion tears down its display").
// Releasing an agent with no instance is a no-op.
func (s *DisplaySandbox) Release(_ context.Context, agentID string) error {
	inst := s.takeInstance(agentID)
	if inst == nil {
		return nil
	}
	return teardownInstance(inst)
}

// Close tears every instance down (host shutdown).
func (s *DisplaySandbox) Close(_ context.Context) error {
	s.mu.Lock()
	insts := make([]*displayInstance, 0, len(s.instances))
	for id, inst := range s.instances {
		insts = append(insts, inst)
		delete(s.instances, id)
	}
	s.mu.Unlock()

	var errs []error
	for _, inst := range insts {
		if err := teardownInstance(inst); err != nil {
			errs = append(errs, fmt.Errorf("sandbox: agent %q: %w", inst.agentID, err))
		}
	}
	return errors.Join(errs...)
}

// instance returns the agent's instance, creating the registry row (with
// the display number allocated and the manager built) on first call.
func (s *DisplaySandbox) instance(agentID string) (*displayInstance, error) {
	if err := validateAgentID(agentID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if inst, ok := s.instances[agentID]; ok {
		return inst, nil
	}
	num := allocateDisplayNum(s.liveDisplayNums())
	dir := filepath.Join(s.root, sandboxDirName, agentID)
	displayEnv := []string{"DISPLAY=:" + strconv.Itoa(num)}
	inst := &displayInstance{
		agentID:    agentID,
		dir:        dir,
		num:        num,
		displayEnv: displayEnv,
		manager: computeruse.NewManager(s.driverBinPath, dir,
			filepath.Join(dir, computeruse.SocketFileName), displayEnv),
	}
	s.instances[agentID] = inst
	return inst, nil
}

// liveDisplayNums collects the numbers live instances hold, so allocation
// never hands the same number to two agents. The caller holds s.mu.
func (s *DisplaySandbox) liveDisplayNums() map[int]bool {
	taken := map[int]bool{}
	for _, inst := range s.instances {
		taken[inst.num] = true
	}
	return taken
}

// ensureDisplay starts the instance's Xvfb display if none is running — the
// lazy start and the crashed-display restart. The per-instance lock
// serializes start and teardown so two concurrent Resolves start exactly
// one display.
func (s *DisplaySandbox) ensureDisplay(ctx context.Context, inst *displayInstance) error {
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.xvfb != nil && !inst.xvfb.HasExited() {
		return nil
	}
	xvfb, err := s.startDisplay(ctx, inst.dir, inst.num)
	if err != nil {
		return fmt.Errorf("start display :%d: %w", inst.num, err)
	}
	inst.xvfb = xvfb
	return nil
}

// takeInstance pops the agent's instance for teardown. The caller holds no
// other lock.
func (s *DisplaySandbox) takeInstance(agentID string) *displayInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.instances[agentID]
	if ok {
		delete(s.instances, agentID)
	}
	return inst
}

// teardownInstance stops the daemon, the display, and removes the runtime
// directory. Every step runs even when an earlier one fails.
func teardownInstance(inst *displayInstance) error {
	inst.mu.Lock()
	defer inst.mu.Unlock()
	var errs []error
	if err := inst.manager.Stop(); err != nil {
		errs = append(errs, fmt.Errorf("stop driver daemon: %w", err))
	}
	if inst.xvfb != nil {
		if err := inst.xvfb.Teardown(); err != nil {
			errs = append(errs, fmt.Errorf("stop display :%d: %w", inst.num, err))
		}
	}
	if err := os.RemoveAll(inst.dir); err != nil {
		errs = append(errs, fmt.Errorf("remove runtime dir: %w", err))
	}
	return errors.Join(errs...)
}

// validateAgentID refuses ids that would escape the runtime-dir layout: an
// agent id is a single clean path element (an agent slug), never empty or a
// traversal.
func validateAgentID(agentID string) error {
	if agentID == "" || agentID == "." || agentID == ".." ||
		strings.ContainsRune(agentID, '/') || strings.ContainsRune(agentID, '\\') {
		return fmt.Errorf("invalid agent id %q", agentID)
	}
	return nil
}

// displayInstance is one agent's sandbox instance: its runtime directory,
// its display number and environment, its driver daemon manager, and its
// Xvfb child once started.
type displayInstance struct {
	agentID    string
	dir        string
	num        int
	displayEnv []string
	manager    *computeruse.Manager

	// mu serializes this instance's display start and teardown.
	mu   sync.Mutex
	xvfb xvfbProc
}
