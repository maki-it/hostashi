-- SPDX-License-Identifier: AGPL-3.0-or-later
-- The operator's brand of the panel (ADR-0104): one row, empty fields are
-- Hostashi's own. The logo is a PNG the panel encoded itself or a checked
-- SVG; internal/branding validates every value.

CREATE TABLE branding (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    name        TEXT    NOT NULL DEFAULT '',
    color       TEXT    NOT NULL DEFAULT '',
    support_url TEXT    NOT NULL DEFAULT '',
    imprint_url TEXT    NOT NULL DEFAULT '',
    privacy_url TEXT    NOT NULL DEFAULT '',
    hide_docs   INTEGER NOT NULL DEFAULT 0 CHECK (hide_docs IN (0, 1)),
    logo        BLOB    CHECK (logo IS NULL OR length(logo) <= 524288),
    logo_type   TEXT    NOT NULL DEFAULT '' CHECK (logo_type IN ('', 'image/png', 'image/svg+xml')),
    logo_sha256 TEXT    NOT NULL DEFAULT '',
    CHECK ((logo IS NULL) = (logo_type = ''))
) STRICT;

INSERT INTO branding (id) VALUES (1);
