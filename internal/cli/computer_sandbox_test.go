package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/config"
	"github.com/oniharnantyo/buddies/internal/sandbox"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// The lane's sandbox seam (add-sandbox-seam tasks 3.1 + 4.2): the lane
// implements agents.ComputerUseSandbox, the disabled posture unregisters
// everyone (no prompt trace), and the desktop composition answers the host
// resolution's shape — the shared supervised child, nothing injected.

var _ agents.ComputerUseSandbox = (*computerLane)(nil)

func TestComputerLaneSandbox_DisabledUnregistersEveryone(t *testing.T) {
	lane := newComputerLane(fake.New(), configLayoutForTest(t), false)
	ctx := context.Background()

	binding, ok := lane.Binding(ctx, "agent-1")
	require.False(t, ok, "the lane-off posture registers no computer-use tools")
	require.False(t, binding.ScreenOnly)
	require.Nil(t, lane.DisplayEnv(ctx, "agent-1"), "no display env without a resolution")
	require.NoError(t, lane.Ensure(ctx, "agent-1"), "ensure is a no-op on a disabled lane")
}

func TestComputerLaneSandbox_EnabledAnswersHostResolution(t *testing.T) {
	lane := newComputerLane(fake.New(), configLayoutForTest(t), true)
	ctx := context.Background()

	binding, ok := lane.Binding(ctx, "agent-1")
	require.True(t, ok, "the host implementation backs every agent on the desktop")
	require.True(t, binding.Shared, "the supervised shared child serves the tools")
	require.False(t, binding.ScreenOnly, "the host resolution registers today's full surface")

	// Stability: a second read answers the same shape.
	binding2, ok2 := lane.Binding(ctx, "agent-1")
	require.True(t, ok2)
	require.True(t, binding2.Shared)

	// The host resolution injects nothing (task 2.3's byte-identical env).
	require.Nil(t, lane.DisplayEnv(ctx, "agent-1"))
	require.NoError(t, lane.Ensure(ctx, "agent-1"))
}

// recordingSandbox records the Release calls reaching a composed registry's
// implementation (the deletion hook's lane half — spec sandbox "Agent
// deletion tears down its display").
type recordingSandbox struct {
	released []string
}

func (s *recordingSandbox) Resolve(_ context.Context, _ string) (sandbox.Resolution, error) {
	return sandbox.Resolution{}, nil
}

func (s *recordingSandbox) Release(_ context.Context, agentID string) error {
	s.released = append(s.released, agentID)
	return nil
}

func (s *recordingSandbox) Close(_ context.Context) error { return nil }

// TestComputerLaneSandbox_ReleaseSandbox covers the lane's deletion-hook
// half (spec sandbox "Agent deletion tears down its display"): a never-
// composed registry releases nothing, and a composed one releases through
// the implementation that served the agent, with the deleted agent's id —
// the wiring the composition root binds into the agents service.
func TestComputerLaneSandbox_ReleaseSandbox(t *testing.T) {
	ctx := context.Background()

	// A never-composed registry releases nothing: the disabled lane and an
	// agent that never resolved a sandbox both land here — a no-op, never an
	// error.
	idle := newComputerLane(fake.New(), configLayoutForTest(t), false)
	require.NoError(t, idle.releaseSandbox(ctx, "agent-1"))

	// An agent with a resolution is released through the registry with its
	// own id — the implementation that served it stops its per-agent daemon
	// and display.
	lane := newComputerLane(fake.New(), configLayoutForTest(t), true)
	rec := &recordingSandbox{}
	lane.registry = sandbox.NewRegistry(rec, nil, nil)
	_, err := lane.sandboxRegistry(ctx).Resolve(ctx, "agent-1")
	require.NoError(t, err)

	require.NoError(t, lane.releaseSandbox(ctx, "agent-1"))
	require.Equal(t, []string{"agent-1"}, rec.released)

	// A second release is harmless: the registry forgot the agent.
	require.NoError(t, lane.releaseSandbox(ctx, "agent-1"))
	require.Equal(t, []string{"agent-1"}, rec.released)
}

// configLayoutForTest is the lane's resolved layout: the root is the only
// field the sandbox composition reads.
func configLayoutForTest(t *testing.T) config.Layout {
	t.Helper()
	return config.Layout{Root: t.TempDir()}
}
