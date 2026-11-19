//go:build server

package cli

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/agents"
	"github.com/oniharnantyo/buddies/internal/browseruse"
	"github.com/oniharnantyo/buddies/internal/services"
)

// The gateway-side client routes (add-client-takeover): the presence
// heartbeat lands in the service, the jar delivery reaches the runtime seam
// with the parsed jar, every failure answers its one fixed body, and no
// cookie-derived material beyond a count ever reaches a log line.

// validInterruptID is a well-formed 128-bit hex interrupt id — the same
// shape the card's newAttentionID mints, which is what the route keys on.
const validInterruptID = "0123456789abcdef0123456789abcdef"

// jarDeliveryRecord is one recorded delivery call.
type jarDeliveryRecord struct {
	interruptID string
	jar         browseruse.CookieJarFile
}

// newClientBridgeUnderTest builds the composed handler over a noop presence
// service and a recording deliverer with the given canned error (nil = 204).
func newClientBridgeUnderTest(deliverErr error) (http.Handler, *services.ClientBridgeService, *[]jarDeliveryRecord) {
	presence := services.NewClientBridgeService(services.Noop{})
	var got []jarDeliveryRecord
	deliver := func(_ context.Context, interruptID string, jar browseruse.CookieJarFile) error {
		got = append(got, jarDeliveryRecord{interruptID: interruptID, jar: jar})
		return deliverErr
	}
	return newClientBridgeHandler(presence, deliver, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot) // the proxy stand-in's unmistakable answer
	})), presence, &got
}

// serveClientBridge drives one request through the composed handler.
func serveClientBridge(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestClientBridgeAnnounce(t *testing.T) {
	h, presence, _ := newClientBridgeUnderTest(nil)

	rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/announce",
		`{"available":true,"capabilities":["client-takeover"]}`)
	require.Equal(t, http.StatusNoContent, rec.Code)

	available, caps := presence.Available()
	require.True(t, available, "the heartbeat landed in the service")
	require.Equal(t, []string{"client-takeover"}, caps)

	// Withdrawal: also 204, and the service flips.
	rec = serveClientBridge(t, h, http.MethodPost, "/v1/client/announce",
		`{"available":false,"capabilities":[]}`)
	require.Equal(t, http.StatusNoContent, rec.Code)
	available, caps = presence.Available()
	require.False(t, available)
	require.Nil(t, caps)
}

func TestClientBridgeAnnounceMalformed(t *testing.T) {
	h, _, _ := newClientBridgeUnderTest(nil)

	rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/announce", `{not json`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.JSONEq(t, clientBridgeBadRequest, rec.Body.String())
}

func TestClientBridgeJarDelivery(t *testing.T) {
	h, _, got := newClientBridgeUnderTest(nil)

	jar := `{"cookies":[{"name":"sid","value":"fresh-session","domain":"example.com","path":"/",
		"expires":1900000000,"secure":true,"httpOnly":true,"sameSite":"Lax"}]}`
	rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+validInterruptID+"/jar", jar)
	require.Equal(t, http.StatusNoContent, rec.Code)

	require.Len(t, *got, 1, "the delivery reached the runtime seam")
	require.Equal(t, validInterruptID, (*got)[0].interruptID,
		"the card's interrupt id is what the seam receives")
	require.Len(t, (*got)[0].jar.Cookies, 1)
	require.Equal(t, "sid", (*got)[0].jar.Cookies[0].Name)
	require.True(t, (*got)[0].jar.Cookies[0].HTTPOnly, "the browser-level jar shape survives the decode")
}

func TestClientBridgeJarGuards(t *testing.T) {
	t.Run("invalid interrupt id format answers the fixed 404", func(t *testing.T) {
		h, _, got := newClientBridgeUnderTest(nil)
		for _, id := range []string{"short", validInterruptID + "extra", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
			rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+id+"/jar",
				`{"cookies":[{"name":"sid","value":"v"}]}`)
			require.Equal(t, http.StatusNotFound, rec.Code, "id %q", id)
			require.JSONEq(t, clientBridgeNotFound, rec.Body.String())
		}
		require.Empty(t, *got, "no delivery may fire for a malformed id")
	})

	t.Run("unknown interrupt id answers the fixed 404", func(t *testing.T) {
		h, _, got := newClientBridgeUnderTest(agents.ErrInputNotPending)
		rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+validInterruptID+"/jar",
			`{"cookies":[{"name":"sid","value":"v"}]}`)
		require.Equal(t, http.StatusNotFound, rec.Code)
		require.JSONEq(t, clientBridgeNotFound, rec.Body.String())
		require.Len(t, *got, 1, "the runtime seam was consulted and refused")
	})

	t.Run("a malformed body answers the fixed 400", func(t *testing.T) {
		h, _, got := newClientBridgeUnderTest(nil)
		rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+validInterruptID+"/jar", `{not json`)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.JSONEq(t, clientBridgeBadRequest, rec.Body.String())
		require.Empty(t, *got)
	})

	t.Run("an oversized body answers the fixed 400", func(t *testing.T) {
		h, _, got := newClientBridgeUnderTest(nil)
		big := `{"cookies":[{"name":"sid","value":"` + strings.Repeat("x", maxJarBodyBytes) + `"}]}`
		rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+validInterruptID+"/jar", big)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Empty(t, *got)
	})

	t.Run("an invalid jar answers the fixed 400", func(t *testing.T) {
		h, _, got := newClientBridgeUnderTest(nil)
		rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+validInterruptID+"/jar", `{"cookies":[]}`)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Empty(t, *got, "the gateway-side guard mirrors the child's rule")
	})

	t.Run("a refused delivery answers the fixed 503", func(t *testing.T) {
		h, _, got := newClientBridgeUnderTest(errors.New("child is restarting"))
		rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+validInterruptID+"/jar",
			`{"cookies":[{"name":"sid","value":"v"}]}`)
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
		require.JSONEq(t, clientBridgeUnavailable, rec.Body.String())
		require.Len(t, *got, 1)
	})

	t.Run("other methods fall through to the proxy branch", func(t *testing.T) {
		h, _, _ := newClientBridgeUnderTest(nil)
		rec := serveClientBridge(t, h, http.MethodGet, "/v1/client/takeover/"+validInterruptID+"/jar", "")
		require.Equal(t, http.StatusTeapot, rec.Code, "the fallback (the Wails proxy stand-in) answers")
	})
}

// TestClientBridgeJarLogDiscipline pins the redaction rule: exactly the
// interrupt id, the cookie count, and the status reach the log — never a
// cookie name, value, domain, or any body material (add-client-takeover spec:
// cookies never leak to logs).
func TestClientBridgeJarLogDiscipline(t *testing.T) {
	h, _, _ := newClientBridgeUnderTest(nil)

	const (
		cookieName  = "sid-canary-name"
		cookieValue = "sid-canary-VALUE-nobody-may-log"
		cookieDom   = "canary.example.com"
	)
	orig := log.Writer()
	sink := &strings.Builder{}
	log.SetOutput(sink)
	defer log.SetOutput(orig)

	body := `{"cookies":[{"name":"` + cookieName + `","value":"` + cookieValue + `","domain":"` + cookieDom + `"}]}`
	rec := serveClientBridge(t, h, http.MethodPost, "/v1/client/takeover/"+validInterruptID+"/jar", body)
	require.Equal(t, http.StatusNoContent, rec.Code)

	logged := sink.String()
	require.Contains(t, logged, "interrupt="+validInterruptID, "the interrupt id is the log's address")
	require.Contains(t, logged, "cookies=1", "the count is the log's only jar-derived fact")
	require.NotContains(t, logged, cookieName)
	require.NotContains(t, logged, cookieValue)
	require.NotContains(t, logged, cookieDom)
	require.NotContains(t, logged, `"cookies"`)
}
