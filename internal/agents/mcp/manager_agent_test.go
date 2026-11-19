package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The per-agent connection cache (add-sandbox-seam task 3.1): the display-
// sandbox agents' per-agent adapter children — one cached connection per
// (server, agent), connected lazily, revalidated against the definition, and
// invoked with the same meta-carrying semantics as the supervised shared
// child.

// agentRef is the per-agent adapter definition the tests dial: the resolved
// socket in the argv, like the composition synthesizes it.
func agentRef(socket string) Ref {
	return Ref{
		ServerID: ComputerUseServerID,
		Name:     ComputerUseServerID,
		Conn: Connection{
			Transport: TransportStdio,
			Command:   "/usr/local/bin/buddies",
			Args:      []string{ComputerUseSubcommand, "--socket", socket, "--ready=true"},
		},
	}
}

func TestToolsForAgentCachesPerAgent(t *testing.T) {
	m, conn := newTestManager(t)
	defer m.Close()
	ctx := context.Background()

	// Two agents resolve to two independent children; the same agent
	// resolves to the same cached one.
	first, err := m.ToolsForAgent(ctx, agentRef("/run/a/cua-driver.sock"), "agent-a")
	require.NoError(t, err)
	again, err := m.ToolsForAgent(ctx, agentRef("/run/a/cua-driver.sock"), "agent-a")
	require.NoError(t, err)
	other, err := m.ToolsForAgent(ctx, agentRef("/run/b/cua-driver.sock"), "agent-b")
	require.NoError(t, err)
	require.Len(t, first, 1)
	require.Len(t, again, 1)
	require.Len(t, other, 1)
	require.Equal(t, 2, conn.count(), "one connect per agent, none for the cache hit")

	// The shared server namespace stays untouched: the per-agent entries
	// live under their agent scope.
	_, _, _, ok := m.Status(ComputerUseServerID)
	require.False(t, ok, "no shared entry exists for the per-agent dials")
}

func TestToolsForAgentReconnectsOnDrift(t *testing.T) {
	m, conn := newTestManager(t)
	defer m.Close()
	ctx := context.Background()

	_, err := m.ToolsForAgent(ctx, agentRef("/run/a/cua-driver.sock"), "agent-a")
	require.NoError(t, err)
	require.Equal(t, 1, conn.count())

	// The agent re-resolved onto another sandbox instance: the drifted
	// definition must not serve a stale child.
	_, err = m.ToolsForAgent(ctx, agentRef("/run/a2/cua-driver.sock"), "agent-a")
	require.NoError(t, err)
	require.Equal(t, 2, conn.count(), "the drift reconnects")
	// The stale client's close runs outside the cache lock — wait for it.
	require.Eventually(t, func() bool {
		return conn.clients[0].closed.Load()
	}, time.Second, 5*time.Millisecond, "the stale child's client closes")

	// An identical definition stays cached.
	_, err = m.ToolsForAgent(ctx, agentRef("/run/a2/cua-driver.sock"), "agent-a")
	require.NoError(t, err)
	require.Equal(t, 2, conn.count())
}

func TestToolsForAgentReapsIdle(t *testing.T) {
	m, conn := newTestManager(t, WithIdleTTL(50*time.Millisecond))
	defer m.Close()

	_, err := m.ToolsForAgent(context.Background(), agentRef("/run/a/cua-driver.sock"), "agent-a")
	require.NoError(t, err)
	m.mu.Lock()
	m.entries[key{serverID: ComputerUseServerID, agent: "agent-a"}].lastUsed = time.Now().Add(-time.Hour)
	m.mu.Unlock()
	m.sweepIdle()

	require.True(t, conn.clients[0].closed.Load(), "the idle per-agent child reaps like any unsupervised entry")
	m.mu.Lock()
	_, ok := m.entries[key{serverID: ComputerUseServerID, agent: "agent-a"}]
	m.mu.Unlock()
	require.False(t, ok)
}

func TestToolsForAgentNegativeCacheRetries(t *testing.T) {
	m, conn := newTestManager(t, WithErrorRetry(time.Hour))
	defer m.Close()
	conn.mu.Lock()
	conn.fail = errors.New("spawn failed")
	conn.mu.Unlock()

	_, err := m.ToolsForAgent(context.Background(), agentRef("/run/a/cua-driver.sock"), "agent-a")
	require.Error(t, err)
	// The errored entry is negatively cached: an immediate retry answers the
	// cached failure without another attempt.
	_, err = m.ToolsForAgent(context.Background(), agentRef("/run/a/cua-driver.sock"), "agent-a")
	require.Error(t, err)
	require.Equal(t, 1, conn.count())
}

func TestInvokeForAgentCarriesMetaOnTheWire(t *testing.T) {
	cli := &recordingClient{}
	m := NewMCPManager()
	t.Cleanup(m.Close)
	m.mu.Lock()
	m.entries[key{serverID: ComputerUseServerID, agent: "agent-a"}] = &cacheEntry{
		conn:   &connection{client: cli},
		status: StatusConnected,
	}
	m.mu.Unlock()

	out, err := m.InvokeForAgent(context.Background(), agentRef("/run/a/cua-driver.sock"), "agent-a",
		"click", `{"element":"btn-1"}`,
		map[string]any{"buddies.dev/screenshot-dir": "/ws/scout/sessions/abc/computer"})
	require.NoError(t, err)
	require.NotEmpty(t, out, "the unwrapped payload is the result")

	req, calls := cli.lastCall()
	require.Equal(t, 1, calls)
	require.Equal(t, "click", req.Params.Name)
	argsRaw, jerr := json.Marshal(req.Params.Arguments)
	require.NoError(t, jerr)
	require.JSONEq(t, `{"element":"btn-1"}`, string(argsRaw))
	require.NotNil(t, req.Params.Meta)
	require.Equal(t, "/ws/scout/sessions/abc/computer", req.Params.Meta.AdditionalFields["buddies.dev/screenshot-dir"])
}

func TestInvokeForAgentRefusesUnreadyEntries(t *testing.T) {
	cli := &recordingClient{}
	m := NewMCPManager()
	t.Cleanup(m.Close)

	// No entry: not-ready, nothing reaches the wire.
	_, err := m.InvokeForAgent(context.Background(), agentRef("/run/a/cua-driver.sock"), "agent-a", "click", `{}`, nil)
	require.ErrorContains(t, err, "not ready")
	_, calls := cli.lastCall()
	require.Zero(t, calls)

	// An errored entry answers the same way.
	m.mu.Lock()
	m.entries[key{serverID: ComputerUseServerID, agent: "agent-a"}] = &cacheEntry{
		err: errors.New("spawn failed"), status: StatusError,
	}
	m.mu.Unlock()
	_, err = m.InvokeForAgent(context.Background(), agentRef("/run/a/cua-driver.sock"), "agent-a", "click", `{}`, nil)
	require.ErrorContains(t, err, "not ready")
	_, calls = cli.lastCall()
	require.Zero(t, calls)
}

// recordingClient (invoke_meta_test.go) doubles as the per-agent call's
// recording client: the wire contract is the same _meta-carrying direct
// invoke.
