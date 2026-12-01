-- SPDX-License-Identifier: AGPL-3.0-or-later
-- ADR-0085: when the server's PHP pools start on demand, a site with
-- php_keep_running = 1 keeps its PHP master running all the time.
ALTER TABLE sites ADD COLUMN php_keep_running INTEGER NOT NULL DEFAULT 0
    CHECK (php_keep_running IN (0, 1));
