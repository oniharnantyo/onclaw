package cli

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/computeruse"
	"github.com/oniharnantyo/buddies/internal/config"
	"github.com/oniharnantyo/buddies/internal/sandbox"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// The machine-backed composition (add-machine-sandbox tasks 2.4/2.5, design
// D2/D5/D6): the lane composes the machine implementation when the host can
// run machines, machines are opt-in per agent through the pin affordance,
// the two-gate rule unregisters computer-use from a driver-less machine's
// agent with no prompt trace, and the machine-backed browser/display
// targets resolve through the same registry. Every test here is hermetic:
// the machine constructor is a recording stub, no engine ever loads.

// stubMachineSandbox is the machine implementation double: it records the
// config it was built with and the agent ids resolved through it, answering
// a canned resolution. DeleteMachine (the confirmed-deletion surface the
// lane's deleteMachine dispatches to — add-machine-sandbox task 2.3) records
// the deleted ids and fails on demand.
type stubMachineSandbox struct {
	cfg     sandbox.MachineConfig
	got     []string
	deleted []string
	delErr  error
	res     sandbox.Resolution
	resBy   map[string]sandbox.Resolution
	err     error
}

func (s *stubMachineSandbox) Resolve(_ context.Context, agentID string) (sandbox.Resolution, error) {
	s.got = append(s.got, agentID)
	if s.err != nil {
		return sandbox.Resolution{}, s.err
	}
	if s.resBy != nil {
		if res, ok := s.resBy[agentID]; ok {
			return res, nil
		}
	}
	return s.res, nil
}

func (s *stubMachineSandbox) DeleteMachine(_ context.Context, agentID string) error {
	s.deleted = append(s.deleted, agentID)
	return s.delErr
}

func (s *stubMachineSandbox) Release(_ context.Context, _ string) error { return nil }
func (s *stubMachineSandbox) Close(_ context.Context) error             { return nil }

// machineLaneForTest builds an enabled lane with the machine tier stubbed:
// available when available is set, the constructor recording into ms. The
// layout is created once per test (the runtime-dir assertions read the same
// root the lane resolves).
func machineLaneForTest(t *testing.T, available bool, ms *stubMachineSandbox, pin sandbox.PinLookup) *computerLane {
	t.Helper()
	return machineLaneForLayout(t, configLayoutForTest(t), available, ms, pin)
}

func machineLaneForLayout(t *testing.T, layout config.Layout, available bool, ms *stubMachineSandbox, pin sandbox.PinLookup) *computerLane {
	t.Helper()
	lane := newComputerLane(fake.New(), layout, true)
	lane.machineAvailable = available
	if ms != nil {
		lane.newMachineSandbox = func(cfg sandbox.MachineConfig) sandbox.Sandbox {
			ms.cfg = cfg
			return ms
		}
	}
	lane.pinEnv = pin
	return lane
}

// pinAll is the env affordance's shape: every agent pinned to impl.
func pinAll(impl string) sandbox.PinLookup {
	return func(string) (string, bool) { return impl, true }
}

// TestSandboxPinFromEnv pins the dev/smoke affordance (tasks 2.4/2.5): the
// env pins every agent to the named implementation; unset — and only unset
// — means no pin at all. It is an environment override, never a settings
// surface, so the lookup is built fresh per lane.
func TestSandboxPinFromEnv(t *testing.T) {
	t.Setenv("BUDDIES_SANDBOX_PIN", "")
	require.Nil(t, sandboxPinFromEnv(), "unset (empty) means no pin — the boot default decides")

	for _, impl := range []string{"host", "display", "machine"} {
		t.Run(impl, func(t *testing.T) {
			t.Setenv("BUDDIES_SANDBOX_PIN", impl)
			pin := sandboxPinFromEnv()
			require.NotNil(t, pin)
			name, ok := pin("any-agent")
			require.True(t, ok)
			require.Equal(t, impl, name, "every agent is pinned to the named implementation")
		})
	}

	t.Run("whitespace is tolerated, unknown names fall through", func(t *testing.T) {
		t.Setenv("BUDDIES_SANDBOX_PIN", "  machine ")
		pin := sandboxPinFromEnv()
		name, ok := pin("a")
		require.True(t, ok)
		require.Equal(t, "machine", name)
	})
}

// TestComputerLaneMachineWorkspaceMount pins the agent-slug join
// (add-machine-sandbox task 2.2, design D2): the composed machine config
// carries the workspace seam, a known agent with a slug resolves the
// per-slug directory under the layout's workspace root (read-write — the
// agent's own working directory), and the honest failure modes — unknown
// agent, row not yet backfilled (empty slug) — mount nothing, no error.
func TestComputerLaneMachineWorkspaceMount(t *testing.T) {
	ctx := context.Background()
	layout := configLayoutForTest(t)
	layout.Workspaces = filepath.Join(layout.Root, "workspaces")
	ms := &stubMachineSandbox{}
	lane := machineLaneForLayout(t, layout, true, ms, pinAll(sandbox.ImplMachine))

	// The composition is lazy: one resolve composes the registry and runs
	// the machine constructor with the config under test.
	_, err := lane.sandboxRegistry(ctx).Resolve(ctx, "agent-1")
	require.NoError(t, err)

	// The composed config carries the seam (nil mounts nothing — the gap
	// this task closes).
	require.NotNil(t, ms.cfg.WorkspaceMount, "the composed machine config carries the workspace seam")

	// A known agent with a slug resolves the right directory, read-write.
	require.NoError(t, lane.st.Agents().Create(ctx, &store.Agent{ID: "agent-1", Name: "One", Slug: "one-slug"}))
	dir, rw, ok := ms.cfg.WorkspaceMount("agent-1")
	require.True(t, ok)
	require.True(t, rw, "the workspace is the agent's own working directory")
	require.Equal(t, filepath.Join(layout.Workspaces, "one-slug"), dir)

	// An unknown agent mounts nothing, no error.
	_, _, ok = ms.cfg.WorkspaceMount("agent-missing")
	require.False(t, ok, "an unknown agent boots without a workspace")

	// A row not yet backfilled (empty slug) mounts nothing.
	require.NoError(t, lane.st.Agents().Create(ctx, &store.Agent{ID: "agent-2", Name: "Two"}))
	_, _, ok = ms.cfg.WorkspaceMount("agent-2")
	require.False(t, ok, "an agent without a slug yet boots without a workspace")
}

// TestComputerLaneMachineComposition pins the composition rule (design D6):
// a host that can run machines composes WithMachine and a machine-pinned
// agent resolves through it; the default stays host — an unpinned agent
// never reaches the machine implementation, and a machine-less host ignores
// the pin entirely.
func TestComputerLaneMachineComposition(t *testing.T) {
	ctx := context.Background()
	ms := &stubMachineSandbox{res: sandbox.Resolution{Machine: true, CDPURL: "ws://127.0.0.1:39401"}}

	// Available: the machine-pinned agent resolves through the machine stub;
	// the composed config carries the layout root, the display enabled (the
	// panel proxy's upstream), and the driver-less pin (this wave's image).
	layout := configLayoutForTest(t)
	lane := machineLaneForLayout(t, layout, true, ms, pinAll(sandbox.ImplMachine))
	res, err := lane.sandboxRegistry(ctx).Resolve(ctx, "agent-1")
	require.NoError(t, err)
	require.Equal(t, []string{"agent-1"}, ms.got)
	require.True(t, res.Machine)
	require.Equal(t, "ws://127.0.0.1:39401", res.CDPURL)
	require.Equal(t, layout.Root, ms.cfg.Root)
	require.True(t, ms.cfg.DisplayEnabled)
	require.False(t, ms.cfg.DriverInImage, "the pinned image ships no computer-use driver")

	// The default stays host (design D6): an unpinned agent never reaches
	// the machine implementation.
	lane2Stub := &stubMachineSandbox{}
	lane2 := machineLaneForTest(t, true, lane2Stub, nil)
	_, err = lane2.sandboxRegistry(ctx).Resolve(ctx, "agent-1")
	require.NoError(t, err)
	require.Empty(t, lane2Stub.got, "the unpinned agent resolves on the boot default, never the machine tier")

	// Unavailable: the machine pin falls back to the boot default — the
	// host implementation answers, the machine constructor never runs.
	unbuilt := &stubMachineSandbox{}
	lane3 := machineLaneForTest(t, false, unbuilt, pinAll(sandbox.ImplMachine))
	_, err = lane3.sandboxRegistry(ctx).Resolve(ctx, "agent-1")
	require.NoError(t, err)
	require.Empty(t, unbuilt.got, "a machine-less host never constructs the machine tier")
}

// TestComputerLaneMachineBindingTwoGate pins the registration two-gate
// (task 2.5, spec machine-sandbox "Tool without guest support is
// unregistered"): the driver-less pinned image unregisters computer-use
// from every machine-pinned agent — no prompt trace — while a driver-capable
// image registers the screen-level surface over the per-agent child on the
// machine's bridged socket. Both answers come from composition constants:
// registration never boots a machine.
func TestComputerLaneMachineBindingTwoGate(t *testing.T) {
	ctx := context.Background()
	layout := configLayoutForTest(t)
	root := layout.Root

	// The pinned image ships no driver: unregistered, and the machine
	// constructor never even ran.
	laneStub := &stubMachineSandbox{}
	lane := machineLaneForLayout(t, layout, true, laneStub, pinAll(sandbox.ImplMachine))
	binding, ok := lane.Binding(ctx, "agent-1")
	require.False(t, ok, "a driver-less machine resolution backs no computer-use tools")
	require.False(t, binding.ScreenOnly)
	require.Nil(t, lane.DisplayEnv(ctx, "agent-1"),
		"machine resolutions carry no host display env — the guest display is not a host DISPLAY")

	// A driver-capable image (cfg.Image override posture): the screen-level
	// surface over the per-agent child, addressed on the machine's bridged
	// socket — the sandbox package's runtime-dir convention.
	lane.machineDriverInImage = true
	binding, ok = lane.Binding(ctx, "agent-1")
	require.True(t, ok, "a driver-capable machine resolution backs the screen-level surface")
	require.True(t, binding.ScreenOnly)
	require.False(t, binding.Shared, "the per-agent child serves it, not the shared daemon")
	socket := filepath.Join(root, "sandbox", "agent-1", computeruse.SocketFileName)
	require.Contains(t, binding.Ref.Conn.Args, "--socket")
	socketIdx := 0
	for i, a := range binding.Ref.Conn.Args {
		if a == "--socket" {
			socketIdx = i + 1
		}
	}
	require.Equal(t, socket, binding.Ref.Conn.Args[socketIdx],
		"the socket is the machine resolution's bridged driver socket path")

	// Registration stays resolve-free even for the driver-capable answer:
	// the machine stub recorded nothing.
	require.Empty(t, laneStub.got, "registration must never boot a machine")
}

// TestComputerLaneMachineEnsureBootsOnDemand pins the lazy start (spec
// machine "Idle machine stops", restart on demand): the machine-pinned
// agent's ensure resolves — boots or restarts — and a resolution failure is
// a readable tool error for the calling turn.
func TestComputerLaneMachineEnsureBootsOnDemand(t *testing.T) {
	ctx := context.Background()
	ms := &stubMachineSandbox{err: errors.New("sandbox: resolve agent \"agent-1\": boot refused")}

	lane := machineLaneForTest(t, true, ms, pinAll(sandbox.ImplMachine))
	err := lane.Ensure(ctx, "agent-1")
	require.Error(t, err, "the boot failure is the tool error the turn renders")
	require.Equal(t, []string{"agent-1"}, ms.got, "ensure resolved — the machine booted on demand")
}

// TestComputerLaneDeleteMachine pins the confirmed machine-deletion path
// (add-machine-sandbox task 2.3, spec machine-sandbox "Machine lifecycle
// bounds"): the lane's deleteMachine reaches the machine implementation's
// DeleteMachine with the agent's id — including when the registry was never
// composed, so a machine created by an earlier host process deletes by name
// — and a machine-less host answers the unavailable error with nothing
// deleted.
func TestComputerLaneDeleteMachine(t *testing.T) {
	ctx := context.Background()

	// Available: the deletion reaches the machine implementation even before
	// any resolve composed the registry — composition happens on demand and
	// must never boot a machine (the stub recorded no resolves).
	ms := &stubMachineSandbox{}
	lane := machineLaneForTest(t, true, ms, pinAll(sandbox.ImplMachine))
	require.NoError(t, lane.deleteMachine(ctx, "agent-1"))
	require.Equal(t, []string{"agent-1"}, ms.deleted)
	require.Empty(t, ms.got, "deletion must never boot a machine")

	// A machine-less host: the unavailable error, nothing recorded.
	unbuilt := &stubMachineSandbox{}
	lane2 := machineLaneForTest(t, false, unbuilt, pinAll(sandbox.ImplMachine))
	err := lane2.deleteMachine(ctx, "agent-1")
	require.ErrorContains(t, err, "machine deletion is not available")
	require.Empty(t, unbuilt.deleted)
}

// TestComputerLaneMachineBrowserAndDisplayTargets pins the machine-backed
// targets riding the same registry (tasks 2.4/3.x): BrowserCDP answers the
// guest CDP endpoint for machine agents and refuses every other shape;
// DisplayTarget answers the panel proxy's upstream on the same terms.
func TestComputerLaneMachineBrowserAndDisplayTargets(t *testing.T) {
	ctx := context.Background()
	ms := &stubMachineSandbox{
		res: sandbox.Resolution{
			Machine:         true,
			CDPURL:          "ws://127.0.0.1:39402",
			DisplayUpstream: "127.0.0.1:39403",
		},
	}
	lane := machineLaneForTest(t, true, ms, pinAll(sandbox.ImplMachine))

	url, ok := lane.BrowserCDP(ctx, "agent-1")
	require.True(t, ok)
	require.Equal(t, "ws://127.0.0.1:39402", url)

	upstream, ok, err := lane.DisplayTarget(ctx, "agent-1")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "127.0.0.1:39403", upstream)

	// A non-machine resolution (a host-pinned agent): both refuse — the
	// browser call rides the local paths, the panel route answers its fixed
	// miss. The machine implementation is never consulted for it.
	before := len(ms.got)
	hostLane := machineLaneForTest(t, true, ms, pinAll(sandbox.ImplHost))
	_, ok = hostLane.BrowserCDP(ctx, "agent-2")
	require.False(t, ok)
	_, ok, err = hostLane.DisplayTarget(ctx, "agent-2")
	require.NoError(t, err)
	require.False(t, ok)
	require.Len(t, ms.got, before, "non-machine agents never reach the machine implementation")

	// A machine resolution whose upstream was not booted by this process:
	// the panel target refuses, the browser endpoint still answers.
	ms.resBy = map[string]sandbox.Resolution{
		"agent-3": {Machine: true, CDPURL: "ws://127.0.0.1:39404"},
	}
	_, ok, err = lane.DisplayTarget(ctx, "agent-3")
	require.NoError(t, err)
	require.False(t, ok)
	url, ok = lane.BrowserCDP(ctx, "agent-3")
	require.True(t, ok)
	require.Equal(t, "ws://127.0.0.1:39404", url)
}
