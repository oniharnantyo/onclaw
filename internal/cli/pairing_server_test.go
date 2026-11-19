//go:build server

package cli

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/oniharnantyo/buddies/internal/store/fake"
)

// pairingTestDevice is one enrolled device's client-side material: the
// keypair the routes' happy paths sign with and the enrollment answer.
type pairingTestDevice struct {
	pub      []byte
	priv     ed25519.PrivateKey
	pairBody pairResponse
}

// newPairingTestServer builds the production public-front shape over a fake
// store: the three pairing routes outside the gate, a tokenless (passthrough)
// probe as the "/" fall-through — the same mounting RunServerHost assembles.
func newPairingTestServer(t *testing.T) (*httptest.Server, store.Store) {
	t.Helper()
	st := fake.New()
	h := newPairingHandlers(st.Devices())
	mux := http.NewServeMux()
	registerPairingRoutes(mux, h)
	mux.Handle("/", BearerGate("", st.Devices())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "passed")
	})))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, st
}

// postJSON posts one JSON document and returns the response with its body
// fully read.
func postJSON(t *testing.T, srv *httptest.Server, path string, body any) (*http.Response, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	resp, err := http.Post(srv.URL+path, "application/json", bytes.NewReader(raw))
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, data
}

// b64 encodes raw bytes as base64 std (the locked wire contract's encoding).
func b64(raw []byte) string { return base64.StdEncoding.EncodeToString(raw) }

// newEd25519Device returns a fresh device keypair.
func newEd25519Device(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return pub, priv
}

// enrollEd25519 drives the full enrollment flow for a fresh ed25519 device:
// mint a code, POST /v1/pair, decode the answer.
func enrollEd25519(t *testing.T, srv *httptest.Server, st store.Store, name string) pairingTestDevice {
	t.Helper()
	pub, priv := newEd25519Device(t)
	code, err := st.Devices().MintPairingCode(context.Background(), time.Now(), pairingCodeTTL)
	require.NoError(t, err)

	resp, body := postJSON(t, srv, "/v1/pair", pairRequest{
		Code:      code,
		Name:      name,
		PublicKey: b64(pub),
		Curve:     curveEd25519,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))

	var parsed pairResponse
	require.NoError(t, json.Unmarshal(body, &parsed))
	return pairingTestDevice{pub: pub, priv: priv, pairBody: parsed}
}

// requestChallenge fetches one nonce for the device.
func requestChallenge(t *testing.T, srv *httptest.Server, pub []byte, curve string) challengeResponse {
	t.Helper()
	resp, body := postJSON(t, srv, "/v1/challenge", challengeRequest{PublicKey: b64(pub), Curve: curve})
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	var parsed challengeResponse
	require.NoError(t, json.Unmarshal(body, &parsed))
	return parsed
}

// redeemNonce answers one challenge nonce with the device's ed25519
// signature and POSTs /v1/sessions.
func redeemNonce(t *testing.T, srv *httptest.Server, dev pairingTestDevice, nonce []byte, curve string) (*http.Response, []byte) {
	t.Helper()
	return postJSON(t, srv, "/v1/sessions", sessionRequest{
		PublicKey: b64(dev.pub),
		Curve:     curve,
		Nonce:     b64(nonce),
		Signature: b64(ed25519.Sign(dev.priv, nonce)),
	})
}

// gateAccepts answers whether an ACTIVE gate (a static token configured, so
// the passthrough is off) accepts the presented bearer credential — the
// session-credential acceptance the gate enforces whenever it gates at all.
func gateAccepts(t *testing.T, st store.Store, token string) bool {
	t.Helper()
	probe := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "passed")
	})
	srv := httptest.NewServer(BearerGate("static-gate-test-token", st.Devices())(probe))
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/wails/runtime", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// TestPairRoute_EnrollHappyPath covers the spec's "Successful enrollment"
// scenario: a valid unconsumed code with a fresh public key and name
// registers the device, consumes the code, and returns the server identity
// fingerprint plus a session credential the gate accepts.
func TestPairRoute_EnrollHappyPath(t *testing.T) {
	srv, st := newPairingTestServer(t)
	ctx := context.Background()

	code, err := st.Devices().MintPairingCode(ctx, time.Now(), pairingCodeTTL)
	require.NoError(t, err)
	pub, _ := newEd25519Device(t)

	resp, body := postJSON(t, srv, "/v1/pair", pairRequest{
		Code:      code,
		Name:      "phone",
		PublicKey: b64(pub),
		Curve:     curveEd25519,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))

	var parsed pairResponse
	require.NoError(t, json.Unmarshal(body, &parsed))

	// The answer carries the server identity: raw 32-byte key plus its
	// lowercase-hex SHA-256 fingerprint (locked wire contract).
	serverPub, err := base64.StdEncoding.DecodeString(parsed.ServerPublicKey)
	require.NoError(t, err)
	require.Len(t, serverPub, ed25519.PublicKeySize)
	sum := sha256.Sum256(serverPub)
	require.Equal(t, hex.EncodeToString(sum[:]), parsed.Fingerprint)
	require.Regexp(t, `^[0-9a-f]{64}$`, parsed.Fingerprint)

	// The minted session works immediately and expires ~24h out.
	require.NotEmpty(t, parsed.SessionToken)
	expires, err := time.Parse(time.RFC3339, parsed.SessionExpiresAt)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(sessionTokenTTL), expires, time.Minute)
	require.True(t, gateAccepts(t, st, parsed.SessionToken),
		"the enrollment response's session must pass the gate")

	// Exactly one device row, registered under the presented name and curve.
	devices, err := st.Devices().Devices(ctx)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Equal(t, "phone", devices[0].Name)
	require.Equal(t, curveEd25519, devices[0].Curve)
	require.Equal(t, []byte(pub), devices[0].PublicKey)

	// The code was consumed by the enrollment: reuse after success answers
	// the same indistinguishable 401 (spec: "Code is single-use").
	reusePub, _ := newEd25519Device(t)
	reuseResp, reuseBody := postJSON(t, srv, "/v1/pair", pairRequest{
		Code:      code,
		Name:      "phone",
		PublicKey: b64(reusePub),
		Curve:     curveEd25519,
	})
	require.Equal(t, http.StatusUnauthorized, reuseResp.StatusCode)
	require.Equal(t, pairingDeniedBody, string(reuseBody))

	// And no second device row appeared from the refused reuse.
	devices, err = st.Devices().Devices(ctx)
	require.NoError(t, err)
	require.Len(t, devices, 1)
}

// TestPairRoute_FailuresAreIndistinguishable covers "Wrong code changes
// nothing": unknown, expired, and consumed codes — and every malformed
// presentation — answer the identical 401 body and create no device row.
func TestPairRoute_FailuresAreIndistinguishable(t *testing.T) {
	srv, st := newPairingTestServer(t)
	ctx := context.Background()
	devices := st.Devices()

	now := time.Now()
	expired, err := devices.MintPairingCode(ctx, now.Add(-16*time.Minute), pairingCodeTTL)
	require.NoError(t, err)
	consumed, err := devices.MintPairingCode(ctx, now, pairingCodeTTL)
	require.NoError(t, err)
	ok, err := devices.ConsumePairingCode(ctx, consumed, now)
	require.NoError(t, err)
	require.True(t, ok)

	pub, _ := newEd25519Device(t)
	pubB64 := b64(pub)

	tests := []struct {
		name string
		body pairRequest
	}{
		{name: "unknown code", body: pairRequest{Code: "ZZZZZZZZ", Name: "phone", PublicKey: pubB64, Curve: curveEd25519}},
		{name: "expired code", body: pairRequest{Code: expired, Name: "phone", PublicKey: pubB64, Curve: curveEd25519}},
		{name: "consumed code", body: pairRequest{Code: consumed, Name: "phone", PublicKey: pubB64, Curve: curveEd25519}},
		{name: "empty code", body: pairRequest{Code: "", Name: "phone", PublicKey: pubB64, Curve: curveEd25519}},
		{name: "empty name", body: pairRequest{Code: "whatever", Name: "", PublicKey: pubB64, Curve: curveEd25519}},
		{name: "malformed key", body: pairRequest{Code: "whatever", Name: "phone", PublicKey: "!!!", Curve: curveEd25519}},
		{name: "wrong key length", body: pairRequest{Code: "whatever", Name: "phone", PublicKey: b64(make([]byte, 31)), Curve: curveEd25519}},
		{name: "curve mismatch", body: pairRequest{Code: "whatever", Name: "phone", PublicKey: pubB64, Curve: curveP256}},
		{name: "unknown curve", body: pairRequest{Code: "whatever", Name: "phone", PublicKey: pubB64, Curve: "rsa"}},
		{name: "empty key", body: pairRequest{Code: "whatever", Name: "phone", PublicKey: "", Curve: curveEd25519}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, body := postJSON(t, srv, "/v1/pair", tt.body)
			require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			require.Equal(t, pairingDeniedBody, string(body),
				"every pairing failure answers the identical body")
		})
	}

	t.Run("unreadable body", func(t *testing.T) {
		resp, err := http.Post(srv.URL+"/v1/pair", "application/json", strings.NewReader("{nope"))
		require.NoError(t, err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, pairingDeniedBody, string(raw))
	})

	t.Run("no device row survives any failure", func(t *testing.T) {
		all, err := devices.Devices(ctx)
		require.NoError(t, err)
		require.Empty(t, all)
	})
}

// TestChallengeRoute_VerifiableIdentitySignature covers the identity pinning
// ground (design D4): the challenge returns a nonce the server identity key
// signs over nonce||publicKey, verifiable against the store's identity key.
func TestChallengeRoute_VerifiableIdentitySignature(t *testing.T) {
	srv, st := newPairingTestServer(t)
	ctx := context.Background()

	dev := enrollEd25519(t, srv, st, "phone")
	challenge := requestChallenge(t, srv, dev.pub, curveEd25519)

	nonce, err := base64.StdEncoding.DecodeString(challenge.Nonce)
	require.NoError(t, err)
	require.Len(t, nonce, 32)
	serverPub, err := base64.StdEncoding.DecodeString(challenge.ServerPublicKey)
	require.NoError(t, err)
	require.Len(t, serverPub, ed25519.PublicKeySize)
	signature, err := base64.StdEncoding.DecodeString(challenge.ServerSignature)
	require.NoError(t, err)

	// The presented identity IS the store's identity key.
	pemKey, err := st.Devices().EnsureIdentityKey(ctx)
	require.NoError(t, err)
	block, _ := pem.Decode([]byte(pemKey))
	require.NotNil(t, block)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	require.NoError(t, err)
	identity, ok := parsed.(ed25519.PrivateKey)
	require.True(t, ok)
	require.Equal(t, []byte(identity.Public().(ed25519.PublicKey)), serverPub)

	// The signature covers nonce || publicKey, raw bytes concatenated.
	signed := append(append([]byte{}, nonce...), dev.pub...)
	require.True(t, ed25519.Verify(identity.Public().(ed25519.PublicKey), signed, signature),
		"the server signature must verify over nonce||publicKey")
	require.False(t, ed25519.Verify(identity.Public().(ed25519.PublicKey), nonce, signature),
		"the signature must not verify over the nonce alone")
}

// TestChallengeRoute_UnknownDeviceIsIndistinguishable covers the challenge's
// failure surface: an unknown device answers the identical auth-failure body
// as every other device-auth failure.
func TestChallengeRoute_UnknownDeviceIsIndistinguishable(t *testing.T) {
	srv, _ := newPairingTestServer(t)

	pub, _ := newEd25519Device(t)
	resp, body := postJSON(t, srv, "/v1/challenge", challengeRequest{PublicKey: b64(pub), Curve: curveEd25519})
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	require.Equal(t, authDeniedBody, string(body))

	// A malformed presentation too.
	resp2, body2 := postJSON(t, srv, "/v1/challenge", challengeRequest{PublicKey: "!!!", Curve: curveEd25519})
	require.Equal(t, http.StatusUnauthorized, resp2.StatusCode)
	require.Equal(t, authDeniedBody, string(body2))
	require.Equal(t, body, body2)
}

// TestSessionsRoute_HappyPathAndFailures covers "Session mint and use" and
// the nonce's single-use/TTL contract: a correctly-signed nonce mints a
// working session; wrong, missing, replayed, and unknown nonces — and wrong
// signatures — answer the identical 401.
func TestSessionsRoute_HappyPathAndFailures(t *testing.T) {
	srv, st := newPairingTestServer(t)

	dev := enrollEd25519(t, srv, st, "phone")

	t.Run("correctly signed nonce mints a working session", func(t *testing.T) {
		challenge := requestChallenge(t, srv, dev.pub, curveEd25519)
		nonce, err := base64.StdEncoding.DecodeString(challenge.Nonce)
		require.NoError(t, err)

		resp, body := redeemNonce(t, srv, dev, nonce, curveEd25519)
		require.Equal(t, http.StatusOK, resp.StatusCode, string(body))

		var parsed sessionResponse
		require.NoError(t, json.Unmarshal(body, &parsed))
		require.NotEmpty(t, parsed.SessionToken)
		expires, err := time.Parse(time.RFC3339, parsed.SessionExpiresAt)
		require.NoError(t, err)
		require.WithinDuration(t, time.Now().Add(sessionTokenTTL), expires, time.Minute)
		require.True(t, gateAccepts(t, st, parsed.SessionToken))
	})

	t.Run("replayed nonce is refused identically", func(t *testing.T) {
		challenge := requestChallenge(t, srv, dev.pub, curveEd25519)
		nonce, err := base64.StdEncoding.DecodeString(challenge.Nonce)
		require.NoError(t, err)

		firstResp, _ := redeemNonce(t, srv, dev, nonce, curveEd25519)
		require.Equal(t, http.StatusOK, firstResp.StatusCode)

		resp, body := redeemNonce(t, srv, dev, nonce, curveEd25519)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, authDeniedBody, string(body))
	})

	t.Run("unknown nonce is refused identically", func(t *testing.T) {
		nonce := make([]byte, 32)
		_, err := rand.Read(nonce)
		require.NoError(t, err)
		resp, body := redeemNonce(t, srv, dev, nonce, curveEd25519)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, authDeniedBody, string(body))
	})

	t.Run("wrong signature is refused identically", func(t *testing.T) {
		challenge := requestChallenge(t, srv, dev.pub, curveEd25519)
		nonce, err := base64.StdEncoding.DecodeString(challenge.Nonce)
		require.NoError(t, err)

		_, otherPriv := newEd25519Device(t)
		wrong := sessionRequest{
			PublicKey: b64(dev.pub),
			Curve:     curveEd25519,
			Nonce:     b64(nonce),
			Signature: b64(ed25519.Sign(otherPriv, nonce)),
		}
		resp, body := postJSON(t, srv, "/v1/sessions", wrong)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, authDeniedBody, string(body))
	})

	t.Run("missing nonce is refused identically", func(t *testing.T) {
		resp, body := postJSON(t, srv, "/v1/sessions", sessionRequest{
			PublicKey: b64(dev.pub),
			Curve:     curveEd25519,
			Nonce:     "",
			Signature: b64(make([]byte, ed25519.SignatureSize)),
		})
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, authDeniedBody, string(body))
	})
}

// TestRevokedDevice_LosesAccessImmediately covers "Revoked device loses
// access at once": after revocation the challenge fails, the sessions route
// fails, and the device's already-minted session no longer passes the gate.
func TestRevokedDevice_LosesAccessImmediately(t *testing.T) {
	srv, st := newPairingTestServer(t)
	ctx := context.Background()

	dev := enrollEd25519(t, srv, st, "phone")
	require.True(t, gateAccepts(t, st, dev.pairBody.SessionToken))

	// A nonce obtained before revocation: redemption must still fail on the
	// gone device row.
	challenge := requestChallenge(t, srv, dev.pub, curveEd25519)
	nonce, err := base64.StdEncoding.DecodeString(challenge.Nonce)
	require.NoError(t, err)

	devices, err := st.Devices().Devices(ctx)
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.NoError(t, st.Devices().RevokeDevice(ctx, devices[0].ID))

	t.Run("challenge fails", func(t *testing.T) {
		resp, body := postJSON(t, srv, "/v1/challenge", challengeRequest{PublicKey: b64(dev.pub), Curve: curveEd25519})
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, authDeniedBody, string(body))
	})

	t.Run("sessions fail", func(t *testing.T) {
		resp, body := redeemNonce(t, srv, dev, nonce, curveEd25519)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, authDeniedBody, string(body))
	})

	t.Run("minted session no longer passes the gate", func(t *testing.T) {
		require.False(t, gateAccepts(t, st, dev.pairBody.SessionToken))
	})

	t.Run("revocation removes the device row", func(t *testing.T) {
		all, err := st.Devices().Devices(ctx)
		require.NoError(t, err)
		require.Empty(t, all)
	})
}

// TestP256Device_EnrollAndSessions covers the p256 path (design: the client
// picks the curve the server accepts — WebCrypto ECDSA P-256 emits raw IEEE
// P1363 r||s over SHA-256): enrollment, challenge, raw-signature redemption,
// and DER-signature refusal.
func TestP256Device_EnrollAndSessions(t *testing.T) {
	srv, st := newPairingTestServer(t)
	ctx := context.Background()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	point := make([]byte, 65)
	point[0] = 0x04
	priv.X.FillBytes(point[1:33])
	priv.Y.FillBytes(point[33:65])

	code, err := st.Devices().MintPairingCode(ctx, time.Now(), pairingCodeTTL)
	require.NoError(t, err)
	resp, body := postJSON(t, srv, "/v1/pair", pairRequest{
		Code:      code,
		Name:      "tablet",
		PublicKey: b64(point),
		Curve:     curveP256,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	var enrolled pairResponse
	require.NoError(t, json.Unmarshal(body, &enrolled))

	// A malformed point is refused at enrollment with the same body.
	badPoint := append([]byte{0x04}, make([]byte, 64)...)
	resp2, body2 := postJSON(t, srv, "/v1/pair", pairRequest{
		Code:      "whatever",
		Name:      "nope",
		PublicKey: b64(badPoint),
		Curve:     curveP256,
	})
	require.Equal(t, http.StatusUnauthorized, resp2.StatusCode)
	require.Equal(t, pairingDeniedBody, string(body2))

	// Challenge, then a raw r||s signature over the SHA-256 digest.
	challenge := requestChallenge(t, srv, point, curveP256)
	nonce, err := base64.StdEncoding.DecodeString(challenge.Nonce)
	require.NoError(t, err)
	digest := sha256.Sum256(nonce)
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	require.NoError(t, err)
	raw := make([]byte, 64)
	r.FillBytes(raw[:32])
	s.FillBytes(raw[32:])

	redeem, redeemBody := postJSON(t, srv, "/v1/sessions", sessionRequest{
		PublicKey: b64(point),
		Curve:     curveP256,
		Nonce:     b64(nonce),
		Signature: b64(raw),
	})
	require.Equal(t, http.StatusOK, redeem.StatusCode, string(redeemBody))
	var session sessionResponse
	require.NoError(t, json.Unmarshal(redeemBody, &session))
	require.NotEmpty(t, session.SessionToken)
	require.True(t, gateAccepts(t, st, session.SessionToken))

	// A DER (ASN.1) signature is exactly the "anything else" the contract
	// rejects: WebCrypto emits raw P1363, never DER.
	challenge2 := requestChallenge(t, srv, point, curveP256)
	nonce2, err := base64.StdEncoding.DecodeString(challenge2.Nonce)
	require.NoError(t, err)
	digest2 := sha256.Sum256(nonce2)
	der, err := ecdsa.SignASN1(rand.Reader, priv, digest2[:])
	require.NoError(t, err)
	redeem2, redeem2Body := postJSON(t, srv, "/v1/sessions", sessionRequest{
		PublicKey: b64(point),
		Curve:     curveP256,
		Nonce:     b64(nonce2),
		Signature: b64(der),
	})
	require.Equal(t, http.StatusUnauthorized, redeem2.StatusCode)
	require.Equal(t, authDeniedBody, string(redeem2Body))
}

// TestNonceStore_SingleUseAndTTL pins the nonce store's own contract:
// redemption consumes, expiry answers false, unknown nonces answer false.
func TestNonceStore_SingleUseAndTTL(t *testing.T) {
	n := newNonceStore()
	now := time.Now()
	raw := []byte("0123456789abcdef0123456789abcdef")

	n.issue(raw, now, challengeNonceTTL)
	require.True(t, n.redeem(raw, now.Add(time.Minute)))
	require.False(t, n.redeem(raw, now.Add(time.Minute)), "a nonce is single-use")

	n.issue(raw, now, challengeNonceTTL)
	require.False(t, n.redeem(raw, now.Add(6*time.Minute)), "an expired nonce is refused")
	require.False(t, n.redeem([]byte("other"), now), "unknown nonces are refused")
}

// TestPublicFrontShape pins the mounting RunServerHost assembles: the
// pairing routes live outside the gate, everything else falls through to the
// gated branch — which, with a token configured, exempts the proxied
// /wails/custom.js read, gates a non-POST on a pairing path like any request,
// and rejects credential-less calls; with no token configured the gate is the
// spec's passthrough (optional server bearer token), so the same front serves
// everything unauthenticated.
func TestPublicFrontShape(t *testing.T) {
	st := fake.New()
	newFront := func(t *testing.T, token string) *httptest.Server {
		t.Helper()
		h := newPairingHandlers(st.Devices())
		mux := http.NewServeMux()
		registerPairingRoutes(mux, h)
		mux.Handle("/", BearerGate(token, st.Devices())(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprintln(w, "passed")
		})))
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		return srv
	}

	t.Run("no token configured: every path passes through unauthenticated", func(t *testing.T) {
		srv := newFront(t, "")

		for _, path := range []string{"/wails/runtime", "/wails/custom.js", "/v1/pair"} {
			resp, err := http.Get(srv.URL + path)
			require.NoError(t, err)
			raw, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			resp.Body.Close()
			require.Equal(t, http.StatusOK, resp.StatusCode, path)
			require.Equal(t, "passed\n", string(raw), path)
		}
	})

	t.Run("token configured: the gated branch still fronts the pairing routes", func(t *testing.T) {
		srv := newFront(t, "static")

		t.Run("custom.js passes the gate without a credential", func(t *testing.T) {
			resp, err := http.Get(srv.URL + "/wails/custom.js")
			require.NoError(t, err)
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, resp.StatusCode)
			require.Equal(t, "passed\n", string(raw))
		})

		t.Run("non-POST on a pairing path reaches the gate and is rejected", func(t *testing.T) {
			resp, err := http.Get(srv.URL + "/v1/pair")
			require.NoError(t, err)
			defer resp.Body.Close()
			raw, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
			require.Equal(t, "unauthorized\n", string(raw), "the gate's own 401 shape")
		})

		t.Run("other paths require a credential", func(t *testing.T) {
			resp, err := http.Get(srv.URL + "/wails/runtime")
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		})
	})
}

// TestFirstBootPairingCode pins the first-boot mint's condition (spec: "First
// boot mints a code"): with no devices enrolled and no unconsumed, unexpired
// code outstanding, a code is minted and its plaintext reaches the log; a
// device, or a live code, suppresses the mint — but an expired-only code does
// not, and a probe fault fails closed without minting. The probe is the
// store's own DeviceStore.HasLivePairingCode (the production call passes the
// method value), so the live/expired-code scenarios exercise the real
// hash-only probe against store state; only the fault case injects.
func TestFirstBootPairingCode(t *testing.T) {
	t0 := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()
	logf := func(string, ...any) {}

	t.Run("mints when no devices and no live code", func(t *testing.T) {
		st := fake.New()
		var logged []string
		code, err := mintFirstBootPairingCode(ctx, st.Devices(), st.Devices().HasLivePairingCode, t0, func(format string, args ...any) {
			logged = append(logged, fmt.Sprintf(format, args...))
		})
		require.NoError(t, err)
		require.Len(t, code, 8)
		require.Len(t, logged, 1)
		require.Contains(t, logged[0], code, "the plaintext must reach the log")
		require.Contains(t, logged[0], "expires in 15m")
	})

	t.Run("skips when a device is enrolled", func(t *testing.T) {
		st := fake.New()
		_, err := st.Devices().RegisterDevice(ctx, "d", make([]byte, ed25519.PublicKeySize), curveEd25519)
		require.NoError(t, err)
		code, err := mintFirstBootPairingCode(ctx, st.Devices(), st.Devices().HasLivePairingCode, t0, logf)
		require.NoError(t, err)
		require.Empty(t, code)
	})

	t.Run("skips when an unconsumed code exists", func(t *testing.T) {
		st := fake.New()
		_, err := st.Devices().MintPairingCode(ctx, t0, pairingCodeTTL)
		require.NoError(t, err)
		code, err := mintFirstBootPairingCode(ctx, st.Devices(), st.Devices().HasLivePairingCode, t0, logf)
		require.NoError(t, err)
		require.Empty(t, code)
	})

	t.Run("does not skip when only an expired code exists", func(t *testing.T) {
		st := fake.New()
		_, err := st.Devices().MintPairingCode(ctx, t0.Add(-16*time.Minute), pairingCodeTTL)
		require.NoError(t, err)
		code, err := mintFirstBootPairingCode(ctx, st.Devices(), st.Devices().HasLivePairingCode, t0, logf)
		require.NoError(t, err)
		require.Len(t, code, 8)
	})

	t.Run("probe fault fails closed", func(t *testing.T) {
		st := fake.New()
		broken := func(context.Context, time.Time) (bool, error) { return false, fmt.Errorf("store down") }
		code, err := mintFirstBootPairingCode(ctx, st.Devices(), broken, t0, logf)
		require.Error(t, err)
		require.Empty(t, code)
	})
}
