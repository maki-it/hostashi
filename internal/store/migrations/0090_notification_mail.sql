-- SPDX-License-Identifier: AGPL-3.0-or-later
-- Allow the notification category 'mail' (ADR-0097): admins hear when a
-- site turns on sending email or reaches its sending limit. SQLite cannot
-- alter a CHECK, so the table is rebuilt.

CREATE TABLE notification_prefs_new (
    user_id  INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    category TEXT    NOT NULL CHECK (category IN ('backups', 'certificates', 'doctor', 'php', 'disk', 'services', 'deploys', 'malware', 'mail')),
    enabled  INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    PRIMARY KEY (user_id, category)
) STRICT;

INSERT INTO notification_prefs_new (user_id, category, enabled)
    SELECT user_id, category, enabled FROM notification_prefs;

DROP TABLE notification_prefs;

ALTER TABLE notification_prefs_new RENAME TO notification_prefs;
