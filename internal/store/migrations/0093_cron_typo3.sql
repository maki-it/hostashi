-- SPDX-License-Identifier: AGPL-3.0-or-later
-- cron_jobs.managed also takes 'typo3', the scheduler of a TYPO3 site
-- (ADR-0102). SQLite cannot change a CHECK, so the table is rebuilt as in
-- migration 0088; no other table references it.
--
-- The ids must not start again below one already handed out (0088): the
-- new table takes over the counter, which can be above the largest id.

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
    -- ADR-0080 part 3, ADR-0102
    managed     TEXT    NOT NULL DEFAULT '' CHECK (managed IN ('', 'wordpress', 'typo3'))
) STRICT;

INSERT INTO cron_jobs_new (id, site_id, schedule, command, timeout_sec, nice, paused, created_at, updated_at, managed)
    SELECT id, site_id, schedule, command, timeout_sec, nice, paused, created_at, updated_at, managed FROM cron_jobs;

DELETE FROM sqlite_sequence WHERE name = 'cron_jobs_new';

INSERT INTO sqlite_sequence (name, seq) SELECT 'cron_jobs_new', seq FROM sqlite_sequence WHERE name = 'cron_jobs';

DROP TABLE cron_jobs;

ALTER TABLE cron_jobs_new RENAME TO cron_jobs;

CREATE INDEX cron_jobs_site ON cron_jobs (site_id, id);

CREATE UNIQUE INDEX cron_jobs_managed ON cron_jobs (site_id, managed) WHERE managed != '';
