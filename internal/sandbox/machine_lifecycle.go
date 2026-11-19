package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// Machine lifecycle (add-machine-sandbox task 2.3, design D5): created on
// first use, stopped by the reaper after the idle bound, restarted on
// demand, bounded at creation by the running-machine bound and a host
// memory check — exhaustion answers the fixed refusals (machine_refusals.go,
// spec "Resource exhaustion refuses creation"). PAUSE IS DELIBERATELY
// ABSENT: a durable checkpoint fails on GPU-backed machines (spike.md §1.4
// — "the initial portable checkpoint profile does not support Vulkan GPU
// state"), and display machines are GPU-backed by design, so idle stop is
// stop/start; the measurements say that is fast enough (stop 0.10 s, warm
// start 0.23 s blocking until guest-ready). Branching is allowed by the
// engine (it works on GPU machines) but nothing here branches: the port
// remap a branch performs (spike.md risk 3) is exactly why resolutions
// re-read ports live (machine.go cdpURL).

// ensureRunning brings the instance's machine up: a disconnected instance
// connects or creates; a stopped machine boots again (restart on demand);
// a warm machine is re-checked against the engine's state — the next-use
// heal (the display sandbox's pattern): a machine the ENGINE lost (an
// engine process crash kills its VMs — spike.md risk 4) is discovered here
// and rebooted instead of serving a stale resolution. The caller holds
// inst.mu.
func (s *MachineSandbox) ensureRunning(ctx context.Context, inst *machineInstance) error {
	if inst.handle == nil {
		created, err := s.connectOrCreate(ctx, inst)
		if err != nil {
			return err
		}
		if created {
			// Create boots the machine (the spike exec'd right after Create
			// returned): the display env wrapped the call, the boot is done.
			inst.running = true
			return s.postBoot(ctx, inst)
		}
	}

	state, err := inst.handle.State(ctx)
	if err != nil {
		return fmt.Errorf("read machine state: %w", err)
	}
	if state == machineStateRunning && inst.running {
		// Warm: booted by us and still running — nothing to do. inst.running
		// is the boot record (not displayUpstream: a display-off machine
		// carries none, and rebooting it per resolve would re-publish its
		// relay port per turn — a moving CDP endpoint).
		inst.running = true
		return nil
	}
	if state == machineStateRunning {
		// Running but booted by ANOTHER host process (a crashed predecessor
		// left the Detached record; the engine reaped its VM with the dead
		// process, but a sibling process could hold it): stop and boot it
		// ourselves so the display port is one we set and recorded.
		if err := inst.handle.Stop(ctx); err != nil {
			return fmt.Errorf("stop machine for re-boot: %w", err)
		}
	}
	if err := s.bootExisting(ctx, inst); err != nil {
		return err
	}
	return s.postBoot(ctx, inst)
}

// connectOrCreate attaches to the agent's persistent machine, creating it
// on first use. Creation is bounds-checked (the fixed refusals) and boots
// the machine with the display env applied (Create reads the booting
// process's environment — spike.md §1.2). Reports whether the machine was
// created. The caller holds inst.mu.
func (s *MachineSandbox) connectOrCreate(ctx context.Context, inst *machineInstance) (created bool, err error) {
	h, err := s.engine.Connect(ctx, inst.name)
	if err == nil {
		inst.handle = h
		return false, nil
	}
	if !errors.Is(err, errMachineNotFound) {
		return false, fmt.Errorf("connect machine %q: %w", inst.name, err)
	}
	if err := s.checkCreateBounds(); err != nil {
		return false, err
	}
	// The guest-tooling mount source must exist when Create runs: the engine
	// refuses a spec whose bind-mount source is missing (a live boot failed
	// with [NOT_FOUND] "Mount source not found"), and the relay binary that
	// fills the dir is only built after boot (ensureRelayBinary) — the same
	// pre-create MkdirAll the workspace mount does in workspaceMount.
	if err := os.MkdirAll(inst.guestDir, 0o755); err != nil {
		return false, fmt.Errorf("create guest dir: %w", err)
	}

	port, perr := freeHostPort()
	if perr != nil {
		return false, fmt.Errorf("allocate display port: %w", perr)
	}
	err = s.withDisplayEnv(port, func() error {
		var cerr error
		h, cerr = s.engine.Create(ctx, s.createSpec(inst))
		return cerr
	})
	if err != nil {
		return false, fmt.Errorf("create machine %q: %w", inst.name, err)
	}
	inst.handle = h
	if s.cfg.DisplayEnabled {
		inst.displayUpstream = loopbackAddr(port)
	}
	return true, nil
}

// bootExisting boots a stopped machine (restart on demand, and the
// post-release re-resolve): the agent's CURRENT egress policy is applied
// while the machine is stopped (policy changes take effect on the next
// start), then the machine boots under the display env. The caller holds
// inst.mu.
func (s *MachineSandbox) bootExisting(ctx context.Context, inst *machineInstance) error {
	if err := inst.handle.SetEgress(ctx, s.egressAllowed(inst.agentID)); err != nil {
		return fmt.Errorf("apply egress policy: %w", err)
	}
	// Clear forwards left over from the previous boot before starting: the
	// boot's readiness waits on every published port's guest listener
	// (unpublishGuestPorts), and the relay that listens starts post-boot.
	if err := s.unpublishGuestPorts(ctx, inst); err != nil {
		return err
	}
	port, err := freeHostPort()
	if err != nil {
		return fmt.Errorf("allocate display port: %w", err)
	}
	if err := s.withDisplayEnv(port, func() error {
		return inst.handle.Start(ctx)
	}); err != nil {
		return fmt.Errorf("start machine %q: %w", inst.name, err)
	}
	inst.running = true
	if s.cfg.DisplayEnabled {
		inst.displayUpstream = loopbackAddr(port)
	}
	return nil
}

// postBoot finishes a boot's machine-side setup: build the relay binary if
// missing (cross-compiled from the embedded source), publish the relay and
// driver ports, start the guest relay, and start the host-side driver
// bridge when the image is driver-capable. The caller holds inst.mu.
func (s *MachineSandbox) postBoot(ctx context.Context, inst *machineInstance) error {
	if err := s.ensureRelayBinary(ctx, inst); err != nil {
		return err
	}
	if err := s.publishPort(ctx, inst, guestRelayPort); err != nil {
		return err
	}
	if _, err := inst.handle.Exec(ctx, []string{filepath.Join(guestBinDir, relayBinName)}, true); err != nil {
		return fmt.Errorf("start guest relay: %w", err)
	}
	if s.cfg.DriverInImage {
		if err := s.startInstanceBridge(ctx, inst); err != nil {
			return err
		}
	}
	return nil
}

// publishPort makes sure the guest port is published, re-reading the live
// mappings first (teardown unpublishes the forwards so a stopped machine
// boots without dead listeners — unpublishGuestPorts; a branch's remap or
// a lost mapping makes re-publishing the safe path).
func (s *MachineSandbox) publishPort(ctx context.Context, inst *machineInstance, guest int) error {
	_, ok, err := publishedHostPort(ctx, inst.handle, guest)
	if err != nil {
		return fmt.Errorf("read published ports: %w", err)
	}
	if ok {
		return nil
	}
	if _, err := inst.handle.Publish(ctx, guest); err != nil {
		return fmt.Errorf("publish guest port %d: %w", guest, err)
	}
	return nil
}

// unpublishGuestPorts drops the machine's published guest forwards (the
// relay port, plus the driver port for driver-capable images). The forwards
// are machine config that outlives a stop, and the engine gates a boot's
// readiness on every published port's guest listener accepting — listeners
// that are guest processes, started only postBoot. A stopped machine that
// keeps them deadlocks its next boot (ready never flips: the live smoke's
// reconnect timeout), so teardown and pre-boot clear them and publishPort
// re-establishes them after boot. Unpublishing an absent port is a no-op.
func (s *MachineSandbox) unpublishGuestPorts(ctx context.Context, inst *machineInstance) error {
	if err := inst.handle.Unpublish(ctx, guestRelayPort); err != nil {
		return fmt.Errorf("unpublish relay port: %w", err)
	}
	if s.cfg.DriverInImage {
		if err := inst.handle.Unpublish(ctx, guestDriverPort); err != nil {
			return fmt.Errorf("unpublish driver port: %w", err)
		}
	}
	return nil
}

// startInstanceBridge publishes the guest driver port and bridges it to the
// instance's host unix socket, so a computer-use adapter child works
// unchanged (it dials <dir>/cua-driver.sock — the display sandbox's layout).
// The caller holds inst.mu.
func (s *MachineSandbox) startInstanceBridge(ctx context.Context, inst *machineInstance) error {
	if err := s.publishPort(ctx, inst, guestDriverPort); err != nil {
		return err
	}
	host, ok, err := publishedHostPort(ctx, inst.handle, guestDriverPort)
	if err != nil {
		return fmt.Errorf("read published ports: %w", err)
	}
	if !ok {
		return fmt.Errorf("driver port %d not published after publish", guestDriverPort)
	}
	bridge, err := s.startBridge(filepath.Join(inst.dir, computeruse.SocketFileName), loopbackAddr(host))
	if err != nil {
		return fmt.Errorf("start driver bridge: %w", err)
	}
	inst.bridge = bridge
	return nil
}

// createSpec builds the machine's create spec: the pinned image, the
// memory cap, GPU when the display is on, the agent's egress policy, and
// the workspace + guest-tooling mounts. Detach makes the machine record
// survive the process — the restart-persistence contract (spec machine
// "Agent state survives gateway restart").
func (s *MachineSandbox) createSpec(inst *machineInstance) machineCreateSpec {
	spec := machineCreateSpec{
		Name:     inst.name,
		Image:    s.image(),
		MemoryMB: s.memoryMB(),
		GPU:      s.cfg.DisplayEnabled,
		Network:  s.egressAllowed(inst.agentID),
		Detach:   true,
		Labels: map[string]string{
			"app":   "buddies",
			"agent": inst.agentID,
		},
	}
	if dir, rw, ok := s.workspaceMount(inst.agentID); ok {
		spec.Mounts = append(spec.Mounts, machineMount{
			Source:   dir,
			Target:   guestWorkspaceDir,
			ReadOnly: !rw,
		})
	}
	spec.Mounts = append(spec.Mounts, machineMount{
		Source:   inst.guestDir,
		Target:   guestBinDir,
		ReadOnly: true,
	})
	return spec
}

// workspaceMount resolves the agent's workspace bind-mount through the
// seam, ensuring the directory exists first (a fresh agent's workspace is
// created lazily; a missing mount source fails the engine's create with
// MOUNT_ERROR).
func (s *MachineSandbox) workspaceMount(agentID string) (dir string, rw bool, ok bool) {
	if s.cfg.WorkspaceMount == nil {
		return "", false, false
	}
	dir, rw, ok = s.cfg.WorkspaceMount(agentID)
	if !ok {
		return "", false, false
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, false
	}
	return dir, rw, true
}

// checkCreateBounds refuses creation at exhaustion (spec machine lifecycle:
// "creation SHALL be refused when host resources (running machines or
// memory) are exhausted, with a fixed user-facing reason", the
// computeruse fixed-refusal discipline). Running machines are unaffected —
// this only answers the refusal, it never preempts anyone.
func (s *MachineSandbox) checkCreateBounds() error {
	s.mu.Lock()
	running := 0
	for _, inst := range s.instances {
		if inst.running {
			running++
		}
	}
	s.mu.Unlock()
	if running >= s.maxRunning() {
		return errors.New(MachineCapacityRefusal)
	}
	if free, ok := s.freeMem(); ok && free < s.memoryMB() {
		return errors.New(MachineMemoryRefusal)
	}
	return nil
}

// withDisplayEnv runs boot under the engine's display environment and
// restores the process env afterwards: the engine reads SMOLVM_DISPLAY and
// SMOLVM_VNC from the BOOTING PROCESS, not per-machine settings (spike.md
// §1.2). It holds s.bootMu across the whole call — the env is process-wide,
// so two machines must never boot concurrently — and restores the previous
// values (the process may carry its own). With the display off, boot runs
// untouched.
func (s *MachineSandbox) withDisplayEnv(port int, boot func() error) error {
	s.bootMu.Lock()
	defer s.bootMu.Unlock()
	if !s.cfg.DisplayEnabled {
		return boot()
	}
	prevDisplay, hadDisplay := os.LookupEnv(smolvmDisplayEnv)
	prevVNC, hadVNC := os.LookupEnv(smolvmVNCEnv)
	if err := os.Setenv(smolvmDisplayEnv, machineDisplayGeometry); err != nil {
		return fmt.Errorf("set %s: %w", smolvmDisplayEnv, err)
	}
	if err := os.Setenv(smolvmVNCEnv, loopbackAddr(port)); err != nil {
		return fmt.Errorf("set %s: %w", smolvmVNCEnv, err)
	}
	defer func() {
		if hadDisplay {
			_ = os.Setenv(smolvmDisplayEnv, prevDisplay)
		} else {
			_ = os.Unsetenv(smolvmDisplayEnv)
		}
		if hadVNC {
			_ = os.Setenv(smolvmVNCEnv, prevVNC)
		} else {
			_ = os.Unsetenv(smolvmVNCEnv)
		}
	}()
	return boot()
}

// stopInstance stops the machine (disk persists — Release-vs-Delete
// semantics) and tears the host-side state down: the bridge listener, the
// handle. The relay is a guest process and dies with the VM's stop. Every
// step runs even when an earlier one fails (the teardownInstance pattern).
func (s *MachineSandbox) stopInstance(ctx context.Context, inst *machineInstance) error {
	inst.mu.Lock()
	defer inst.mu.Unlock()
	var errs []error
	if inst.bridge != nil {
		inst.bridge.Close()
		inst.bridge = nil
	}
	if inst.handle != nil && inst.running {
		if err := inst.handle.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("stop machine: %w", err))
		}
	}
	if inst.handle != nil {
		// A stopped machine must not keep its forwards: the next boot's
		// readiness waits on their guest listeners (unpublishGuestPorts).
		if err := s.unpublishGuestPorts(ctx, inst); err != nil {
			errs = append(errs, err)
		}
	}
	inst.handle = nil
	inst.running = false
	inst.displayUpstream = ""
	return errors.Join(errs...)
}

// reapLoop stops machines idle past the bound. The reaper owns no
// resolution state: a stopped machine restarts transparently on the next
// Resolve (spec "Idle machine stops").
func (s *MachineSandbox) reapLoop() {
	ticker := time.NewTicker(machineReapInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			s.reapOnce()
		}
	}
}

// reapOnce stops every running machine idle past the bound. Extraction
// keeps the reaper's decision testable with the injected clock — the tests
// call it directly instead of waiting on real timers.
func (s *MachineSandbox) reapOnce() {
	idle := s.idleStop()
	now := s.now()

	s.mu.Lock()
	candidates := make([]*machineInstance, 0)
	for _, inst := range s.instances {
		if inst.running && now.Sub(inst.lastActivity) >= idle {
			candidates = append(candidates, inst)
		}
	}
	s.mu.Unlock()

	ctx := context.Background()
	for _, inst := range candidates {
		// Re-verify under the instance lock: a Resolve that landed between
		// the scan and this teardown reset the idle clock — its machine
		// must not be stopped out from under the agent.
		inst.mu.Lock()
		stillIdle := inst.running && now.Sub(inst.lastActivity) >= idle
		inst.mu.Unlock()
		if !stillIdle {
			continue
		}
		if err := s.stopInstance(ctx, inst); err != nil {
			// The reaper has no caller: a failed stop leaves the machine
			// running and retried on the next tick — visible on stderr like
			// every child's output.
			fmt.Fprintf(os.Stderr, "sandbox: idle stop machine %q: %v\n", inst.name, err)
		}
	}
}

// loopbackAddr renders a host-loopback address for a port (the display
// upstream and the bridge target: the machine's endpoints bind host
// loopback only — spec machine "reachable only from the host process").
func loopbackAddr(port int) string {
	return fmt.Sprintf("127.0.0.1:%d", port)
}
