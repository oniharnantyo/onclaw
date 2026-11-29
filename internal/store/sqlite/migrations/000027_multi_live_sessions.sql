-- Schema v27: multi-live sessions (refine-roster-session-history section 7,
-- the 2026-11-21 revision). The v25 partial unique index enforced one live
-- session per agent and made resume a swap; allowing more than one live
-- session retires it. The drop is the whole migration: archived_at and the
-- v25 backfill stay (legacy archived rows keep browsing, resuming, and
-- refusing turns), and nothing else in the schema references the index.
-- Rollback note: re-creating the unique index fails once an agent holds
-- several live rows (UNIQUE violation) — by design, the multi-live state is
-- the product. Conventions as in every schema: RFC3339Nano TEXT timestamps,
-- NULL archived_at = live.

DROP INDEX IF EXISTS idx_sessions_agent_live;
