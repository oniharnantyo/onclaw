package sandbox

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// The guest relay's build and install (add-machine-sandbox task 2.2,
// spike.md §1.3): the relay source (machine_relay/relay_src.go, embedded
// below) is cross-compiled at machine setup into the instance's guest
// directory with the host's Go toolchain — GOOS=linux, GOARCH=<host arch>
// (host==guest arch, spike.md §1.1), CGO_ENABLED=0 — and the binary rides
// the read-only virtio-fs mount into the guest. This is the
// spike-validated pattern (a static relay binary mounted via virtio-fs);
// the alternatives the task considered — carrying a prebuilt binary in the
// repo, or compiling in-guest (no Go there) — are worse: a committed
// binary rots with the toolchain, and the guest has no compiler.
//
// Offline-refusal note (task 2.1): the repo has no pre-existing
// offline-refusal flag convention (grepped internal/ for
// NO_DOWNLOAD/offline — only MCP OAuth's access_type=offline, unrelated).
// The engine's own SMOLMACHINES_NO_DOWNLOAD=1 refusal is honored as-is: the
// spike measured it as an instant [HYPERVISOR_UNAVAILABLE] failure with an
// empty runtime cache (spike.md §1.4), and nothing here sets or clears it
// — the environment's flag passes through untouched. The relay build
// itself sets GOPROXY=off: the source is stdlib-only, so a build never
// touches the network.

// relayBinName is the relay binary's name in the guest directory and on
// the guest mount.
const relayBinName = "cdp-relay"

// relaySource is machine_relay/relay_src.go's bytes: embedded rather than
// copied so the compiled-in source and the vetted package cannot drift.
//
//go:embed machine_relay/relay_src.go
var relaySource string

// relayBuildTimeout bounds the cross-compile: a stdlib-only single-file
// build finishes in seconds on a warm cache; the bound keeps a cold host
// cache from wedging a Resolve forever.
const relayBuildTimeout = 2 * time.Minute

// ensureRelayBinary builds the relay binary into the instance's guest
// directory if it is not there already. The caller holds inst.mu.
func (s *MachineSandbox) ensureRelayBinary(_ context.Context, inst *machineInstance) error {
	dst := filepath.Join(inst.guestDir, relayBinName)
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	if err := os.MkdirAll(inst.guestDir, 0o755); err != nil {
		return fmt.Errorf("create guest dir: %w", err)
	}
	if err := s.buildRelay(dst); err != nil {
		return err
	}
	return nil
}

// buildRelayBinary cross-compiles the embedded relay source to dst for the
// guest (linux/<host arch>, CGO off, no network). A missing Go toolchain
// answers the fixed relay refusal; every other failure is wrapped.
func buildRelayBinary(dst string) error {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("%w: %v", errors.New(MachineRelayRefusal), err)
	}
	src := dst + ".go"
	if err := os.WriteFile(src, []byte(relaySource), 0o644); err != nil {
		return fmt.Errorf("write relay source: %w", err)
	}
	defer os.Remove(src)

	ctx, cancel := context.WithTimeout(context.Background(), relayBuildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, goBin, "build", "-trimpath", "-o", dst, src)
	cmd.Env = append(os.Environ(),
		"GOOS=linux",
		"GOARCH="+runtime.GOARCH,
		"CGO_ENABLED=0",
		"GOPROXY=off",
	)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build guest relay: %w", err)
	}
	return nil
}
