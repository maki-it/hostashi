-- SPDX-License-Identifier: AGPL-3.0-or-later
-- ADR-0085 addendum: how a site's PHP master runs. '' follows the
-- server's setting, 'on_demand' starts it on the first request and stops
-- it when idle, 'always' keeps it running. Replaces php_keep_running.
ALTER TABLE sites ADD COLUMN php_mode TEXT NOT NULL DEFAULT ''
    CHECK (php_mode IN ('', 'on_demand', 'always'));
UPDATE sites SET php_mode = 'always' WHERE php_keep_running = 1;
ALTER TABLE sites DROP COLUMN php_keep_running;
