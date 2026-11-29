-- SPDX-License-Identifier: AGPL-3.0-or-later
-- Rewrite WordPress's addresses after a domain change (ADR-0080 part 6).
--
-- site_domain_changes.rewrite_wordpress: when the waiting change goes
-- live, the site's WordPress gets its old primary domain rewritten to the
-- new one.
--
-- site_wordpress_rewrites holds a rewrite that is due: the old primary
-- domain and the new address of the site (scheme and host). The panel
-- starts it as a WordPress task as soon as no other task of the site runs
-- and deletes the row once it succeeded. A failed rewrite stays with its
-- error and the dump written before it, and is not started again until
-- the person asks.

ALTER TABLE site_domain_changes ADD COLUMN rewrite_wordpress INTEGER NOT NULL DEFAULT 0
    CHECK (rewrite_wordpress IN (0, 1));

CREATE TABLE site_wordpress_rewrites (
    site_id      INTEGER PRIMARY KEY REFERENCES sites (id) ON DELETE CASCADE,
    from_domain  TEXT    NOT NULL CHECK (length(from_domain) BETWEEN 1 AND 253),
    to_url       TEXT    NOT NULL CHECK (length(to_url) BETWEEN 1 AND 300),
    -- the user who asked; NULL for a deleted user
    requested_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    requested_at INTEGER NOT NULL,
    error        TEXT    NOT NULL DEFAULT '' CHECK (length(error) <= 4096),
    -- the dump written before the failed rewrite, '' for none
    dump         TEXT    NOT NULL DEFAULT '' CHECK (length(dump) <= 100),
    failed_at    INTEGER NOT NULL DEFAULT 0
) STRICT;
