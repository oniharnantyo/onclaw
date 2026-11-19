package browseruse

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/chromedp/cdproto/network"
)

// This file is the client-takeover primitive (add-client-takeover design
// D3/D4): a headed Chromium on a throwaway scratch profile that the shell
// opens at a requested URL for a paired gateway workspace, lets a person
// sign in by hand, harvests the full cookie jar in memory over the
// browser-level CDP endpoint, and tears everything down. The shell's client
// bridge (internal/clientbridge) drives it; this file only owns the browser.
// The jar never touches buddies' own disk here: the export reads the live
// browser and hands the in-memory jar straight back to the caller (design
// D4 — no local jar retention; Chromium's own profile-internal store is
// unavoidable, the buddies jar file must not exist at the client).

// Client-takeover terminal outcomes. Exactly one path ends a session:
// Done (harvest), Cancel (refused or withdrawn), or the window closing by
// itself. The bridge maps the sentinels to its fixed reason codes.
var (
	// ErrClientTakeoverCancelled reports the session was cancelled: nothing
	// was exported, nothing was sent.
	ErrClientTakeoverCancelled = errors.New("browser: client takeover cancelled")
	// ErrClientTakeoverAbandoned reports the person closed the browser
	// window (or the process died) before the harvest: nothing was exported,
	// nothing was sent. The bridge answers it the same "cancelled, nothing
	// sent" way.
	ErrClientTakeoverAbandoned = errors.New("browser: client takeover window closed before completion")
	// ErrClientTakeoverEnded reports a Done/Cancel call on a session that
	// already ended another way (double-terminal refusal).
	ErrClientTakeoverEnded = errors.New("browser: client takeover already ended")
)

// clientTakeoverNavTimeout bounds the scratch window's landing navigation,
// the same budget as the headed takeover relaunch's carry-over. A navigation
// that cannot land within it fails the launch: the gateway asked for a
// specific sign-in page, and silently landing on about:blank would strand
// the person.
const clientTakeoverNavTimeout = 15 * time.Second

// newScratchDir creates the takeover's scratch profile directory: a fresh
// random directory under the system temp root, 0700. It never touches the
// local gateway's profiles root, so the per-directory browser lock never
// contends. A var seam so tests can point the directory somewhere
// inspectable (the manager's `now` seam precedent).
var newScratchDir = func() (string, error) {
	return os.MkdirTemp("", "buddies-client-takeover-")
}

// launchClientSession launches the scratch browser and lands it on url. A
// package-level seam exactly like manager.launch: tests stub it to hand back
// a fake session; production points at launchAndNavigate.
var launchClientSession = launchAndNavigate

// launchAndNavigate is the production launcher: Chromium headed on the
// scratch directory (the config's Headless is forced off by the caller),
// navigated to url before the session is handed out. A failed navigation
// tears the browser down and fails the launch — a window left on the wrong
// page is not a session the person can complete.
func launchAndNavigate(ctx context.Context, dir string, cfg Config, url string) (*profileSession, error) {
	s, err := launchChromiumSession(ctx, dir, cfg)
	if err != nil {
		return nil, err
	}
	navCtx, cancel := context.WithTimeout(ctx, clientTakeoverNavTimeout)
	defer cancel()
	s.mu.Lock()
	_, _, err = s.navigate(navCtx, url, true)
	s.mu.Unlock()
	if err != nil {
		_ = s.closeSession()
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("browser: client takeover navigate: %w", err)
	}
	return s, nil
}

// ClientTakeover is one live client-takeover browser session: a headed
// Chromium on a scratch profile with exactly one terminal outcome — Done
// (export the jar), Cancel (refused/withdrawn), or the window closing by
// itself (abandoned). Every terminal path tears the browser down and removes
// the scratch directory; Done and Cancel refuse a second call.
type ClientTakeover struct {
	// session is the underlying profile session from the launcher seam.
	session *profileSession
	// dir is the scratch profile directory, removed at teardown.
	dir string
	// cookiesFn reads every cookie of the live browser over the
	// browser-level endpoint (Storage.getCookies, HttpOnly included). Wired
	// to the browser endpoint at launch; a seam so tests can fake the
	// harvest without Chromium.
	cookiesFn func(ctx context.Context) ([]*network.Cookie, error)
	// exitedFn reports the channel that closes when the Chromium process is
	// reaped. Wired to the owned proc at launch; nil on test stubs without a
	// proc (a stub session is never abandoned).
	exitedFn func() <-chan struct{}
	// onDone receives the session's terminal outcome exactly once, on its
	// own goroutine, async-safe against every other terminal path.
	onDone func(CookieJarFile, error)

	// mu guards the terminal state below. ended latches the first terminal
	// path; endErr records its outcome for late callers (double-terminal
	// refusal returns the first outcome's error, or Ended when the first
	// outcome was a successful harvest).
	mu     sync.Mutex
	ended  bool
	endErr error
}

// LaunchClientTakeover launches a headed Chromium at url on a fresh scratch
// profile and returns once the page has landed; the session stays open for
// the person until Done or Cancel. onDone is invoked exactly once,
// asynchronously, with the terminal outcome: (jar, nil) after a successful
// Done, (nil, ErrClientTakeoverCancelled) after Cancel, (nil,
// ErrClientTakeoverAbandoned) when the window closed by itself, or
// (nil, err) when Done's harvest failed. cfg's Headless is forced off —
// the person must see the sign-in. The scratch profile carries no buddies
// cookie jar (missing jars are not an injection error), and the harvest
// never writes one: the jar moves from the browser endpoint straight into
// the caller's memory (design D4).
func LaunchClientTakeover(ctx context.Context, cfg Config, url string, onDone func(CookieJarFile, error)) (*ClientTakeover, error) {
	dir, err := newScratchDir()
	if err != nil {
		return nil, fmt.Errorf("browser: create client takeover scratch dir: %w", err)
	}
	headed := cfg
	headed.Headless = false
	s, err := launchClientSession(ctx, dir, headed, url)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	c := &ClientTakeover{session: s, dir: dir, onDone: onDone}
	c.cookiesFn = func(callCtx context.Context) ([]*network.Cookie, error) {
		runCtx, cancel := bindCall(s.browserCtx, callCtx)
		defer cancel()
		return browserCookies(runCtx)
	}
	if s.proc != nil {
		exited := s.proc.exited()
		c.exitedFn = func() <-chan struct{} { return exited }
	}
	if onDone != nil {
		go c.watchAbandoned()
	}
	return c, nil
}

// Done exports the full cookie jar from the live browser — HttpOnly cookies
// included, straight from the browser-level endpoint into memory — tears the
// session down, and removes the scratch profile. The export runs while the
// browser is still connected. When the session already ended another way the
// recorded outcome's error is returned (abandoned/cancelled sentinel, or
// ErrClientTakeoverEnded after a successful harvest) and nothing is exported.
func (c *ClientTakeover) Done(ctx context.Context) (CookieJarFile, error) {
	return c.finish(func() (CookieJarFile, error) {
		c.session.mu.Lock()
		alive := c.session.sessionAlive()
		c.session.mu.Unlock()
		if !alive {
			// The person closed the window before finishing: the same
			// outcome as the abandonment watcher, answered deterministically
			// instead of surfacing as a raw CDP connection failure.
			return CookieJarFile{}, ErrClientTakeoverAbandoned
		}
		cookies, err := c.cookiesFn(ctx)
		if err != nil {
			return CookieJarFile{}, fmt.Errorf("browser: client takeover harvest: %w", err)
		}
		return cookiesToJar(cookies), nil
	})
}

// Cancel tears the session down without exporting anything; the onDone
// callback carries ErrClientTakeoverCancelled. Safe to call more than once
// and concurrently with every other terminal path.
func (c *ClientTakeover) Cancel() {
	_, _ = c.finish(func() (CookieJarFile, error) {
		return CookieJarFile{}, ErrClientTakeoverCancelled
	})
}

// watchAbandoned waits for the Chromium process to exit on its own — the
// person closing the window, or a crash — and ends the session as abandoned.
// Sessions without a process handle (test stubs) are never abandoned.
func (c *ClientTakeover) watchAbandoned() {
	if c.exitedFn == nil {
		return
	}
	<-c.exitedFn()
	_, _ = c.finish(func() (CookieJarFile, error) {
		return CookieJarFile{}, ErrClientTakeoverAbandoned
	})
}

// finish is the single terminal gate: it latches the first terminal path,
// computes its outcome, tears the browser down, removes the scratch
// directory, and delivers the outcome to onDone. A second terminal call
// returns the first outcome's error without recomputing anything.
func (c *ClientTakeover) finish(compute func() (CookieJarFile, error)) (CookieJarFile, error) {
	c.mu.Lock()
	if c.ended {
		err := c.endErr
		if err == nil {
			err = ErrClientTakeoverEnded
		}
		c.mu.Unlock()
		return CookieJarFile{}, err
	}
	c.ended = true
	c.mu.Unlock()

	jar, err := compute()
	c.mu.Lock()
	c.endErr = err
	c.mu.Unlock()

	// Teardown is best-effort: the kills are ours either way, and a teardown
	// error must not mask the outcome.
	_ = c.session.closeSession()
	_ = os.RemoveAll(c.dir)

	if c.onDone != nil {
		// On its own goroutine: the callback may take the bridge's locks, and
		// the Done caller may hold some of its own.
		go c.onDone(jar, err)
	}
	return jar, err
}
