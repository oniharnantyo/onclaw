package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/store"
)

// fakeSessions is the test SessionValidator: the tokens in live resolve to a
// device, everything else is an unknown/expired/revoked token.
type fakeSessions struct {
	mu    sync.Mutex
	live  map[string]bool
	calls int
}

func newFakeSessions(tokens ...string) *fakeSessions {
	f := &fakeSessions{live: make(map[string]bool)}
	for _, t := range tokens {
		f.live[t] = true
	}
	return f
}

func (f *fakeSessions) SessionDevice(_ context.Context, token string, _ time.Time) (store.Device, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return store.Device{ID: 1, Name: "device"}, f.live[token], nil
}

// TestBearerGate is table-driven over the gate's contract: with no static
// token configured everything passes through — regardless of a wired session
// validator, per the optional-server-bearer-token spec ("Token absent from
// config → clients connect without authentication"); with a token configured,
// missing or wrong credentials are rejected (401) and a credential is
// accepted via either the Authorization header or the ?token= query fallback
// (browsers cannot set headers on WebSocket) — the static token by
// constant-time compare, the session token through the validator
// (add-device-pairing design D3) — and the query token never reaches the
// downstream handler.
func TestBearerGate(t *testing.T) {
	const token = "s3cret"
	const session = "opaque-session-token"

	probe := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Seen-Query", r.URL.RawQuery)
		fmt.Fprintln(w, "passed")
	})

	tests := []struct {
		name         string
		configure    string           // static token configured for the gate; "" = none
		validator    SessionValidator // nil = no session validator wired (interface-nil, never a typed nil)
		authHeader   string
		queryToken   string
		wantStatus   int
		wantBody     string
		wantStripped bool // query token must not reach the downstream handler
	}{
		{
			name:       "no token configured: passthrough without credentials",
			configure:  "",
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:       "no token configured: garbage credentials still pass",
			configure:  "",
			authHeader: "Bearer wrong",
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:       "configured: missing token rejected",
			configure:  token,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "configured: wrong bearer token rejected",
			configure:  token,
			authHeader: "Bearer wrong",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "configured: wrong query token rejected",
			configure:  token,
			queryToken: "wrong",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "configured: valid bearer header accepted",
			configure:  token,
			authHeader: "Bearer " + token,
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:       "configured: bearer header is case-insensitive",
			configure:  token,
			authHeader: "bearer " + token,
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:         "configured: valid query token accepted and stripped",
			configure:    token,
			queryToken:   token,
			wantStatus:   http.StatusOK,
			wantBody:     "passed\n",
			wantStripped: true,
		},
		{
			name:       "configured with validator: valid static token still accepted",
			configure:  token,
			validator:  newFakeSessions(session),
			authHeader: "Bearer " + token,
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:       "validator wired, no token: missing credential passes through",
			configure:  "",
			validator:  newFakeSessions(session),
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:       "validator wired, no token: garbage credentials still pass",
			configure:  "",
			validator:  newFakeSessions(session),
			authHeader: "Bearer wrong",
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:       "configured with validator: session token accepted",
			configure:  token,
			validator:  newFakeSessions(session),
			authHeader: "Bearer " + session,
			wantStatus: http.StatusOK,
			wantBody:   "passed\n",
		},
		{
			name:         "configured with validator: session token via query accepted and stripped",
			configure:    token,
			validator:    newFakeSessions(session),
			queryToken:   session,
			wantStatus:   http.StatusOK,
			wantBody:     "passed\n",
			wantStripped: true,
		},
		{
			name:       "configured with validator: unknown session token rejected",
			configure:  token,
			validator:  newFakeSessions(session),
			authHeader: "Bearer not-a-session",
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seenQuery string
			called := false
			downstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				seenQuery = r.URL.RawQuery
				probe.ServeHTTP(w, r)
			})

			srv := httptest.NewServer(BearerGate(tt.configure, tt.validator)(downstream))
			t.Cleanup(srv.Close)

			req, err := http.NewRequest(http.MethodGet, srv.URL+"/anything", nil)
			require.NoError(t, err)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			if tt.queryToken != "" {
				q := req.URL.Query()
				q.Set("token", tt.queryToken)
				req.URL.RawQuery = q.Encode()
			}

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			if tt.wantStatus != http.StatusOK {
				assert.False(t, called, "downstream must not see a rejected request")
				return
			}
			require.True(t, called)
			if tt.wantStripped {
				assert.NotContains(t, seenQuery, "token=")
			}
		})
	}
}

// TestBearerGate_ExemptPairingRoutes pins the gate-side exemption
// (add-device-pairing design D3): the three self-authenticating pairing
// routes and the Wails runtime bootstrap script are reachable without any
// credential even when the gate is fully configured — matched on the exact
// method and path, so any other method on those paths is still gated.
func TestBearerGate_ExemptPairingRoutes(t *testing.T) {
	const token = "s3cret"

	called := false
	probe := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		fmt.Fprintln(w, "passed")
	})
	srv := httptest.NewServer(BearerGate(token, newFakeSessions())(probe))
	t.Cleanup(srv.Close)

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{name: "pair exempt without credential", method: http.MethodPost, path: "/v1/pair", wantStatus: http.StatusOK},
		{name: "challenge exempt without credential", method: http.MethodPost, path: "/v1/challenge", wantStatus: http.StatusOK},
		{name: "sessions exempt without credential", method: http.MethodPost, path: "/v1/sessions", wantStatus: http.StatusOK},
		{name: "wails custom.js exempt without credential", method: http.MethodGet, path: "/wails/custom.js", wantStatus: http.StatusOK},
		{name: "GET a pairing route is still gated", method: http.MethodGet, path: "/v1/pair", wantStatus: http.StatusUnauthorized},
		{name: "HEAD a pairing route is still gated", method: http.MethodHead, path: "/v1/pair", wantStatus: http.StatusUnauthorized},
		{name: "POST custom.js is still gated", method: http.MethodPost, path: "/wails/custom.js", wantStatus: http.StatusUnauthorized},
		{name: "trailing slash is not exempt", method: http.MethodPost, path: "/v1/pair/", wantStatus: http.StatusUnauthorized},
		{name: "neighbouring path is not exempt", method: http.MethodPost, path: "/v1/pairs", wantStatus: http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called = false
			req, err := http.NewRequest(tt.method, srv.URL+tt.path, nil)
			require.NoError(t, err)

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, tt.wantStatus, resp.StatusCode)
			if tt.wantStatus == http.StatusOK {
				assert.True(t, called, "exempt request must reach the handler")
			} else {
				assert.False(t, called, "downstream must not see a rejected request")
			}
		})
	}
}

// TestBearerGate_GatesFileRoutes pins the file-transfer prefix behind the
// gate (add-remote-file-transfer task 1.6, design D1): with the gate
// configured, every /v1/files route — upload init, chunk PUT, commit, abort,
// and the four download shapes — rejects without a credential and reaches
// the downstream handler with the static token, exactly like the proxied
// surface. The routes sit inside the gate by construction at the mount;
// here the same middleware answers for them with a probe downstream.
func TestBearerGate_GatesFileRoutes(t *testing.T) {
	const token = "s3cret"

	called := false
	probe := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		fmt.Fprintln(w, "passed")
	})
	srv := httptest.NewServer(BearerGate(token, newFakeSessions())(probe))
	t.Cleanup(srv.Close)

	routes := []struct {
		name   string
		method string
		path   string
	}{
		{"upload init", http.MethodPost, "/v1/files/uploads"},
		{"chunk put", http.MethodPut, "/v1/files/uploads/0123456789abcdef0123456789abcdef/chunks/0"},
		{"commit", http.MethodPost, "/v1/files/uploads/0123456789abcdef0123456789abcdef/commit"},
		{"abort", http.MethodDelete, "/v1/files/uploads/0123456789abcdef0123456789abcdef"},
		{"attachment download", http.MethodGet, "/v1/files/attachments/0123456789abcdef0123456789abcdef"},
		{"workspace download", http.MethodGet, "/v1/files/workspace?agentID=a&path=b"},
		{"artifact download", http.MethodGet, "/v1/files/artifact?agentID=a&sessionID=&name=report.pdf"},
		{"knowledge download", http.MethodGet, "/v1/files/knowledge/doc-1"},
	}

	for _, tt := range routes {
		t.Run(tt.name+" without credential is rejected", func(t *testing.T) {
			called = false
			req, err := http.NewRequest(tt.method, srv.URL+tt.path, nil)
			require.NoError(t, err)

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			assert.False(t, called, "the gate must not pass an uncredentialed file-route request")
		})
		t.Run(tt.name+" passes with the token", func(t *testing.T) {
			called = false
			req, err := http.NewRequest(tt.method, srv.URL+tt.path, nil)
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+token)

			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, http.StatusOK, resp.StatusCode, "the probe answered: the gate passed")
			assert.True(t, called, "a credentialed file-route request must reach the handler")
		})
	}
}

// TestBearerGate_SessionValidatorErrorFailsClosed pins the validator's error
// path while the gate is active: a store fault behind the validator must
// reject, never widen access.
func TestBearerGate_SessionValidatorErrorFailsClosed(t *testing.T) {
	failing := failingSessions{}
	probe := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "passed")
	})
	srv := httptest.NewServer(BearerGate("static", &failing)(probe))
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/anything", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer some-token")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

// failingSessions is a SessionValidator whose backing store is broken.
type failingSessions struct{}

func (failingSessions) SessionDevice(context.Context, string, time.Time) (store.Device, bool, error) {
	return store.Device{}, false, fmt.Errorf("store down")
}
