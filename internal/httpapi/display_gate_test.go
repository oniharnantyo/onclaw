// The BearerGate mount contract for the machine display route
// (add-machine-sandbox tasks 3.1/3.2, design D3: the display port has NO
// auth of its own — it never faces the network except through the gate).
// The gate lives in internal/cli and wraps the handler WHOLESALE at the
// mount (server_host.go: mux.Handle("/v1/files/", BearerGate(...)(files)) —
// the same wrapper instance covers the second /v1/machines/ mount), so this
// file is the one place a cross-package test is warranted: it mounts the
// handler through the REAL gate exactly the way the server front does and
// pins the refusal parity — an unauthenticated display request is refused
// with the same fixed 401 as every other gated path, upgrades included,
// and an authenticated request reaches the handler (its fixed 404 here,
// the resolver being unwired).
package httpapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/cli"
	"github.com/oniharnantyo/buddies/internal/httpapi"
)

const (
	gateToken  = "secret-token"
	machineWS  = "/v1/machines/agent-a/display/websockify"
	filesRoute = "/v1/files/uploads"
)

func TestDisplayRoute_RidesBearerGate(t *testing.T) {
	h := httpapi.New(httpapi.Deps{}) // nothing wired: every resolved path is the fixed 404
	t.Cleanup(h.Stop)

	// The mount shape the server front uses: BOTH prefixes wrapped in the
	// same gate construction (the handler dispatches the two subtrees).
	gate := cli.BearerGate(gateToken, nil)
	mux := http.NewServeMux()
	mux.Handle("/v1/files/", gate(h))
	mux.Handle("/v1/machines/", gate(h))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Unauthenticated: the display route refuses exactly like the files
	// routes — same status, same fixed body, plain HTTP and WS upgrade
	// attempts alike.
	for _, target := range []string{machineWS, filesRoute} {
		resp, err := http.Get(srv.URL + target)
		require.NoError(t, err)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, "%q: unauthenticated", target)
		require.Equal(t, "unauthorized\n", body(t, resp), "%q: the fixed gate body", target)

		req, err := http.NewRequest(http.MethodGet, srv.URL+target, nil)
		require.NoError(t, err)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		resp2, err := srv.Client().Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusUnauthorized, resp2.StatusCode, "%q: unauthenticated upgrade attempt", target)
		require.Equal(t, "unauthorized\n", body(t, resp2), "%q: upgrades ride the same gate", target)
	}

	// Authenticated: the gate passes the request INTO the handler — the
	// answer flips from the gate's 401 to the handler's own fixed 404
	// (resolver unwired), never a second-class auth answer.
	req, err := http.NewRequest(http.MethodGet, srv.URL+machineWS, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+gateToken)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, resp.StatusCode, "authenticated reaches the handler")
	require.Equal(t, "not found\n", body(t, resp), "the handler's fixed 404")
}

func body(t *testing.T, resp *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	resp.Body.Close()
	return string(raw)
}
