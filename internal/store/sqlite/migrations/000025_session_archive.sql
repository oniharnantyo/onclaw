-- Schema v25: session archive (adopt-single-thread-per-agent design D1/D2).
-- One live thread per agent, enforced by the schema. Conventions as in
-- every schema: RFC3339Nano TEXT timestamps. archived_at is nullable TEXT —
-- NULL = live, a timestamp = archived (the devices.last_seen_at precedent
-- for a nullable row timestamp read back as the zero time). The backfill
-- keeps exactly one live session per agent — the most recently active one,
-- tie-broken by the per-agent listing order (last_activity_at DESC,
-- created_at DESC, id ASC) so the survivor is deterministic — and archives
-- every other row at the migration instant. The UPDATE runs BEFORE the
-- partial unique index is created so the constraint is satisfiable against
-- the pre-existing rows, and it is idempotent by construction: the
-- archived_at IS NULL guard never re-stamps archived rows, and the keeper
-- selection always preserves one live row per agent (pre-existing archived
-- rows lose the ranking only when a live row outranks them — with the
-- guard, they are never touched again). No rows are deleted. The partial
-- unique index is the load-bearing rule (design D2): two surfaces racing to
-- mint for an agent with no thread cannot both insert — the loser fails
-- with a UNIQUE constraint violation, surfaced as the store's ErrDuplicate
-- sentinel, and re-resolves the winner. No backfill beyond the archive
-- stamp; rollback is unnecessary — the migration is additive (ALTER TABLE
-- DROP COLUMN archived_at plus DROP INDEX in reverse order would undo it).

ALTER TABLE sessions ADD COLUMN archived_at TEXT;

UPDATE sessions SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE archived_at IS NULL
  AND id NOT IN (
      SELECT keep.id
      FROM sessions keep
      WHERE keep.agent_id = sessions.agent_id
      ORDER BY keep.last_activity_at DESC, keep.created_at DESC, keep.id ASC
      LIMIT 1
  );

CREATE UNIQUE INDEX idx_sessions_agent_live
    ON sessions (agent_id) WHERE archived_at IS NULL;
