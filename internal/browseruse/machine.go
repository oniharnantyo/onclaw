package browseruse

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

// The machine-backed browser path (add-machine-sandbox task 2.4, design D2):
// browser sessions for machine-backed agents run against the machine's OWN
// Chromium — the headless-shell inside the guest microVM — instead of a
// host-side Chromium child. Tool semantics are unchanged: the chromedp
// engine simply attaches to the guest's CDP endpoint over host loopback, and
// profile state stays inside the machine's disk (the guest Chromium's own
// profile; no host user-data directory is used, so logins persist in the
// machine disk across restarts — design D2's per-profile model carried
// over).
//
// Attach is the spike's validated recipe (spike.md §1.3): the guest
// Chromium binds DevTools to ITS 127.0.0.1 (headless-shell hard-binds and
// ignores --remote-debugging-address), and smolvm published ports only
// reach guest-network-bound services — so a guest-side relay (0.0.0.0:9223
// → 127.0.0.1:9222, published to host loopback by the sandbox) carries CDP.
// Chromium advertises its webSocketDebuggerUrl as ws://127.0.0.1:9222/... —
// the GUEST's loopback, unreachable from the host — so the discovery
// response's host:port is rewritten to the host-reachable endpoint before
// the allocator dials it (remote.NoModifyURL keeps chromedp from re-reading
// the advertised URL and bypassing the relay again).

// remoteAttachDiscoveryTimeout bounds the /json/version discovery round
// trip against a freshly resolved machine. The sandbox's Resolve has
// already answered (the machine is booted) by the time attach runs, so a
// wedged guest is the only way this waits — and a wedged one must fail the
// launch like any other unattachable browser, not stall the tool call.
const remoteAttachDiscoveryTimeout = launchStepTimeout

// launchRemoteSession attaches the engine to the already-running guest
// Chromium behind cdpURL (the sandbox Resolution.CDPURL shape,
// ws://127.0.0.1:<host port>) and opens the session's single page. There is
// no owned process: the guest's Chromium lives and dies with the machine
// (the sandbox's lifecycle owns it), so teardown cancels the CDP contexts
// and nothing else. Cookie-jar export/inject are deliberately absent — the
// guest profile persists its own state inside the machine disk, and a host
// jar file would be a second, divergent store.
func launchRemoteSession(ctx context.Context, cdpURL string) (*profileSession, error) {
	wsURL, err := resolveRemoteBrowserURL(ctx, cdpURL)
	if err != nil {
		return nil, err
	}

	// The allocator context is backgrounded on purpose, exactly like the
	// local launch: the session must outlive the tool call that attached it,
	// so nothing derives from ctx past this point. The launch budget bounds
	// the anchored steps from the outside instead (callBounded).
	allocCtx, cancelAlloc := remote.NewAllocator(context.Background(), wsURL, remote.NoModifyURL)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)

	attachErr := callBounded(launchStepTimeout, func() error {
		_, err := chromedp.CallBrowser(browserCtx, browser.GetVersion, cdp.Empty{})
		return err
	})
	if attachErr != nil {
		cancelBrowser()
		cancelAlloc()
		return nil, fmt.Errorf("connect to guest chromium: %w", attachErr)
	}

	// The session's single page: one about:blank tab, opened at attach like
	// the local launch opens one at process start — every session has
	// exactly one target.
	pageCtx, cancelPage := chromedp.NewContext(browserCtx)
	openErr := callBounded(launchStepTimeout, func() error {
		return chromedp.Do(pageCtx)
	})
	if openErr != nil {
		cancelPage()
		cancelBrowser()
		cancelAlloc()
		return nil, fmt.Errorf("open page: %w", openErr)
	}

	// Cancels run in the local teardown's order (page, browser, allocator —
	// the tab closes before the connection drops).
	return &profileSession{
		browserCtx: browserCtx,
		pageCtx:    pageCtx,
		closeFn: func() error {
			cancelPage()
			cancelBrowser()
			cancelAlloc()
			return nil
		},
		aliveFn: func() bool {
			return probeSessionAlive(pageCtx)
		},
		// No exportFn: the machine profile keeps its own cookie state inside
		// the machine disk; saveCookieJar is a no-op on a nil exporter.
	}, nil
}

// resolveRemoteBrowserURL discovers the guest Chromium's browser websocket
// endpoint through cdpURL and returns it with the advertised host:port
// rewritten to the host-reachable one. Chromium advertises its own bind
// address (the guest's 127.0.0.1:9222) in webSocketDebuggerUrl; the spike
// validated that chromedp dials exactly that advertised URL, so the rewrite
// is what keeps the dial on the relay (spike.md §1.3).
func resolveRemoteBrowserURL(ctx context.Context, cdpURL string) (string, error) {
	u, err := url.Parse(cdpURL)
	if err != nil {
		return "", fmt.Errorf("browser: bad machine cdp url %q: %w", cdpURL, err)
	}
	if (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" {
		return "", fmt.Errorf("browser: machine cdp url %q is not a ws://host:port endpoint", cdpURL)
	}
	discovery := *u
	discovery.Scheme = "http"
	discovery.Path = "/json/version"

	dctx, cancel := context.WithTimeout(ctx, remoteAttachDiscoveryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, discovery.String(), nil)
	if err != nil {
		return "", fmt.Errorf("browser: machine cdp discovery: %w", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("browser: machine cdp discovery at %s: %w", discovery.String(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("browser: machine cdp discovery at %s: status %d", discovery.String(), resp.StatusCode)
	}
	var payload struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("browser: machine cdp discovery: decode: %w", err)
	}
	advertised, err := url.Parse(payload.WebSocketDebuggerURL)
	if err != nil || advertised.Host == "" {
		return "", fmt.Errorf("browser: machine cdp discovery: no usable webSocketDebuggerUrl")
	}
	// The endpoint path and scheme stay the guest's own answer (the browser
	// target id cannot be guessed); only the host:port moves to the
	// host-reachable endpoint the resolution carried.
	advertised.Host = u.Host
	return advertised.String(), nil
}
