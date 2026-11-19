package sqlite

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"testing"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
	"github.com/stretchr/testify/require"
)

// t0 is the fixed clock the pairing tests run against.
var t0 = time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)

// newKey builds a deterministic raw public key of n bytes so duplicates and
// lookups are exact.
func newKey(seed byte, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = seed + byte(i)
	}
	return b
}

// TestDevicePairing_Codes covers the one-time code lifecycle: mints are
// fresh Crockford codes, consumption is single-use, and unknown / expired
// codes are indistinguishable failures that modify nothing.
func TestDevicePairing_Codes(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	devices := s.Devices()

	t.Run("mint returns a fresh 8-char Crockford code", func(t *testing.T) {
		code, err := devices.MintPairingCode(ctx, t0, 15*time.Minute)
		require.NoError(t, err)
		require.Len(t, code, 8)
		for _, c := range code {
			require.Contains(t, crockfordBase32, string(c), "code chars must be Crockford base32")
		}
		again, err := devices.MintPairingCode(ctx, t0, 15*time.Minute)
		require.NoError(t, err)
		require.NotEqual(t, code, again, "each mint is fresh")
	})

	t.Run("first consume true, second consume false", func(t *testing.T) {
		code, err := devices.MintPairingCode(ctx, t0, 15*time.Minute)
		require.NoError(t, err)
		ok, err := devices.ConsumePairingCode(ctx, code, t0.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = devices.ConsumePairingCode(ctx, code, t0.Add(2*time.Minute))
		require.NoError(t, err)
		require.False(t, ok, "a consumed code is single-use")
	})

	t.Run("unknown code false", func(t *testing.T) {
		ok, err := devices.ConsumePairingCode(ctx, "ZZZZZZZZ", t0)
		require.NoError(t, err)
		require.False(t, ok)
	})

	t.Run("expired code false and its row treated as absent", func(t *testing.T) {
		code, err := devices.MintPairingCode(ctx, t0, 15*time.Minute)
		require.NoError(t, err)
		ok, err := devices.ConsumePairingCode(ctx, code, t0.Add(16*time.Minute))
		require.NoError(t, err)
		require.False(t, ok, "an expired code is inert")

		sum := sha256.Sum256([]byte(code))
		var consumed int
		require.NoError(t, s.db.QueryRow(
			`SELECT consumed FROM pairing_codes WHERE code_hash = ?`,
			hex.EncodeToString(sum[:])).Scan(&consumed))
		require.Zero(t, consumed, "a failed consume must leave no trace")
	})
}

// TestDevicePairing_HasLivePairingCode covers the first-boot mint gate: a
// live (unconsumed, unexpired) code is reported, while consumed, expired,
// and absent codes are not. Each case runs against its own store so the
// cases stay independent.
func TestDevicePairing_HasLivePairingCode(t *testing.T) {
	ctx := context.Background()

	t.Run("no code minted", func(t *testing.T) {
		devices := newTestStore(t).Devices()
		live, err := devices.HasLivePairingCode(ctx, t0)
		require.NoError(t, err)
		require.False(t, live)
	})

	t.Run("live unconsumed code", func(t *testing.T) {
		devices := newTestStore(t).Devices()
		_, err := devices.MintPairingCode(ctx, t0, 15*time.Minute)
		require.NoError(t, err)
		live, err := devices.HasLivePairingCode(ctx, t0.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, live)
	})

	t.Run("consumed code is not live", func(t *testing.T) {
		devices := newTestStore(t).Devices()
		code, err := devices.MintPairingCode(ctx, t0, 15*time.Minute)
		require.NoError(t, err)
		ok, err := devices.ConsumePairingCode(ctx, code, t0.Add(time.Minute))
		require.NoError(t, err)
		require.True(t, ok)
		live, err := devices.HasLivePairingCode(ctx, t0.Add(2*time.Minute))
		require.NoError(t, err)
		require.False(t, live, "a consumed code never counts as live")
	})

	t.Run("expired code is not live", func(t *testing.T) {
		devices := newTestStore(t).Devices()
		_, err := devices.MintPairingCode(ctx, t0, time.Minute)
		require.NoError(t, err)
		live, err := devices.HasLivePairingCode(ctx, t0.Add(2*time.Minute))
		require.NoError(t, err)
		require.False(t, live, "an expired code never counts as live")
	})
}

// TestDevicePairing_HashOnlyAtRest covers the at-rest invariant: after
// minting, no raw column of the secret-bearing tables contains the
// plaintext; the digest columns hold exactly the sha256 hex of it.
func TestDevicePairing_HashOnlyAtRest(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	devices := s.Devices()

	code, err := devices.MintPairingCode(ctx, t0, 15*time.Minute)
	require.NoError(t, err)
	dev, err := devices.RegisterDevice(ctx, "phone", newKey(1, 32), "ed25519")
	require.NoError(t, err)
	token, _, err := devices.MintSession(ctx, dev.ID, t0, time.Hour)
	require.NoError(t, err)

	for _, tc := range []struct {
		table     string
		hashCol   string
		plaintext string
	}{
		{"pairing_codes", "code_hash", code},
		{"device_sessions", "token_hash", token},
	} {
		t.Run(tc.table+" stores hash only", func(t *testing.T) {
			sum := sha256.Sum256([]byte(tc.plaintext))
			wantHash := hex.EncodeToString(sum[:])

			rows, err := s.db.Query(`SELECT * FROM ` + tc.table)
			require.NoError(t, err)
			defer rows.Close()
			cols, err := rows.Columns()
			require.NoError(t, err)
			found := 0
			for rows.Next() {
				found++
				vals := make([]any, len(cols))
				raws := make([]sql.RawBytes, len(cols))
				for i := range raws {
					vals[i] = &raws[i]
				}
				require.NoError(t, rows.Scan(vals...))
				for i, raw := range raws {
					require.NotContains(t, string(raw), tc.plaintext,
						"column %s of %s must never hold the plaintext", cols[i], tc.table)
				}
			}
			require.NoError(t, rows.Err())
			require.Positive(t, found, "the minted row must exist")

			var gotHash string
			require.NoError(t, s.db.QueryRow(
				`SELECT `+tc.hashCol+` FROM `+tc.table+` WHERE `+tc.hashCol+` = ?`,
				wantHash).Scan(&gotHash))
			require.Equal(t, wantHash, gotHash, "the digest column is the sha256 hex of the plaintext")
		})
	}
}

// TestDevices_RegisterAndLookup covers enrollment: the store assigns the id
// and stamps created, lookups round-trip by public key, a duplicate public
// key is the ErrDuplicate sentinel, and an absent key is ErrNotFound.
func TestDevices_RegisterAndLookup(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	devices := s.Devices()

	var first store.Device
	t.Run("register assigns id and stamps created", func(t *testing.T) {
		dev, err := devices.RegisterDevice(ctx, "phone", newKey(1, 32), "ed25519")
		require.NoError(t, err)
		require.Positive(t, dev.ID)
		require.Equal(t, "phone", dev.Name)
		require.Equal(t, "ed25519", dev.Curve)
		require.False(t, dev.CreatedAt.IsZero())
		require.True(t, dev.LastSeenAt.IsZero(), "a fresh device has never been seen")
		first = dev
	})

	t.Run("lookup by public key round-trips", func(t *testing.T) {
		got, err := devices.DeviceByPublicKey(ctx, newKey(1, 32))
		require.NoError(t, err)
		require.Equal(t, first.ID, got.ID)
		require.Equal(t, "phone", got.Name)
		require.Equal(t, "ed25519", got.Curve)
		require.Equal(t, newKey(1, 32), got.PublicKey)
		require.True(t, got.LastSeenAt.IsZero())
	})

	t.Run("duplicate public key rejected", func(t *testing.T) {
		_, err := devices.RegisterDevice(ctx, "clone", newKey(1, 32), "ed25519")
		require.True(t, errors.Is(err, store.ErrDuplicate), "want ErrDuplicate, got %v", err)
	})

	t.Run("unknown public key is ErrNotFound", func(t *testing.T) {
		_, err := devices.DeviceByPublicKey(ctx, newKey(200, 32))
		require.True(t, errors.Is(err, store.ErrNotFound), "want ErrNotFound, got %v", err)
	})

	t.Run("list returns every device", func(t *testing.T) {
		_, err := devices.RegisterDevice(ctx, "tablet", newKey(2, 65), "p256")
		require.NoError(t, err)
		out, err := devices.Devices(ctx)
		require.NoError(t, err)
		require.Len(t, out, 2)
	})
}

// TestDevices_RevokeIsolation covers revocation: the device row and all of
// its sessions go together, while a second device and its sessions survive
// untouched.
func TestDevices_RevokeIsolation(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	devices := s.Devices()

	devA, err := devices.RegisterDevice(ctx, "phone", newKey(1, 32), "ed25519")
	require.NoError(t, err)
	devB, err := devices.RegisterDevice(ctx, "tablet", newKey(2, 65), "p256")
	require.NoError(t, err)
	tokenA, _, err := devices.MintSession(ctx, devA.ID, t0, time.Hour)
	require.NoError(t, err)
	tokenB, _, err := devices.MintSession(ctx, devB.ID, t0, time.Hour)
	require.NoError(t, err)

	require.NoError(t, devices.RevokeDevice(ctx, devA.ID))

	require.Equal(t, 1, countRows(t, s.db, "devices"), "only the revoked device's row is gone")
	require.Equal(t, 1, countRows(t, s.db, "device_sessions"), "the revoked device's sessions cascade")

	_, ok, err := devices.SessionDevice(ctx, tokenA, t0.Add(time.Minute))
	require.NoError(t, err)
	require.False(t, ok, "the revoked device's token is dead")

	got, ok, err := devices.SessionDevice(ctx, tokenB, t0.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, ok, "the other device keeps working without re-pairing")
	require.Equal(t, devB.ID, got.ID)

	_, err = devices.DeviceByPublicKey(ctx, newKey(1, 32))
	require.True(t, errors.Is(err, store.ErrNotFound), "the revoked device's key is gone")
	_, err = devices.DeviceByPublicKey(ctx, newKey(2, 65))
	require.NoError(t, err)

	err = devices.RevokeDevice(ctx, 999)
	require.True(t, errors.Is(err, store.ErrNotFound), "want ErrNotFound, got %v", err)
}

// TestDevices_Sessions covers the session token lifecycle: mint returns the
// plaintext exactly once with its expiry, lookup resolves and touches
// last-seen, expired and revoked-device tokens are dead, and mints sweep
// expired rows.
func TestDevices_Sessions(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)
	devices := s.Devices()

	dev, err := devices.RegisterDevice(ctx, "phone", newKey(1, 65), "p256")
	require.NoError(t, err)

	t.Run("mint returns an opaque token and its expiry", func(t *testing.T) {
		token, expires, err := devices.MintSession(ctx, dev.ID, t0, 10*time.Minute)
		require.NoError(t, err)
		require.Len(t, token, 43, "32 raw bytes, base64 RawURLEncoding")
		require.True(t, expires.Equal(t0.Add(10*time.Minute)), "expires = now + ttl")
	})

	t.Run("lookup resolves the device and touches last-seen", func(t *testing.T) {
		token, _, err := devices.MintSession(ctx, dev.ID, t0, 10*time.Minute)
		require.NoError(t, err)
		later := t0.Add(5 * time.Minute)
		got, ok, err := devices.SessionDevice(ctx, token, later)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, dev.ID, got.ID)
		require.Equal(t, "phone", got.Name)
		require.True(t, got.LastSeenAt.Equal(later), "a hit touches last_seen_at")
	})

	t.Run("expired token false", func(t *testing.T) {
		token, _, err := devices.MintSession(ctx, dev.ID, t0, 10*time.Minute)
		require.NoError(t, err)
		_, ok, err := devices.SessionDevice(ctx, token, t0.Add(11*time.Minute))
		require.NoError(t, err)
		require.False(t, ok)
	})

	t.Run("unknown token false", func(t *testing.T) {
		_, ok, err := devices.SessionDevice(ctx, "no-such-token", t0)
		require.NoError(t, err)
		require.False(t, ok)
	})

	t.Run("mint sweeps expired session rows", func(t *testing.T) {
		_, _, err := devices.MintSession(ctx, dev.ID, t0.Add(20*time.Minute), time.Hour)
		require.NoError(t, err)
		require.Equal(t, 1, countRows(t, s.db, "device_sessions"),
			"the opportunistic sweep dropped the expired rows")
	})

	t.Run("revoked device's token false", func(t *testing.T) {
		token, _, err := devices.MintSession(ctx, dev.ID, t0.Add(21*time.Minute), time.Hour)
		require.NoError(t, err)
		require.NoError(t, devices.RevokeDevice(ctx, dev.ID))
		_, ok, err := devices.SessionDevice(ctx, token, t0.Add(22*time.Minute))
		require.NoError(t, err)
		require.False(t, ok, "revocation kills sessions immediately")
	})

	t.Run("mint on absent device is ErrNotFound", func(t *testing.T) {
		_, _, err := devices.MintSession(ctx, 999, t0, time.Hour)
		require.True(t, errors.Is(err, store.ErrNotFound), "want ErrNotFound, got %v", err)
	})
}

// TestDevices_IdentityKey covers the server identity key: generated once,
// idempotent across calls and re-opens, and a valid PKCS#8 PEM of an
// Ed25519 key.
func TestDevices_IdentityKey(t *testing.T) {
	ctx := context.Background()
	path := t.TempDir() + "/identity.db"

	st, err := Open(ctx, path)
	require.NoError(t, err)
	key1, err := st.Devices().EnsureIdentityKey(ctx)
	require.NoError(t, err)
	key2, err := st.Devices().EnsureIdentityKey(ctx)
	require.NoError(t, err)
	require.Equal(t, key1, key2, "the identity key is idempotent")
	require.NoError(t, st.Close())

	st2, err := Open(ctx, path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st2.Close() })
	key3, err := st2.Devices().EnsureIdentityKey(ctx)
	require.NoError(t, err)
	require.Equal(t, key1, key3, "the identity key survives the reopen")

	block, _ := pem.Decode([]byte(key1))
	require.NotNil(t, block, "the identity key is PEM")
	require.Equal(t, "PRIVATE KEY", block.Type)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	require.NoError(t, err)
	_, isEd25519 := parsed.(ed25519.PrivateKey)
	require.True(t, isEd25519, "the identity key is Ed25519, got %T", parsed)
}

// TestDevices_VisibleThroughTx covers the tx-scoped device store: writes
// inside WithTx commit with the transaction.
func TestDevices_VisibleThroughTx(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t)

	var devID int64
	err := s.WithTx(ctx, func(tx store.Store) error {
		dev, err := tx.Devices().RegisterDevice(ctx, "tx-phone", newKey(9, 32), "ed25519")
		if err != nil {
			return err
		}
		devID = dev.ID
		return tx.Devices().TouchDevice(ctx, dev.ID, t0)
	})
	require.NoError(t, err)

	got, err := s.Devices().DeviceByPublicKey(ctx, newKey(9, 32))
	require.NoError(t, err)
	require.Equal(t, devID, got.ID)
	require.True(t, got.LastSeenAt.Equal(t0), "the touch committed with the transaction")
}
