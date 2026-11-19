package sandbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The live machine smoke (add-machine-sandbox task 2.6, the
// live_profile_smoke_test.go guard pattern): it boots a REAL machine
// through the smol SDK and asserts the two endpoints the rest of the
// change rides — CDP attach on host loopback and the machine display's RFB
// upstream — plus the stop/start disk persistence the spec's restart
// scenario rests on. Skipped unless BUDDIES_MACHINE_SANDBOX_LIVE=1, and it
// must SKIP cleanly (never fail) when the host cannot run machines: the
// hermetic suite above is the gate for CI; this is the spike-host evidence.

// TestMachineLive_BootCDPAndRestartPersistence needs a hypervisor, the
// engine's runtime cache (~105 MB on first use, downloaded by the SDK) and
// the pinned image; it deletes the machine it created.
func TestMachineLive_BootCDPAndRestartPersistence(t *testing.T) {
	if os.Getenv("BUDDIES_MACHINE_SANDBOX_LIVE") != "1" {
		t.Skip("live smoke: set BUDDIES_MACHINE_SANDBOX_LIVE=1 to boot a real machine")
	}
	av := ProbeMachineAvailability()
	if !av.Available {
		t.Skipf("live smoke: this host cannot run machines ([%s] %s)", av.Code, av.Reason)
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("live smoke: the guest relay needs the Go toolchain to cross-compile")
	}

	sb := NewMachineSandbox(MachineConfig{
		Root:           t.TempDir(),
		DisplayEnabled: true,
		// DriverInImage stays false: the pinned image ships no driver, so
		// the two-gate contract is exercised for real.
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	t.Cleanup(func() {
		_ = sb.Close(context.Background())
		_ = sb.DeleteMachine(context.Background(), "live-agent")
	})

	// Boot: the resolution carries the guest CDP endpoint and the display
	// upstream, both host-loopback only.
	res, err := sb.Resolve(ctx, "live-agent")
	require.NoError(t, err)
	require.True(t, res.Machine)
	require.True(t, strings.HasPrefix(res.CDPURL, "ws://127.0.0.1:"))
	require.NotEmpty(t, res.DisplayUpstream)
	require.Empty(t, res.SocketPath, "the pinned image ships no driver")

	// CDP attach: the published relay port answers /json/version — the
	// spike's §1.3 path, end to end through our own relay.
	httpURL := "http://" + strings.TrimPrefix(res.CDPURL, "ws://")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Get(httpURL + "/json/version")
	require.NoError(t, err, "guest CDP unreachable through the relay")
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var version map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&version))
	require.Contains(t, version, "Browser", "the endpoint is Chromium DevTools, not something else")

	// Display: the machine's VNC port speaks raw RFB 3.8 (spike.md §1.2).
	conn, err := net.DialTimeout("tcp", res.DisplayUpstream, 5*time.Second)
	require.NoError(t, err)
	banner := make([]byte, 12)
	_, err = conn.Read(banner)
	require.NoError(t, err)
	require.Equal(t, "RFB 003.008\n", string(banner))
	require.NoError(t, conn.Close())

	// Marker in the guest, then stop and boot again: the disk persists
	// (spike.md §1.4) — the restart-persistence contract. /root, not /tmp:
	// the pinned image's guest init clears /tmp at every boot (measured on
	// the spike host — a /tmp marker vanishes across a healthy stop/boot
	// while /root files survive), so /tmp would test the init, not the disk.
	inst := sb.instances["live-agent"]
	require.NotNil(t, inst)
	inst.mu.Lock()
	handle := inst.handle
	inst.mu.Unlock()
	require.NotNil(t, handle)
	require.NoError(t, handle.WriteFile(ctx, "/root/live-marker", []byte("persisted"), 0o644))

	require.NoError(t, sb.Release(ctx, "live-agent"))
	res2, err := sb.Resolve(ctx, "live-agent")
	require.NoError(t, err)
	require.NotEmpty(t, res2.CDPURL)

	inst2 := sb.instances["live-agent"]
	require.NotNil(t, inst2)
	inst2.mu.Lock()
	handle2 := inst2.handle
	inst2.mu.Unlock()
	require.NotNil(t, handle2)
	out, err := handle2.Exec(ctx, []string{"cat", "/root/live-marker"}, false)
	require.NoError(t, err)
	require.Equal(t, "persisted", strings.TrimSpace(out.Stdout),
		"the guest file survived Release (stop) and the re-boot")

	fmt.Println("live machine smoke: CDP at", res.CDPURL, "display at", res.DisplayUpstream)
}
