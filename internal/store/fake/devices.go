package fake

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"sort"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

type deviceStore struct{ s *Store }

// fakePairingCode is one stored pairing code: the fake, like the real
// adapter, holds only the sha256 hex of the plaintext.
type fakePairingCode struct {
	expires  time.Time
	consumed bool
}

// fakeDeviceSession is one stored session: token hash only, bound to its
// device until it expires.
type fakeDeviceSession struct {
	deviceID int64
	expires  time.Time
}

// crockfordBase32 is the Crockford alphabet the pairing code draws from,
// mirroring the sqlite adapter.
const crockfordBase32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// sha256Hex is the one digest secrets persist through, mirroring the
// sqlite adapter.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// EnsureIdentityKey returns the server identity Ed25519 private key as
// PKCS#8 PEM, generating it once in memory.
func (f deviceStore) EnsureIdentityKey(_ context.Context) (string, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if f.s.identityPEM != "" {
		return f.s.identityPEM, nil
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("ensure identity key: generate ed25519 key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", fmt.Errorf("ensure identity key: marshal pkcs8: %w", err)
	}
	f.s.identityPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	return f.s.identityPEM, nil
}

// MintPairingCode mints one one-time code; only its hash is kept.
func (f deviceStore) MintPairingCode(_ context.Context, now time.Time, ttl time.Duration) (string, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("mint pairing code: %w", err)
	}
	code := make([]byte, len(raw))
	for i, b := range raw {
		code[i] = crockfordBase32[int(b&0x1f)]
	}
	f.s.pairingCodes[sha256Hex(string(code))] = fakePairingCode{
		expires: now.Add(ttl),
	}
	return string(code), nil
}

// ConsumePairingCode marks a valid, unexpired, unconsumed code consumed;
// anything else returns (false, nil) and modifies nothing.
func (f deviceStore) ConsumePairingCode(_ context.Context, code string, now time.Time) (bool, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	hash := sha256Hex(code)
	rec, ok := f.s.pairingCodes[hash]
	if !ok || rec.consumed || !rec.expires.After(now) {
		return false, nil
	}
	rec.consumed = true
	f.s.pairingCodes[hash] = rec
	return true, nil
}

// HasLivePairingCode reports whether an unconsumed, unexpired pairing code
// exists; it counts rows and never returns code material.
func (f deviceStore) HasLivePairingCode(_ context.Context, now time.Time) (bool, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	for _, rec := range f.s.pairingCodes {
		if !rec.consumed && rec.expires.After(now) {
			return true, nil
		}
	}
	return false, nil
}

// RegisterDevice enrolls one device; a duplicate public key is the
// ErrDuplicate sentinel.
func (f deviceStore) RegisterDevice(_ context.Context, name string, publicKey []byte, curve string) (store.Device, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	for _, dev := range f.s.devices {
		if string(dev.PublicKey) == string(publicKey) {
			return store.Device{}, fmt.Errorf("register device: %w", store.ErrDuplicate)
		}
	}
	id := f.s.nextDeviceID
	f.s.nextDeviceID++
	dev := store.Device{
		ID:        id,
		Name:      name,
		PublicKey: cloneBytes(publicKey),
		Curve:     curve,
		CreatedAt: nowUTC(),
	}
	f.s.devices[id] = dev
	return dev, nil
}

// Devices returns every enrolled device, oldest first. The result is never
// nil.
func (f deviceStore) Devices(_ context.Context) ([]store.Device, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	out := make([]store.Device, 0, len(f.s.devices))
	for _, dev := range f.s.devices {
		dev.PublicKey = cloneBytes(dev.PublicKey)
		out = append(out, dev)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// DeviceByPublicKey returns the device enrolled under the given raw public
// key; ErrNotFound when absent.
func (f deviceStore) DeviceByPublicKey(_ context.Context, publicKey []byte) (store.Device, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	for _, dev := range f.s.devices {
		if string(dev.PublicKey) == string(publicKey) {
			dev.PublicKey = cloneBytes(dev.PublicKey)
			return dev, nil
		}
	}
	return store.Device{}, fmt.Errorf("get device by public key: %w", store.ErrNotFound)
}

// TouchDevice stamps the device's last-seen time; ErrNotFound when absent.
func (f deviceStore) TouchDevice(_ context.Context, id int64, now time.Time) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	dev, ok := f.s.devices[id]
	if !ok {
		return fmt.Errorf("touch device %d: %w", id, store.ErrNotFound)
	}
	dev.LastSeenAt = now
	f.s.devices[id] = dev
	return nil
}

// RevokeDevice deletes the device and every session bound to it; other
// devices and their sessions are untouched. ErrNotFound when absent.
func (f deviceStore) RevokeDevice(_ context.Context, id int64) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if _, ok := f.s.devices[id]; !ok {
		return fmt.Errorf("revoke device %d: %w", id, store.ErrNotFound)
	}
	delete(f.s.devices, id)
	for hash, sess := range f.s.deviceSessions {
		if sess.deviceID == id {
			delete(f.s.deviceSessions, hash)
		}
	}
	return nil
}

// MintSession mints one opaque session token for the device; only its hash
// is kept and expired session rows are swept. ErrNotFound when the device
// is absent.
func (f deviceStore) MintSession(_ context.Context, deviceID int64, now time.Time, ttl time.Duration) (string, time.Time, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	if _, ok := f.s.devices[deviceID]; !ok {
		return "", time.Time{}, fmt.Errorf("mint device session %d: %w", deviceID, store.ErrNotFound)
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("mint device session: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	expires := now.Add(ttl)
	f.s.deviceSessions[sha256Hex(token)] = fakeDeviceSession{
		deviceID: deviceID,
		expires:  expires,
	}
	f.s.sweepExpiredSessionsLocked(now)
	return token, expires, nil
}

// SessionDevice resolves a live session token to its device and touches the
// device's last-seen time on a hit; unknown, expired, and revoked-device
// tokens all return (Device{}, false, nil).
func (f deviceStore) SessionDevice(_ context.Context, token string, now time.Time) (store.Device, bool, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	sess, ok := f.s.deviceSessions[sha256Hex(token)]
	if !ok || !sess.expires.After(now) {
		return store.Device{}, false, nil
	}
	dev, ok := f.s.devices[sess.deviceID]
	if !ok {
		return store.Device{}, false, nil
	}
	dev.LastSeenAt = now
	f.s.devices[dev.ID] = dev
	dev.PublicKey = cloneBytes(dev.PublicKey)
	return dev, true, nil
}

// DeleteExpiredSessions removes every session row whose expires_at has
// passed.
func (f deviceStore) DeleteExpiredSessions(_ context.Context, now time.Time) error {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()

	f.s.sweepExpiredSessionsLocked(now)
	return nil
}

// sweepExpiredSessionsLocked drops expired session rows; the caller holds
// the store mutex.
func (s *Store) sweepExpiredSessionsLocked(now time.Time) {
	for hash, sess := range s.deviceSessions {
		if !sess.expires.After(now) {
			delete(s.deviceSessions, hash)
		}
	}
}
