-- SPDX-License-Identifier: AGPL-3.0-or-later
-- Email from PHP's mail() per site (ADR-0097). site_mail is the switch,
-- the sender address and the limits; a site without a row has mail off.
-- site_mail_dkim holds the DKIM keys of the site's domains, sealed with
-- the server key; site_mail_domains are further sender domains, usable
-- once their DKIM record is found in DNS; site_mail_log is what the panel handed to Postfix or
-- refused, kept 14 days.

CREATE TABLE site_mail (
    site_id    INTEGER PRIMARY KEY REFERENCES sites (id) ON DELETE CASCADE,
    enabled    INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    -- an admin stopped the site's mail; only an admin starts it again
    paused     INTEGER NOT NULL DEFAULT 0 CHECK (paused IN (0, 1)),
    sender     TEXT    NOT NULL CHECK (length(sender) BETWEEN 3 AND 254),
    -- recipients per hour and per day
    per_hour   INTEGER NOT NULL DEFAULT 100 CHECK (per_hour BETWEEN 1 AND 10000),
    per_day    INTEGER NOT NULL DEFAULT 500 CHECK (per_day BETWEEN 1 AND 100000),
    updated_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE site_mail_dkim (
    site_id    INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    domain     TEXT    NOT NULL CHECK (length(domain) BETWEEN 1 AND 253),
    -- PKCS #8, sealed (context secrets.DKIMContext)
    rsa        BLOB    NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (site_id, domain)
) STRICT;

CREATE TABLE site_mail_domains (
    site_id     INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    domain      TEXT    NOT NULL CHECK (length(domain) BETWEEN 1 AND 253),
    created_at  INTEGER NOT NULL,
    -- when the domain's DKIM record was found; NULL: not usable yet
    verified_at INTEGER,
    PRIMARY KEY (site_id, domain)
) STRICT;

CREATE INDEX site_mail_domains_domain ON site_mail_domains (domain);

CREATE TABLE site_mail_log (
    id         INTEGER PRIMARY KEY,
    site_id    INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    at         INTEGER NOT NULL,
    sender     TEXT    NOT NULL CHECK (length(sender) <= 254),
    -- the recipients, comma-separated, cut at 2000 characters
    recipients TEXT    NOT NULL CHECK (length(recipients) <= 2000),
    count      INTEGER NOT NULL CHECK (count >= 0),
    size       INTEGER NOT NULL CHECK (size >= 0),
    message_id TEXT    NOT NULL DEFAULT '' CHECK (length(message_id) <= 256),
    result     TEXT    NOT NULL CHECK (result IN ('sent', 'refused', 'limited', 'failed')),
    reason     TEXT    NOT NULL DEFAULT '' CHECK (length(reason) <= 400)
) STRICT;

CREATE INDEX site_mail_log_site_at ON site_mail_log (site_id, at);
CREATE INDEX site_mail_log_at ON site_mail_log (at);
