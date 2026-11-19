package agents

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents/mcp"
	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
	"github.com/oniharnantyo/buddies/internal/workspaces"
)

// The browser sandbox seam (add-machine-sandbox task 2.4, design D2): a
// machine-backed agent's browser-use calls stamp the guest CDP endpoint
// through the call's _meta — the host profile binding is withheld (the
// machine disk owns the state) — while every non-machine agent's meta is
// byte-identical to the pre-machine contract. The attention channel's
// prepare-class calls carry the same machine binding; the delivery calls
// stay on the profile meta (the child rebuilds the machine session from the
// key the prepare call parked).

// fakeBrowserSandbox answers one canned endpoint (ok true) or refuses
// everything (url empty), recording the agent ids it was consulted for.
type fakeBrowserSandbox struct {
	url     string
	asked   []string
	gotMeta bool
}

func (f *fakeBrowserSandbox) BrowserCDP(_ context.Context, agentID string) (string, bool) {
	f.asked = append(f.asked, agentID)
	if f.url == "" {
		return "", false
	}
	return f.url, true
}

// TestWrapSessionDirToolsStampsCDPOnMachineAgents pins the machine-backed
// stamping (task 2.4): the guest CDP endpoint rides MetaCDPURL beside the
// session dir, the host profile-dir binding is withheld (the child treats a
// machine-backed call as machine-only), and the machine resolution is
// consulted per agent.
func TestWrapSessionDirToolsStampsCDPOnMachineAgents(t *testing.T) {
	const (
		slug      = "scout"
		sessionID = "e7238190a1b2c3d4e5f60718293a4b5c"
		endpoint  = "ws://127.0.0.1:39321"
	)
	m, wsRoot := newWrapManager(t, slug)
	bs := &fakeBrowserSandbox{url: endpoint}
	m.browser = bs
	inv := &fakeMetaInvoker{out: `{"ok":true}`}
	m.mcpManager = inv

	wrapped := m.wrapSessionDirTools(mcp.Ref{ServerID: mcp.SystemServerID},
		[]tool.BaseTool{&stubRawTool{name: "navigate"}},
		store.Agent{ID: "agent-1", Slug: slug}, attentionScope{sessionID: sessionID}, nil)
	require.Len(t, wrapped, 1)

	_, err := wrapped[0].(tool.InvokableTool).InvokableRun(context.Background(), `{}`)
	require.NoError(t, err)
	require.Equal(t, []string{"agent-1"}, bs.asked, "the seam is consulted with the agent id")

	_, _, metas := inv.snapshot()
	require.Len(t, metas, 1)
	require.Equal(t, endpoint, metas[0][MetaCDPURL],
		"the meta carries the machine's guest CDP endpoint")
	require.NotContains(t, metas[0], MetaProfileDir,
		"the host profile directory is withheld from a machine-backed call")
	require.NotContains(t, metas[0], MetaProfileName,
		"the profile binding is withheld with it — the parent stamps the state it means")
	require.Equal(t,
		filepath.Join(wsRoot, slug, "sessions", sessionID, workspaces.DirBrowser),
		metas[0][MetaScreenshotDir],
		"the session-dir stamping is unaffected: screenshots still land in the workspace jail")
}

// TestWrapSessionDirToolsNonMachineAgentsKeepTheLocalMeta pins the
// byte-identical contract (task 2.4): a seam that answers ok=false — every
// non-machine agent — stamps nothing new, and today's profile binding rides
// exactly as before.
func TestWrapSessionDirToolsNonMachineAgentsKeepTheLocalMeta(t *testing.T) {
	const (
		slug      = "scout"
		sessionID = "e7238190a1b2c3d4e5f60718293a4b5c"
	)
	m, wsRoot := newWrapManager(t, slug)
	bs := &fakeBrowserSandbox{url: ""} // ok=false: not machine-backed
	m.browser = bs
	inv := &fakeMetaInvoker{out: `{"ok":true}`}
	m.mcpManager = inv

	wrapped := m.wrapSessionDirTools(mcp.Ref{ServerID: mcp.SystemServerID},
		[]tool.BaseTool{&stubRawTool{name: "navigate"}},
		store.Agent{ID: "agent-2", Slug: slug}, attentionScope{sessionID: sessionID}, nil)
	require.Len(t, wrapped, 1)

	_, err := wrapped[0].(tool.InvokableTool).InvokableRun(context.Background(), `{}`)
	require.NoError(t, err)

	_, _, metas := inv.snapshot()
	require.Len(t, metas, 1)
	require.NotContains(t, metas[0], MetaCDPURL, "a non-machine call stamps no cdp endpoint")
	require.Equal(t,
		filepath.Join(wsRoot, slug, workspaces.DirBrowserProfile),
		metas[0][MetaProfileDir],
		"the local profile binding rides unchanged")
}

// TestWrapSessionDirToolsNoBrowserSeamStampsNothing pins the nil-seam
// default (task 2.4): without the WithBrowserSandbox wiring the meta is
// byte-identical to the pre-machine contract — no endpoint, no seam calls.
func TestWrapSessionDirToolsNoBrowserSeamStampsNothing(t *testing.T) {
	const (
		slug      = "scout"
		sessionID = "e7238190a1b2c3d4e5f60718293a4b5c"
	)
	m, _ := newWrapManager(t, slug)
	require.Nil(t, m.browser, "the default manager carries no browser seam")
	bs := &fakeBrowserSandbox{url: "ws://127.0.0.1:39322"}
	// Even a wired-but-never-consulted seam proves the nil check: the
	// resolver closure is nil, so nothing below can run.
	m.browser = nil
	_ = bs

	inv := &fakeMetaInvoker{out: `{"ok":true}`}
	m.mcpManager = inv
	wrapped := m.wrapSessionDirTools(mcp.Ref{ServerID: mcp.SystemServerID},
		[]tool.BaseTool{&stubRawTool{name: "navigate"}},
		store.Agent{ID: "agent-3", Slug: slug}, attentionScope{sessionID: sessionID}, nil)
	_, err := wrapped[0].(tool.InvokableTool).InvokableRun(context.Background(), `{}`)
	require.NoError(t, err)
	_, _, metas := inv.snapshot()
	require.NotContains(t, metas[0], MetaCDPURL)
}

// TestBrowserCDPResolverScopedToTheAgent pins the closure: the resolver
// captures the agent id once — every later call consults the seam for that
// agent, and a nil seam renders nil (the wrap degrades, nothing stamps).
func TestBrowserCDPResolverScopedToTheAgent(t *testing.T) {
	m := newManager(fake.New(), nil, &fakeRegistry{})
	bs := &fakeBrowserSandbox{url: "ws://127.0.0.1:39323"}
	m.browser = bs
	res := m.browserCDPResolver("agent-9")
	require.NotNil(t, res)
	url, ok := res(context.Background())
	require.True(t, ok)
	require.Equal(t, "ws://127.0.0.1:39323", url)
	require.Equal(t, []string{"agent-9"}, bs.asked)

	m.browser = nil
	require.Nil(t, m.browserCDPResolver("agent-9"))
}

// TestChannelBindingMetaCarriesCDP pins the prepare-class channel meta
// (task 2.4): __request_secret on a machine-backed agent carries the CDP
// binding beside the display name — the child reaches the machine's own
// Chromium — while the profile-dir key is withheld; a non-machine answer
// leaves the binding meta exactly as before.
func TestChannelBindingMetaCarriesCDP(t *testing.T) {
	ctx := context.Background()
	endpoint := "ws://127.0.0.1:39324"
	cdp := func(context.Context) (string, bool) { return endpoint, true }

	meta := channelBindingMeta(ctx, "/workspaces/scout/browser-profile", "scout", cdp)
	require.Equal(t, endpoint, meta[MetaCDPURL])
	require.Equal(t, "scout", meta[MetaProfileName])
	require.NotContains(t, meta, MetaProfileDir)

	// ok=false: the profile binding exactly as before.
	off := func(context.Context) (string, bool) { return "", false }
	meta = channelBindingMeta(ctx, "/workspaces/scout/browser-profile", "scout", off)
	require.Equal(t, "/workspaces/scout/browser-profile", meta[MetaProfileDir])
	require.Equal(t, "scout", meta[MetaProfileName])
	require.NotContains(t, meta, MetaCDPURL)

	// nil seam: unchanged profileMeta behavior.
	require.Nil(t, channelBindingMeta(ctx, "", "", nil))
}
