package cli

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

// SessionValidator resolves a presented opaque credential to a live device
// session (add-device-pairing design D3): the second credential type the
// gate accepts beside the static bearer token. store.DeviceStore satisfies
// it — SessionDevice answers false for unknown, expired, and revoked-device
// tokens indistinguishably and touches the device's last-seen time on a hit.
type SessionValidator interface {
	SessionDevice(ctx context.Context, token string, now time.Time) (store.Device, bool, error)
}

// BearerGate returns middleware enforcing the public surface's credentials
// (design D7 of server mode; add-device-pairing design D3/D5). With no
// static token configured the returned middleware is a passthrough — the
// local single-user assumption means no authentication is required (spec:
// optional server bearer token, "Token absent from config → clients connect
// without authentication"), regardless of whether a session validator is
// wired. When a token is configured, every request — plain HTTP and
// WebSocket upgrades alike — must either target an exempt pairing route
// (see exemptPairingRoute) or present a credential that constant-time
// matches the static token or resolves to a live device session through the
// validator.
//
// Token delivery story (one mechanism covers HTTP and both WebSocket
// endpoints /wails/events and /wails/stream/ws, which sit in front of the
// Wails handler):
//
//   - "Authorization: Bearer <token>" header — for non-browser clients and
//     for the browser's normal fetch/HTTP traffic;
//   - a single "?token=<token>" query parameter fallback — because browsers
//     cannot set custom headers on `new WebSocket(...)`. The parameter is
//     stripped from the request before it is forwarded downstream, for
//     session credentials exactly as for the static token.
//
// Anything else is rejected with 401 Unauthorized.
func BearerGate(token string, sessions SessionValidator) func(http.Handler) http.Handler {
	if token == "" {
		return func(next http.Handler) http.Handler {
			return next
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if exemptPairingRoute(r.Method, r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			presented, viaQuery := requestToken(r)
			if !credentialAccepted(r.Context(), token, sessions, presented) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="buddies"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if viaQuery {
				// Keep the token out of downstream logs and redirects.
				r2 := r.Clone(r.Context())
				q := r2.URL.Query()
				q.Del("token")
				r2.URL.RawQuery = q.Encode()
				r = r2
			}
			next.ServeHTTP(w, r)
		})
	}
}

// exemptPairingRoute reports whether a request targets one of the routes the
// gate must let through without any credential (add-device-pairing design
// D3), matched on the exact path and method:
//
//   - POST /v1/pair, /v1/challenge, /v1/sessions — the three
//     self-authenticating pairing routes: the presented one-time code or the
//     device-key signature IS the credential, so bearer gating them would
//     make enrollment impossible;
//   - GET /wails/custom.js — the Wails server-mode runtime bootstrap script
//     (application.AssetFileServerFS serves it; @wailsio/runtime loads it via
//     loadOptionalScript on every page load, before the app can enroll or
//     hold a session). GET-only: it is a static script read, never a mutation.
//
// The match is exact on both dimensions: /v1/pair/ or a GET on a pairing
// route falls through to credential validation like any other request.
func exemptPairingRoute(method, path string) bool {
	switch {
	case method == http.MethodPost && path == "/v1/pair",
		method == http.MethodPost && path == "/v1/challenge",
		method == http.MethodPost && path == "/v1/sessions",
		method == http.MethodGet && path == "/wails/custom.js":
		return true
	}
	return false
}

// credentialAccepted decides the presented credential while the gate is
// active (a static token is configured): it must be present, then
// constant-time-match the static token, or resolve through the session
// validator to a live device. A validator error fails closed — an internal
// fault never widens access. The static comparison runs only when a token is
// configured, so an empty token never authenticates an empty credential.
func credentialAccepted(ctx context.Context, token string, sessions SessionValidator, presented string) bool {
	if presented == "" {
		return false
	}
	if token != "" && subtle.ConstantTimeCompare([]byte(presented), []byte(token)) == 1 {
		return true
	}
	if sessions != nil {
		if _, ok, err := sessions.SessionDevice(ctx, presented, time.Now()); err == nil && ok {
			return true
		}
	}
	return false
}

// requestToken extracts the presented token: the Authorization bearer header
// first, the ?token= query parameter second. The boolean reports that the
// token came from the query string.
func requestToken(r *http.Request) (string, bool) {
	auth := r.Header.Get("Authorization")
	if len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
		return strings.TrimSpace(auth[7:]), false
	}
	if t := r.URL.Query().Get("token"); t != "" {
		return t, true
	}
	return "", false
}
