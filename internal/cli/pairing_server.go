//go:build server

package cli

import (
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
	"log"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

// pairingCodeTTL is the one-time pairing code lifetime (spec: pairing code
// lifecycle — single-use, expires after 15 minutes).
const pairingCodeTTL = 15 * time.Minute

// sessionTokenTTL is the device session token lifetime (locked wire
// contract, add-device-pairing task 2.3): minted via DeviceStore.MintSession.
const sessionTokenTTL = 24 * time.Hour

// challengeNonceTTL is the single-use challenge nonce lifetime: a client has
// five minutes between fetching its nonce and redeeming it.
const challengeNonceTTL = 5 * time.Minute

// maxPairingBodyBytes bounds every pairing route's request body; all three
// payloads are small JSON documents (a code, a name, base64 keys).
const maxPairingBodyBytes = 64 << 10

// The two curves the store's schema CHECK constraint and the locked wire
// contract both pin.
const (
	curveEd25519 = "ed25519"
	curveP256    = "p256"
)

// The two indistinguishable 401 bodies (locked wire contract: every failure
// of a route answers byte-identically so the response leaks nothing about
// which check failed).
const (
	pairingDeniedBody = `{"error":"pairing failed"}`
	authDeniedBody    = `{"error":"authentication failed"}`
)

// pairingHandlers serves the three self-authenticating device-pairing routes
// on the public surface (add-device-pairing tasks 2.2/2.3, locked wire
// contract): POST /v1/pair enrolls a device from a one-time code,
// POST /v1/challenge issues a signed nonce, and POST /v1/sessions redeems a
// correctly-signed nonce for a session token.
type pairingHandlers struct {
	devices store.DeviceStore
	nonces  *nonceStore
}

// newPairingHandlers binds the routes to a device store.
func newPairingHandlers(devices store.DeviceStore) *pairingHandlers {
	return &pairingHandlers{devices: devices, nonces: newNonceStore()}
}

// registerPairingRoutes mounts the three routes on mux with POST-method
// patterns: any other method or path spelling falls through to the gated
// branch, where the gate's exemption (exemptPairingRoute) is exact too — so
// a GET /v1/pair still requires a credential.
func registerPairingRoutes(mux *http.ServeMux, h *pairingHandlers) {
	mux.HandleFunc("POST /v1/pair", h.handlePair)
	mux.HandleFunc("POST /v1/challenge", h.handleChallenge)
	mux.HandleFunc("POST /v1/sessions", h.handleSessions)
}

// pairRequest is the POST /v1/pair body (locked wire contract): publicKey is
// base64 std RFC4648 of the RAW device public key bytes.
type pairRequest struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	PublicKey string `json:"publicKey"`
	Curve     string `json:"curve"`
}

// pairResponse is the POST /v1/pair success body (locked wire contract).
type pairResponse struct {
	ServerPublicKey  string `json:"serverPublicKey"`
	Fingerprint      string `json:"fingerprint"`
	SessionToken     string `json:"sessionToken"`
	SessionExpiresAt string `json:"sessionExpiresAt"`
}

// handlePair enrolls one device: consume the one-time code, register the
// device, mint its first session. The enrollment order is locked (Consume →
// Register → Mint); a burned code on a failed register is acceptable, and no
// device row may survive a failed enrollment (a MintSession failure revokes
// the just-registered device before denying).
func (h *pairingHandlers) handlePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePairingDenied(w)
		return
	}
	var req pairRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPairingBodyBytes)).Decode(&req); err != nil {
		writePairingDenied(w)
		return
	}
	publicKey, err := decodeDeviceKey(req.Curve, req.PublicKey)
	if err != nil || req.Code == "" || req.Name == "" {
		writePairingDenied(w)
		return
	}

	ctx := r.Context()
	// The identity resolution runs before the code is consumed: an identity
	// failure must not burn the one-time code (nothing else is mutated yet).
	_, identityPub, err := identitySigner(ctx, h.devices)
	if err != nil {
		log.Printf("pair: resolve server identity: %v", err)
		writePairingDenied(w)
		return
	}
	consumed, err := h.devices.ConsumePairingCode(ctx, req.Code, time.Now())
	if err != nil || !consumed {
		if err != nil {
			log.Printf("pair: consume code: %v", err)
		}
		writePairingDenied(w)
		return
	}
	device, err := h.devices.RegisterDevice(ctx, req.Name, publicKey, req.Curve)
	if err != nil {
		// The code is already burned (acceptable per the locked contract);
		// no device row exists on a RegisterDevice failure.
		log.Printf("pair: register device: %v", err)
		writePairingDenied(w)
		return
	}
	token, expires, err := h.devices.MintSession(ctx, device.ID, time.Now(), sessionTokenTTL)
	if err != nil {
		// No device row may survive a failed enrollment: undo the register.
		if revErr := h.devices.RevokeDevice(ctx, device.ID); revErr != nil {
			log.Printf("pair: revoke device after failed mint: %v", revErr)
		}
		log.Printf("pair: mint session: %v", err)
		writePairingDenied(w)
		return
	}

	writeJSON(w, http.StatusOK, pairResponse{
		ServerPublicKey:  base64.StdEncoding.EncodeToString(identityPub),
		Fingerprint:      identityFingerprint(identityPub),
		SessionToken:     token,
		SessionExpiresAt: expires.UTC().Format(time.RFC3339),
	})
}

// challengeRequest is the POST /v1/challenge body (locked wire contract).
type challengeRequest struct {
	PublicKey string `json:"publicKey"`
	Curve     string `json:"curve"`
}

// challengeResponse is the POST /v1/challenge success body: the server's
// identity signature covers nonce || publicKey (raw bytes concatenated), so
// a client can pin the identity fingerprint before it ever signs anything.
type challengeResponse struct {
	Nonce           string `json:"nonce"`
	ServerPublicKey string `json:"serverPublicKey"`
	ServerSignature string `json:"serverSignature"`
}

// handleChallenge issues a fresh single-use nonce and the server identity's
// Ed25519 signature over nonce || publicKey. Unknown or malformed devices
// answer the one indistinguishable auth failure.
func (h *pairingHandlers) handleChallenge(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAuthDenied(w)
		return
	}
	var req challengeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPairingBodyBytes)).Decode(&req); err != nil {
		writeAuthDenied(w)
		return
	}
	publicKey, err := decodeDeviceKey(req.Curve, req.PublicKey)
	if err != nil {
		writeAuthDenied(w)
		return
	}

	ctx := r.Context()
	device, err := h.devices.DeviceByPublicKey(ctx, publicKey)
	if err != nil || device.Curve != req.Curve {
		writeAuthDenied(w)
		return
	}
	signer, identityPub, err := identitySigner(ctx, h.devices)
	if err != nil {
		log.Printf("challenge: resolve server identity: %v", err)
		writeAuthDenied(w)
		return
	}

	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		log.Printf("challenge: mint nonce: %v", err)
		writeAuthDenied(w)
		return
	}
	h.nonces.issue(nonce, time.Now(), challengeNonceTTL)

	// The signature covers the raw nonce bytes followed by the raw device
	// public key bytes (locked wire contract).
	signed := make([]byte, 0, len(nonce)+len(publicKey))
	signed = append(signed, nonce...)
	signed = append(signed, publicKey...)

	writeJSON(w, http.StatusOK, challengeResponse{
		Nonce:           base64.StdEncoding.EncodeToString(nonce),
		ServerPublicKey: base64.StdEncoding.EncodeToString(identityPub),
		ServerSignature: base64.StdEncoding.EncodeToString(ed25519.Sign(signer, signed)),
	})
}

// sessionRequest is the POST /v1/sessions body (locked wire contract): the
// signature is the device key's signature over the nonce's raw bytes — for
// p256 devices a raw IEEE P1363 r||s (exactly 64 bytes, never DER) over the
// SHA-256 digest, matching what WebCrypto's ECDSA produces.
type sessionRequest struct {
	PublicKey string `json:"publicKey"`
	Curve     string `json:"curve"`
	Nonce     string `json:"nonce"`
	Signature string `json:"signature"`
}

// sessionResponse is the POST /v1/sessions success body (locked wire
// contract).
type sessionResponse struct {
	SessionToken     string `json:"sessionToken"`
	SessionExpiresAt string `json:"sessionExpiresAt"`
}

// handleSessions redeems a single-use nonce for a session token: look the
// device up, consume the nonce (single-use, on redemption), verify the
// device's signature over the nonce, mint the session. Every failure —
// unknown device, missing/expired/replayed nonce, bad signature — answers
// the one indistinguishable auth failure.
func (h *pairingHandlers) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAuthDenied(w)
		return
	}
	var req sessionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPairingBodyBytes)).Decode(&req); err != nil {
		writeAuthDenied(w)
		return
	}
	publicKey, err := decodeDeviceKey(req.Curve, req.PublicKey)
	if err != nil {
		writeAuthDenied(w)
		return
	}
	nonce, err := base64.StdEncoding.DecodeString(req.Nonce)
	if err != nil {
		writeAuthDenied(w)
		return
	}

	ctx := r.Context()
	device, err := h.devices.DeviceByPublicKey(ctx, publicKey)
	if err != nil || device.Curve != req.Curve {
		writeAuthDenied(w)
		return
	}
	// Consume on redemption: the nonce is popped before the signature check,
	// so a redeem can never succeed twice regardless of interleaving.
	if !h.nonces.redeem(nonce, time.Now()) {
		writeAuthDenied(w)
		return
	}
	signature, err := base64.StdEncoding.DecodeString(req.Signature)
	if err != nil || !verifyDeviceSignature(device.Curve, device.PublicKey, nonce, signature) {
		writeAuthDenied(w)
		return
	}

	token, expires, err := h.devices.MintSession(ctx, device.ID, time.Now(), sessionTokenTTL)
	if err != nil {
		log.Printf("sessions: mint session: %v", err)
		writeAuthDenied(w)
		return
	}

	writeJSON(w, http.StatusOK, sessionResponse{
		SessionToken:     token,
		SessionExpiresAt: expires.UTC().Format(time.RFC3339),
	})
}

// decodeDeviceKey decodes a base64 std raw public key and validates it
// against its declared curve (locked wire contract): ed25519 is 32 raw
// bytes; p256 is the 65-byte uncompressed point 0x04||X||Y on the P-256
// curve. Anything else is refused.
func decodeDeviceKey(curve, encoded string) ([]byte, error) {
	publicKey, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if err := validateDeviceKey(curve, publicKey); err != nil {
		return nil, err
	}
	return publicKey, nil
}

// validateDeviceKey checks raw key bytes against the curve's shape.
func validateDeviceKey(curve string, publicKey []byte) error {
	switch curve {
	case curveEd25519:
		if len(publicKey) != ed25519.PublicKeySize {
			return fmt.Errorf("ed25519 public key must be %d bytes, got %d", ed25519.PublicKeySize, len(publicKey))
		}
		return nil
	case curveP256:
		if len(publicKey) != 65 || publicKey[0] != 0x04 {
			return fmt.Errorf("p256 public key must be a 65-byte uncompressed point")
		}
		x := new(big.Int).SetBytes(publicKey[1:33])
		y := new(big.Int).SetBytes(publicKey[33:65])
		if !elliptic.P256().IsOnCurve(x, y) {
			return fmt.Errorf("p256 public key point is not on the curve")
		}
		return nil
	}
	return fmt.Errorf("unsupported curve %q", curve)
}

// verifyDeviceSignature verifies a device-key signature over the raw nonce
// bytes: ed25519.Verify for ed25519 devices; for p256 devices the raw IEEE
// P1363 r||s encoding (exactly 64 bytes, never DER) of an ECDSA signature
// over the SHA-256 digest of the nonce — exactly what WebCrypto's
// ECDSA P-256 emits. Anything else is rejected.
func verifyDeviceSignature(curve string, publicKey, nonce, signature []byte) bool {
	switch curve {
	case curveEd25519:
		if len(signature) != ed25519.SignatureSize {
			return false
		}
		return ed25519.Verify(ed25519.PublicKey(publicKey), nonce, signature)
	case curveP256:
		if len(publicKey) != 65 || publicKey[0] != 0x04 || len(signature) != 64 {
			return false
		}
		pub := ecdsa.PublicKey{
			Curve: elliptic.P256(),
			X:     new(big.Int).SetBytes(publicKey[1:33]),
			Y:     new(big.Int).SetBytes(publicKey[33:65]),
		}
		digest := sha256.Sum256(nonce)
		r := new(big.Int).SetBytes(signature[:32])
		s := new(big.Int).SetBytes(signature[32:])
		return ecdsa.Verify(&pub, digest[:], r, s)
	}
	return false
}

// identitySigner resolves the server identity key (design D4):
// DeviceStore.EnsureIdentityKey's PKCS#8 PEM parses to the Ed25519 private
// key that signs challenge nonces, alongside its raw public bytes — the
// material the enrollment fingerprint pins.
func identitySigner(ctx context.Context, devices store.DeviceStore) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	pemKey, err := devices.EnsureIdentityKey(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("ensure identity key: %w", err)
	}
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, nil, fmt.Errorf("identity key: not a PEM PRIVATE KEY block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, nil, fmt.Errorf("identity key: parse pkcs8: %w", err)
	}
	priv, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, nil, fmt.Errorf("identity key: not an ed25519 key")
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return nil, nil, fmt.Errorf("identity key: unreachable public key type")
	}
	return priv, pub, nil
}

// identityFingerprint is the server identity pin (design D4): lowercase hex
// SHA-256 over the raw public key bytes. The client stores it beside its
// device credential and refuses to authenticate against any other identity.
func identityFingerprint(publicKey []byte) string {
	sum := sha256.Sum256(publicKey)
	return hex.EncodeToString(sum[:])
}

// nonceStore holds the outstanding challenge nonces in memory (task 2.3):
// single-use, short-TTL, process-local. A restart drops them, which only
// costs a client one fresh challenge.
type nonceStore struct {
	mu      sync.Mutex
	pending map[string]time.Time
}

// newNonceStore returns an empty nonce store.
func newNonceStore() *nonceStore {
	return &nonceStore{pending: make(map[string]time.Time)}
}

// issue registers a fresh nonce until now+ttl.
func (n *nonceStore) issue(raw []byte, now time.Time, ttl time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.pending[string(raw)] = now.Add(ttl)
}

// redeem consumes one nonce: true only for an outstanding, unexpired nonce,
// and never twice — redemption deletes the entry before the verdict is
// returned, so concurrent redeems of the same nonce cannot both succeed.
// Expired entries are dropped when seen.
func (n *nonceStore) redeem(raw []byte, now time.Time) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	expires, ok := n.pending[string(raw)]
	if !ok {
		return false
	}
	delete(n.pending, string(raw))
	return expires.After(now)
}

// mintFirstBootPairingCode implements the spec's exact first-boot condition
// (spec: "First boot mints a code"): with no devices enrolled AND no
// unconsumed, unexpired pairing code outstanding, mint one and write its
// plaintext to the log — the journal is the deploy recipe's delivery channel.
// hasLiveCode is the unconsumed-code probe (DeviceStore.HasLivePairingCode's
// shape — the production host passes the store's own method value); a probe
// error fails closed without minting. Returns the minted plaintext, or ""
// when the condition did not hold.
func mintFirstBootPairingCode(ctx context.Context, devices store.DeviceStore, hasLiveCode func(context.Context, time.Time) (bool, error), now time.Time, logf func(string, ...any)) (string, error) {
	enrolled, err := devices.Devices(ctx)
	if err != nil {
		return "", fmt.Errorf("first boot pairing code: %w", err)
	}
	if len(enrolled) > 0 {
		return "", nil
	}
	live, err := hasLiveCode(ctx, now)
	if err != nil {
		return "", fmt.Errorf("first boot pairing code: %w", err)
	}
	if live {
		return "", nil
	}
	code, err := devices.MintPairingCode(ctx, now, pairingCodeTTL)
	if err != nil {
		return "", fmt.Errorf("first boot pairing code: %w", err)
	}
	logf("pairing code %s (expires in %dm) — enter it once in the buddies client to pair this gateway", code, int(pairingCodeTTL.Minutes()))
	return code, nil
}

// writePairingDenied answers the one indistinguishable /v1/pair failure:
// unknown, expired, or consumed code, malformed key, bad curve, empty name,
// unreadable body — the identical 401 body every time.
func writePairingDenied(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(pairingDeniedBody))
}

// writeAuthDenied answers the one indistinguishable device-auth failure of
// /v1/challenge and /v1/sessions: unknown or revoked device, missing,
// expired, or replayed nonce, bad signature — the identical 401 body.
func writeAuthDenied(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(authDeniedBody))
}

// writeJSON answers one success body.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("pairing: write response: %v", err)
	}
}
