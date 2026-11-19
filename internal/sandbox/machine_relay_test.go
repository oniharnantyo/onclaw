package sandbox

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The relay tests (add-machine-sandbox task 2.6): the embedded source is
// the production relay, so these tests compile it (both cross-compiled for
// the guest like buildRelayBinary does, and for the host so it can actually
// run here) and prove the forwarding contract end-to-end over loopback.
// Hermetic: a temp dir, two loopback ports, the local Go toolchain — no
// engine, no network beyond localhost.

// portTaken reports whether something already listens on the port (the
// relay and its upstream use fixed ports — the guest constants; a busy
// port skips the test rather than flaking).
func portTaken(t *testing.T, port int) bool {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return true
	}
	_ = l.Close()
	return false
}

// TestRelaySourceCrossCompilesForGuest: the production build path —
// GOOS=linux, GOARCH=<host arch>, CGO_ENABLED=0, GOPROXY=off — produces a
// binary from the embedded source (task 2.2's cross-compile contract).
func TestRelaySourceCrossCompilesForGuest(t *testing.T) {
	dst := filepath.Join(t.TempDir(), relayBinName)
	require.NoError(t, buildRelayBinary(dst))
	info, err := os.Stat(dst)
	require.NoError(t, err)
	require.NotZero(t, info.Size())
}

// TestRelayForwardsGuestLoopback (spike.md §1.3): the relay listening on
// 0.0.0.0:9223 reaches a service bound to 127.0.0.1:9222 — the reason it
// exists. Compiled for the HOST so it can run here; the forwarding code is
// GOOS-independent.
func TestRelayForwardsGuestLoopback(t *testing.T) {
	if portTaken(t, guestCDPPort) || portTaken(t, guestRelayPort) {
		t.Skip("a local service already holds 9222 or 9223; the relay test needs both")
	}

	// The fake guest Chromium: DevTools bound to the guest loopback. It
	// keeps accepting (the readiness probe also lands here) and reports
	// every non-empty payload it reads.
	upstream, err := net.Listen("tcp", "127.0.0.1:9222")
	require.NoError(t, err)
	t.Cleanup(func() { _ = upstream.Close() })
	got := make(chan string, 8)
	go func() {
		for {
			conn, err := upstream.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				buf := make([]byte, 16)
				n, _ := conn.Read(buf)
				if n > 0 {
					got <- string(buf[:n])
				}
			}()
		}
	}()

	// The relay, built from the embedded source with the host toolchain.
	dir := t.TempDir()
	src := filepath.Join(dir, "relay.go")
	require.NoError(t, os.WriteFile(src, []byte(relaySource), 0o644))
	bin := filepath.Join(dir, relayBinName)
	build := exec.Command("go", "build", "-o", bin, src)
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=off")
	require.NoError(t, build.Run())

	ctx := exec.Command(bin)
	require.NoError(t, ctx.Start())
	t.Cleanup(func() { _ = ctx.Process.Kill() })

	// Wait for the listener, then connect and prove the round trip.
	require.Eventually(t, func() bool {
		c, err := net.DialTimeout("tcp", "127.0.0.1:9223", 100*time.Millisecond)
		if err != nil {
			return false
		}
		_ = c.Close()
		return true
	}, 5*time.Second, 50*time.Millisecond, "the relay did not start listening")

	conn, err := net.Dial("tcp", "127.0.0.1:9223")
	require.NoError(t, err)
	defer conn.Close()
	_, err = conn.Write([]byte("RFB 003.008\n"))
	require.NoError(t, err)

	select {
	case payload := <-got:
		require.Equal(t, "RFB 003.008\n", payload, "the bytes crossed the relay to the guest loopback")
	case <-time.After(5 * time.Second):
		t.Fatal("the fake DevTools endpoint never received the connection")
	}
}
