-- SPDX-License-Identifier: AGPL-3.0-or-later
-- ADR-0052 addendum 3: the 15 s points of the last hour, which the 1 h
-- charts and the 1 h ranking show, were kept in memory only and got lost on
-- every panel restart (upgrade, reboot, crash). They are written here as
-- well, one JSON record per point, and read back when the panel starts.
CREATE TABLE host_live_samples (
    at   INTEGER NOT NULL PRIMARY KEY,
    data TEXT    NOT NULL CHECK (json_valid(data))
) STRICT, WITHOUT ROWID;

CREATE TABLE site_live_samples (
    site_id INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    at      INTEGER NOT NULL,
    data    TEXT    NOT NULL CHECK (json_valid(data)),
    PRIMARY KEY (site_id, at)
) STRICT, WITHOUT ROWID;

CREATE INDEX site_live_samples_at ON site_live_samples (at);
