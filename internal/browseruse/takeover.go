package browseruse

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/mark3labs/mcp-go/mcp"
)

// This file is the browser-takeover handover (design D8): the public
// request_takeover tool (a guarded refusal — the parent host parks the
// attention card), the internal __request_takeover / __begin_takeover /
// __resolve_attention channel tools, and the headed relaunch that hands the
// browser to a person. Held state ends only at resolution or tab close — no
// timeout. The client resolution mode (add-client-takeover) extends
// __begin_takeover: on a client-capable spawn the hold happens without the
// headed relaunch (a remote gateway has no display a person can touch), and
// __client_takeover_deliver accepts the client's harvested cookie jar —
// closing the held session first so its teardown jar export cannot clobber
// the fresh jar written right after it.

// Fixed reason codes for the client-resolution channel answers, in the same
// fixed vocabulary as attention.go's codes: never page state, never free-form
// text.
const (
	// reasonClientResolutionUnsupported refuses mode=client on a spawn whose
	// config did not enable the client resolution (--takeover-via-client).
	reasonClientResolutionUnsupported = "client-resolution-unsupported"
	// reasonInvalidCookieJar refuses a delivered jar that fails validation.
	reasonInvalidCookieJar = "invalid-cookie-jar"
	// reasonStreamUnavailable refuses a streamed begin with nothing to
	// stream: no live session for the profile, a dead browser, or a session
	// already under protection (add-remote-takeover-viewer).
	reasonStreamUnavailable = "stream-unavailable"
)

// takeoverModeStream is the resolution name the streamed begin reports
// (add-remote-takeover-viewer). Unlike the parent-supplied modes, streamed is
// never an argument: the resolution selects it at begin time (design D5).
const takeoverModeStream = "stream"

// maxDeliveredCookies bounds a client-delivered jar: a real login jar stays
// orders of magnitude under this; anything larger is malformed or hostile.
const maxDeliveredCookies = 10000

// The takeover resolution modes of __begin_takeover. The empty mode is the
// host relaunch — the pre-client behavior, kept for parents that do not send
// the mode.
const (
	takeoverModeHost   = "host"
	takeoverModeClient = "client"
)

// takeoverArgs is the internal __request_takeover argument shape.
type takeoverArgs struct {
	Reason  string `json:"reason"`
	Profile string `json:"profile"`
	// URL is where the headed window should land — the page the person must
	// act on, named by the agent. Empty falls back to the session's current
	// page.
	URL string `json:"url"`
}

// beginTakeoverArgs is the internal __begin_takeover argument shape.
type beginTakeoverArgs struct {
	RequestID string `json:"requestID"`
	// Mode selects the resolution site: "host" (or empty) relaunches the
	// profile browser headed; "client" holds the session for the connected
	// client to complete the sign-in on its own machine.
	Mode string `json:"mode,omitempty"`
}

// requestIDArgs is the argument shape of the tools that address a parked
// request by ID (__begin_takeover).
type requestIDArgs struct {
	RequestID string `json:"requestID"`
}

// clientTakeoverDeliverArgs is the internal __client_takeover_deliver
// argument shape. The jar rides the parent's channel from the connected
// client's harvest — the model never sees it.
type clientTakeoverDeliverArgs struct {
	RequestID string        `json:"requestID"`
	Jar       CookieJarFile `json:"jar"`
}

// resolveAttentionArgs is the internal __resolve_attention argument shape.
type resolveAttentionArgs struct {
	RequestID string `json:"requestID"`
	Outcome   string `json:"outcome"`
}

// takeoverReadyResult is the internal channel's takeover-ready receipt.
type takeoverReadyResult struct {
	Status    string `json:"status"` // "ready"
	RequestID string `json:"requestID"`
	Profile   string `json:"profile"`
}

// takeoverActiveResult reports the headed browser took over the session.
type takeoverActiveResult struct {
	Status string `json:"status"` // "active"
	// Resolution names the resolution site when it is not the default host
	// relaunch: "client" for a client-mode hold (add-client-takeover),
	// "stream" for a streamed takeover (add-remote-takeover-viewer).
	// Additive and empty for host begins — the parent only acks the begin.
	Resolution string `json:"resolution,omitempty"`
	// StreamSessionID is the streamed takeover's session id (add-remote-
	// takeover-viewer): the id the WS lane opens with and every input frame
	// carries. Empty on the headed and client paths — their begins involve
	// no stream.
	StreamSessionID string `json:"streamSessionID,omitempty"`
}

// takeoverDeliveredResult reports the client's harvested jar was written into
// the profile.
type takeoverDeliveredResult struct {
	Status string `json:"status"` // "delivered"
}

// attentionResolvedResult reports the attention request ended.
type attentionResolvedResult struct {
	Status string `json:"status"` // "resolved"
}

// requestTakeoverTool builds the public request_takeover schema (design D8).
func requestTakeoverTool() mcp.Tool {
	return mcp.NewTool("request_takeover",
		mcp.WithDescription("Hand the browser to a person: request a headed takeover when sign-in is blocked "+
			"(captcha, SSO, risk checks). The person signs in by hand in the browser window while the session "+
			"stays frozen; the buddies host shows the approval card and drives the handover — invoking this "+
			"tool directly is refused. After they finish, take a fresh snapshot before acting."),
		mcp.WithString("reason", mcp.Required(),
			mcp.Description("Why the handover is needed."),
			mcp.Enum("sign-in-blocked")),
		mcp.WithString("profile", mcp.Description(profileArgDesc)),
		mcp.WithString("url", mcp.Description("Where the headed window lands: the page the person must act on "+
			"(e.g. the blocked login page). Defaults to the session's current page. http/https only.")),
	)
}

// requestTakeoverInternalTool builds the internal __request_takeover channel
// tool: same contract, addressed by the parent host only (design D7).
func requestTakeoverInternalTool() mcp.Tool {
	return mcp.NewTool("__request_takeover",
		mcp.WithDescription("Internal buddies host channel: park a browser takeover for the person's "+
			"approval. Invoked only by the buddies host; never by the model."),
		mcp.WithString("reason", mcp.Required(),
			mcp.Description("Why the handover is needed."),
			mcp.Enum("sign-in-blocked")),
		mcp.WithString("profile", mcp.Description(profileArgDesc)),
		mcp.WithString("url", mcp.Description("Where the headed window lands; defaults to the session's current page.")),
	)
}

// beginTakeoverTool builds the internal __begin_takeover channel tool.
func beginTakeoverTool() mcp.Tool {
	return mcp.NewTool("__begin_takeover",
		mcp.WithDescription("Internal buddies host channel: relaunch the parked takeover's profile browser "+
			"headed and focused, and hold the session for the person. Invoked only by the buddies host; "+
			"never by the model."),
		mcp.WithString("requestID", mcp.Required(),
			mcp.Description("The requestID returned by the ready receipt.")),
		mcp.WithString("mode", mcp.Description("How the takeover resolves: host (default) relaunches headed "+
			"on this machine; client holds the session for the connected client to complete the sign-in "+
			"on its own machine (only on spawns with the client resolution enabled).")),
	)
}

// clientTakeoverDeliverTool builds the internal __client_takeover_deliver
// channel tool (add-client-takeover).
func clientTakeoverDeliverTool() mcp.Tool {
	return mcp.NewTool("__client_takeover_deliver",
		mcp.WithDescription("Internal buddies host channel: write the connected client's harvested cookie jar "+
			"into the parked takeover's profile, closing the held session first so its stale teardown "+
			"export cannot clobber the fresh jar. Invoked only by the buddies host; never by the model."),
		mcp.WithString("requestID", mcp.Required(),
			mcp.Description("The requestID returned by the ready receipt.")),
		mcp.WithObject("jar", mcp.Required(),
			mcp.Description("The harvested cookie jar: {\"cookies\":[{name, value, domain, path, expires, "+
				"secure, httpOnly, sameSite}]}. The full browser-level export, HttpOnly cookies included.")),
	)
}

// resolveAttentionTool builds the internal __resolve_attention channel tool.
func resolveAttentionTool() mcp.Tool {
	return mcp.NewTool("__resolve_attention",
		mcp.WithDescription("Internal buddies host channel: end an attention request (secret protection or "+
			"takeover hold) without filling anything. Invoked only by the buddies host; never by the model."),
		mcp.WithString("requestID", mcp.Required(),
			mcp.Description("The requestID of the attention request.")),
		mcp.WithString("outcome", mcp.Required(),
			mcp.Description("How the person's attention ended."),
			mcp.Enum("completed", "cancelled", "expired")),
	)
}

// handleTakeover is the public tool's handler: a guarded refusal, always.
func (b *browserTools) handleTakeover(_ context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return errResult(errors.New(takeoverGuard)), nil
}

// handleRequestTakeover parks a takeover request for the parent host. The
// profile must exist: a live session or an on-disk profile directory — a
// bound profile always qualifies, because the resolution seam creates its
// directory on demand (design D4 of add-per-agent-browser-profiles). An
// explicit url names the headed window's landing page; an invalid one
// refuses the request — silently ignoring it would land the person
// somewhere else. The parked entry carries the sessions key (the bound
// directory when bound) so the relaunch opens the right browser; the echo's
// Profile field is the display name.
func (b *browserTools) handleRequestTakeover(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args takeoverArgs
	if err := req.BindArguments(&args); err != nil {
		return errResult(fmt.Errorf("browser: bad arguments: %w", err)), nil
	}
	if args.Reason != "sign-in-blocked" {
		return errResult(fmt.Errorf("browser: reason must be sign-in-blocked, got %q", args.Reason)), nil
	}
	prof, err := b.resolveProfile(req, args.Profile)
	if err != nil {
		return errResult(err), nil
	}
	if prof.CDPURL != "" {
		// A machine-backed session has no host browser to hand to
		// (add-machine-sandbox task 2.4): the headed relaunch would target a
		// host profile directory that does not exist, and a client-delivered
		// jar would land beside — never inside — the guest profile. Refuse at
		// request time with the fixed guard, the same refusal a person-facing
		// takeover gives when it cannot run.
		return errResult(errors.New("browser: takeover runs on the gateway's own browser; this profile's browser runs inside the agent's machine")), nil
	}
	if err := b.mgr.profileExists(b.cfg.BrowserDir, prof.Key); err != nil {
		return renderResult(secretUnavailable(reasonProfileMissing), nil)
	}
	if args.URL != "" {
		if _, err := validateNavigateURL(ctx, args.URL, b.allowPrivate()); err != nil {
			return errResult(fmt.Errorf("browser: invalid takeover url: %w", err)), nil
		}
	}
	id := newRequestID()
	b.mgr.parkAttention(&attentionRequest{ID: id, Kind: attentionTakeover, Profile: prof.Key, URL: args.URL})
	return renderResult(takeoverReadyResult{Status: "ready", RequestID: id, Profile: prof.Name}, nil)
}

// handleBeginTakeover resolves the parked takeover per the requested mode:
// the host mode (default) relaunches the profile browser headed and focused,
// invalidates the session's refs and snapshot, and holds the session — every
// public tool refuses until __resolve_attention or tab close. The client mode
// (add-client-takeover) holds without any relaunch: a remote gateway has no
// display a person can touch, so the connected client completes the sign-in
// on its own machine and delivers the jar through __client_takeover_deliver.
func (b *browserTools) handleBeginTakeover(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args beginTakeoverArgs
	if err := req.BindArguments(&args); err != nil {
		return errResult(fmt.Errorf("browser: bad arguments: %w", err)), nil
	}
	if args.RequestID == "" {
		return errResult(errors.New("browser: requestID is required for __begin_takeover")), nil
	}
	switch args.Mode {
	case "", takeoverModeHost, takeoverModeClient:
	default:
		return errResult(fmt.Errorf("browser: mode must be host or client, got %q", args.Mode)), nil
	}
	entry, ok := b.mgr.findAttention(args.RequestID)
	if !ok || entry.Kind != attentionTakeover {
		return errResult(errors.New(inertRefusal)), nil
	}
	if args.Mode == takeoverModeClient {
		return b.beginClientTakeover(args.RequestID, entry)
	}
	// The streamed resolution (add-remote-takeover-viewer, design D5): the
	// selection seam decides at begin time — a display-less host advertising
	// takeover-remote streams the held session instead of relaunching it
	// headed. The seam is nil (never streamed) until the wiring fills it, so
	// the headed path below runs byte-identical to the pre-stream behavior.
	if b.streamSelected != nil && b.streamSelected() {
		return b.beginStreamTakeover(args.RequestID, entry)
	}
	s, release, err := b.mgr.relaunchHeaded(ctx, b.cfg.BrowserDir, entry.Profile, b.cfg, entry.URL)
	if err != nil {
		// The takeover cannot happen: end the request so the channel goes
		// inert and the parent can surface the fallback.
		b.mgr.dropAttention(args.RequestID)
		return renderResult(channelFailedResult{Status: "failed", ReasonCode: reasonRelaunchFailed}, nil)
	}
	// A relaunch is a fresh session: refs and the snapshot cache died with the
	// old browser, and the held mark is the only state on the new one.
	s.holdSession(args.RequestID)
	release()
	return renderResult(takeoverActiveResult{Status: "active"}, nil)
}

// beginClientTakeover holds the parked takeover without the headed relaunch
// (add-client-takeover): the live session stays exactly as it is, frozen for
// the person, and the connected client drives the sign-in on its own machine.
// A spawn without the client resolution answers the fixed refusal — the
// parent's spawn snapshot and this child's can disagree across a presence
// flip until the next idle-boundary respawn.
func (b *browserTools) beginClientTakeover(requestID string, entry *attentionRequest) (*mcp.CallToolResult, error) {
	if !b.cfg.TakeoverViaClient {
		return renderResult(channelFailedResult{Status: "failed", ReasonCode: reasonClientResolutionUnsupported}, nil)
	}
	// No relaunch, no close: the held mark is the only state that changes on
	// the live session. A profile without a live session (on-disk only)
	// holds nothing — the delivery writes the jar and the next launch injects
	// it (the inject-before-first-use contract).
	b.mgr.holdProfileSession(entry.Profile, requestID)
	return renderResult(takeoverActiveResult{Status: "active", Resolution: takeoverModeClient}, nil)
}

// beginStreamTakeover starts the streamed takeover over the held session's
// own CDP connection (add-remote-takeover-viewer, design D1): no relaunch —
// the live session is held frozen for the person and its screen streams to
// the takeover card, the person's pointer and keys driving the real page.
// The begin result carries the stream session id (task 1.1's pinned result
// shape); the parent hands it to the WS lane. A begin with nothing to stream
// (no live session, a dead browser, a protected session) ends the request
// with the fixed failure receipt — the parent surfaces the fallback, exactly
// like a failed relaunch.
func (b *browserTools) beginStreamTakeover(requestID string, entry *attentionRequest) (*mcp.CallToolResult, error) {
	// The relay listener binds before the first stream session exists
	// (add-remote-takeover-viewer): the host's lane reaches the child's
	// sessions only through the socket, so a begin that cannot offer the
	// socket is a takeover that cannot be watched — it fails with the same
	// fixed receipt as a stream with nothing to stream, keeping the
	// "an existing session is always attachable" invariant. The listener
	// stays bound for the child's process lifetime once started.
	if err := b.mgr.ensureStreamRelay(b.cfg.BrowserDir); err != nil {
		b.mgr.dropAttention(requestID)
		return renderResult(channelFailedResult{Status: "failed", ReasonCode: reasonStreamUnavailable}, nil)
	}
	st, err := b.mgr.streamForTakeover(entry.Profile, requestID, entry.URL)
	if err != nil {
		// The takeover cannot happen: end the request so the channel goes
		// inert and the parent can surface the fallback. The hold (if any was
		// armed) is released with the stream.
		b.mgr.dropAttention(requestID)
		return renderResult(channelFailedResult{Status: "failed", ReasonCode: reasonStreamUnavailable}, nil)
	}
	return renderResult(takeoverActiveResult{
		Status:          "active",
		Resolution:      takeoverModeStream,
		StreamSessionID: st.id,
	}, nil)
}

// handleClientTakeoverDeliver writes the client's harvested jar into the
// parked takeover's profile (add-client-takeover). Ordering is the invariant:
// the held session is closed FIRST — its teardown would otherwise re-export
// the stale jar over the fresh one — and the fresh jar is written second, so
// the next session launch injects it (inject-before-first-use). The attention
// entry stays parked: the parent resolves the takeover right after the
// delivery receipt. A session that died since the begin (the person closed
// the local window, a crash) still delivers — the jar write is what matters.
func (b *browserTools) handleClientTakeoverDeliver(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args clientTakeoverDeliverArgs
	if err := req.BindArguments(&args); err != nil {
		return errResult(fmt.Errorf("browser: bad arguments: %w", err)), nil
	}
	if args.RequestID == "" {
		return errResult(errors.New("browser: requestID is required for __client_takeover_deliver")), nil
	}
	entry, ok := b.mgr.findAttention(args.RequestID)
	if !ok || entry.Kind != attentionTakeover {
		return errResult(errors.New(inertRefusal)), nil
	}
	if err := ValidateDeliveredJar(args.Jar); err != nil {
		return renderResult(channelFailedResult{Status: "failed", ReasonCode: reasonInvalidCookieJar}, nil)
	}
	// Close the held session (its saveCookieJar writes the stale jar — that is
	// expected and immediately overwritten), then write the fresh jar. No
	// locks across the write: the manager helper releases before the write so
	// the file work never runs under session or registry mutexes.
	b.mgr.closeForDelivery(entry.Profile)
	dir, err := ProfileDir(b.cfg.BrowserDir, entry.Profile)
	if err != nil {
		return renderResult(nil, err)
	}
	if err := writeCookieJar(dir, args.Jar); err != nil {
		return renderResult(nil, err)
	}
	return renderResult(takeoverDeliveredResult{Status: "delivered"}, nil)
}

// ValidateDeliveredJar checks the client-delivered jar: non-empty, within the
// cookie cap, and every cookie carries a name and a value. Domain and path
// are optional (they default through the CDP param shape at inject time).
// Exported so the gateway's jar route pre-guards with the exact rule the
// child enforces — a delivery that would fail there must not cost the round
// trip.
func ValidateDeliveredJar(jar CookieJarFile) error {
	if len(jar.Cookies) == 0 {
		return errors.New("browser: delivered jar carries no cookies")
	}
	if len(jar.Cookies) > maxDeliveredCookies {
		return fmt.Errorf("browser: delivered jar carries %d cookies, over the %d cap", len(jar.Cookies), maxDeliveredCookies)
	}
	for _, c := range jar.Cookies {
		if c.Name == "" || c.Value == "" {
			return errors.New("browser: delivered jar carries a cookie without a name or value")
		}
	}
	return nil
}

// handleResolveAttention ends an attention request: the held or protection
// state clears, and any parked request releases without filling. Unknown or
// expired request IDs answer the inert refusal.
func (b *browserTools) handleResolveAttention(_ context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args resolveAttentionArgs
	if err := req.BindArguments(&args); err != nil {
		return errResult(fmt.Errorf("browser: bad arguments: %w", err)), nil
	}
	if args.Outcome != "completed" && args.Outcome != "cancelled" && args.Outcome != "expired" {
		return errResult(fmt.Errorf("browser: outcome must be completed, cancelled, or expired, got %q", args.Outcome)), nil
	}
	if !b.mgr.resolveAttention(args.RequestID) {
		return errResult(errors.New(inertRefusal)), nil
	}
	return renderResult(attentionResolvedResult{Status: "resolved"}, nil)
}

// profileExists reports whether the profile is usable for a takeover: a live
// session, or an on-disk profile directory from earlier use.
func (m *manager) profileExists(browserDir, name string) error {
	m.mu.Lock()
	_, live := m.sessions[name]
	m.mu.Unlock()
	if live {
		return nil
	}
	dir, err := ProfileDir(browserDir, name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("browser: profile %s does not exist yet", name)
	}
	return nil
}

// relaunchHeaded closes any live browser for the profile and relaunches it
// headed and focused — the takeover relaunch overrides the headless config
// for this launch only; the next idle respawn launches from the config again
// (design D8). The headed window lands on takeoverURL when the agent named
// one, else on the URL the session was browsing, so the person takes over
// the page in front of the agent. The returned session is handed out locked.
func (m *manager) relaunchHeaded(ctx context.Context, browserDir, name string, cfg Config, takeoverURL string) (*profileSession, func(), error) {
	m.mu.Lock()
	previous := ""
	if s, ok := m.sessions[name]; ok {
		delete(m.sessions, name)
		s.mu.Lock()
		m.mu.Unlock()
		previous = s.carryOverURL()
		s.saveCookieJar()
		_ = s.closeSession() // best-effort: the headed relaunch replaces it
		s.mu.Unlock()
	} else {
		m.mu.Unlock()
	}

	headed := cfg
	headed.Headless = false
	s, err := m.createSession(ctx, browserDir, name, headed)
	if err != nil {
		return nil, nil, err
	}
	s.idleTTL = idleTTL(headed)
	s.lastUsed = m.now()

	m.mu.Lock()
	if existing, ok := m.sessions[name]; ok {
		// Another goroutine launched the same profile meanwhile; discard the
		// loser and reuse the winner.
		m.mu.Unlock()
		_ = s.closeSession()
		existing.mu.Lock()
		return existing, existing.mu.Unlock, nil
	}
	m.sessions[name] = s
	m.mu.Unlock()

	target := takeoverURL
	if target == "" {
		target = previous
	}
	s.carryOver(target)
	s.focus()
	s.mu.Lock()
	return s, s.mu.Unlock, nil
}

// holdProfileSession marks the profile's live session takeover-held, when one
// is live (add-client-takeover's no-relaunch hold). A profile without a live
// session holds nothing and answers false — the client-mode begin still
// succeeds, because the delivery only needs the profile directory.
func (m *manager) holdProfileSession(name, requestID string) bool {
	m.mu.Lock()
	s := m.sessions[name]
	if s != nil {
		s.mu.Lock()
	}
	m.mu.Unlock()
	if s == nil {
		return false
	}
	s.holdSession(requestID)
	s.mu.Unlock()
	return true
}

// closeForDelivery closes and forgets the profile's live session so a client
// delivery can write the fresh jar uncontested (add-client-takeover): the
// close path's teardown jar export writes the stale state, and the caller's
// writeCookieJar immediately overwrites it. Best-effort, like every close —
// a session that is already gone (or wedged) still delivers. The attention
// registry is untouched: the parked takeover stays resolvable by the parent.
func (m *manager) closeForDelivery(name string) {
	m.mu.Lock()
	s, ok := m.sessions[name]
	if ok {
		delete(m.sessions, name)
		s.mu.Lock()
		m.mu.Unlock()
	} else {
		m.mu.Unlock()
		return
	}
	s.saveCookieJar()
	_ = s.closeSession() // best-effort: the fresh jar lands right after
	s.mu.Unlock()
}

// takeoverNavTimeout bounds the headed relaunch's carry-over navigation.
const takeoverNavTimeout = 15 * time.Second

// carryOverURL returns the live session's current page URL for the headed
// takeover relaunch to land on — empty when the session has no page (a test
// stub), is dead, or is still on the launch blank. Best-effort by contract:
// the person can always navigate by hand, so the takeover never fails over
// this. Caller holds s.mu.
func (s *profileSession) carryOverURL() string {
	if s.pageCtx == nil {
		return ""
	}
	url, _ := pageInfo(s.pageCtx)
	if url == "" || url == "about:blank" {
		return ""
	}
	return url
}

// carryOver navigates the fresh headed window to the URL the agent was
// browsing (design D8: the person takes over the page in front of them, not
// a blank tab). Best-effort: a failed or slow navigation leaves about:blank;
// it is never surfaced and never blocks the hold.
func (s *profileSession) carryOver(url string) {
	if url == "" || s.pageCtx == nil {
		return
	}
	runCtx, cancel := bindCall(s.pageCtx, s.pageCtx)
	defer cancel()
	navCtx, cancelNav := context.WithTimeout(runCtx, takeoverNavTimeout)
	defer cancelNav()
	_, _ = chromedp.Run(navCtx, chromedp.Navigate(url)) // best-effort: see above
}

// focus brings the browser window to the front, best-effort: the person must
// see the sign-in they are taking over. Test stubs without a page stay quiet.
func (s *profileSession) focus() {
	if s.pageCtx == nil {
		return
	}
	runCtx, cancel := bindCall(s.pageCtx, s.pageCtx)
	defer cancel()
	// Page.bringToFront activates the session's tab and raises its window in
	// a headed browser (design D8's focused takeover).
	_ = chromedp.Do(runCtx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, page.BringToFront, cdp.Empty{})
		return err
	}))
}
