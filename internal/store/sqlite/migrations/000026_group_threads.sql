-- Schema v26: group threads (add-group-threads design D1/D2/D3/D5). The
-- agents' v25 one-live-row rule ports to groups: agent_group_threads holds
-- one row per chapter with archived_at (NULL = live, the sessions
-- precedent) and the partial unique index UNIQUE(group_id) WHERE
-- archived_at IS NULL enforcing at most one live thread per group. The
-- per-group message seq stays monotonic across chapters — the message PK
-- (group_id, seq) is untouched, a new nullable thread_id column assigns
-- each row to one thread and reads filter by it (design D2). The compaction
-- summary re-keys from the group to the thread (design D5): the summary
-- table is rebuilt with thread_id as its key so the outgoing chapter keeps
-- its summary and a started thread begins summary-less; the store's
-- group-keyed summary reads/writes resolve the group's live thread.
-- Backfill (design D3, invisible at boot): one LIVE genesis thread is
-- minted per group holding all its existing messages — no rows deleted, no
-- seq touched. The thread insert precedes stamping thread_id onto messages
-- (the referenced rows must exist) and everything here runs inside the
-- migration's single transaction (see migrate.go: one transaction per
-- migration). Genesis threads title from the group's first historical USER
-- message (author_kind = 'user'), mirroring the sessions' titling grammar:
-- the message payload's text field (groupPayload, owned by the groups
-- service), whitespace-trimmed, first line only, cut to 80 characters —
-- untitled ('') when no user message carries text. created_at derives from
-- the first message's occurrence (the chapter truly started there),
-- falling back to the group's own creation; thread ids mint through
-- lower(hex(randomblob(16))) — the same 32-hex shape the store's newID
-- assigns. json_valid guards payload rows whose text is absent or the
-- column holds '' (textless rows store no JSON). Rollback is unnecessary
-- (additive); the reverse would drop the new table and index, the
-- thread_id column, and rebuild summaries back onto group_id.

CREATE TABLE agent_group_threads (
    id          TEXT PRIMARY KEY,
    group_id    TEXT NOT NULL REFERENCES agent_groups(id) ON DELETE CASCADE,
    title       TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    archived_at TEXT
);

-- One live genesis thread per group, holding all its existing rows. The
-- partial unique index is created only after this mint, mirroring v25's
-- backfill-before-index order.
INSERT INTO agent_group_threads (id, group_id, title, created_at)
SELECT
    lower(hex(randomblob(16))),
    g.id,
    COALESCE((
        SELECT substr(
                   trim(substr(
                       trim(CAST(json_extract(CAST(m.payload AS TEXT), '$.text') AS TEXT),
                            char(32) || char(9) || char(10) || char(13))
                           || char(10),
                       1,
                       instr(
                           trim(CAST(json_extract(CAST(m.payload AS TEXT), '$.text') AS TEXT),
                                char(32) || char(9) || char(10) || char(13))
                               || char(10),
                           char(10)) - 1),
                   char(32) || char(9) || char(10) || char(13)),
                   1, 80)
        FROM agent_group_messages m
        WHERE m.group_id = g.id
          AND m.author_kind = 'user'
          AND json_valid(CAST(m.payload AS TEXT))
          AND COALESCE(trim(CAST(json_extract(CAST(m.payload AS TEXT), '$.text') AS TEXT),
                            char(32) || char(9) || char(10) || char(13)), '') != ''
        ORDER BY m.seq
        LIMIT 1
    ), ''),
    COALESCE(
        (SELECT MIN(m.occurred_at) FROM agent_group_messages m WHERE m.group_id = g.id),
        g.created_at)
FROM agent_groups g;

-- Every transcript row joins its group's genesis thread. ADD COLUMN keeps
-- the column nullable and NULL first so the stamp below can resolve each
-- group's live thread; inserts always stamp from here on — the groups
-- service resolves the live thread and hands the id to the store
-- (add-group-threads design D4), so no unstamped rows survive past the
-- first append of the groups-service wave. Plain TEXT, no foreign key:
-- thread deletion removes its messages explicitly through the store
-- (DeleteThread), the sessions-events precedent for columns whose removal
-- is store code, not a cascade.
ALTER TABLE agent_group_messages ADD COLUMN thread_id TEXT
    REFERENCES agent_group_threads(id);

UPDATE agent_group_messages SET thread_id = (
    SELECT t.id FROM agent_group_threads t
    WHERE t.group_id = agent_group_messages.group_id
      AND t.archived_at IS NULL
);

-- The summary re-keys to the thread (design D5): rebuild with thread_id as
-- the key so a group's summary is its live thread's, and the outgoing
-- chapter retains its summary at the start boundary. Every pre-existing
-- summary lands on its group's genesis (live) thread; the FK cascade drops
-- a thread's summary with the thread. agent_group_contexts keeps its
-- schema — its re-baseline (through_seq 0, summary_version 0) is a
-- StartThread write, not a migration step.
CREATE TABLE agent_group_summaries_v26 (
    thread_id   TEXT PRIMARY KEY REFERENCES agent_group_threads(id) ON DELETE CASCADE,
    version     INTEGER NOT NULL DEFAULT 0,
    through_seq INTEGER NOT NULL DEFAULT 0,
    text        TEXT NOT NULL DEFAULT ''
);

INSERT INTO agent_group_summaries_v26 (thread_id, version, through_seq, text)
SELECT t.id, s.version, s.through_seq, s.text
FROM agent_group_summaries s
JOIN agent_group_threads t ON t.group_id = s.group_id AND t.archived_at IS NULL;

DROP TABLE agent_group_summaries;
ALTER TABLE agent_group_summaries_v26 RENAME TO agent_group_summaries;

-- The load-bearing rule (design D1): two surfaces racing to mint a live
-- thread for one group cannot both insert — the loser fails with a UNIQUE
-- constraint violation, surfaced as store.ErrDuplicate, and re-resolves
-- the winner.
CREATE UNIQUE INDEX idx_agent_group_threads_group_live
    ON agent_group_threads (group_id) WHERE archived_at IS NULL;
