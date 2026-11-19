package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mark3labs/mcp-go/server"
	"github.com/urfave/cli/v3"

	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/services"
)

// newBrowserMCPCommand returns the "browser-mcp" subcommand: the Browser Use
// system MCP server (design D2) — the same buddies binary speaking MCP over
// stdio. The parent spawns it with every flag set explicitly; the flag
// defaults are only fallbacks. It keeps no network listener and exits when
// its input stream closes, so a dead parent leaves no orphan.
func newBrowserMCPCommand() *cli.Command {
	return &cli.Command{
		Name:  "browser-mcp",
		Usage: "Run the Browser Use MCP server on stdio (spawned by buddies itself)",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:     "browser-dir",
				Usage:    "Browser root directory: profiles/, screenshots/, and the ownership lockfile live under it.",
				Required: true,
			},
			&cli.StringFlag{
				Name:  "default-profile",
				Usage: "Profile used when a tool call names none.",
				Value: "default",
			},
			&cli.BoolFlag{
				Name:  "headless",
				Usage: "Launch Chromium without a window.",
				Value: true,
			},
			&cli.IntFlag{
				Name:  "idle-timeout",
				Usage: "Seconds an idle profile browser survives before the janitor closes it.",
				Value: 120,
			},
			&cli.IntFlag{
				Name:  "action-timeout",
				Usage: "Seconds one tool action may take.",
				Value: 30,
			},
			&cli.BoolFlag{
				Name:  "allow-private",
				Usage: "Permit navigating private and local network addresses.",
				Value: false,
			},
			&cli.BoolFlag{
				Name: "takeover",
				Usage: "Register the display-bound takeover tools (request_takeover and the " +
					"parent's __request_takeover / __begin_takeover channel). Defaults to true so a " +
					"manual/dev spawn keeps the full surface; the production parent always passes " +
					"the flag explicitly, resolved from the host capability set (design D8: every " +
					"flag set explicitly at every spawn).",
				Value: true,
			},
			&cli.BoolFlag{
				Name: "takeover-via-client",
				Usage: "Enable the takeover client resolution (add-client-takeover): __begin_takeover " +
					"accepts mode=client (hold without the headed relaunch) and the " +
					"__client_takeover_deliver jar channel registers. The production parent passes " +
					"the flag explicitly, resolved from the connected client's presence.",
				Value: false,
			},
			&cli.BoolFlag{
				Name: "takeover-stream",
				Usage: "Select the streamed takeover resolution (add-remote-takeover-viewer, design D5): " +
					"__begin_takeover streams the held session to the takeover card instead of relaunching " +
					"it headed, and the child serves the takeover-stream relay socket the host's lane " +
					"adapter dials. The production parent passes the flag explicitly, resolved from the " +
					"host capability set (takeover-remote).",
				Value: false,
			},
		},
		Action: runBrowserMCP,
	}
}

// browserUseChildConfig maps the child command's parsed flags onto the
// server config snapshot (the parse half of the spawn-flag round trip: the
// parent's SystemServerConfig → systemBrowserUseRef argv → these flags →
// this Config; add-remote-takeover-viewer's plumbing rides the same lane as
// every other spawn flag, design D8).
func browserUseChildConfig(cmd *cli.Command) browseruse.Config {
	return browseruse.Config{
		BrowserDir:           cmd.String("browser-dir"),
		DefaultProfile:       cmd.String("default-profile"),
		Headless:             cmd.Bool("headless"),
		IdleTimeoutSeconds:   cmd.Int("idle-timeout"),
		ActionTimeoutSeconds: cmd.Int("action-timeout"),
		AllowPrivate:         cmd.Bool("allow-private"),
		TakeoverAvailable:    cmd.Bool("takeover"),
		TakeoverViaClient:    cmd.Bool("takeover-via-client"),
		StreamSelected:       cmd.Bool("takeover-stream"),
	}
}

// runBrowserMCP serves the Browser Use MCP server on stdio until stdin EOF or
// SIGINT/SIGTERM, then shuts every live profile browser down (cookie jar
// export, Chromium exit) and releases the single-owner lock.
func runBrowserMCP(ctx context.Context, cmd *cli.Command) error {
	cfg := browserUseChildConfig(cmd)
	if cfg.BrowserDir == "" {
		return errors.New("browser-mcp: --browser-dir is required")
	}

	// Single ownership of the browser dir comes before anything else: a live
	// conflict is the startup failure the parent surfaces in the pane.
	releaseLock, err := browseruse.AcquireBrowserLock(cfg.BrowserDir)
	if err != nil {
		return err // printed to stderr by the entrypoint; exit stays nonzero
	}

	srv := browseruse.NewMCPServer(cfg, services.AppVersion)
	stdio := server.NewStdioServer(srv)

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Listen returns on stdin EOF (the standard MCP stdio contract), on a
	// signal, or on a stream error — every path falls through to the same
	// graceful teardown.
	listenErr := stdio.Listen(ctx, os.Stdin, os.Stdout)
	shutdownErr := browseruse.ShutdownAllProfiles()
	// The relay socket is the child's last word on the takeover path
	// (add-remote-takeover-viewer): the listener stops, every attached
	// connection drops, and the socket file is removed so the path never
	// outlives the process that owns the browser dir lock.
	browseruse.CloseStreamRelay()
	if err := releaseLock(); err != nil {
		if shutdownErr == nil {
			shutdownErr = err
		}
	}
	if listenErr != nil && !errors.Is(listenErr, context.Canceled) {
		if shutdownErr != nil {
			return fmt.Errorf("%w; shutdown: %w", listenErr, shutdownErr)
		}
		return listenErr
	}
	return shutdownErr
}
