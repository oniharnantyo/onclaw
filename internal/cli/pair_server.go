//go:build server

package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/urfave/cli/v3"
)

// pairAction is the server build's pair seam (add-device-pairing task 2.1,
// spec: pairing code lifecycle): mints a fresh one-time pairing code on the
// already-assembled app and prints its plaintext to the command writer — the
// operator's terminal is the code's only delivery channel; it is never
// logged or listed anywhere else.
func pairAction(ctx context.Context, app *App, cmd *cli.Command) error {
	code, err := app.Store.Devices().MintPairingCode(ctx, time.Now(), pairingCodeTTL)
	if err != nil {
		return fmt.Errorf("pair: mint pairing code: %w", err)
	}
	fmt.Fprintf(cmd.Root().Writer, "%s (expires in %dm)\n", code, int(pairingCodeTTL.Minutes()))
	return nil
}
