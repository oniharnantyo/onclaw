//go:build !server

package cli

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/services"
)

// TestPairAction_NotImplemented pins the desktop build's pair seam: pairing
// codes are minted by the server binary.
func TestPairAction_NotImplemented(t *testing.T) {
	err := pairAction(context.Background(), nil, nil)
	require.ErrorIs(t, err, ErrPairNotImplemented)
}

func TestRootCommand_Pair_NotImplementedInDesktopBuild(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	cmd := NewRootCommand(&recordingEmitter{}, services.NoBrowser{}, guiShouldNotRun, nil, WithoutSystemBrowserUse())

	err := cmd.Run(context.Background(), []string{services.AppName, "pair"})
	require.ErrorIs(t, err, ErrPairNotImplemented)
}
