-- SPDX-License-Identifier: AGPL-3.0-or-later
-- Moves of a site's home to another storage pool (ADR-0082 addendum 1).
-- One row per site: the last move, replaced by the next one. The panel
-- takes a running move one phase further on each poll; the site's own
-- sites.pool changes in the same transaction as the phase "starting".
CREATE TABLE site_moves (
    site_id      INTEGER PRIMARY KEY REFERENCES sites (id) ON DELETE CASCADE,
    from_pool    TEXT    NOT NULL CHECK (length(from_pool) BETWEEN 1 AND 64),
    to_pool      TEXT    NOT NULL CHECK (length(to_pool) BETWEEN 1 AND 64 AND to_pool != from_pool),
    phase        TEXT    NOT NULL CHECK (phase IN ('copying', 'stopping', 'syncing', 'switching', 'starting', 'retiring', 'aborting', 'reverting', 'resuming', 'done', 'failed', 'canceled')),
    -- the agent's job of the running pass, '' between passes
    job          TEXT    NOT NULL DEFAULT '' CHECK (job = '' OR (length(job) = 16 AND job NOT GLOB '*[^0-9a-f]*')),
    -- when the first pass started (Unix nanoseconds): the final pass
    -- copies what changed since then
    copy_started INTEGER NOT NULL DEFAULT 0,
    -- when the final pass started (Unix seconds), for its time limit
    sync_started INTEGER NOT NULL DEFAULT 0,
    -- tries of the phase starting, which is retried once before a revert
    tries        INTEGER NOT NULL DEFAULT 0 CHECK (tries >= 0),
    -- an admin asked to cancel; honored before the switch
    cancel       INTEGER NOT NULL DEFAULT 0 CHECK (cancel IN (0, 1)),
    -- the old home's name below the old pool's .hostashi-moved
    old_copy     TEXT    NOT NULL DEFAULT '' CHECK (length(old_copy) <= 128),
    error        TEXT    NOT NULL DEFAULT '' CHECK (length(error) <= 512),
    started_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
    started_at   INTEGER NOT NULL,
    finished_at  INTEGER NOT NULL DEFAULT 0
) STRICT;
