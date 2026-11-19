package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/oniharnantyo/buddies/internal/browseruse"
)

// The spawn-flag round trip's child half (add-remote-takeover-viewer): the
// streamed takeover selection cannot ride the stored settings — it crosses
// the process boundary Config → argv → parse → Config, exactly like every
// other spawn flag (design D8). The parent half (SystemServerConfig → the
// exact argv) is pinned by the agents/mcp suite; this pins that the same
// argv shape parses back into the child config with every flag intact — the
// literal here mirrors the pinned contract byte-for-byte, new flags appended
// at the end per the argv contract.
func TestBrowserMCPFlagsRoundTrip(t *testing.T) {
	// The argv the supervisor renders for a display-less streaming host with
	// a connected client — the exact shape TestSystemBrowserUseRefMatchesContract
	// pins on the parent side (bool flags in the attached "--flag=value" form;
	// see TestBrowserMCPFalseFlagsRoundTrip for why the attached form is the
	// contract).
	argv := []string{
		"browser-mcp",
		"--browser-dir", "/data/browser",
		"--default-profile", "work",
		"--headless=true",
		"--idle-timeout", "45",
		"--action-timeout", "90",
		"--allow-private=true",
		"--takeover=true",
		"--takeover-via-client=true",
		"--takeover-stream=true",
	}

	cmd := newBrowserMCPCommand()
	var got browseruse.Config
	ran := false
	cmd.Action = func(_ context.Context, c *cli.Command) error {
		ran = true
		got = browserUseChildConfig(c)
		return nil // parsing under test only: no server, no browser lock
	}
	require.NoError(t, cmd.Run(context.Background(), argv))
	require.True(t, ran, "the argv must parse and dispatch")

	require.Equal(t, "/data/browser", got.BrowserDir)
	require.Equal(t, "work", got.DefaultProfile)
	require.True(t, got.Headless)
	require.Equal(t, 45, got.IdleTimeoutSeconds)
	require.Equal(t, 90, got.ActionTimeoutSeconds)
	require.True(t, got.AllowPrivate)
	require.True(t, got.TakeoverAvailable)
	require.True(t, got.TakeoverViaClient)
	require.True(t, got.StreamSelected,
		"the streamed-selection flag rides the same round trip as the other spawn flags")
}

// TestBrowserMCPFlagsDefaultKeepsHeaded pins the flag defaults: a spawn path
// unaware of --takeover-stream (manual/dev spawns) keeps the headed
// resolution — the seam stays unfilled there (design D5's byte-identity
// premise).
func TestBrowserMCPFlagsDefaultKeepsHeaded(t *testing.T) {
	cmd := newBrowserMCPCommand()
	var got browseruse.Config
	cmd.Action = func(_ context.Context, c *cli.Command) error {
		got = browserUseChildConfig(c)
		return nil
	}
	require.NoError(t, cmd.Run(context.Background(), []string{
		"browser-mcp", "--browser-dir", "/data/browser",
	}))
	require.False(t, got.StreamSelected)
	require.True(t, got.TakeoverAvailable, "the takeover flag's manual-spawn default is true")
	require.False(t, got.TakeoverViaClient)
}

// TestBrowserMCPFalseFlagsRoundTrip pins the child half of the false-valued
// spawn flags (add-client-takeover task 5.3 live smoke): the supervisor
// renders bool flags in the attached "--flag=value" form, because urfave/cli
// bools never consume a following token — the separate "--takeover false"
// shape parses as a bare "--takeover" (true) plus a stray "false" positional,
// silently registering the takeover surface no matter what the host
// capability set and the client presence resolved. The literal here is the
// parent's exact argv for "no takeover anywhere".
func TestBrowserMCPFalseFlagsRoundTrip(t *testing.T) {
	argv := []string{
		"browser-mcp",
		"--browser-dir", "/data/browser",
		"--default-profile", "work",
		"--headless=false",
		"--idle-timeout", "45",
		"--action-timeout", "90",
		"--allow-private=false",
		"--takeover=false",
		"--takeover-via-client=false",
		"--takeover-stream=false",
	}

	cmd := newBrowserMCPCommand()
	var got browseruse.Config
	ran := false
	cmd.Action = func(_ context.Context, c *cli.Command) error {
		ran = true
		got = browserUseChildConfig(c)
		return nil
	}
	require.NoError(t, cmd.Run(context.Background(), argv))
	require.True(t, ran, "the argv must parse and dispatch")

	require.False(t, got.Headless, "--headless=false must parse false (the headed relaunch intent)")
	require.False(t, got.AllowPrivate)
	require.False(t, got.TakeoverAvailable, "a display-less host with no client must not register the takeover tools")
	require.False(t, got.TakeoverViaClient, "no connected client must not register the client jar channel")
	require.False(t, got.StreamSelected)
}
