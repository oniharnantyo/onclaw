package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/cli"
	"github.com/oniharnantyo/buddies/internal/httpapi"
)

// The BearerGate mount contract for the takeover stream route
// (add-remote-takeover-viewer task 2.1, design D3): the lane rides the
// public server inside the same wholesale gate wrap as the files and
// machine-display prefixes (server_host.go mounts one wrapped handler per
// prefix). An unauthenticated request — plain GET or a WS upgrade attempt
// alike — is refused with the same fixed 401 as every other gated path, and
// an authenticated request reaches the handler, whose own fixed 404 (the
// takeover backend unwired or the session unknown) replaces the gate's
// answer. The gate is the REAL cli.BearerGate, mounted exactly the way the
// server front does; the lane behavior itself is covered in-package by
// takeover_test.go.

// fakeGateTakeover implements httpapi.TakeoverStreamBackend with every
// session unknown (ok=false) — enough to prove an authenticated request
// passes through the gate into the wired handler.
type fakeGateTakeover struct{}

func (fakeGateTakeover) Stream(context.Context, string) (<-chan []byte, chan<- []byte, bool, error) {
	return nil, nil, false, nil
}

func TestTakeoverRoute_RidesBearerGate(t *testing.T) {
	h := httpapi.New(httpapi.Deps{}) // nothing wired: the takeover route is inert
	t.Cleanup(h.Stop)

	// The mount shape the server front uses: each prefix wrapped in the same
	// gate construction (the handler dispatches the subtrees).
	gate := cli.BearerGate(gateToken, nil)
	mux := http.NewServeMux()
	mux.Handle("/v1/files/", gate(h))
	mux.Handle("/v1/machines/", gate(h))
	mux.Handle("/v1/takeover/", gate(h))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	target := "/v1/takeover/sess-1/stream"

	// Unauthenticated: the takeover route refuses exactly like the files and
	// display routes — same status, same fixed body, plain HTTP and WS
	// upgrade attempts alike.
	resp, err := http.Get(srv.URL + target)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode, "unauthenticated GET")
	require.Equal(t, "unauthorized\n", body(t, resp), "the fixed gate body")

	req, err := http.NewRequest(http.MethodGet, srv.URL+target, nil)
	require.NoError(t, err)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	resp2, err := srv.Client().Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, resp2.StatusCode, "unauthenticated upgrade attempt")
	require.Equal(t, "unauthorized\n", body(t, resp2), "upgrades ride the same gate")

	// Authenticated with the backend unwired: the gate passes the request
	// INTO the handler — the answer flips from the gate's 401 to the
	// handler's own fixed 404, never a second-class auth answer.
	req3, err := http.NewRequest(http.MethodGet, srv.URL+target, nil)
	require.NoError(t, err)
	req3.Header.Set("Authorization", "Bearer "+gateToken)
	resp3, err := srv.Client().Do(req3)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, resp3.StatusCode, "authenticated reaches the handler")
	require.Equal(t, "not found\n", body(t, resp3), "the handler's fixed 404")

	// Authenticated with a wired backend refusing the session: the same
	// fixed 404 — the route's own refusal, not the gate's.
	wired := http.NewServeMux()
	wired.Handle("/v1/takeover/", gate(httpapi.New(httpapi.Deps{Takeover: fakeGateTakeover{}})))
	wsrv := httptest.NewServer(wired)
	defer wsrv.Close()

	req4, err := http.NewRequest(http.MethodGet, wsrv.URL+target, nil)
	require.NoError(t, err)
	req4.Header.Set("Authorization", "Bearer "+gateToken)
	resp4, err := wsrv.Client().Do(req4)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, resp4.StatusCode, "authenticated unknown session")
	require.Equal(t, "not found\n", body(t, resp4), "the wired handler's fixed 404")
}
