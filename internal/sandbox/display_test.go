package sandbox

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/computeruse"
)

// The display implementation tests (add-sandbox-seam tasks 2.1, 2.2, 2.5):
// lazy per-agent display start, per-agent lease isolation, teardown on
// agent release and host shutdown, and the crash-restart-on-next-use heal —
// all against the fake runner, never a real Xvfb.

// TestDisplayLazyStart pins the lazy rule (design D3): Resolve creates the
// registry row and starts the display exactly once; a second turn reuses
// the running display and daemon.
func TestDisplayLazyStart(t *testing.T) {
	runner, daemon := newFakeRunner(), newRecordingDaemon()
	sb := newDisplaySandbox(t, runner, daemon)

	require.Zero(t, runner.startCount(), "construction starts nothing")

	res, err := sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)

	require.Equal(t, []int{99}, runner.startedNums(), "the first display takes the base number")
	require.Equal(t, []string{"DISPLAY=:99"}, res.DisplayEnv)
	require.Equal(t, filepath.Join(sb.root, sandboxDirName, "ada", computeruse.SocketFileName), res.SocketPath)
	require.NotNil(t, res.Lease)
	inst := sb.instances["ada"]
	require.NotNil(t, inst)
	require.Equal(t, 1, daemon.startCount(inst.manager), "the daemon starts on first use")

	second, err := sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)
	require.Equal(t, res, second, "resolution is stable across turns")
	require.Equal(t, 1, runner.startCount(), "a running display is not restarted")
	require.Equal(t, 2, daemon.startCount(inst.manager), "the daemon start is re-checked per resolve")
}

// TestDisplayTwoAgentsIsolated pins the per-agent instance rule (spec
// sandbox "Two agents resolve to independent sandboxes"): two agents hold
// different displays, sockets, and leases — one's in-flight lease never
// refuses the other.
func TestDisplayTwoAgentsIsolated(t *testing.T) {
	runner, daemon := newFakeRunner(), newRecordingDaemon()
	sb := newDisplaySandbox(t, runner, daemon)

	ctx := context.Background()
	first, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	second, err := sb.Resolve(ctx, "grace")
	require.NoError(t, err)

	require.Equal(t, []int{99, 100}, runner.startedNums(), "each agent takes the next free display number")
	require.NotEqual(t, first.SocketPath, second.SocketPath)
	require.NotEqual(t, first.DisplayEnv, second.DisplayEnv)
	require.NotSame(t, first.Lease, second.Lease, "each instance owns its lease")

	// Lease isolation: both act "concurrently" — neither refuses the other.
	require.NoError(t, first.Lease.Acquire())
	require.NoError(t, second.Lease.Acquire(), "another instance's held lease must never refuse this one")
	err = first.Lease.Acquire()
	require.Error(t, err, "same-instance contention still refuses")
	require.Equal(t, computeruse.BusyRefusal, err.Error())
	first.Lease.Release()
	second.Lease.Release()

	// One daemon manager per agent.
	require.Len(t, daemon.starts, 2)
}

// TestDisplayReleaseTeardown pins the agent-deletion teardown (spec sandbox
// "Agent deletion tears down its display"): Release stops the display,
// removes the runtime directory, and the next Resolve starts a fresh
// instance on the freed number.
func TestDisplayReleaseTeardown(t *testing.T) {
	runner, daemon := newFakeRunner(), newRecordingDaemon()
	sb := newDisplaySandbox(t, runner, daemon)
	root := sb.root

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	dir := filepath.Join(root, sandboxDirName, "ada")

	require.NoError(t, sb.Release(ctx, "ada"))
	require.True(t, runner.proc(99).tornDown, "the display is stopped")
	require.NoDirExists(t, dir, "the runtime directory is removed")

	// The next resolve starts a fresh instance; the number is free again.
	res, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, []int{99, 99}, runner.startedNums(), "the released number is reallocated")
	require.Equal(t, []string{"DISPLAY=:99"}, res.DisplayEnv)
}

// TestDisplayCloseTearsDownAll pins the host-shutdown teardown: Close stops
// every agent's display and removes every runtime directory.
func TestDisplayCloseTearsDownAll(t *testing.T) {
	runner, daemon := newFakeRunner(), newRecordingDaemon()
	sb := newDisplaySandbox(t, runner, daemon)
	root := sb.root

	ctx := context.Background()
	_, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	_, err = sb.Resolve(ctx, "grace")
	require.NoError(t, err)
	require.Len(t, daemon.starts, 2)

	require.NoError(t, sb.Close(ctx))
	require.True(t, runner.proc(99).tornDown)
	require.True(t, runner.proc(100).tornDown)
	require.NoDirExists(t, filepath.Join(root, sandboxDirName, "ada"))
	require.NoDirExists(t, filepath.Join(root, sandboxDirName, "grace"))
}

// TestDisplayCrashRestartOnNextUse pins the next-use heal (task 2.5): a
// display child that exited on its own is replaced by the next Resolve
// instead of answering with a dead instance — and the healed resolution is
// identical: same display number, socket, and lease.
func TestDisplayCrashRestartOnNextUse(t *testing.T) {
	runner, daemon := newFakeRunner(), newRecordingDaemon()
	sb := newDisplaySandbox(t, runner, daemon)

	ctx := context.Background()
	res, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)

	// The display child crashes on its own (no teardown involved).
	runner.proc(99).crash()
	require.True(t, runner.proc(99).HasExited())

	next, err := sb.Resolve(ctx, "ada")
	require.NoError(t, err)
	require.Equal(t, 2, runner.startCount(), "the next use replaces the crashed display")
	require.Equal(t, res, next, "the healed resolution is identical: same display, socket, lease")
}

// TestDisplayStartFailureIsRetriable: a failed display start errors the
// resolve with a readable reason and the next use retries.
func TestDisplayStartFailureIsRetriable(t *testing.T) {
	runner, daemon := newFakeRunner(), newRecordingDaemon()
	sb := newDisplaySandbox(t, runner, daemon)
	runner.failNext = errors.New("no Xvfb")

	_, err := sb.Resolve(context.Background(), "ada")
	require.Error(t, err)
	require.Contains(t, err.Error(), "no Xvfb")
	require.Contains(t, err.Error(), "ada")

	// The next use retries the start.
	res, err := sb.Resolve(context.Background(), "ada")
	require.NoError(t, err)
	require.Equal(t, []string{"DISPLAY=:99"}, res.DisplayEnv)
}

// TestDisplayInvalidAgentID: ids that would escape the runtime-dir layout
// are refused before anything is created or started.
func TestDisplayInvalidAgentID(t *testing.T) {
	runner, daemon := newFakeRunner(), newRecordingDaemon()
	sb := newDisplaySandbox(t, runner, daemon)
	root := sb.root

	for _, id := range []string{"", ".", "..", "../escape", "a/b", `a\b`} {
		_, err := sb.Resolve(context.Background(), id)
		require.Error(t, err, "agent id %q must be refused", id)
		require.Zero(t, runner.startCount(), "nothing starts for a refused id")
	}
	require.NoDirExists(t, filepath.Join(root, sandboxDirName))
}
