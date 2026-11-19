package store

import (
	"context"
	"time"
)

// Device is one enrolled client device.
type Device struct {
	ID         int64
	Name       string
	PublicKey  []byte // raw bytes: ed25519 = 32B, p256 = 65B uncompressed point
	Curve      string // "ed25519" or "p256"
	CreatedAt  time.Time
	LastSeenAt time.Time // zero value = never seen
}

// DeviceStore persists the device-pairing aggregate
// (add-device-pairing design D1–D3): the server identity key, enrolled
// client devices, one-time pairing codes, and per-device session tokens.
// Pairing codes and session tokens are stored hash-only — the plaintext
// exists exactly once, in the return value of the minting call, and is
// never persisted. Absent device rows read as ErrNotFound; a violated
// public-key uniqueness reads as ErrDuplicate.
type DeviceStore interface {
	// EnsureIdentityKey returns the server identity Ed25519 private key as
	// PKCS#8 PEM, generating and persisting it on first call. Idempotent:
	// every later call returns the same key.
	EnsureIdentityKey(ctx context.Context) (string, error)
	// MintPairingCode generates the plaintext code (8 chars, Crockford
	// base32, crypto/rand), persists ONLY its SHA-256 hex hash with the
	// given TTL, and returns the plaintext exactly once.
	MintPairingCode(ctx context.Context, now time.Time, ttl time.Duration) (string, error)
	// ConsumePairingCode marks a valid code consumed (single-use). Hashes the
	// presented code (sha256 hex) and compares constant-time against the
	// stored hash; unknown, expired, or already-consumed codes all return
	// (false, nil) indistinguishably and modify nothing.
	ConsumePairingCode(ctx context.Context, code string, now time.Time) (bool, error)
	// HasLivePairingCode reports whether an unconsumed, unexpired pairing
	// code exists. Hash-only storage is unaffected: it counts rows, it never
	// returns code material.
	HasLivePairingCode(ctx context.Context, now time.Time) (bool, error)
	RegisterDevice(ctx context.Context, name string, publicKey []byte, curve string) (Device, error)
	Devices(ctx context.Context) ([]Device, error)
	DeviceByPublicKey(ctx context.Context, publicKey []byte) (Device, error)
	// TouchDevice updates last_seen_at.
	TouchDevice(ctx context.Context, id int64, now time.Time) error
	// RevokeDevice deletes the device row and all of its session rows in one
	// transaction. Other devices and their sessions are untouched.
	RevokeDevice(ctx context.Context, id int64) error
	// MintSession generates the token plaintext (32 bytes crypto/rand,
	// base64 RawURLEncoding), persists ONLY its SHA-256 hex hash bound to the
	// device with the given TTL, opportunistically sweeps expired session
	// rows, and returns the plaintext exactly once.
	MintSession(ctx context.Context, deviceID int64, now time.Time, ttl time.Duration) (token string, expires time.Time, err error)
	// SessionDevice resolves a live session (unexpired, device exists) to its
	// device and touches the device's last_seen_at on a hit. Unknown,
	// expired, or revoked-device tokens return (Device{}, false, nil).
	SessionDevice(ctx context.Context, token string, now time.Time) (Device, bool, error)
	// DeleteExpiredSessions removes session rows whose expires_at has passed.
	DeleteExpiredSessions(ctx context.Context, now time.Time) error
}
