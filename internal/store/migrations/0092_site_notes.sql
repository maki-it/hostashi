-- SPDX-License-Identifier: AGPL-3.0-or-later
-- Notes per site (ADR-0099): an internal note for admins and managers and
-- an agency note that the agency of the site reads too. Plain text; an
-- empty note has no row. The notes never reach the agent.

CREATE TABLE site_notes (
    site_id    INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (kind IN ('internal', 'agency')),
    body       TEXT    NOT NULL CHECK (length(body) BETWEEN 1 AND 10000),
    -- the user who saved it last; NULL for a deleted user
    updated_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (site_id, kind)
) STRICT;
