package sqlite

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"time"

	"github.com/oniharnantyo/buddies/internal/store"
)

// deviceStore implements store.DeviceStore (add-device-pairing design
// D1–D3): the server identity key, enrolled devices, hash-only pairing
// codes, and per-device session tokens.
type deviceStore struct{ e executor }

const deviceColumns = `id, name, public_key, curve, created_at, last_seen_at`

// crockfordBase32 is the Crockford alphabet: digits plus uppercase letters
// minus the visually ambiguous I, L, O, U. Pairing codes are drawn from it
// so a code read aloud from the journal survives transcription.
const crockfordBase32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// sha256Hex is the one digest the aggregate stores secrets through: pairing
// codes and session tokens are persisted exclusively as their sha256 hex.
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// EnsureIdentityKey returns the singleton server identity Ed25519 private
// key as PKCS#8 PEM, generating and persisting it on the first call. A
// concurrent first call loses the insert race and re-reads the winner's key,
// so every call observes the same key.
func (s *deviceStore) EnsureIdentityKey(ctx context.Context) (string, error) {
	key, err := s.identityKey(ctx)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("ensure identity key: %w", err)
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("ensure identity key: generate ed25519 key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", fmt.Errorf("ensure identity key: marshal pkcs8: %w", err)
	}
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))

	_, err = s.e.ExecContext(ctx, `
INSERT INTO server_identity (id, private_key_pem, created_at)
VALUES (1, ?, ?)`, pemKey, formatTime(nowUTC()))
	if err != nil {
		if isUniqueConstraintErr(err) {
			// Lost the first-call race: the key another caller persisted is
			// the identity now.
			key, rerr := s.identityKey(ctx)
			if rerr != nil {
				return "", fmt.Errorf("ensure identity key: %w", rerr)
			}
			return key, nil
		}
		return "", fmt.Errorf("ensure identity key: %w", err)
	}
	return pemKey, nil
}

// identityKey reads the persisted identity PEM; ErrNotFound when the server
// has never minted one.
func (s *deviceStore) identityKey(ctx context.Context) (string, error) {
	var pemKey string
	err := s.e.QueryRowContext(ctx,
		`SELECT private_key_pem FROM server_identity WHERE id = 1`).Scan(&pemKey)
	if err != nil {
		return "", readErr("read server identity key", err)
	}
	return pemKey, nil
}

// MintPairingCode mints one one-time code: the plaintext is returned to the
// caller exactly once, only its sha256 hex is persisted, and the code is
// dead at now+ttl.
func (s *deviceStore) MintPairingCode(ctx context.Context, now time.Time, ttl time.Duration) (string, error) {
	// One 5-bit group per code char; masking a random byte to 5 bits is
	// exactly uniform because 256 = 8 * 32.
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("mint pairing code: %w", err)
	}
	code := make([]byte, len(raw))
	for i, b := range raw {
		code[i] = crockfordBase32[int(b&0x1f)]
	}

	created := now.UTC()
	_, err := s.e.ExecContext(ctx, `
INSERT INTO pairing_codes (code_hash, created_at, expires_at, consumed)
VALUES (?, ?, ?, 0)`,
		sha256Hex(string(code)), formatTime(created), formatTime(created.Add(ttl)),
	)
	if err != nil {
		return "", fmt.Errorf("mint pairing code: %w", err)
	}
	return string(code), nil
}

// ConsumePairingCode marks a valid, unexpired, unconsumed code consumed.
// Unknown, expired, and already-consumed codes are indistinguishable: all
// return (false, nil) and modify nothing.
func (s *deviceStore) ConsumePairingCode(ctx context.Context, code string, now time.Time) (bool, error) {
	hash := sha256Hex(code)
	var storedHash string
	var consumed int
	var expiresAt string
	err := s.e.QueryRowContext(ctx, `
SELECT code_hash, consumed, expires_at FROM pairing_codes WHERE code_hash = ?`, hash).
		Scan(&storedHash, &consumed, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("consume pairing code: %w", err)
	}
	// Constant-time compare of the presented digest against the stored one;
	// the digest equality decides, never the plaintext.
	if subtle.ConstantTimeCompare([]byte(storedHash), []byte(hash)) != 1 {
		return false, nil
	}
	if consumed != 0 {
		return false, nil
	}
	expires, err := parseTime(expiresAt)
	if err != nil {
		return false, fmt.Errorf("consume pairing code: %w", err)
	}
	if !expires.After(now) {
		// Expired: inert, treated as absent — the row stays untouched so a
		// failed consumption leaves no trace.
		return false, nil
	}
	res, err := s.e.ExecContext(ctx, `
UPDATE pairing_codes SET consumed = 1 WHERE code_hash = ? AND consumed = 0`, hash)
	if err != nil {
		return false, fmt.Errorf("consume pairing code: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil // lost the single-use race to a concurrent consume
	}
	return true, nil
}

// HasLivePairingCode reports whether an unconsumed, unexpired pairing code
// exists — the first-boot mint gate (spec: mint only when no unconsumed
// unexpired code exists). Rows are counted, never returned: no code material
// crosses this port. The expiry comparison runs Go-side, mirroring
// sweepExpiredSessions (RFC3339Nano text does not sort lexicographically
// across the second boundary, so an SQL string comparison would misjudge
// codes expiring within a second's fraction).
func (s *deviceStore) HasLivePairingCode(ctx context.Context, now time.Time) (bool, error) {
	rows, err := s.e.QueryContext(ctx,
		`SELECT expires_at FROM pairing_codes WHERE consumed = 0`)
	if err != nil {
		return false, fmt.Errorf("check live pairing code: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var expiresAt string
		if err := rows.Scan(&expiresAt); err != nil {
			return false, fmt.Errorf("check live pairing code: %w", err)
		}
		expires, err := parseTime(expiresAt)
		if err != nil {
			return false, fmt.Errorf("check live pairing code: %w", err)
		}
		if expires.After(now) {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("check live pairing code: %w", err)
	}
	return false, nil
}

// RegisterDevice enrolls one device public key; a duplicate public key is
// the ErrDuplicate sentinel. The device starts unseen (last_seen_at NULL).
func (s *deviceStore) RegisterDevice(ctx context.Context, name string, publicKey []byte, curve string) (store.Device, error) {
	created := nowUTC()
	res, err := s.e.ExecContext(ctx, `
INSERT INTO devices (name, public_key, curve, created_at, last_seen_at)
VALUES (?, ?, ?, ?, NULL)`, name, publicKey, curve, formatTime(created))
	if err != nil {
		if isUniqueConstraintErr(err) {
			return store.Device{}, fmt.Errorf("register device: %w", store.ErrDuplicate)
		}
		return store.Device{}, fmt.Errorf("register device: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return store.Device{}, fmt.Errorf("register device: %w", err)
	}
	return store.Device{
		ID:        id,
		Name:      name,
		PublicKey: publicKey,
		Curve:     curve,
		CreatedAt: created,
	}, nil
}

// Devices returns every enrolled device, oldest first. The result is never
// nil.
func (s *deviceStore) Devices(ctx context.Context) ([]store.Device, error) {
	rows, err := s.e.QueryContext(ctx,
		`SELECT `+deviceColumns+` FROM devices ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	defer rows.Close()

	devices := make([]store.Device, 0)
	for rows.Next() {
		dev, err := scanDevice(rows)
		if err != nil {
			return nil, fmt.Errorf("list devices: %w", err)
		}
		devices = append(devices, dev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	return devices, nil
}

// DeviceByPublicKey returns the device enrolled under the given raw public
// key; ErrNotFound when absent.
func (s *deviceStore) DeviceByPublicKey(ctx context.Context, publicKey []byte) (store.Device, error) {
	row := s.e.QueryRowContext(ctx,
		`SELECT `+deviceColumns+` FROM devices WHERE public_key = ?`, publicKey)
	dev, err := scanDevice(row)
	if err != nil {
		return store.Device{}, readErr("get device by public key", err)
	}
	return dev, nil
}

// TouchDevice stamps the device's last-seen time; ErrNotFound when absent.
func (s *deviceStore) TouchDevice(ctx context.Context, id int64, now time.Time) error {
	res, err := s.e.ExecContext(ctx,
		`UPDATE devices SET last_seen_at = ? WHERE id = ?`, formatTime(now.UTC()), id)
	if err != nil {
		return fmt.Errorf("touch device %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("touch device %d: %w", id, store.ErrNotFound)
	}
	return nil
}

// RevokeDevice deletes the device; its session rows go with it through the
// FK cascade inside the one DELETE statement. Other devices are untouched.
// ErrNotFound when absent.
func (s *deviceStore) RevokeDevice(ctx context.Context, id int64) error {
	res, err := s.e.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("revoke device %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("revoke device %d: %w", id, store.ErrNotFound)
	}
	return nil
}

// MintSession mints one opaque session token for the device: the plaintext
// is returned exactly once, only its sha256 hex is persisted, and expired
// session rows are swept opportunistically. ErrNotFound when the device is
// absent.
func (s *deviceStore) MintSession(ctx context.Context, deviceID int64, now time.Time, ttl time.Duration) (string, time.Time, error) {
	// The existence check doubles as the FK guard: an absent device
	// surfaces the store sentinel instead of a driver constraint error.
	var n int
	if err := s.e.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM devices WHERE id = ?`, deviceID).Scan(&n); err != nil {
		return "", time.Time{}, fmt.Errorf("mint device session: %w", err)
	}
	if n == 0 {
		return "", time.Time{}, fmt.Errorf("mint device session %d: %w", deviceID, store.ErrNotFound)
	}

	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("mint device session: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])

	created := now.UTC()
	expires := created.Add(ttl)
	_, err := s.e.ExecContext(ctx, `
INSERT INTO device_sessions (device_id, token_hash, created_at, expires_at)
VALUES (?, ?, ?, ?)`, deviceID, sha256Hex(token), formatTime(created), formatTime(expires))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("mint device session: %w", err)
	}
	if err := s.sweepExpiredSessions(ctx, created); err != nil {
		return "", time.Time{}, fmt.Errorf("mint device session: %w", err)
	}
	return token, expires, nil
}

// SessionDevice resolves a live session token to its device and touches the
// device's last-seen time on a hit. Unknown, expired, and revoked-device
// tokens are indistinguishable: all return (Device{}, false, nil).
func (s *deviceStore) SessionDevice(ctx context.Context, token string, now time.Time) (store.Device, bool, error) {
	var deviceID int64
	var expiresAt string
	err := s.e.QueryRowContext(ctx, `
SELECT device_id, expires_at FROM device_sessions WHERE token_hash = ?`, sha256Hex(token)).
		Scan(&deviceID, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.Device{}, false, nil
		}
		return store.Device{}, false, fmt.Errorf("resolve device session: %w", err)
	}
	expires, err := parseTime(expiresAt)
	if err != nil {
		return store.Device{}, false, fmt.Errorf("resolve device session: %w", err)
	}
	if !expires.After(now) {
		return store.Device{}, false, nil
	}
	dev, err := s.deviceByID(ctx, deviceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			// The session outlived its device: revoked. The FK cascade makes
			// this a narrow race, but the verdict is the same — no access.
			return store.Device{}, false, nil
		}
		return store.Device{}, false, fmt.Errorf("resolve device session: %w", err)
	}
	if err := s.TouchDevice(ctx, dev.ID, now); err != nil {
		return store.Device{}, false, fmt.Errorf("resolve device session: %w", err)
	}
	dev.LastSeenAt = now.UTC()
	return dev, true, nil
}

// DeleteExpiredSessions removes every session row whose expires_at has
// passed.
func (s *deviceStore) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	if err := s.sweepExpiredSessions(ctx, now.UTC()); err != nil {
		return fmt.Errorf("delete expired device sessions: %w", err)
	}
	return nil
}

// sweepExpiredSessions deletes expired session rows. The expiry comparison
// runs Go-side: RFC3339Nano text does not sort lexicographically across the
// second boundary (fraction digits are trimmed), so an SQL string
// comparison would be off by fractions of a second.
func (s *deviceStore) sweepExpiredSessions(ctx context.Context, now time.Time) error {
	rows, err := s.e.QueryContext(ctx, `SELECT id, expires_at FROM device_sessions`)
	if err != nil {
		return fmt.Errorf("sweep expired device sessions: %w", err)
	}
	defer rows.Close()

	var expired []int64
	for rows.Next() {
		var id int64
		var expiresAt string
		if err := rows.Scan(&id, &expiresAt); err != nil {
			return fmt.Errorf("sweep expired device sessions: %w", err)
		}
		expires, err := parseTime(expiresAt)
		if err != nil {
			return fmt.Errorf("sweep expired device sessions: %w", err)
		}
		if !expires.After(now) {
			expired = append(expired, id)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sweep expired device sessions: %w", err)
	}
	for _, id := range expired {
		if _, err := s.e.ExecContext(ctx, `DELETE FROM device_sessions WHERE id = ?`, id); err != nil {
			return fmt.Errorf("sweep expired device sessions: %w", err)
		}
	}
	return nil
}

// deviceByID reads one device row; ErrNotFound when absent.
func (s *deviceStore) deviceByID(ctx context.Context, id int64) (store.Device, error) {
	row := s.e.QueryRowContext(ctx,
		`SELECT `+deviceColumns+` FROM devices WHERE id = ?`, id)
	dev, err := scanDevice(row)
	if err != nil {
		return store.Device{}, readErr("get device", err)
	}
	return dev, nil
}

// scanDevice scans one devices row from a single- or multi-row result; the
// nullable last_seen_at reads back as the zero time (= never seen).
func scanDevice(row scanner) (store.Device, error) {
	var dev store.Device
	var createdAt string
	var lastSeenAt sql.NullString

	err := row.Scan(&dev.ID, &dev.Name, &dev.PublicKey, &dev.Curve, &createdAt, &lastSeenAt)
	if err != nil {
		return store.Device{}, err
	}
	if dev.CreatedAt, err = parseTime(createdAt); err != nil {
		return store.Device{}, err
	}
	if lastSeenAt.Valid {
		if dev.LastSeenAt, err = parseTime(lastSeenAt.String); err != nil {
			return store.Device{}, err
		}
	}
	return dev, nil
}
