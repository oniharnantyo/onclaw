package sandbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// Xvfb child lifecycle (add-sandbox-seam design D3): one virtual display
// per display instance, started lazily, owned like every child in this repo
// — own process group (the browseruse launch.go precedent), a
// parent-liveness watchdog, and on Linux the OOM-score inversion that makes
// the display child die before the host under memory pressure. Display
// numbers are allocated by scanning /tmp/.X11-unix for taken X<n> sockets
// and skipping the numbers live instances hold (allocateDisplayNum).

const (
	// xvfbBinName is the Xvfb binary looked up on PATH at start.
	xvfbBinName = "Xvfb"
	// baseDisplayNum is the first display number allocation considers:
	// ephemeral displays live above the conventional local range (:0-:63).
	baseDisplayNum = 99
	// displayGeometry is the bounded default screen (design D3: 1280x800x24,
	// the exploration's OpenBot default).
	displayGeometry = "1280x800x24"
	// xSocketsDir is where running X servers create their X<n> socket files;
	// display allocation scans it for taken numbers.
	xSocketsDir = "/tmp/.X11-unix"
	// xvfbWaitTimeout bounds the post-start wait for the display socket.
	xvfbWaitTimeout = 10 * time.Second
	// xvfbWaitPoll is the socket-existence poll interval.
	xvfbWaitPoll = 100 * time.Millisecond
	// xvfbTerminateGrace is how long SIGTERM teardown waits before SIGKILL.
	xvfbTerminateGrace = 3 * time.Second
	// watchdogInterval is how often the display child's parent-liveness
	// watchdog polls (the repo-wide child-hygiene interval).
	watchdogInterval = 2 * time.Second
)

// startXvfbFn starts one Xvfb child for display <num> (its socket is
// xSocketPath(num)) with dir as the child's working directory, and returns
// its handle once the display is ready. The seam keeps the lifecycle tests
// off a real Xvfb binary.
type startXvfbFn func(ctx context.Context, dir string, num int) (xvfbProc, error)

// xvfbProc is one Xvfb child's handle: the graceful teardown and the
// exited check the lazy restart reads.
type xvfbProc interface {
	// Teardown stops the display child: SIGTERM, SIGKILL after the grace,
	// reap. A child that already died is not an error. Safe to repeat.
	Teardown() error
	// HasExited reports whether the child's process has already exited.
	HasExited() bool
}

// realStartXvfb is the production startXvfbFn: spawn the Xvfb binary on its
// own process group with the OOM inversion applied, wait for the display
// socket, and hand back the watched child.
func realStartXvfb(ctx context.Context, dir string, num int) (xvfbProc, error) {
	bin, err := exec.LookPath(xvfbBinName)
	if err != nil {
		return nil, fmt.Errorf("find %s on PATH: %w", xvfbBinName, err)
	}
	cmd := exec.Command(bin, fmt.Sprintf(":%d", num), "-screen", "0", displayGeometry, "-nolisten", "tcp")
	cmd.Dir = dir
	// The daemon's logs route to the app's stderr like every child's.
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	group, err := startProcGroup(cmd)
	if err != nil {
		return nil, fmt.Errorf("start Xvfb: %w", err)
	}
	// Best-effort OOM inversion: a host that refuses the adjustment (some
	// containers) keeps the child's default score — never a launch failure.
	_ = applyOOMInversion(int(group))
	proc := newXvfbChild(cmd, group)
	if err := waitXSocket(ctx, num); err != nil {
		_ = proc.Teardown()
		return nil, fmt.Errorf("display :%d: %w", num, err)
	}
	return proc, nil
}

// allocateDisplayNum returns the smallest display number from
// baseDisplayNum up that no live instance holds (the taken set) and whose
// /tmp/.X11-unix/X<n> socket does not already exist. A missing socket
// directory — a host that has never run an X server, the fresh-VPS case —
// leaves every number free. The caller serializes allocation under the
// sandbox lock, so two agents never take the same number.
func allocateDisplayNum(taken map[int]bool) int {
	for n := baseDisplayNum; ; n++ {
		if taken[n] {
			continue
		}
		if _, err := os.Stat(xSocketPath(n)); err == nil {
			continue
		}
		return n
	}
}

// xSocketPath is the unix socket file display <num> listens on.
func xSocketPath(num int) string {
	return filepath.Join(xSocketsDir, "X"+strconv.Itoa(num))
}

// waitXSocket polls for the display socket to appear — the readiness signal
// that needs no cooperation from the Xvfb process.
func waitXSocket(ctx context.Context, num int) error {
	deadline := time.Now().Add(xvfbWaitTimeout)
	for {
		if _, err := os.Stat(xSocketPath(num)); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("display socket did not appear within %s", xvfbWaitTimeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(xvfbWaitPoll):
		}
	}
}

// xvfbChild is the real Xvfb handle: the process group, the reaper, and the
// parent-liveness watchdog (the computeruse daemonProc / browseruse
// browserProc pattern). teardown is the single graceful path; the watchdog
// the single crash path — the display never outlives the app.
type xvfbChild struct {
	group     groupHandle
	exited    chan struct{}
	watchCtx  context.Context
	watchStop context.CancelFunc
}

// newXvfbChild wraps a started display child: it starts the reaper goroutine
// that owns cmd.Wait and the crash-path watchdog.
func newXvfbChild(cmd *exec.Cmd, group groupHandle) *xvfbChild {
	p := &xvfbChild{group: group, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait() // any exit status is fine; the kills are ours
		close(p.exited)
	}()
	p.watchCtx, p.watchStop = context.WithCancel(context.Background())
	go p.watchParent()
	return p
}

// HasExited reports whether the display child has already exited.
func (p *xvfbChild) HasExited() bool {
	select {
	case <-p.exited:
		return true
	default:
		return false
	}
}

// Teardown stops the display child gracefully: SIGTERM the group (Xvfb
// exits and drops its socket), SIGKILL whatever outlives the grace, reap.
func (p *xvfbChild) Teardown() error {
	p.watchStop()
	_ = terminateGroup(p.group, 0, xvfbTerminateGrace)
	timer := time.NewTimer(xvfbTerminateGrace)
	defer timer.Stop()
	select {
	case <-p.exited:
	case <-timer.C:
	}
	return nil
}

// watchParent is the crash path: when the app process dies, force-kill the
// display group so no Xvfb outlives the app by more than one interval.
func (p *xvfbChild) watchParent() {
	defer p.watchStop()
	ticker := time.NewTicker(watchdogInterval)
	defer ticker.Stop()
	for {
		select {
		case <-p.watchCtx.Done():
			return
		case <-p.exited:
			return
		case <-ticker.C:
		}
		if !parentDied(os.Getppid()) {
			continue
		}
		_ = forceKillGroup(p.group, 0)
		return
	}
}
