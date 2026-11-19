package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/computeruse"
	"github.com/stretchr/testify/require"
)

// Fakes for the machine tests (the testutil_test.go pattern): a fake engine
// and fake machine handles standing in for the smolvm SDK — the lifecycle
// tests never boot a real machine (the live smoke, machine_live_test.go,
// does, env-gated).

// fakeEngine is the machineEngine seam: a persistent in-memory machine
// store keyed by name — its map SURVIVES across fakeEngine consumers, which
// is exactly how the tests simulate a host restart (a new MachineSandbox
// over the same engine finds its machines, like a restarted gateway
// Connects to the Detached records).
type fakeEngine struct {
	mu       sync.Mutex
	machines map[string]*fakeMachine
	creates  []machineCreateSpec
	connects []string
	// envAtCreate and envAtStart snapshot the process env AT BOOT TIME —
	// the engine reads the booting process's SMOLVM_* env (spike.md §1.2),
	// so the tests assert the boot saw the sandbox's display env.
	envAtCreate map[string]string
	envAtStart  []map[string]string
	// missingMountSourcesAtCreate records, per created machine, the mount
	// sources that did NOT exist when Create was called (empty when the
	// sandbox pre-created them all): the real engine refuses such a spec
	// ([NOT_FOUND] Mount source not found), which the hermetic fake only
	// catches through this recording.
	missingMountSourcesAtCreate map[string][]string
	// createErr, when set, fails every Create.
	createErr error
	nextPort  int
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		machines:                    map[string]*fakeMachine{},
		nextPort:                    20000,
		envAtCreate:                 map[string]string{},
		missingMountSourcesAtCreate: map[string][]string{},
	}
}

func (e *fakeEngine) Create(_ context.Context, spec machineCreateSpec) (machineHandle, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.createErr != nil {
		return nil, e.createErr
	}
	e.creates = append(e.creates, spec)
	e.envAtCreate[spec.Name] = os.Getenv(smolvmVNCEnv)
	var missing []string
	for _, m := range spec.Mounts {
		if _, err := os.Stat(m.Source); err != nil {
			missing = append(missing, m.Source)
		}
	}
	e.missingMountSourcesAtCreate[spec.Name] = missing
	if _, ok := e.machines[spec.Name]; ok {
		return nil, errors.New("fake engine: machine already exists")
	}
	m := &fakeMachine{engine: e, name: spec.Name, state: machineStateRunning}
	e.machines[spec.Name] = m
	return m, nil
}

func (e *fakeEngine) Connect(_ context.Context, name string) (machineHandle, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.connects = append(e.connects, name)
	m, ok := e.machines[name]
	if !ok {
		return nil, errMachineNotFound
	}
	return m, nil
}

func (e *fakeEngine) CheckLocal() machineAvailability {
	return machineAvailability{Available: true}
}

func (e *fakeEngine) createCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.creates)
}

// createCountFor counts the creates of ONE machine (the reaper test boots
// several agents' machines; only one agent's count matters there).
func (e *fakeEngine) createCountFor(name string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, spec := range e.creates {
		if spec.Name == name {
			n++
		}
	}
	return n
}

func (e *fakeEngine) machineNames() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	names := make([]string, 0, len(e.machines))
	for name := range e.machines {
		names = append(names, name)
	}
	return names
}

// allocPort hands out fake host ports (the engine picks a free host port
// on Publish).
func (e *fakeEngine) allocPort() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextPort++
	return e.nextPort
}

// fakeMachine is the machineHandle seam: call log plus manual lifecycle.
type fakeMachine struct {
	engine *fakeEngine
	name   string

	mu          sync.Mutex
	state       string
	egress      []bool
	execCmds    []string
	writes      []string
	deleted     bool
	ports       []machinePublishedPort
	unpublishes []int
}

func (m *fakeMachine) Name() string { return m.name }

func (m *fakeMachine) State(_ context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, nil
}

func (m *fakeMachine) Start(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.engine.mu.Lock()
	m.engine.envAtStart = append(m.engine.envAtStart, map[string]string{
		smolvmVNCEnv: os.Getenv(smolvmVNCEnv),
	})
	m.engine.mu.Unlock()
	m.state = machineStateRunning
	return nil
}

func (m *fakeMachine) Stop(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = "stopped"
	return nil
}

func (m *fakeMachine) SetEgress(_ context.Context, allow bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.egress = append(m.egress, allow)
	return nil
}

func (m *fakeMachine) Exec(_ context.Context, command []string, _ bool) (*machineExecResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.execCmds = append(m.execCmds, strings.Join(command, " "))
	return &machineExecResult{ExitCode: 0}, nil
}

func (m *fakeMachine) WriteFile(_ context.Context, path string, _ []byte, _ os.FileMode) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, path)
	return nil
}

func (m *fakeMachine) Publish(_ context.Context, guest int) (machinePublishedPort, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.ports {
		if p.Guest == guest {
			return p, nil
		}
	}
	p := machinePublishedPort{Host: m.engine.allocPort(), Guest: guest}
	m.ports = append(m.ports, p)
	return p, nil
}

// Unpublish removes one guest port's forward (the seam's Unpublish; a
// no-op when absent) and logs the call — the release/reaper tests assert a
// stopped machine carries no forwards.
func (m *fakeMachine) Unpublish(_ context.Context, guest int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := make([]machinePublishedPort, 0, len(m.ports))
	for _, p := range m.ports {
		if p.Guest != guest {
			next = append(next, p)
		}
	}
	m.ports = next
	m.unpublishes = append(m.unpublishes, guest)
	return nil
}

func (m *fakeMachine) Ports(_ context.Context) ([]machinePublishedPort, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]machinePublishedPort(nil), m.ports...), nil
}

func (m *fakeMachine) Delete(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleted = true
	m.state = "deleted"
	m.engine.mu.Lock()
	delete(m.engine.machines, m.name)
	m.engine.mu.Unlock()
	return nil
}

// execCount returns how many times the command ran (the relay's per-boot
// launch).
func (m *fakeMachine) execCount(prefix string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, cmd := range m.execCmds {
		if strings.HasPrefix(cmd, prefix) {
			n++
		}
	}
	return n
}

// remapPort simulates a branch's port remap (spike.md risk 3): the guest
// port's host side moves to a new free port.
func (m *fakeMachine) remapPort(guest int) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.ports {
		if m.ports[i].Guest == guest {
			m.ports[i].Host = m.engine.allocPort()
			return m.ports[i].Host
		}
	}
	return 0
}

func (m *fakeMachine) isRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state == machineStateRunning
}

func (m *fakeMachine) isDeleted() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleted
}

// newMachineSandbox builds a MachineSandbox over the given engine with the
// test seams injected: a stub relay builder (writes a marker binary — the
// real cross-compile is machine_relay_test.go's business), a controllable
// clock, and a memory probe whose verdict the test sets.
func newMachineSandbox(t *testing.T, cfg MachineConfig, engine *fakeEngine) (*MachineSandbox, *timeControl, *memControl) {
	t.Helper()
	sb := NewMachineSandbox(cfg)
	sb.engine = engine
	sb.buildRelay = func(dst string) error {
		return os.WriteFile(dst, []byte("fake-relay-bin"), 0o755)
	}
	// The bridge seam: a listener-less bridge stub (its real behavior is
	// machine_bridge_test.go's business — the resolution tests stay off
	// real unix sockets).
	sb.startBridge = func(sockPath, tcpAddr string) (*driverBridge, error) {
		return &driverBridge{sockPath: sockPath, conns: map[net.Conn]struct{}{}, done: make(chan struct{})}, nil
	}
	clock := newTimeControl()
	sb.now = clock.time
	mem := &memControl{mb: 4096, ok: true}
	sb.freeMem = mem.probe
	return sb, clock, mem
}

// timeControl is the clock seam: tests advance it past the idle bound to
// drive the reaper without real timers.
type timeControl struct {
	mu  sync.Mutex
	now time.Time
}

func newTimeControl() *timeControl {
	return &timeControl{now: time.Unix(0, 0)}
}

func (c *timeControl) time() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *timeControl) advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

// memControl is the host-memory probe seam.
type memControl struct {
	mu    sync.Mutex
	mb    int
	ok    bool
	calls int
}

func (c *memControl) probe() (int, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.mb, c.ok
}

// TestMachineResolveCreatesOnceAndReuses (task 2.2): the first Resolve
// creates and boots the agent's machine; the second reuses it — one
// create, the warm path, the same endpoints.
func TestMachineResolveCreatesOnceAndReuses(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	ctx := context.Background()
	first, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.True(t, first.Machine)
	require.Empty(t, first.DisplayEnv, "machines inject nothing into the agent's processes")
	require.NotEmpty(t, first.CDPURL)
	require.True(t, strings.HasPrefix(first.CDPURL, "ws://127.0.0.1:"),
		"CDP is host loopback only, got %q", first.CDPURL)

	second, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, first, second, "resolution is stable across turns")

	require.Equal(t, 1, engine.createCount(), "the machine is created exactly once")
	require.Equal(t, []string{machineName("ada")}, engine.machineNames())
}

// TestMachineResolutionContract pins the resolution field semantics other
// workers code against: driver-capable images carry the bridged socket and
// a per-machine lease; the pinned image (no driver) leaves them empty —
// the two-gate rule — and the display upstream appears only when the
// machine display is on.
func TestMachineResolutionContract(t *testing.T) {
	t.Run("driver-capable image", func(t *testing.T) {
		sb, _, _ := newMachineSandbox(t, MachineConfig{
			Root:           t.TempDir(),
			DisplayEnabled: true,
			DriverInImage:  true,
		}, newFakeEngine())

		res, err := sb.Resolve(context.Background(), "ada")
		require.NoError(t, err)
		require.True(t, res.Machine)
		require.NotEmpty(t, res.CDPURL)
		require.NotEmpty(t, res.DisplayUpstream)
		require.True(t, strings.HasPrefix(res.DisplayUpstream, "127.0.0.1:"))
		require.Equal(t, filepath.Join(sb.root(), sandboxDirName, "ada", computeruse.SocketFileName), res.SocketPath)
		require.NotNil(t, res.Lease, "a driver-capable machine resolves with its own dispatch lease")
	})

	t.Run("pinned image has no driver", func(t *testing.T) {
		sb, _, _ := newMachineSandbox(t, MachineConfig{
			Root:           t.TempDir(),
			DisplayEnabled: true,
		}, newFakeEngine())

		res, err := sb.Resolve(context.Background(), "ada")
		require.NoError(t, err)
		require.True(t, res.Machine)
		require.NotEmpty(t, res.CDPURL)
		require.Empty(t, res.SocketPath, "no driver in image: the two-gate registration leaves computer-use unregistered")
		require.Nil(t, res.Lease)
		require.NotEmpty(t, res.DisplayUpstream)
	})

	t.Run("display off", func(t *testing.T) {
		sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, newFakeEngine())

		res, err := sb.Resolve(context.Background(), "ada")
		require.NoError(t, err)
		require.Empty(t, res.DisplayUpstream)
	})
}

// TestMachineCreateSpec pins what the machine is created WITH (task 2.2):
// the pinned image (or override), the memory cap, GPU only for display
// machines, guest networking per the agent's egress policy, Detach for
// restart persistence, and the workspace + guest-tooling mounts.
func TestMachineCreateSpec(t *testing.T) {
	root := t.TempDir()
	workspace := t.TempDir()
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{
		Root:           root,
		DisplayEnabled: true,
		DriverInImage:  true,
		MemoryMB:       4096,
		EgressPolicy:   func(string) bool { return true },
		WorkspaceMount: func(string) (string, bool, bool) { return workspace, true, true },
	}, engine)

	_, err := sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)

	require.Equal(t, 1, engine.createCount())
	spec := engine.creates[0]
	require.Equal(t, machineName("ada"), spec.Name)
	require.Equal(t, pinnedMachineImage, spec.Image, "no override means the release pin")
	require.Equal(t, 4096, spec.MemoryMB)
	require.True(t, spec.GPU, "display machines boot with --gpu (spike.md §1.2)")
	require.True(t, spec.Network, "the egress policy grants guest networking")
	require.True(t, spec.Detach, "machines outlive the process: the restart-persistence contract")
	require.Equal(t, "ada", spec.Labels["agent"])

	require.Len(t, spec.Mounts, 2)
	require.Equal(t, workspace, spec.Mounts[0].Source)
	require.Equal(t, guestWorkspaceDir, spec.Mounts[0].Target)
	require.False(t, spec.Mounts[0].ReadOnly, "the workspace policy granted rw")
	require.Equal(t, filepath.Join(root, sandboxDirName, "ada", "guest"), spec.Mounts[1].Source)
	require.Equal(t, guestBinDir, spec.Mounts[1].Target)
	require.True(t, spec.Mounts[1].ReadOnly, "the guest tooling mount is always read-only")
}

// TestMachineGuestDirExistsBeforeCreate (the live-run blocker's hermetic
// regression): the guest-tooling mount source must EXIST when Create is
// called — the real engine refuses a spec whose bind-mount source is
// missing ([NOT_FOUND] Mount source not found) — but the relay binary that
// fills the dir is only built after boot, so the sandbox itself pre-creates
// the dir on the create path, exactly like the workspace mount does.
func TestMachineGuestDirExistsBeforeCreate(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	_, err := sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)

	require.Equal(t, 1, engine.createCount())
	require.Empty(t, engine.missingMountSourcesAtCreate[machineName("ada")],
		"every mount source existed at create time (the guest dir pre-created)")
}

// TestMachineCreateSpecDefaults: the defaults — pinned image, memory cap,
// egress off, read-only workspace, no display GPU.
func TestMachineCreateSpecDefaults(t *testing.T) {
	workspace := t.TempDir()
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{
		Root:           t.TempDir(),
		WorkspaceMount: func(string) (string, bool, bool) { return workspace, false, true },
	}, engine)

	_, err := sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)

	spec := engine.creates[0]
	require.Equal(t, pinnedMachineImage, spec.Image)
	require.Equal(t, defaultMemoryMB, spec.MemoryMB)
	require.False(t, spec.GPU)
	require.False(t, spec.Network, "egress is OFF by default (design D5)")
	require.True(t, spec.Mounts[0].ReadOnly, "the workspace is read-only by default (design D2)")
}

// TestMachineNoWorkspaceMount: a nil workspace seam mounts nothing.
func TestMachineNoWorkspaceMount(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	_, err := sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)
	require.Len(t, engine.creates[0].Mounts, 1, "only the guest tooling mount")
}

// TestMachineRestartPersistenceAcrossHostRestart (spec machine "Agent state
// survives gateway restart"): a new MachineSandbox over the same engine —
// the restarted gateway — connects to the existing machine by name, boots
// it, and creates NOTHING.
func TestMachineRestartPersistenceAcrossHostRestart(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir(), DisplayEnabled: true}, engine)

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.NoError(t, sb.Close(ctx))

	restarted, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir(), DisplayEnabled: true}, engine)
	res, err := restarted.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.True(t, res.Machine)
	require.NotEmpty(t, res.CDPURL)
	require.NotEmpty(t, res.DisplayUpstream, "the restarted gateway booted the machine under its own display env")
	require.Equal(t, 1, engine.createCount(), "the machine record persisted: no second create")
	require.Len(t, engine.envAtStart, 1, "the boot went through Start under the display env")
}

// TestMachineReleaseStopsKeepsDisk pins Release-vs-Delete semantics (task
// 2.3, spec machine lifecycle): Release stops the machine — the record and
// disk persist, logins survive — and drops the instance state, so a later
// resolve reconnects and boots without creating.
func TestMachineReleaseStopsKeepsDisk(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	require.NoError(t, sb.Release(ctx, "ada"))
	require.False(t, engine.machines[machineName("ada")].isDeleted(),
		"release must never delete the disk: agent deletion OFFERS machine deletion separately")
	require.Len(t, engine.machineNames(), 1, "the machine record persists after release")
	require.Empty(t, engine.machines[machineName("ada")].ports,
		"a stopped machine carries no published forwards: the engine gates a boot's readiness on every published port's guest listener, and the relay listening there is started post-boot (the live smoke's reconnect timeout)")

	res, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.NotEmpty(t, res.CDPURL)
	require.Len(t, engine.machines[machineName("ada")].ports, 1,
		"the re-boot re-published the relay port")
	require.Equal(t, 1, engine.createCount(), "re-resolve reconnects, never recreates")
}

// TestMachineDeleteMachineDestroysDisk: the explicit confirmed-deletion
// path deletes the machine AND its disk and removes the runtime dir —
// including for a machine this process never resolved (the record is
// Detached).
func TestMachineDeleteMachineDestroysDisk(t *testing.T) {
	t.Run("resolved instance", func(t *testing.T) {
		root := t.TempDir()
		engine := newFakeEngine()
		sb, _, _ := newMachineSandbox(t, MachineConfig{Root: root}, engine)

		ctx := context.Background()
		_, err := sb.Resolve(ctx, "ada")
		require.NoError(t, err)
		require.DirExists(t, filepath.Join(root, sandboxDirName, "ada"))

		require.NoError(t, sb.DeleteMachine(ctx, "ada"))
		require.Empty(t, engine.machineNames(), "the machine record and its disk are gone")
		require.NoDirExists(t, filepath.Join(root, sandboxDirName, "ada"), "the runtime dir goes with the disk")
	})

	t.Run("never resolved in this process", func(t *testing.T) {
		engine := newFakeEngine()
		sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

		ctx := context.Background()
		_, err := engine.Create(ctx, machineCreateSpec{Name: machineName("ghost")})
		require.NoError(t, err)

		require.NoError(t, sb.DeleteMachine(ctx, "ghost"))
		require.Empty(t, engine.machineNames(), "the Detached record is found and deleted")
	})

	t.Run("machine does not exist", func(t *testing.T) {
		sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, newFakeEngine())
		require.NoError(t, sb.DeleteMachine(context.Background(), "nobody"), "deleting a nonexistent machine is a no-op")
	})
}

// TestMachineTraversalGuard: agent ids that would escape the runtime-dir
// layout are refused, never turned into machine names or paths.
func TestMachineTraversalGuard(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	ctx := context.Background()
	for _, id := range []string{"", ".", "..", "a/b", "a\\b", "../escape"} {
		_, err := sb.Resolve(ctx, id)
		require.Error(t, err, "id %q must be refused", id)
		require.Error(t, sb.DeleteMachine(ctx, id), "id %q must be refused", id)
	}
	require.Equal(t, 0, engine.createCount())
}

// TestMachineEgressPolicyOnOffAndChange (spec machine "No network unless
// enabled"): the policy gates the guest's network at create AND is
// re-applied at every boot of an existing machine, so enabling it for one
// agent takes effect on that agent's next use — never host-wide.
func TestMachineEgressPolicyOnOffAndChange(t *testing.T) {
	allowed := map[string]bool{"ada": true}
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{
		Root:         t.TempDir(),
		EgressPolicy: func(agentID string) bool { return allowed[agentID] },
	}, engine)

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	_, err = sb.Resolve(ctx, "grace")
	require.NoError(t, err)

	require.False(t, engine.creates[1].Network, "grace's machine boots offline: the default")
	require.True(t, engine.creates[0].Network, "ada's policy grants its machine networking")

	// Revoke ada's policy: the next boot applies the CURRENT policy to the
	// stopped machine.
	allowed["ada"] = false
	require.NoError(t, sb.Release(ctx, "ada"))
	_, err = sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	m := engine.machines[machineName("ada")]
	m.mu.Lock()
	egress := append([]bool(nil), m.egress...)
	m.mu.Unlock()
	require.NotEmpty(t, egress)
	require.False(t, egress[len(egress)-1], "the revoked policy was applied at the next boot")
}

// TestMachineIdleReaper (task 2.3, spec "Idle machine stops"): the reaper
// stops machines idle past the bound; the next Resolve boots the machine
// again transparently. A busy machine is left running.
func TestMachineIdleReaper(t *testing.T) {
	engine := newFakeEngine()
	sb, clock, _ := newMachineSandbox(t, MachineConfig{
		Root:     t.TempDir(),
		IdleStop: 15 * time.Minute,
	}, engine)

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	_, err = sb.Resolve(ctx, "grace")
	require.NoError(t, err)

	// ada goes idle past the bound; grace stays active — one more Resolve
	// resets its idle clock right before the reaping pass.
	clock.advance(16 * time.Minute)
	_, err = sb.Resolve(ctx, "grace")
	require.NoError(t, err)
	clock.advance(1 * time.Minute)
	sb.reapOnce()

	ada := engine.machines[machineName("ada")]
	grace := engine.machines[machineName("grace")]
	require.False(t, ada.isRunning(), "the idle machine stopped, releasing its memory")
	require.True(t, grace.isRunning(), "the active machine is unaffected")
	require.False(t, ada.isDeleted(), "idle stop never deletes the disk")

	res, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.NotEmpty(t, res.CDPURL, "the machine restarted on demand")
	require.True(t, ada.isRunning())
	require.Equal(t, 1, engine.createCountFor(machineName("ada")), "restart on demand never recreates")
	require.Equal(t, 2, ada.execCount("/opt/buddies/cdp-relay"), "each boot starts its own relay")
}

// TestMachineIdleReaperRespectsLastActivity: activity resets the idle
// clock — a machine resolved within the bound is not reaped.
func TestMachineIdleReaperRespectsLastActivity(t *testing.T) {
	engine := newFakeEngine()
	sb, clock, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	clock.advance(10 * time.Minute)
	_, err = sb.Resolve(ctx, "ada")
	require.NoError(t, err, "activity resets the idle clock")

	clock.advance(10 * time.Minute)
	sb.reapOnce()
	require.True(t, engine.machines[machineName("ada")].isRunning(),
		"20 minutes passed, but only 10 since the last activity")
}

// TestMachineCapacityRefusal (spec "Resource exhaustion refuses
// creation"): the running-machine bound answers the FIXED refusal, and
// running machines are unaffected.
func TestMachineCapacityRefusal(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir(), MaxRunning: 1}, engine)

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	_, err = sb.Resolve(ctx, "grace")
	require.Error(t, err)
	require.ErrorContains(t, err, MachineCapacityRefusal)
	require.True(t, engine.machines[machineName("ada")].isRunning(),
		"running machines are unaffected by the refusal")

	// After ada goes idle (its slot frees), grace resolves.
	require.NoError(t, sb.Release(ctx, "ada"))
	_, err = sb.Resolve(ctx, "grace")
	require.NoError(t, err)
}

// TestMachineMemoryRefusal: the host-memory check before create answers
// the FIXED refusal; a host without the probe skips the check.
func TestMachineMemoryRefusal(t *testing.T) {
	engine := newFakeEngine()
	sb, _, mem := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	mem.mb, mem.ok = 512, true
	_, err := sb.Resolve(context.Background(), "ada")
	require.Error(t, err)
	require.ErrorContains(t, err, MachineMemoryRefusal)
	require.Equal(t, 0, engine.createCount())

	mem.mb, mem.ok = 8192, true
	_, err = sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)

	// A platform without the probe never refuses on memory.
	mem.ok = false
	_, err = sb.Resolve(context.Background(), "grace")
	require.NoError(t, err)
}

// TestMachineDisplayEnvAroundBoot (spike.md §1.2): the engine reads the
// booting process's SMOLVM_* env, so the boot must see the sandbox's
// display port and the process env must be restored afterwards — the
// previous value back, unset when there was none.
func TestMachineDisplayEnvAroundBoot(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir(), DisplayEnabled: true}, engine)

	ctx := context.Background()
	res, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	port := strings.TrimPrefix(res.DisplayUpstream, "127.0.0.1:")
	require.Equal(t, res.DisplayUpstream, engine.envAtCreate[machineName("ada")],
		"the booting process saw exactly the display port the resolution reports")
	require.NotEmpty(t, port)

	_, had := os.LookupEnv(smolvmVNCEnv)
	require.False(t, had, "the process env is restored after the boot")

	// A pre-existing env value is restored, too.
	t.Setenv(smolvmVNCEnv, "127.0.0.1:5999")
	require.NoError(t, sb.Release(ctx, "ada"))
	_, err = sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1:5999", os.Getenv(smolvmVNCEnv),
		"the previous env value is put back after the boot")
}

// TestMachineNextUseHeal (spike.md risk 4): an engine crash kills the VMs
// it hosts — the next Resolve discovers the dead machine through the
// engine's state and reboots it instead of serving the stale resolution.
func TestMachineNextUseHeal(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	// Simulate the engine crash: the VM dies behind the sandbox's back.
	ada := engine.machines[machineName("ada")]
	ada.mu.Lock()
	ada.state = "stopped"
	ada.mu.Unlock()

	res, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.NotEmpty(t, res.CDPURL, "the healed resolution carries a live endpoint")
	require.True(t, ada.isRunning())
	require.Equal(t, 1, engine.createCountFor(machineName("ada")), "the heal reboots, never recreates")
}

// TestMachineCDPURLReReadsLivePorts (spike.md risk 3): branches remap
// published ports, so resolutions re-read them live — never cached.
func TestMachineCDPURLReReadsLivePorts(t *testing.T) {
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, engine)

	ctx := context.Background()
	first, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	newHost := engine.machines[machineName("ada")].remapPort(guestRelayPort)
	require.NotZero(t, newHost)

	second, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf("ws://127.0.0.1:%d", newHost), second.CDPURL)
	require.NotEqual(t, first.CDPURL, second.CDPURL)
}

// TestMachineRelaySetup (spike.md §1.3): each boot builds the relay binary
// into the guest mount dir once, publishes the relay port, and launches
// the relay in the guest.
func TestMachineRelaySetup(t *testing.T) {
	root := t.TempDir()
	engine := newFakeEngine()
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: root}, engine)

	ctx := context.Background()
	res, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	guestDir := filepath.Join(root, sandboxDirName, "ada", "guest")
	require.FileExists(t, filepath.Join(guestDir, relayBinName), "the relay binary was built into the guest dir")

	ada := engine.machines[machineName("ada")]
	require.Equal(t, 1, ada.execCount("/opt/buddies/cdp-relay"), "the relay is started in the guest")

	port := strings.TrimPrefix(res.CDPURL, "ws://127.0.0.1:")
	require.NotEqual(t, port, strconv.Itoa(guestRelayPort),
		"the CDP URL carries the PUBLISHED host port, not the guest port")

	// A re-boot re-launches the relay but does not rebuild the binary.
	require.NoError(t, sb.Release(ctx, "ada"))
	_, err = sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, 2, ada.execCount("/opt/buddies/cdp-relay"))
}

// TestMachineRelayMissingToolchain: no Go toolchain on the host answers the
// fixed relay refusal (task 2.2's "refusing with a fixed reason").
func TestMachineRelayMissingToolchain(t *testing.T) {
	t.Setenv("PATH", "")
	sb, _, _ := newMachineSandbox(t, MachineConfig{Root: t.TempDir()}, newFakeEngine())
	sb.buildRelay = buildRelayBinary // the real builder, with no `go` on PATH

	_, err := sb.Resolve(context.Background(), "ada")
	require.Error(t, err)
	require.ErrorContains(t, err, MachineRelayRefusal)
}

// TestRegistryMachinePin (task 2.x registry extension): a machine pin
// resolves through the machine implementation when installed, falls back
// to the default when not (the default stays host/display — design D6),
// and the choice is stable per agent.
func TestRegistryMachinePin(t *testing.T) {
	host, display := newStubSandbox(ImplHost), newStubSandbox(ImplDisplay)
	machine := newStubSandbox(ImplMachine)

	pinned := func(string) (string, bool) { return ImplMachine, true }

	t.Run("machine installed", func(t *testing.T) {
		registry := NewRegistry(host, display, pinned, WithMachine(machine))
		res, err := registry.Resolve(context.Background(), "ada")
		require.NoError(t, err)
		require.Equal(t, "/tmp/"+ImplMachine+"/ada.sock", res.SocketPath,
			"the machine pin answers the machine implementation")
	})

	t.Run("machine not installed falls back to default", func(t *testing.T) {
		registry := NewRegistry(host, display, pinned)
		res, err := registry.Resolve(context.Background(), "ada")
		require.NoError(t, err)
		require.Equal(t, "/tmp/"+ImplHost+"/ada.sock", res.SocketPath)
	})

	t.Run("no pin never touches the machine", func(t *testing.T) {
		registry := NewRegistry(host, display, nil, WithMachine(machine))
		res, err := registry.Resolve(context.Background(), "ada")
		require.NoError(t, err)
		require.Equal(t, "/tmp/"+ImplHost+"/ada.sock", res.SocketPath)
	})

	t.Run("close includes the machine", func(t *testing.T) {
		registry := NewRegistry(host, display, nil, WithMachine(machine))
		require.NoError(t, registry.Close(context.Background()))
		require.True(t, machine.closed)
	})
}

// TestProbeMachineAvailability: the probe answers a structured verdict and
// never errors — a pure engine check (spike.md §1.1: never probe /dev/kvm
// by hand). Available verdicts carry no code; unavailable ones do.
func TestProbeMachineAvailability(t *testing.T) {
	av := ProbeMachineAvailability()
	if av.Available {
		require.Empty(t, av.Code)
	} else {
		require.NotEmpty(t, av.Code)
	}
}
