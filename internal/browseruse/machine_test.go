package browseruse

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

// The machine-backed browser path (add-machine-sandbox task 2.4): the
// endpoint discovery rewrites the advertised host:port to the host-reachable
// one (the spike's validated recipe — chromedp otherwise dials the guest's
// own 127.0.0.1:9222), the call-level meta binds a session to the guest CDP
// endpoint instead of a local Chromium child, and the takeover arc refuses a
// machine-backed session instead of relaunching a host browser that does not
// exist. Every test here is hermetic: no machine, no real Chromium.

// TestResolveRemoteBrowserURLRewritesTheAdvertisedEndpoint pins the spike's
// recipe (spike.md §1.3): the guest Chromium advertises
// ws://127.0.0.1:9222/devtools/browser/<id> — ITS loopback, unreachable
// from the host — and the discovery response's host:port must move to the
// host-reachable endpoint the resolution carried, with the guest's own
// scheme, path, and browser target id kept verbatim.
func TestResolveRemoteBrowserURLRewritesTheAdvertisedEndpoint(t *testing.T) {
	// The fake discovery endpoint: what a guest relay would answer. The
	// advertised URL deliberately names the GUEST's bind address.
	const advertised = "ws://127.0.0.1:9222/devtools/browser/guest-browser-id"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/json/version") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"Browser":              "HeadlessChrome/158.0.8127.37",
			"webSocketDebuggerUrl": advertised,
		})
	}))
	t.Cleanup(srv.Close)

	// The resolution's CDPURL shape: ws://127.0.0.1:<host port> — the same
	// host:port the test server listens on.
	host := strings.TrimPrefix(srv.URL, "http://")
	cdpURL := "ws://" + host

	wsURL, err := resolveRemoteBrowserURL(context.Background(), cdpURL)
	require.NoError(t, err)
	require.Equal(t, "ws://"+host+"/devtools/browser/guest-browser-id", wsURL,
		"the advertised host:port is rewritten to the host-reachable endpoint; the guest's path is kept")
}

// TestResolveRemoteBrowserURLRejectsNonEndpoints pins the guard: only a
// ws://host:port endpoint is a machine CDP URL — anything else refuses
// before any discovery round trip can run.
func TestResolveRemoteBrowserURLRejectsNonEndpoints(t *testing.T) {
	for _, bad := range []string{
		"",
		"http://127.0.0.1:9222",
		"ws://",
		"nonsense",
		"://missing-scheme",
	} {
		_, err := resolveRemoteBrowserURL(context.Background(), bad)
		require.Error(t, err, "url %q must refuse", bad)
	}
}

// remoteLaunch is the recorded launchRemote seam: it counts attaches per
// CDP URL and hands back stub sessions whose close is counted, so the
// relaunch and dedupe behavior is observable without a machine.
type remoteLaunch struct {
	mu      sync.Mutex
	attache []string
	closes  int32
}

func (r *remoteLaunch) launch(_ context.Context, cdpURL string) (*profileSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attache = append(r.attache, cdpURL)
	return &profileSession{
		closeFn: func() error { r.closes++; return nil },
	}, nil
}

func (r *remoteLaunch) attaches() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.attache...)
}

// TestAcquireRemoteKeysTheSessionByCDPEndpoint pins the machine acquire
// path: the launchRemote seam is consulted with the resolution's CDP URL,
// the session keys by that endpoint (a remap answers under a new key), and
// a repeat acquire reuses the live session without a second attach.
func TestAcquireRemoteKeysTheSessionByCDPEndpoint(t *testing.T) {
	m := newManager()
	rl := &remoteLaunch{}
	m.launchRemote = rl.launch

	const endpoint = "ws://127.0.0.1:39223"
	s, release, err := m.acquireRemote(context.Background(), endpoint, DefaultConfig())
	require.NoError(t, err)
	require.Equal(t, []string{endpoint}, rl.attaches(),
		"the attach runs against the resolution's CDP URL")
	require.Empty(t, s.dir, "no host profile directory — the machine disk owns the state")

	// The live session is reused: no second attach. The acquire hands the
	// session out locked, so the first action releases before the next one.
	release()
	s2, release2, err := m.acquireRemote(context.Background(), endpoint, DefaultConfig())
	require.NoError(t, err)
	require.Same(t, s, s2, "the keyed session is reused")
	require.Equal(t, []string{endpoint}, rl.attaches())
	release2()

	// A remapped endpoint (spike.md risk 3) answers under a new key.
	_, release3, err := m.acquireRemote(context.Background(), "ws://127.0.0.1:39999", DefaultConfig())
	require.NoError(t, err)
	defer release3()
	require.Equal(t, 2, len(rl.attaches()), "a new endpoint attaches a new session")
}

// TestAcquireRemoteSurfacesAttachFailure pins the readable failure: a
// machine whose guest browser cannot be attached fails the acquire with the
// endpoint in the message (the calling tool call renders it).
func TestAcquireRemoteSurfacesAttachFailure(t *testing.T) {
	m := newManager()
	m.launchRemote = func(_ context.Context, _ string) (*profileSession, error) {
		return nil, errors.New("connect to guest chromium: dial refused")
	}
	_, _, err := m.acquireRemote(context.Background(), "ws://127.0.0.1:39224", DefaultConfig())
	require.Error(t, err)
	require.Contains(t, err.Error(), "ws://127.0.0.1:39224")
}

// TestMetaCDPURLBindsTheMachinePath is the resolution table for the
// machine-backed meta (add-machine-sandbox task 2.4): a ws:// meta binds
// the call to the guest endpoint — the profile directory and the profile
// argument are both ignored — and every malformed or absent value leaves
// the local paths in charge.
func TestMetaCDPURLBindsTheMachinePath(t *testing.T) {
	b := &browserTools{cfg: DefaultConfig(), mgr: newManager()}
	b.cfg.BrowserDir = t.TempDir()
	b.cfg.DefaultProfile = "configured"

	const endpoint = "ws://127.0.0.1:39225"
	cases := []struct {
		name    string
		meta    map[string]any
		arg     string
		wantKey string
		wantCDP string
	}{
		{
			name:    "cdp meta binds the machine path, ignoring dir and argument",
			meta:    map[string]any{MetaCDPURL: endpoint, MetaProfileDir: t.TempDir(), MetaProfileName: "scout"},
			arg:     "other",
			wantKey: endpoint,
			wantCDP: endpoint,
		},
		{
			name:    "no meta: named profile path unchanged",
			meta:    nil,
			arg:     "",
			wantKey: "configured",
			wantCDP: "",
		},
		{
			name:    "http meta is not a cdp endpoint: local paths decide",
			meta:    map[string]any{MetaCDPURL: "http://127.0.0.1:9222"},
			wantKey: "configured",
			wantCDP: "",
		},
		{
			name:    "scheme-less meta refuses: local paths decide",
			meta:    map[string]any{MetaCDPURL: "127.0.0.1:9222"},
			wantKey: "configured",
			wantCDP: "",
		},
		{
			name:    "profile dir meta keeps today's binding exactly",
			meta:    map[string]any{MetaProfileDir: "/tmp/somewhere/scout", MetaProfileName: "scout"},
			wantKey: "/tmp/somewhere/scout",
			wantCDP: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mcp.CallToolRequest{Params: mcp.CallToolParams{Name: "navigate", Arguments: map[string]any{"profile": tc.arg}}}
			if tc.meta != nil {
				r.Params.Meta = mcp.NewMetaFromMap(tc.meta)
			}
			prof, err := b.resolveProfile(r, tc.arg)
			require.NoError(t, err)
			require.Equal(t, tc.wantKey, prof.Key)
			require.Equal(t, tc.wantCDP, prof.CDPURL)
		})
	}
}

// TestAcquireForRoutesByResolution pins the router: a machine-backed
// resolution reaches acquireRemote (the launchRemote seam records the
// endpoint), every other resolution reaches the local launcher with the
// profile directory — the pre-machine path byte-identical.
func TestAcquireForRoutesByResolution(t *testing.T) {
	m := newManager()
	rl := &remoteLaunch{}
	m.launchRemote = rl.launch

	localLaunches := 0
	m.launch = func(_ context.Context, dir string, _ Config) (*profileSession, error) {
		localLaunches++
		require.Contains(t, dir, "profiles", "the local launcher receives the profile directory")
		return &profileSession{closeFn: func() error { return nil }}, nil
	}
	b := &browserTools{cfg: DefaultConfig(), mgr: m}
	b.cfg.BrowserDir = t.TempDir()

	// Machine-backed: the attach seam, the endpoint as the key.
	s, release, err := b.acquireFor(context.Background(), profileResolution{Key: "ws://127.0.0.1:39226", CDPURL: "ws://127.0.0.1:39226"})
	require.NoError(t, err)
	release()
	require.Equal(t, []string{"ws://127.0.0.1:39226"}, rl.attaches())
	require.Zero(t, localLaunches, "a machine-backed call never launches a local Chromium")

	// Local: the launcher, keyed by the profile directory.
	s2, release2, err := b.acquireFor(context.Background(), profileResolution{Key: "named"})
	require.NoError(t, err)
	release2()
	require.Len(t, rl.attaches(), 1, "a local call never attaches to a machine")
	require.Equal(t, 1, localLaunches)
	require.NotNil(t, s)
	require.NotNil(t, s2)
}

// TestMachineTakeoverRefusesCleanly pins the takeover guard
// (add-machine-sandbox task 2.4): a machine-backed session has no host
// browser to hand to — the request refuses with a readable error instead of
// parking a takeover that would relaunch a host profile that does not exist.
func TestMachineTakeoverRefusesCleanly(t *testing.T) {
	b := &browserTools{cfg: DefaultConfig(), mgr: newManager()}
	b.cfg.BrowserDir = t.TempDir()

	res := callHandlerMeta(t, b.handleRequestTakeover,
		map[string]any{"reason": "sign-in-blocked"},
		map[string]any{MetaCDPURL: "ws://127.0.0.1:39227", MetaProfileName: "scout"})
	require.True(t, res.IsError, "the machine-backed takeover refuses")
	require.Contains(t, mcpText(t, res), "machine")
}

// mcpText renders a tool result's single text content.
func mcpText(t *testing.T, res mcp.CallToolResult) string {
	t.Helper()
	require.Len(t, res.Content, 1)
	raw, err := json.Marshal(res.Content[0])
	require.NoError(t, err)
	var shaped struct {
		Text string `json:"text"`
	}
	require.NoError(t, json.Unmarshal(raw, &shaped))
	return shaped.Text
}
