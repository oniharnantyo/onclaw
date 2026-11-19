-- Schema v24: device pairing (add-device-pairing design D1–D3). Four
-- tables: the singleton server identity key, enrolled devices, hash-only
-- pairing codes, and per-device session tokens. Conventions as in every
-- schema: RFC3339Nano TEXT timestamps, 0/1 INTEGER booleans — with three
-- deliberate departures. (1) Integer autoincrement ids: the DeviceStore
-- contract exposes Device.ID as int64 and session rows reference it, so
-- these aggregates use INTEGER PRIMARY KEY instead of the store-assigned
-- hex ids. (2) public_key is BLOB holding the raw key bytes (ed25519 =
-- 32B, p256 = 65B uncompressed point) — keys are binary material, not
-- text. (3) Secrets live hash-only: pairing codes and session tokens are
-- stored exclusively as sha256 hex digests, so the plaintext never
-- touches disk (add-device-pairing design D1, the claim's rule adopted
-- verbatim). last_seen_at is nullable: NULL means the device has never
-- connected. device_sessions cascades on device delete so revocation is
-- one row deletion ending every session of the device at once. No
-- backfill; rollback is DROP TABLE in reverse creation order.

CREATE TABLE server_identity (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    private_key_pem TEXT NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE devices (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    public_key   BLOB NOT NULL UNIQUE,
    curve        TEXT NOT NULL CHECK (curve IN ('ed25519', 'p256')),
    created_at   TEXT NOT NULL,
    last_seen_at TEXT
);

CREATE TABLE pairing_codes (
    id         INTEGER PRIMARY KEY,
    code_hash  TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    consumed   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE device_sessions (
    id         INTEGER PRIMARY KEY,
    device_id  INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);

CREATE INDEX idx_device_sessions_device ON device_sessions (device_id);
