package browseruse

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/stretchr/testify/require"
)

// takeoverOutcome is one async terminal callback observed by a test.
type takeoverOutcome struct {
	jar CookieJarFile
	err error
}

// stubTakeoverSession returns a profileSession stub without a browser: the
// closer counts teardowns and liveness is caller-controlled, exactly like the
// manager tests' stubbed sessions.
func stubTakeoverSession(closes *int, alive *bool) *profileSession {
	return &profileSession{
		closeFn: func() error { *closes++; return nil },
		aliveFn: func() bool { return *alive },
	}
}

// stubTakeoverLaunch swaps both takeover seams for the test's duration: the
// launcher hands back a stub session (recording the config and URL it got)
// and the scratch directory lands under root. Returns the closes and alive
// handles the stub session carries.
func stubTakeoverLaunch(t *testing.T, root string, launchErr error) (*int, *bool, *string, *Config) {
	t.Helper()
	var (
		closes int
		alive  = true
		seen   string
		gotCfg Config
	)
	prevLaunch := launchClientSession
	launchClientSession = func(_ context.Context, dir string, cfg Config, url string) (*profileSession, error) {
		if launchErr != nil {
			return nil, launchErr
		}
		seen = url
		gotCfg = cfg
		return stubTakeoverSession(&closes, &alive), nil
	}
	prevDir := newScratchDir
	newScratchDir = func() (string, error) {
		return filepath.Join(root, "scratch"), nil
	}
	t.Cleanup(func() {
		launchClientSession = prevLaunch
		newScratchDir = prevDir
	})
	return &closes, &alive, &seen, &gotCfg
}

// waitForOutcome reads one terminal callback, failing the test when none
// arrives: every terminal path must fire onDone exactly once.
func waitForOutcome(t *testing.T, ch <-chan takeoverOutcome) takeoverOutcome {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("terminal callback never arrived")
		return takeoverOutcome{}
	}
}

// assertNoOutcome fails the test when a second terminal callback arrives:
// exactly one outcome ends a session.
func assertNoOutcome(t *testing.T, ch <-chan takeoverOutcome) {
	t.Helper()
	select {
	case got := <-ch:
		t.Fatalf("unexpected terminal callback: jar=%v err=%v", got.jar, got.err)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestClientTakeover_DoneHarvestsInMemory proves the harvest contract end to
// end at the seam level: the launch is forced headed, Done reads the live
// cookies through the browser endpoint seam into memory (HttpOnly included),
// tears the browser down, removes the scratch profile, and — the design D4
// invariant — no buddies jar file ever exists under the scratch root.
func TestClientTakeover_DoneHarvestsInMemory(t *testing.T) {
	root := t.TempDir()
	closes, _, seenURL, gotCfg := stubTakeoverLaunch(t, root, nil)

	callbacks := make(chan takeoverOutcome, 4)
	c, err := LaunchClientTakeover(context.Background(), Config{Headless: true},
		"https://gw.example.com/signin",
		func(jar CookieJarFile, err error) { callbacks <- takeoverOutcome{jar, err} })
	require.NoError(t, err)
	require.Equal(t, "https://gw.example.com/signin", *seenURL)
	require.False(t, gotCfg.Headless, "the client window must be headed regardless of the passed config")

	harvests := 0
	c.mu.Lock()
	c.cookiesFn = func(context.Context) ([]*network.Cookie, error) {
		harvests++
		return []*network.Cookie{
			{Name: "sess", Value: "s3cret", Domain: "gw.example.com", HTTPOnly: true},
		}, nil
	}
	c.mu.Unlock()

	jar, err := c.Done(context.Background())
	require.NoError(t, err)
	require.Len(t, jar.Cookies, 1)
	require.True(t, jar.Cookies[0].HTTPOnly, "the harvest keeps HttpOnly cookies")
	require.Equal(t, 1, harvests)
	require.Equal(t, 1, *closes, "Done tears the browser down exactly once")

	_, statErr := os.Stat(filepath.Join(root, "scratch"))
	require.ErrorIs(t, statErr, os.ErrNotExist, "Done removes the scratch profile")
	requireNoJarFile(t, root)

	out := waitForOutcome(t, callbacks)
	require.NoError(t, out.err)
	require.Len(t, out.jar.Cookies, 1)
	assertNoOutcome(t, callbacks)
}

// TestClientTakeover_DoneDeadWindowAbandoned pins the deterministic mapping:
// a Done racing a person-closed window reports the abandoned sentinel —
// never a raw CDP connection failure — and the harvest never runs.
func TestClientTakeover_DoneDeadWindowAbandoned(t *testing.T) {
	root := t.TempDir()
	closes, alive, _, _ := stubTakeoverLaunch(t, root, nil)

	callbacks := make(chan takeoverOutcome, 4)
	c, err := LaunchClientTakeover(context.Background(), Config{},
		"https://gw.example.com/signin",
		func(jar CookieJarFile, err error) { callbacks <- takeoverOutcome{jar, err} })
	require.NoError(t, err)

	harvests := 0
	c.mu.Lock()
	c.cookiesFn = func(context.Context) ([]*network.Cookie, error) {
		harvests++
		return nil, errors.New("must not be called on a dead browser")
	}
	c.mu.Unlock()
	*alive = false

	jar, err := c.Done(context.Background())
	require.ErrorIs(t, err, ErrClientTakeoverAbandoned)
	require.Empty(t, jar.Cookies)
	require.Zero(t, harvests)
	require.Equal(t, 1, *closes, "the abandoned Done still tears the browser down")
	requireNoJarFile(t, root)

	out := waitForOutcome(t, callbacks)
	require.ErrorIs(t, out.err, ErrClientTakeoverAbandoned)
}

// TestClientTakeover_CancelExportsNothing proves the cancel contract:
// nothing is harvested, the sentinel rides the callback, the browser is torn
// down and the scratch profile removed, and a second Cancel (and a late Done)
// is refused without a second teardown.
func TestClientTakeover_CancelExportsNothing(t *testing.T) {
	root := t.TempDir()
	closes, _, _, _ := stubTakeoverLaunch(t, root, nil)

	callbacks := make(chan takeoverOutcome, 4)
	c, err := LaunchClientTakeover(context.Background(), Config{},
		"https://gw.example.com/signin",
		func(jar CookieJarFile, err error) { callbacks <- takeoverOutcome{jar, err} })
	require.NoError(t, err)

	harvests := 0
	c.mu.Lock()
	c.cookiesFn = func(context.Context) ([]*network.Cookie, error) {
		harvests++
		return nil, errors.New("cancel must not harvest")
	}
	c.mu.Unlock()

	c.Cancel()

	out := waitForOutcome(t, callbacks)
	require.ErrorIs(t, out.err, ErrClientTakeoverCancelled)
	require.Zero(t, harvests, "cancel exports nothing")
	require.Equal(t, 1, *closes)
	_, statErr := os.Stat(filepath.Join(root, "scratch"))
	require.ErrorIs(t, statErr, os.ErrNotExist)

	// Double-terminal refusal: the late calls re-report the first outcome
	// without touching the (already torn down) browser again.
	c.Cancel()
	jar, err := c.Done(context.Background())
	require.ErrorIs(t, err, ErrClientTakeoverCancelled)
	require.Empty(t, jar.Cookies)
	require.Equal(t, 1, *closes)
	assertNoOutcome(t, callbacks)
}

// TestClientTakeover_DoubleDoneRefused pins the double-Done refusal: the
// second Done returns ErrClientTakeoverEnded (the first outcome was a
// successful harvest) and harvests nothing more.
func TestClientTakeover_DoubleDoneRefused(t *testing.T) {
	root := t.TempDir()
	closes, _, _, _ := stubTakeoverLaunch(t, root, nil)

	callbacks := make(chan takeoverOutcome, 4)
	c, err := LaunchClientTakeover(context.Background(), Config{},
		"https://gw.example.com/signin",
		func(jar CookieJarFile, err error) { callbacks <- takeoverOutcome{jar, err} })
	require.NoError(t, err)

	harvests := 0
	c.mu.Lock()
	c.cookiesFn = func(context.Context) ([]*network.Cookie, error) {
		harvests++
		return []*network.Cookie{{Name: "a", Value: "b"}}, nil
	}
	c.mu.Unlock()

	_, err = c.Done(context.Background())
	require.NoError(t, err)
	jar, err := c.Done(context.Background())
	require.ErrorIs(t, err, ErrClientTakeoverEnded)
	require.Empty(t, jar.Cookies)
	require.Equal(t, 1, harvests, "the second Done must not harvest again")
	require.Equal(t, 1, *closes)
}

// TestClientTakeover_AbandonedWindow proves the process-exit watcher: the
// person closing the window ends the session with the abandoned sentinel —
// no export, teardown, scratch profile removed, one callback.
func TestClientTakeover_AbandonedWindow(t *testing.T) {
	root := t.TempDir()
	scratch := filepath.Join(root, "scratch")
	require.NoError(t, os.MkdirAll(scratch, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(scratch, "marker.txt"), []byte("x"), 0o600))
	closes := 0
	aliveTrue := true
	exited := make(chan struct{})
	callbacks := make(chan takeoverOutcome, 4)

	// Constructed directly (not through the launcher seam) so the exited
	// channel is injectable: the watcher starts against it.
	c := &ClientTakeover{
		session: stubTakeoverSession(&closes, &aliveTrue),
		dir:     scratch,
		cookiesFn: func(context.Context) ([]*network.Cookie, error) {
			return nil, errors.New("abandonment must not harvest")
		},
		exitedFn: func() <-chan struct{} { return exited },
		onDone:   func(jar CookieJarFile, err error) { callbacks <- takeoverOutcome{jar, err} },
	}
	go c.watchAbandoned()
	close(exited)

	out := waitForOutcome(t, callbacks)
	require.ErrorIs(t, out.err, ErrClientTakeoverAbandoned)
	require.Equal(t, 1, closes, "abandonment tears the browser down")
	_, statErr := os.Stat(scratch)
	require.ErrorIs(t, statErr, os.ErrNotExist, "abandonment removes the scratch profile")
	requireNoJarFile(t, root)
}

// TestClientTakeover_LaunchFailureCleansScratchDir proves a failed launch
// leaves nothing behind: no session handle and no scratch directory.
func TestClientTakeover_LaunchFailureCleansScratchDir(t *testing.T) {
	root := t.TempDir()
	stubTakeoverLaunch(t, root, errors.New("no browser binary"))

	callbacks := make(chan takeoverOutcome, 4)
	c, err := LaunchClientTakeover(context.Background(), Config{},
		"https://gw.example.com/signin",
		func(jar CookieJarFile, err error) { callbacks <- takeoverOutcome{jar, err} })
	require.Error(t, err)
	require.Nil(t, c)
	assertNoOutcome(t, callbacks)
	requireNoJarFile(t, root)
}

// requireNoJarFile walks root and fails the test when any buddies cookie jar
// file exists anywhere under it: the takeover must never write one (design
// D4 — the harvest moves straight from the browser into memory).
func requireNoJarFile(t *testing.T, root string) {
	t.Helper()
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() && info.Name() == cookieJarName {
			t.Errorf("client takeover wrote a cookie jar file: %s", path)
		}
		return nil
	})
	require.NoError(t, err)
}
