//go:build !server

package cli

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

// ErrPairNotImplemented reports that device pairing is not part of this
// build: pairing codes are minted by the server binary (the routes and the
// minting host live behind the server build tag).
var ErrPairNotImplemented = fmt.Errorf("pair: device pairing is not implemented in this build")

// pairAction is the desktop build's pair seam: pairing lives in the
// -tags server binary (the serve.go/serve_server.go seam pattern).
func pairAction(_ context.Context, _ *App, _ *cli.Command) error {
	return ErrPairNotImplemented
}
