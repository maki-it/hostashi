-- SPDX-License-Identifier: AGPL-3.0-or-later
-- Cron job ids are never handed out twice. A job's systemd units are named
-- after its id (hostashi-cron-<site>-<id>), and so are the journal entries
-- of its runs. With a plain INTEGER PRIMARY KEY, SQLite gives a new row
-- the largest id plus one, so after the newest job was deleted the next
-- one got its id, and with it the deleted job's run history and unit
-- state. AUTOINCREMENT keeps ids in sqlite_sequence; it cannot be added
-- to a table, so cron_jobs is rebuilt. No other table references it.
--
-- Copying the rows with their ids sets sqlite_sequence to the largest id.
-- Ids deleted before this migration above that may still come back once;
-- the panel hides runs older than a job (internal/hosting) for them.

CREATE TABLE cron_jobs_new (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    site_id     INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    schedule    TEXT    NOT NULL CHECK (length(schedule) BETWEEN 1 AND 200),
    command     TEXT    NOT NULL CHECK (length(command) BETWEEN 1 AND 4096),
    -- seconds; 0: the default (1 hour)
    timeout_sec INTEGER NOT NULL DEFAULT 0 CHECK (timeout_sec BETWEEN 0 AND 86400),
    -- NULL: the default niceness (ADR-0015)
    nice        INTEGER CHECK (nice BETWEEN 0 AND 19),
    paused      INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    -- ADR-0080 part 3, migration 0075
    managed     TEXT    NOT NULL DEFAULT '' CHECK (managed IN ('', 'wordpress'))
) STRICT;

INSERT INTO cron_jobs_new (id, site_id, schedule, command, timeout_sec, nice, paused, created_at, updated_at, managed)
    SELECT id, site_id, schedule, command, timeout_sec, nice, paused, created_at, updated_at, managed FROM cron_jobs;

DROP TABLE cron_jobs;

ALTER TABLE cron_jobs_new RENAME TO cron_jobs;

CREATE INDEX cron_jobs_site ON cron_jobs (site_id, id);

CREATE UNIQUE INDEX cron_jobs_managed ON cron_jobs (site_id, managed) WHERE managed != '';
