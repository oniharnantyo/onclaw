package clientbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/services"
	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Hand-written fakes for every seam (no mockery — the repo's bridge tests
// stay plain testing + testify), plus table-driven protocol, consent,
// switch-immediacy, delivery, and lifecycle scenarios over a real
// httptest-backed gateway for the delivery path.

// fakeRegistry is a map-backed GatewayRegistry.
type fakeRegistry struct {
	mu      sync.Mutex
	entries map[string]fakeEntry // normalized origin → entry
}

type fakeEntry struct {
	id      string
	name    string
	url     string
	actions bool
}

func newTestRegistry() *fakeRegistry {
	return &fakeRegistry{entries: map[string]fakeEntry{
		"https://gw.example.com": {id: "gw-1", name: "Home VPS", url: "https://gw.example.com", actions: true},
	}}
}

func (r *fakeRegistry) ClientActionsEnabled(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		if e.id == id {
			return e.actions
		}
	}
	return false
}

func (r *fakeRegistry) EntryByOrigin(origin string) (string, string, string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[origin]
	if !ok {
		return "", "", "", false
	}
	return e.id, e.name, e.url, true
}

func (r *fakeRegistry) setActions(id string, on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for origin, e := range r.entries {
		if e.id == id {
			e.actions = on
			r.entries[origin] = e
		}
	}
}

// fakeConsenter records consent calls, answers programmatically, and can
// hold the caller at the dialog (gate) or run a hook mid-request.
type fakeConsenter struct {
	mu         sync.Mutex
	calls      []string
	answer     bool
	gate       chan struct{}
	onRequest  func()
	callSignal chan struct{}
}

func (c *fakeConsenter) RequestConsent(gatewayName, action string) bool {
	c.mu.Lock()
	c.calls = append(c.calls, gatewayName+"|"+action)
	gate, hook, signal := c.gate, c.onRequest, c.callSignal
	c.mu.Unlock()
	if signal != nil {
		signal <- struct{}{}
	}
	if hook != nil {
		hook()
	}
	if gate != nil {
		<-gate
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.answer
}

func (c *fakeConsenter) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

// fakeSession is a ClientSession double with programmable Done results.
type fakeSession struct {
	mu          sync.Mutex
	jar         Jar
	err         error
	doneCalls   int
	cancelCalls int
}

func (s *fakeSession) Done(context.Context) (Jar, error) {
	s.mu.Lock()
	s.doneCalls++
	jar, err := s.jar, s.err
	s.mu.Unlock()
	return jar, err
}

func (s *fakeSession) Cancel() {
	s.mu.Lock()
	s.cancelCalls++
	s.mu.Unlock()
}

// fakeLauncher records launches, captures the terminal callback, and
// returns a programmable session or error.
type fakeLauncher struct {
	mu       sync.Mutex
	urls     []string
	session  ClientSession
	err      error
	captured func(Jar, error) // the onDone of the last successful launch
	release  chan struct{}    // when non-nil, Launch blocks until closed
}

func (l *fakeLauncher) Launch(_ context.Context, url string, onDone func(Jar, error)) (ClientSession, error) {
	l.mu.Lock()
	l.urls = append(l.urls, url)
	session, err, release := l.session, l.err, l.release
	l.mu.Unlock()
	if release != nil {
		<-release
	}
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	l.captured = onDone
	l.mu.Unlock()
	return session, nil
}

func (l *fakeLauncher) launchCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.urls)
}

func (l *fakeLauncher) abandon() {
	l.mu.Lock()
	captured := l.captured
	l.mu.Unlock()
	captured(Jar{}, browseruse.ErrClientTakeoverAbandoned)
}

// fakeDeliverer records posts and answers programmatically.
type fakeDeliverer struct {
	mu     sync.Mutex
	posts  []recordedPost
	status int
	err    error
}

type recordedPost struct {
	url   string
	token string
	body  []byte
}

func (d *fakeDeliverer) PostJSON(_ context.Context, url, token string, body []byte) (int, error) {
	d.mu.Lock()
	d.posts = append(d.posts, recordedPost{url: url, token: token, body: append([]byte(nil), body...)})
	status, err := d.status, d.err
	d.mu.Unlock()
	return status, err
}

func (d *fakeDeliverer) postCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.posts)
}

// fakeEmitter records emitted events.
type fakeEmitter struct {
	mu     sync.Mutex
	events []capturedEvent
}

type capturedEvent struct {
	name string
	data any
}

func (e *fakeEmitter) Emit(name string, data ...any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var payload any
	if len(data) > 0 {
		payload = data[0]
	}
	e.events = append(e.events, capturedEvent{name: name, data: payload})
}

func (e *fakeEmitter) resultFor(requestID string, out *services.ClientBridgeResultEvent) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	found := false
	for _, ev := range e.events {
		if ev.name != services.EventClientBridgeResult {
			continue
		}
		res, ok := ev.data.(services.ClientBridgeResultEvent)
		if ok && res.RequestID == requestID {
			*out = res // keep scanning: the latest event for the id wins
			found = true
		}
	}
	return found
}

func (e *fakeEmitter) announces() []services.ClientBridgeAnnounceEvent {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []services.ClientBridgeAnnounceEvent
	for _, ev := range e.events {
		if ev.name == services.EventClientBridgeAnnounce {
			out = append(out, ev.data.(services.ClientBridgeAnnounceEvent))
		}
	}
	return out
}

// httpPoster is the test's real HTTP deliverer, mirroring the desktop's
// per-call client discipline (no cookie jar).
type httpPoster struct{}

func (httpPoster) PostJSON(ctx context.Context, url, token string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, nil
}

// bridgeMsg builds a valid wire envelope; fields override the defaults.
func bridgeMsg(typ, requestID string) string {
	return bridgeMsgFull(typ, requestID, "https://gw.example.com/signin", "page-token-1")
}

func bridgeMsgFull(typ, requestID, url, token string) string {
	data, err := json.Marshal(wireMessage{
		Bridge:       bridgeName,
		V:            bridgeVersion,
		Type:         typ,
		RequestID:    requestID,
		URL:          url,
		SessionToken: token,
	})
	if err != nil {
		panic(err)
	}
	return string(data)
}

// captureLogs swaps the default slog logger for a debug-level buffer,
// restoring it at cleanup, so tests can assert the logging discipline.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	require.Eventually(t, cond, 2*time.Second, 5*time.Millisecond, "condition never held")
}

// waitResult returns the result event for requestID once it arrives.
func waitResult(t *testing.T, e *fakeEmitter, requestID string) services.ClientBridgeResultEvent {
	t.Helper()
	var out services.ClientBridgeResultEvent
	waitFor(t, func() bool { return e.resultFor(requestID, &out) })
	return out
}

// launchSynchronously drives one full launch from origin (consent
// auto-approved, no switch flip) and waits for its ok result.
func launchSynchronously(t *testing.T, b *Bridge, consenter *fakeConsenter, launcher *fakeLauncher, emitter *fakeEmitter, origin, requestID string) {
	t.Helper()
	consenter.mu.Lock()
	consenter.answer = true
	consenter.mu.Unlock()
	launcher.mu.Lock()
	before := len(launcher.urls)
	launcher.mu.Unlock()
	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, requestID), originInfo(origin))
	var res services.ClientBridgeResultEvent
	require.Eventually(t, func() bool {
		return emitter.resultFor(requestID, &res) && res.OK
	}, 2*time.Second, 5*time.Millisecond, "launch never succeeded")
	waitFor(t, func() bool { return launcher.launchCount() > before })
}

// originInfo builds the Wails origin info for an origin.
func originInfo(origin string) *application.OriginInfo {
	return &application.OriginInfo{Origin: origin, TopOrigin: origin, IsMainFrame: true}
}

// TestBridge_DropsForeignEnvelopes proves the protocol gate: anything that
// is not a buddies-client v1 message with a known type, request id, and
// token is dropped with no consent call, no launch, and no result.
func TestBridge_DropsForeignEnvelopes(t *testing.T) {
	cases := []struct {
		name    string
		message string
	}{
		{"unknown bridge", `{"bridge":"other","v":1,"type":"takeover-launch","requestId":"r1","sessionToken":"t"}`},
		{"wrong version", `{"bridge":"buddies-client","v":2,"type":"takeover-launch","requestId":"r1","sessionToken":"t"}`},
		{"unknown type", `{"bridge":"buddies-client","v":1,"type":"export-files","requestId":"r1","sessionToken":"t"}`},
		{"missing request id", `{"bridge":"buddies-client","v":1,"type":"takeover-launch","sessionToken":"t"}`},
		{"missing token", `{"bridge":"buddies-client","v":1,"type":"takeover-launch","requestId":"r1"}`},
		{"not json", `hello`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			consenter := &fakeConsenter{answer: true}
			launcher := &fakeLauncher{session: &fakeSession{}}
			emitter := &fakeEmitter{}
			b := NewBridge(newTestRegistry(), consenter, launcher, &fakeDeliverer{}, emitter)

			b.HandleRawMessage(nil, tc.message, originInfo("https://gw.example.com"))

			require.Zero(t, consenter.callCount(), "foreign envelopes must not reach consent")
			require.Zero(t, launcher.launchCount(), "foreign envelopes must not reach the launcher")
			require.Empty(t, emitter.events, "foreign envelopes are dropped silently")
		})
	}
}

// TestBridge_UnpairedOriginRefused proves the origin gate: a caller that is
// not a stored remote gateway — an unknown origin, or the Local workspace's
// non-http(s) asset origin — is refused unpaired-origin, whatever the
// message's own fields claim.
func TestBridge_UnpairedOriginRefused(t *testing.T) {
	cases := []struct {
		name   string
		origin string
	}{
		{"unknown origin", "https://evil.example.net"},
		{"local asset origin", "wails://localhost"},
		{"http(s)-less origin", "about:blank"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			consenter := &fakeConsenter{answer: true}
			launcher := &fakeLauncher{session: &fakeSession{}}
			emitter := &fakeEmitter{}
			b := NewBridge(newTestRegistry(), consenter, launcher, &fakeDeliverer{}, emitter)

			b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, "req-1"), originInfo(tc.origin))

			res := waitResult(t, emitter, "req-1")
			require.False(t, res.OK)
			require.Equal(t, "unpaired-origin", res.ReasonCode)
			require.Zero(t, consenter.callCount())
			require.Zero(t, launcher.launchCount())
		})
	}
}

// TestBridge_LaunchRefusedWhenSwitchOff proves the standing revocation at
// the first transition: switch off refuses the launch before consent.
func TestBridge_LaunchRefusedWhenSwitchOff(t *testing.T) {
	reg := newTestRegistry()
	reg.setActions("gw-1", false)
	consenter := &fakeConsenter{answer: true}
	launcher := &fakeLauncher{session: &fakeSession{}}
	emitter := &fakeEmitter{}
	b := NewBridge(reg, consenter, launcher, &fakeDeliverer{}, emitter)

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, "req-1"), originInfo("https://gw.example.com"))

	res := waitResult(t, emitter, "req-1")
	require.False(t, res.OK)
	require.Equal(t, "client-actions-disabled", res.ReasonCode)
	require.Zero(t, consenter.callCount(), "switch-off refuses before consent")
	require.Zero(t, launcher.launchCount())
}

// TestBridge_BusyWhileInFlight proves the single-slot rule: while the first
// takeover holds the slot (its consent dialog still up), a second launch is
// refused busy.
func TestBridge_BusyWhileInFlight(t *testing.T) {
	gate := make(chan struct{})
	consenter := &fakeConsenter{answer: true, gate: gate}
	launcher := &fakeLauncher{session: &fakeSession{}}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, &fakeDeliverer{}, emitter)

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, "req-1"), originInfo("https://gw.example.com"))
	waitFor(t, func() bool { return consenter.callCount() == 1 })

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, "req-2"), originInfo("https://gw.example.com"))
	res := waitResult(t, emitter, "req-2")
	require.False(t, res.OK)
	require.Equal(t, "busy", res.ReasonCode)
	require.Zero(t, launcher.launchCount(),
		"the first launch is still at its dialog and the second never reaches the launcher")

	// The first launch proceeds once its dialog is answered.
	close(gate)
	res = waitResult(t, emitter, "req-1")
	require.True(t, res.OK)
}

// TestBridge_ConsentDeclinedNoLaunch proves consent precedes every launch:
// a declined dialog ends the request with nothing launched.
func TestBridge_ConsentDeclinedNoLaunch(t *testing.T) {
	consenter := &fakeConsenter{answer: false}
	launcher := &fakeLauncher{session: &fakeSession{}}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, &fakeDeliverer{}, emitter)

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, "req-1"), originInfo("https://gw.example.com"))

	res := waitResult(t, emitter, "req-1")
	require.False(t, res.OK)
	require.Equal(t, "consent-declined", res.ReasonCode)
	require.Zero(t, launcher.launchCount())
}

// TestBridge_SwitchOffMidConsentRefused proves the immediacy contract: the
// switch flipped between the consent accept and the launch refuses with
// client-actions-disabled, before the launcher ever runs.
func TestBridge_SwitchOffMidConsentRefused(t *testing.T) {
	reg := newTestRegistry()
	consenter := &fakeConsenter{
		answer: true,
		onRequest: func() {
			reg.setActions("gw-1", false) // the flip lands while the dialog is up
		},
	}
	launcher := &fakeLauncher{session: &fakeSession{}}
	emitter := &fakeEmitter{}
	b := NewBridge(reg, consenter, launcher, &fakeDeliverer{}, emitter)

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, "req-1"), originInfo("https://gw.example.com"))

	res := waitResult(t, emitter, "req-1")
	require.False(t, res.OK)
	require.Equal(t, "client-actions-disabled", res.ReasonCode)
	require.Zero(t, launcher.launchCount())
}

// TestBridge_LaunchSuccessStartsHeartbeat proves the success path: consent
// names both parties, the result is ok, the announce reflects the switch,
// and the presence heartbeat starts beating with the page-presented token.
func TestBridge_LaunchSuccessStartsHeartbeat(t *testing.T) {
	consenter := &fakeConsenter{answer: true}
	launcher := &fakeLauncher{session: &fakeSession{}}
	deliverer := &fakeDeliverer{}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, deliverer, emitter)

	// The workspace is on screen before the page speaks.
	b.SetActiveOrigin("https://gw.example.com")
	announces := emitter.announces()
	require.Len(t, announces, 1)
	require.True(t, announces[0].Available)
	require.Equal(t, []string{"takeover-client"}, announces[0].Actions)

	launchSynchronously(t, b, consenter, launcher, emitter, "https://gw.example.com", "req-1")
	require.Equal(t, []string{"Home VPS|takeover-client"}, consenter.calls, "the consent names both parties")

	// The heartbeat beats immediately with the message's token.
	waitFor(t, func() bool { return deliverer.postCount() >= 1 })
	deliverer.mu.Lock()
	post := deliverer.posts[0]
	deliverer.mu.Unlock()
	require.Equal(t, "https://gw.example.com/v1/client/announce", post.url)
	require.Equal(t, "page-token-1", post.token)
	var body announceBody
	require.NoError(t, json.Unmarshal(post.body, &body))
	require.True(t, body.Available)
	require.Equal(t, []string{"client-takeover"}, body.Capabilities)
}

// TestBridge_DoneDeliversJar drives the full harvest→deliver arc against a
// real fake gateway: the jar goes to the REGISTRY URL's jar route with the
// message's Bearer token, decodes to the jar shape with the HttpOnly cookie,
// and — the logging discipline — no cookie value and no token appear in any
// log line.
func TestBridge_DoneDeliversJar(t *testing.T) {
	logs := captureLogs(t)

	const (
		requestID   = "req-1"
		pageToken   = "page-token-1"
		cookieValue = "s3cret-session-value"
	)

	var mu sync.Mutex
	var gotPath, gotAuth string
	var gotBody []byte
	var jarPosts int
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/client/takeover/") {
			// The presence heartbeat lands here too; it is not a jar post.
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		jarPosts++
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		gotBody = body
		w.WriteHeader(http.StatusNoContent)
	}))
	defer gateway.Close()

	// The registry entry's URL points at the fake gateway: the delivery base
	// comes from the registry, never from the message.
	reg := newTestRegistry()
	reg.mu.Lock()
	reg.entries[gateway.URL] = fakeEntry{id: "gw-1", name: "Home VPS", url: gateway.URL, actions: true}
	delete(reg.entries, "https://gw.example.com")
	reg.mu.Unlock()

	jar := Jar{Cookies: []browseruse.StoredCookie{
		{Name: "sess", Value: cookieValue, Domain: "gw.example.com", Path: "/", HTTPOnly: true},
	}}
	consenter := &fakeConsenter{answer: true}
	launcher := &fakeLauncher{session: &fakeSession{jar: jar}}
	emitter := &fakeEmitter{}
	b := NewBridge(reg, consenter, launcher, httpPoster{}, emitter)

	b.SetActiveOrigin(gateway.URL)
	launchSynchronously(t, b, consenter, launcher, emitter, gateway.URL, requestID)

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverDone, requestID), originInfo(gateway.URL))

	res := waitResult(t, emitter, requestID)
	require.True(t, res.OK, "delivery should succeed, got reason %q", res.ReasonCode)

	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return jarPosts == 1
	})
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, "/v1/client/takeover/"+requestID+"/jar", gotPath)
	require.Equal(t, "Bearer "+pageToken, gotAuth)
	var delivered Jar
	require.NoError(t, json.Unmarshal(gotBody, &delivered))
	require.Len(t, delivered.Cookies, 1)
	require.True(t, delivered.Cookies[0].HTTPOnly, "the harvest keeps HttpOnly cookies")
	require.Equal(t, cookieValue, delivered.Cookies[0].Value)

	// Logging discipline: the count may appear; the value and the token may
	// not — in any log line.
	logOut := logs.String()
	require.Contains(t, logOut, "jar delivered")
	require.NotContains(t, logOut, cookieValue)
	require.NotContains(t, logOut, pageToken)
}

// TestBridge_DoneMismatchAndCancel proves the request-matching rules: a
// done for an unknown or non-in-flight request id is refused and delivers
// nothing, and a cancel answers ok without any delivery POST.
func TestBridge_DoneMismatchAndCancel(t *testing.T) {
	jar := Jar{Cookies: []browseruse.StoredCookie{{Name: "sess", Value: "v"}}}
	consenter := &fakeConsenter{answer: true}
	session := &fakeSession{jar: jar}
	launcher := &fakeLauncher{session: session}
	deliverer := &fakeDeliverer{}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, deliverer, emitter)

	// A done with nothing in flight at all.
	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverDone, "req-9"), originInfo("https://gw.example.com"))
	res := waitResult(t, emitter, "req-9")
	require.False(t, res.OK)
	require.Equal(t, "unknown-request", res.ReasonCode)

	launchSynchronously(t, b, consenter, launcher, emitter, "https://gw.example.com", "req-1")

	// A done with a mismatched id while req-1 is in flight.
	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverDone, "req-2"), originInfo("https://gw.example.com"))
	res = waitResult(t, emitter, "req-2")
	require.False(t, res.OK)
	require.Equal(t, "unknown-request", res.ReasonCode)

	// A cancel of the in-flight request: ok, no jar POST, the session dies.
	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverCancel, "req-1"), originInfo("https://gw.example.com"))
	res = waitResult(t, emitter, "req-1")
	require.True(t, res.OK)
	require.Zero(t, deliverer.postCount(), "cancel must never deliver")
	waitFor(t, func() bool {
		session.mu.Lock()
		defer session.mu.Unlock()
		return session.cancelCalls == 1
	})

	// The slot is free again: the same id can start over.
	launchSynchronously(t, b, consenter, launcher, emitter, "https://gw.example.com", "req-1")
}

// TestBridge_AbandonedWindowNoPost proves the abandonment path: the
// launcher reporting the process exit clears the slot, answers
// abandoned, delivers nothing, and a late done finds no request.
func TestBridge_AbandonedWindowNoPost(t *testing.T) {
	consenter := &fakeConsenter{answer: true}
	session := &fakeSession{jar: Jar{Cookies: []browseruse.StoredCookie{{Name: "sess", Value: "v"}}}}
	launcher := &fakeLauncher{session: session}
	deliverer := &fakeDeliverer{}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, deliverer, emitter)

	launchSynchronously(t, b, consenter, launcher, emitter, "https://gw.example.com", "req-1")

	launcher.abandon()

	res := waitResult(t, emitter, "req-1")
	require.False(t, res.OK)
	require.Equal(t, "abandoned", res.ReasonCode)
	require.Zero(t, deliverer.postCount(), "abandonment delivers nothing")

	// The window's own late done finds no in-flight request.
	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverDone, "req-1"), originInfo("https://gw.example.com"))
	res = waitResult(t, emitter, "req-1")
	require.False(t, res.OK)
	require.Equal(t, "unknown-request", res.ReasonCode)
	require.Zero(t, deliverer.postCount())
}

// TestBridge_DeliverFailureRefused proves non-2xx deliveries and transport
// failures answer deliver-failed (table-driven over the outcomes).
func TestBridge_DeliverFailureRefused(t *testing.T) {
	cases := []struct {
		name   string
		status int
		err    error
	}{
		{"server error", http.StatusInternalServerError, nil},
		{"unauthorized", http.StatusUnauthorized, nil},
		{"transport failure", 0, errors.New("connect refused")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			consenter := &fakeConsenter{answer: true}
			launcher := &fakeLauncher{session: &fakeSession{jar: Jar{Cookies: []browseruse.StoredCookie{{Name: "sess", Value: "v"}}}}}
			deliverer := &fakeDeliverer{status: tc.status, err: tc.err}
			emitter := &fakeEmitter{}
			b := NewBridge(newTestRegistry(), consenter, launcher, deliverer, emitter)

			launchSynchronously(t, b, consenter, launcher, emitter, "https://gw.example.com", "req-1")
			postsAfterLaunch := deliverer.postCount() // the heartbeat's first beat

			b.HandleRawMessage(nil, bridgeMsg(typeTakeoverDone, "req-1"), originInfo("https://gw.example.com"))

			res := waitResult(t, emitter, "req-1")
			require.False(t, res.OK)
			require.Equal(t, "deliver-failed", res.ReasonCode)
			require.Equal(t, postsAfterLaunch+1, deliverer.postCount(),
				"the delivery attempted exactly one jar POST")
		})
	}
}

// TestBridge_SetActiveOriginAnnounce proves the announce lifecycle over the
// workspace changes (table-driven): a switched-on remote offers, a
// switched-off remote refuses, navigating home withdraws, and re-announcing
// the same origin does not repeat.
func TestBridge_SetActiveOriginAnnounce(t *testing.T) {
	cases := []struct {
		name      string
		switchOn  bool
		origin    string
		available bool
	}{
		{"remote with switch on offers", true, "https://gw.example.com", true},
		{"remote with switch off refuses", false, "https://gw.example.com", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := newTestRegistry()
			reg.setActions("gw-1", tc.switchOn)
			emitter := &fakeEmitter{}
			b := NewBridge(reg, &fakeConsenter{}, &fakeLauncher{}, &fakeDeliverer{}, emitter)

			b.SetActiveOrigin(tc.origin)

			announces := emitter.announces()
			require.Len(t, announces, 1)
			require.Equal(t, tc.available, announces[0].Available)
			require.Equal(t, []string{"takeover-client"}, announces[0].Actions,
				"the vocabulary rides every announce, available or not")
		})
	}

	t.Run("navigating home withdraws", func(t *testing.T) {
		emitter := &fakeEmitter{}
		b := NewBridge(newTestRegistry(), &fakeConsenter{}, &fakeLauncher{}, &fakeDeliverer{}, emitter)
		b.SetActiveOrigin("https://gw.example.com")
		b.SetActiveOrigin("")
		announces := emitter.announces()
		require.Len(t, announces, 2)
		require.True(t, announces[0].Available)
		require.False(t, announces[1].Available)
		require.Equal(t, []string{"takeover-client"}, announces[1].Actions)
	})

	t.Run("same origin does not repeat", func(t *testing.T) {
		emitter := &fakeEmitter{}
		b := NewBridge(newTestRegistry(), &fakeConsenter{}, &fakeLauncher{}, &fakeDeliverer{}, emitter)
		b.SetActiveOrigin("https://gw.example.com")
		b.SetActiveOrigin("https://gw.example.com")
		b.SetActiveOrigin("")
		require.Len(t, emitter.announces(), 2, "one offer, one withdrawal")
	})
}

// TestBridge_SwitchOffCancelsInflight proves the hook's immediacy: flipping
// the switch off withdraws presence (available:false once) and cancels an
// in-flight takeover with the disabled reason.
func TestBridge_SwitchOffCancelsInflight(t *testing.T) {
	consenter := &fakeConsenter{answer: true}
	session := &fakeSession{jar: Jar{Cookies: []browseruse.StoredCookie{{Name: "sess", Value: "v"}}}}
	launcher := &fakeLauncher{session: session}
	deliverer := &fakeDeliverer{}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, deliverer, emitter)

	b.SetActiveOrigin("https://gw.example.com")
	launchSynchronously(t, b, consenter, launcher, emitter, "https://gw.example.com", "req-1")
	waitFor(t, func() bool { return deliverer.postCount() >= 1 }) // heartbeat beating
	beatsBefore := deliverer.postCount()

	b.ClientActionsChanged("gw-1", false)

	res := waitResult(t, emitter, "req-1")
	require.False(t, res.OK)
	require.Equal(t, "client-actions-disabled", res.ReasonCode)
	waitFor(t, func() bool {
		session.mu.Lock()
		defer session.mu.Unlock()
		return session.cancelCalls == 1
	})
	announces := emitter.announces()
	require.True(t, len(announces) >= 2)
	require.False(t, announces[len(announces)-1].Available, "the withdrawal announce lands")

	// Exactly one withdraw POST with empty capabilities after the flip.
	waitFor(t, func() bool { return deliverer.postCount() >= beatsBefore+1 })
	deliverer.mu.Lock()
	last := deliverer.posts[len(deliverer.posts)-1]
	deliverer.mu.Unlock()
	var body announceBody
	require.NoError(t, json.Unmarshal(last.body, &body))
	require.False(t, body.Available)
	require.Empty(t, body.Capabilities)
}

// TestBridge_ShutdownCancelsSession proves the shutdown path kills the
// in-flight session without any delivery or result emission.
func TestBridge_ShutdownCancelsSession(t *testing.T) {
	consenter := &fakeConsenter{answer: true}
	session := &fakeSession{jar: Jar{Cookies: []browseruse.StoredCookie{{Name: "sess", Value: "v"}}}}
	launcher := &fakeLauncher{session: session}
	deliverer := &fakeDeliverer{}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, deliverer, emitter)

	launchSynchronously(t, b, consenter, launcher, emitter, "https://gw.example.com", "req-1")

	b.Shutdown()
	b.Shutdown() // idempotent

	waitFor(t, func() bool {
		session.mu.Lock()
		defer session.mu.Unlock()
		return session.cancelCalls == 1
	})
	require.Equal(t, 1, session.cancelCalls, "shutdown cancels exactly once")
	require.Zero(t, deliverer.postCount(), "shutdown delivers nothing")
}

// TestBridge_DoneBeforeLaunchLanded proves the not-yet-active guard: a done
// arriving while the launch is still at the consent dialog is refused
// unknown-request and delivers nothing.
func TestBridge_DoneBeforeLaunchLanded(t *testing.T) {
	gate := make(chan struct{})
	consenter := &fakeConsenter{answer: true, gate: gate}
	session := &fakeSession{jar: Jar{Cookies: []browseruse.StoredCookie{{Name: "sess", Value: "v"}}}}
	launcher := &fakeLauncher{session: session}
	deliverer := &fakeDeliverer{}
	emitter := &fakeEmitter{}
	b := NewBridge(newTestRegistry(), consenter, launcher, deliverer, emitter)

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverLaunch, "req-1"), originInfo("https://gw.example.com"))
	waitFor(t, func() bool { return consenter.callCount() == 1 })

	b.HandleRawMessage(nil, bridgeMsg(typeTakeoverDone, "req-1"), originInfo("https://gw.example.com"))
	res := waitResult(t, emitter, "req-1")
	require.False(t, res.OK)
	require.Equal(t, "unknown-request", res.ReasonCode)
	require.Zero(t, deliverer.postCount())

	close(gate)
	// The launch completes normally after the dialog; its ok result is the
	// next event for the id.
	var okRes services.ClientBridgeResultEvent
	require.Eventually(t, func() bool {
		return emitter.resultFor("req-1", &okRes) && okRes.OK
	}, 2*time.Second, 5*time.Millisecond)
	require.True(t, strings.Contains(consenter.calls[0], "takeover-client"))
}
