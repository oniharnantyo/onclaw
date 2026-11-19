// package main is the guest-side CDP relay (add-machine-sandbox task 2.2,
// spike.md §1.3): smolvm's published ports forward to the GUEST NETWORK
// address, while chromedp/headless-shell hard-binds DevTools to 127.0.0.1
// and modern Chrome ignores --remote-debugging-address — so a published
// port cannot reach CDP directly. This ~30-line relay listens on the guest
// network (0.0.0.0:9223) and forwards to the guest loopback (127.0.0.1:9222);
// the machine sandbox publishes 9223 and the host attaches to the published
// port, which the spike validated end-to-end through an authenticated
// proxy.
//
// The sandbox package embeds THIS FILE's source (go:embed in
// machine_relay.go), writes it into the instance's guest directory and
// cross-compiles it with the host's Go toolchain (GOOS=linux,
// GOARCH=<host arch>, CGO_ENABLED=0) at machine setup; the static binary
// rides the read-only virtio-fs mount into the guest (the spike-validated
// pattern). Keeping the source here — a real package in the module — means
// go build ./... and go vet vet it like any other code; the sandbox only
// ever reads its bytes.
//
// Host and guest architectures must match (spike.md §1.1), so building for
// the host GOARCH is correct on both Apple Silicon and the KVM gateway.
package main

import (
	"io"
	"net"
)

// The relay's fixed endpoints: they match the sandbox package's
// guestRelayPort and guestCDPPort constants (kept literal here — this file
// compiles standalone for the guest and must not import the host package).
const (
	relayListenAddr = "0.0.0.0:9223"
	relayUpstream   = "127.0.0.1:9222"
)

func main() {
	listener, err := net.Listen("tcp", relayListenAddr)
	if err != nil {
		// A second relay (a raced boot) loses the bind and exits silently —
		// the first one serves. Any other failure has the same answer: the
		// relay is a guest daemon, its operator reads the machine logs.
		return
	}
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		go relay(conn)
	}
}

// relay pumps one CDP connection to the guest loopback DevTools endpoint
// until either side closes.
func relay(conn net.Conn) {
	defer conn.Close()
	upstream, err := net.Dial("tcp", relayUpstream)
	if err != nil {
		return
	}
	defer upstream.Close()
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, conn)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, upstream)
		done <- struct{}{}
	}()
	<-done
}
