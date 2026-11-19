package agents

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/cloudwego/eino/components/tool"

	"github.com/oniharnantyo/buddies/internal/agents/mcp"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/stretchr/testify/require"
)

// The computer-use registration gate (add-sandbox-seam tasks 3.1 + 3.3,
// design D5/D6, spec computer-use "Sandbox-aware toolset availability" and
// "Desktop-only availability"): the toolset registration consults the
// agent's sandbox RESOLUTION instead of the build tag — registered only
// when a supported implementation can back the resolution, unregistered
// with no prompt trace when none can, and the screen-level surface only on
// display sandboxes. The per-agent adapter child dials the resolved socket,
// and its calls bring the sandbox instance up before reaching it.

// fakeSandboxSeam implements agents' ComputerUseSandbox with canned answers
// and a recorded ensure log.
type fakeSandboxSeam struct {
	binding   ComputerUseBinding
	ok        bool
	env       []string
	ensureErr error

	mu      sync.Mutex
	ensured []string
}

func (f *fakeSandboxSeam) Binding(_ context.Context, _ string) (ComputerUseBinding, bool) {
	return f.binding, f.ok
}

func (f *fakeSandboxSeam) Ensure(_ context.Context, agentID string) error {
	f.mu.Lock()
	f.ensured = append(f.ensured, agentID)
	f.mu.Unlock()
	return f.ensureErr
}

func (f *fakeSandboxSeam) DisplayEnv(_ context.Context, _ string) []string { return f.env }

func (f *fakeSandboxSeam) ensureCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ensured...)
}

// computerSource is the system-server + per-agent tool source the resolution
// type-asserts: the registered computer-use entry, the per-agent surface the
// display bindings dial, and the meta-carrying invoker the wraps route
// through.
type computerSource struct {
	*fakeMetaInvoker
	entries    []mcp.SystemServerEntry
	agentTools map[string][]tool.BaseTool

	mu         sync.Mutex
	sharedSeen []string
	agentSeen  []string
}

func (s *computerSource) SystemServers() []mcp.SystemServerEntry { return s.entries }

func (s *computerSource) Tools(_ context.Context, ref mcp.Ref) ([]tool.BaseTool, error) {
	s.mu.Lock()
	s.sharedSeen = append(s.sharedSeen, ref.ServerID)
	s.mu.Unlock()
	return nil, nil
}

func (s *computerSource) ToolsForAgent(_ context.Context, _ mcp.Ref, agentID string) ([]tool.BaseTool, error) {
	s.mu.Lock()
	s.agentSeen = append(s.agentSeen, agentID)
	s.mu.Unlock()
	return s.agentTools[agentID], nil
}

func (s *computerSource) InvokeForAgent(ctx context.Context, ref mcp.Ref, agentID, name, argsJSON string, meta map[string]any) (string, error) {
	s.mu.Lock()
	s.agentSeen = append(s.agentSeen, agentID)
	s.mu.Unlock()
	return s.fakeMetaInvoker.Invoke(ctx, ref, name, argsJSON, meta)
}

func (s *computerSource) seen() (shared, agent []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sharedSeen...), append([]string(nil), s.agentSeen...)
}

// computerEntry is the registered computer-use system server's entry (the
// spec the supervision option registers when the lane is enabled).
func computerEntry() mcp.SystemServerEntry {
	return mcp.SystemServerEntry{
		Ref:   mcp.Ref{ServerID: mcp.ComputerUseServerID, Name: mcp.ComputerUseServerID},
		OptIn: true,
	}
}

// displayBinding is the composition's display-sandbox answer: the per-agent
// child's argv on the resolved socket, screen-level surface.
func displayBinding(agentID string) ComputerUseBinding {
	return ComputerUseBinding{
		Ref: mcp.Ref{
			ServerID: mcp.ComputerUseServerID,
			Name:     mcp.ComputerUseServerID,
			Conn: mcp.Connection{
				Transport: mcp.TransportStdio,
				Command:   "/usr/local/bin/buddies",
				Args:      []string{mcp.ComputerUseSubcommand, "--socket", fmt.Sprintf("/run/sandbox/%s/cua-driver.sock", agentID), "--ready=true"},
			},
		},
		ScreenOnly: true,
	}
}

// newComputerGateFixture wires a manager with the computer-use entry
// registered, the agent naming it (the opt-in rule), and the given seam —
// the two-gate rule's agent side under test.
func newComputerGateFixture(t *testing.T, seam ComputerUseSandbox, src *computerSource, agentID string) *manager {
	t.Helper()
	m, _ := newWrapManager(t, "scout")
	m.mcpManager = src
	m.computer = seam
	return m
}

func TestResolveMCPTools_ComputerUseHeadlessRegistersNothing(t *testing.T) {
	// The headless host's composition (add-sandbox-seam design D5): the
	// spec may be registered, but no supported implementation can back the
	// agent's resolution — the toolset unregisters with NO prompt trace.
	src := &computerSource{
		fakeMetaInvoker: &fakeMetaInvoker{out: `{"ok":true}`},
		entries:         []mcp.SystemServerEntry{computerEntry()},
	}
	seam := &fakeSandboxSeam{ok: false}
	m := newComputerGateFixture(t, seam, src, "agent-1")

	agent := storeAgent("agent-1")
	tools, err := m.resolveMCPTools(t.Context(), agent, attentionScope{sessionID: "e7238190a1b2c3d4e5f60718293a4b5c"})
	require.NoError(t, err)
	for _, name := range mcpToolNames(t, tools) {
		require.NotContains(t, name, "computer-use",
			"the headless resolution registers no computer-use tools and no prompt fragment")
	}
	shared, agentSeen := src.seen()
	require.Empty(t, shared)
	require.Empty(t, agentSeen)
	require.Empty(t, seam.ensureCalls(), "nothing starts behind a registration that never happened")
}

func TestResolveMCPTools_ComputerUseDisplayBindingRegistersScreenLevel(t *testing.T) {
	// The display-capable server's display-backed resolution: the per-agent
	// child on the resolved socket, and the SCREEN-LEVEL surface only — the
	// window-level targeting tools are withheld rather than
	// registered-and-failing (add-sandbox-seam design D6).
	src := &computerSource{
		fakeMetaInvoker: &fakeMetaInvoker{out: `{"ok":true}`},
		entries:         []mcp.SystemServerEntry{computerEntry()},
		agentTools: map[string][]tool.BaseTool{
			"agent-1": {
				&stubRawTool{name: "list_apps"},
				&stubRawTool{name: "list_windows"},
				&stubRawTool{name: "observe_window"},
				&stubRawTool{name: "kill_app"},
				&stubRawTool{name: "observe_desktop"},
				&stubRawTool{name: "click"},
				&stubRawTool{name: "type"},
			},
		},
	}
	seam := &fakeSandboxSeam{ok: true, binding: displayBinding("agent-1")}
	m := newComputerGateFixture(t, seam, src, "agent-1")

	agent := storeAgent("agent-1")
	tools, err := m.resolveMCPTools(t.Context(), agent, attentionScope{sessionID: "e7238190a1b2c3d4e5f60718293a4b5c"})
	require.NoError(t, err)
	names := mcpToolNames(t, tools)
	require.Contains(t, names, "mcp__computer-use__observe_desktop", "screen-level observe registers")
	require.Contains(t, names, "mcp__computer-use__click", "screen-level act with coordinate addressing registers")
	require.Contains(t, names, "mcp__computer-use__type")
	require.NotContains(t, names, "mcp__computer-use__list_apps", "the window list is withheld")
	require.NotContains(t, names, "mcp__computer-use__list_windows")
	require.NotContains(t, names, "mcp__computer-use__observe_window", "bundle/app targeting is withheld")
	require.NotContains(t, names, "mcp__computer-use__kill_app")

	_, agentSeen := src.seen()
	require.Equal(t, []string{"agent-1"}, agentSeen, "the per-agent surface resolves for this agent only")

	// The invocation brings the sandbox up before reaching the agent's own
	// child, and rides the per-agent invoke with the agent scope.
	_, runErr := tools[0].(tool.InvokableTool).InvokableRun(t.Context(), `{}`)
	require.NoError(t, runErr)
	require.Equal(t, []string{"agent-1"}, seam.ensureCalls(), "the lazy display start rides the first call")
	names2, _, metas := src.fakeMetaInvoker.snapshot()
	require.Len(t, names2, 1)
	require.Len(t, metas, 1)
	require.NotEmpty(t, metas[0][MetaScreenshotDir], "the session-dir stamping rides the per-agent call")
}

func TestResolveMCPTools_ComputerUseDisplayEnsureFailureIsReadable(t *testing.T) {
	// A sandbox that cannot start (no Xvfb, no driver) answers a readable
	// tool error — never a transport smell or a turn failure.
	src := &computerSource{
		fakeMetaInvoker: &fakeMetaInvoker{out: `{"ok":true}`},
		entries:         []mcp.SystemServerEntry{computerEntry()},
		agentTools:      map[string][]tool.BaseTool{"agent-1": {&stubRawTool{name: "click"}}},
	}
	seam := &fakeSandboxSeam{ok: true, binding: displayBinding("agent-1"), ensureErr: fmt.Errorf("start display :99: Xvfb not found")}
	m := newComputerGateFixture(t, seam, src, "agent-1")

	agent := storeAgent("agent-1")
	tools, err := m.resolveMCPTools(t.Context(), agent, attentionScope{sessionID: "e7238190a1b2c3d4e5f60718293a4b5c"})
	require.NoError(t, err)
	require.Len(t, tools, 1)
	_, runErr := tools[0].(tool.InvokableTool).InvokableRun(t.Context(), `{}`)
	require.ErrorContains(t, runErr, "computer sandbox")
	require.ErrorContains(t, runErr, "Xvfb not found")
	_, _, metas := src.fakeMetaInvoker.snapshot()
	require.Empty(t, metas, "the call never reaches the child")
}

func TestResolveMCPTools_ComputerUseSharedBindingKeepsSharedPath(t *testing.T) {
	// The host-backed resolution (the desktop default, and a server with a
	// real display): the supervised shared child serves the tools — the
	// pre-seam path, byte-identical (add-sandbox-seam design D2).
	src := &computerSource{
		fakeMetaInvoker: &fakeMetaInvoker{out: `{"ok":true}`},
		entries:         []mcp.SystemServerEntry{computerEntry()},
	}
	seam := &fakeSandboxSeam{ok: true, binding: ComputerUseBinding{Ref: computerEntry().Ref, Shared: true}}
	m := newComputerGateFixture(t, seam, src, "agent-1")

	agent := storeAgent("agent-1")
	tools, err := m.resolveMCPTools(t.Context(), agent, attentionScope{sessionID: "e7238190a1b2c3d4e5f60718293a4b5c"})
	require.NoError(t, err)
	shared, agentSeen := src.seen()
	require.Equal(t, []string{mcp.ComputerUseServerID}, shared, "the supervised shared child answers")
	require.Empty(t, agentSeen, "no per-agent surface is dialed")
	require.Empty(t, tools, "the shared source's tool table is empty here — the shared PATH ran")
	require.Empty(t, seam.ensureCalls(), "shared resolutions need no ensure")
}

// storeAgent is the minimal agent row the resolution reads.
func storeAgent(id string) store.Agent {
	return store.Agent{ID: id, Slug: "scout", MCPServers: []string{"computer-use"}}
}
