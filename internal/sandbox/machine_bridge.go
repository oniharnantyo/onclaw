package sandbox

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
)

// The driver bridge (add-machine-sandbox task 2.2): when the machine image
// ships a computer-use driver (MachineConfig.DriverInImage), the guest
// driver listens on guestDriverPort and the sandbox publishes that port to
// the host — but the computeruse adapter child dials a UNIX socket (the
// display sandbox's <dir>/cua-driver.sock layout, unchanged). This tiny
// host-side forwarder bridges them: it listens on the instance's unix
// socket and pumps every accepted connection to the machine's published
// TCP port on loopback. It is INERT for the pinned image (no driver in the
// image → no publish, no bridge, SocketPath empty in the resolution — the
// two-gate rule), and it is the reason the mission's "driver bridge ...
// stays inert for the pinned image" holds: every path that touches it is
// gated on DriverInImage.
//
// The bridge is owned by its instance: started at each boot
// (postBoot → startBridge), closed at idle stop, Release, and Close — the
// same lifecycle the guest relay has, minus surviving restarts (a stop
// kills the guest driver too; the next boot rebuilds both).

// driverBridge is one running forwarder: its unix listener, its in-flight
// connections, and the goroutine bookkeeping to stop cleanly.
type driverBridge struct {
	listener net.Listener
	sockPath string

	mu    sync.Mutex
	conns map[net.Conn]struct{}
	wg    sync.WaitGroup
	done  chan struct{}
	once  sync.Once
}

// startDriverBridge listens on sockPath and forwards every connection to
// tcpAddr (the machine's published driver port, 127.0.0.1:<host port> —
// published ports bind host loopback, the spec's host-process-only
// reachability). A stale socket file from a previous host process is
// removed first (the listener would otherwise refuse the bind).
func startDriverBridge(sockPath, tcpAddr string) (*driverBridge, error) {
	if err := removeStaleSocket(sockPath); err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, err
	}
	b := &driverBridge{
		listener: listener,
		sockPath: sockPath,
		conns:    map[net.Conn]struct{}{},
		done:     make(chan struct{}),
	}
	b.wg.Add(1)
	go b.serve(tcpAddr)
	return b, nil
}

// removeStaleSocket clears a leftover unix socket file from a previous
// host process (the bridge socket lives in the persistent runtime
// directory; the bind refuses a taken path).
func removeStaleSocket(sockPath string) error {
	if err := os.Remove(sockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale driver socket: %w", err)
	}
	return nil
}

// serve accepts until Close. Each accepted connection pumps both
// directions until either side closes.
func (b *driverBridge) serve(tcpAddr string) {
	defer b.wg.Done()
	for {
		conn, err := b.listener.Accept()
		if err != nil {
			return
		}
		b.wg.Add(1)
		go b.forward(conn, tcpAddr)
	}
}

// forward pumps one bridged connection: guest-driver-side bytes flow to
// the adapter and back, exactly as if the driver were local.
func (b *driverBridge) forward(conn net.Conn, tcpAddr string) {
	defer b.wg.Done()

	b.mu.Lock()
	b.conns[conn] = struct{}{}
	b.mu.Unlock()

	upstream, err := net.Dial("tcp", tcpAddr)
	if err != nil {
		conn.Close()
		b.mu.Lock()
		delete(b.conns, conn)
		b.mu.Unlock()
		return
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(upstream, conn)
		_ = upstream.Close()
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(conn, upstream)
		_ = conn.Close()
	}()
	wg.Wait()

	b.mu.Lock()
	delete(b.conns, conn)
	b.mu.Unlock()
}

// Close stops the listener, closes every in-flight connection, and waits
// for the goroutines to drain. Safe to repeat (the idempotent teardown the
// stop paths rely on); it does not remove the socket file — DeleteMachine
// removes the whole runtime directory.
func (b *driverBridge) Close() {
	b.once.Do(func() {
		close(b.done)
		if b.listener != nil {
			_ = b.listener.Close()
		}
		b.mu.Lock()
		for conn := range b.conns {
			_ = conn.Close()
		}
		b.mu.Unlock()
		b.wg.Wait()
	})
}
