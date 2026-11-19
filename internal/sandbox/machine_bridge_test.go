package sandbox

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/computeruse"
	"github.com/stretchr/testify/require"
)

// The driver bridge tests (add-machine-sandbox task 2.6): the bridge is
// unit-tested against a fake guest driver — a plain TCP echo server on
// loopback standing in for the in-guest driver's published port. Hermetic:
// localhost sockets and a temp-dir unix socket only.

// shortTempDir is a socket-friendly temp dir: macOS unix binds fail with
// "invalid argument" once the path crosses the 104-byte sun_path limit,
// which t.TempDir() (prefixed by the long test-runner dir) does. /tmp's
// short path stays under the limit everywhere the unix socket works.
func shortTempDir(t *testing.T) string {
	t.Helper()
	if dir, err := os.MkdirTemp("/tmp", "buddies-bridge-"); err == nil {
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		return dir
	}
	return t.TempDir()
}

// skipUnsupportedGOOS skips the unix-socket tests where they cannot run.
func skipUnsupportedGOOS(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets are not exercised on windows")
	}
}

// echoListener is the fake guest driver: accepts forever, echoes every
// byte back. Returns the listener (caller closes) and the listen address.
func echoListener(t *testing.T) (net.Listener, string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = io.Copy(conn, conn)
				_ = conn.Close()
			}()
		}
	}()
	t.Cleanup(func() {
		_ = l.Close()
		wg.Wait()
	})
	return l, l.Addr().String()
}

// TestDriverBridgeForwarding: a connection to the bridged unix socket
// round-trips through to the guest driver's TCP port — the computeruse
// adapter child's view of the machine is byte-identical to a local socket.
func TestDriverBridgeForwarding(t *testing.T) {
	skipUnsupportedGOOS(t)
	_, tcpAddr := echoListener(t)
	sockPath := filepath.Join(shortTempDir(t), computeruse.SocketFileName)

	bridge, err := startDriverBridge(sockPath, tcpAddr)
	require.NoError(t, err)
	t.Cleanup(bridge.Close)

	conn, err := net.Dial("unix", sockPath)
	require.NoError(t, err)

	_, err = conn.Write([]byte("observe"))
	require.NoError(t, err)
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	buf := make([]byte, 7)
	_, err = io.ReadFull(conn, buf)
	require.NoError(t, err)
	require.Equal(t, "observe", string(buf))
	require.NoError(t, conn.Close())
}

// TestDriverBridgeRemovesStaleSocket: a socket file left by a previous
// host process (the runtime dir persists across restarts) does not block
// the bind.
func TestDriverBridgeRemovesStaleSocket(t *testing.T) {
	skipUnsupportedGOOS(t)
	_, tcpAddr := echoListener(t)
	sockPath := filepath.Join(shortTempDir(t), computeruse.SocketFileName)
	require.NoError(t, os.WriteFile(sockPath, []byte("stale"), 0o644))

	bridge, err := startDriverBridge(sockPath, tcpAddr)
	require.NoError(t, err)
	defer bridge.Close()

	conn, err := net.Dial("unix", sockPath)
	require.NoError(t, err)
	require.NoError(t, conn.Close())
}

// TestDriverBridgeCloseIdempotent: the teardown paths (idle stop, Release,
// Close) may all call Close — repeating it is safe and drains the
// goroutines.
func TestDriverBridgeCloseIdempotent(t *testing.T) {
	skipUnsupportedGOOS(t)
	_, tcpAddr := echoListener(t)
	bridge, err := startDriverBridge(filepath.Join(shortTempDir(t), computeruse.SocketFileName), tcpAddr)
	require.NoError(t, err)

	bridge.Close()
	bridge.Close() // must not panic or hang
}

// TestDriverBridgeCloseBreaksConnections: an in-flight connection is torn
// down with the bridge (the instance's stop path closes the bridge before
// the machine stops).
func TestDriverBridgeCloseBreaksConnections(t *testing.T) {
	skipUnsupportedGOOS(t)
	_, tcpAddr := echoListener(t)
	bridge, err := startDriverBridge(filepath.Join(shortTempDir(t), computeruse.SocketFileName), tcpAddr)
	require.NoError(t, err)

	conn, err := net.Dial("unix", sockPathForBridge(bridge))
	require.NoError(t, err)

	bridge.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	buf := make([]byte, 1)
	_, err = conn.Read(buf)
	require.Error(t, err, "the bridged connection closes with the bridge")
}

// sockPathForBridge reads a bridge's socket path (the test needs it to dial
// before closing).
func sockPathForBridge(b *driverBridge) string { return b.sockPath }
