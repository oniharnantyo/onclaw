package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/capabilities"
	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// The capability and presence threading through the Browser Use spawn-config
// provider (add-host-capabilities task 4.2, add-client-takeover task 4.1):
// the takeover flags are resolved live at every spawn boundary — the base
// takeover flag from the host capability set captured at assembly, the client
// resolution from the connected client's presence — never stored user
// settings. The desktop lane gate (task 4.1) has no cheap unit seam —
// capabilities.Host() reads this process's own build shape, so the
// composition is only falsifiable per host — and carries no new test here;
// the browseruse and agents/mcp suites carry the spec scenarios.

func TestBrowserUseSystemConfig_TakeoverFollowsCaps(t *testing.T) {
	full := capabilities.Derive(capabilities.BuildDesktop, "darwin", true, false, false, false)
	reduced := capabilities.Derive(capabilities.BuildServer, "linux", false, false, false, false)
	require.True(t, full.Has(capabilities.Takeover))
	require.False(t, reduced.Has(capabilities.Takeover))
	// The streamed resolution (add-remote-takeover-viewer task 4.2): the
	// takeover-remote capability rides Derive's own input, independent of
	// the headed pair above.
	require.True(t, capabilities.Derive(capabilities.BuildServer, "linux", false, false, false, true).
		Has(capabilities.TakeoverRemote))

	// noClient assembles the provider over an inert presence service: the
	// pre-client shapes are byte-identical to the caps-only provider.
	noClient := services.NewClientBridgeService(services.Noop{})

	t.Run("the host backs takeover", func(t *testing.T) {
		provider := browserUseSystemConfig(fake.New(), full, noClient)
		cfg, err := provider(context.Background())
		require.NoError(t, err)
		require.True(t, cfg.TakeoverAvailable,
			"the capability decision rides the spawn snapshot")
		require.False(t, cfg.TakeoverViaClient,
			"host capabilities alone never enable the client resolution")
	})

	t.Run("the host cannot back takeover", func(t *testing.T) {
		provider := browserUseSystemConfig(fake.New(), reduced, noClient)
		cfg, err := provider(context.Background())
		require.NoError(t, err)
		require.False(t, cfg.TakeoverAvailable,
			"a display-less host without takeover-remote and without a client must not thread "+
				"the takeover tools into the child — streaming unsupported leaves the toolset "+
				"unregistered with no prompt trace (the two-gate rule, task 4.1)")
		require.False(t, cfg.StreamSelected,
			"streaming is never selected without the takeover-remote capability")
	})

	t.Run("a display-less host with takeover-remote registers the streamed leg", func(t *testing.T) {
		// The registration flip (add-remote-takeover-viewer task 4.1): the
		// streamed begin exists behind the filled selection seam — a
		// display-less begin streams instead of falling through to the headed
		// relaunch — so the takeover toolset registers on the streamed
		// capability alone.
		streaming := capabilities.Derive(capabilities.BuildServer, "linux", false, false, false, true)
		require.True(t, streaming.Has(capabilities.TakeoverRemote))
		provider := browserUseSystemConfig(fake.New(), streaming, noClient)
		cfg, err := provider(context.Background())
		require.NoError(t, err)
		require.True(t, cfg.TakeoverAvailable,
			"the streamed leg registers the takeover toolset on a display-less host")
		require.True(t, cfg.StreamSelected,
			"the begin-time selection seam fills on the takeover-remote capability")
		require.False(t, cfg.TakeoverViaClient,
			"host capabilities alone never enable the client resolution")
	})

	t.Run("a capable client enables the client resolution on a headless host", func(t *testing.T) {
		presence := services.NewClientBridgeService(services.Noop{})
		presence.Announce(context.Background(), true, []string{capabilities.ClientTakeover})
		provider := browserUseSystemConfig(fake.New(), reduced, presence)
		cfg, err := provider(context.Background())
		require.NoError(t, err)
		require.True(t, cfg.TakeoverAvailable,
			"a connected capable client enables the takeover path without any host display")
		require.True(t, cfg.TakeoverViaClient,
			"the client resolution rides the announced capability")
	})

	t.Run("an announced client without the capability enables nothing", func(t *testing.T) {
		presence := services.NewClientBridgeService(services.Noop{})
		presence.Announce(context.Background(), true, []string{"teleport"})
		provider := browserUseSystemConfig(fake.New(), reduced, presence)
		cfg, err := provider(context.Background())
		require.NoError(t, err)
		require.False(t, cfg.TakeoverAvailable)
		require.False(t, cfg.TakeoverViaClient)
	})

	t.Run("a stored takeover key is ignored — it is not a user setting", func(t *testing.T) {
		st := fake.New()
		require.NoError(t, st.ToolSettings().Set(context.Background(),
			services.BrowserSettingsKey,
			`{"headless":false,"takeoverAvailable":false,"takeoverViaClient":true}`))
		provider := browserUseSystemConfig(st, full, noClient)
		cfg, err := provider(context.Background())
		require.NoError(t, err)
		require.False(t, cfg.Headless, "stored user settings still flow through")
		require.True(t, cfg.TakeoverAvailable,
			"the stored document never answers the capability gate")
		require.False(t, cfg.TakeoverViaClient,
			"the stored document never answers the presence gate either")
	})
}
