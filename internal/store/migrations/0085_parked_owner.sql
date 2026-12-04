-- SPDX-License-Identifier: AGPL-3.0-or-later
-- The owner of a parked domain (ADR-0088 addendum 1): the agency that
-- parked it. NULL is server-wide, as every parked domain before; a removed
-- account leaves its parked domains server-wide.
ALTER TABLE parked_domains ADD COLUMN owner INTEGER REFERENCES users (id) ON DELETE SET NULL;
CREATE INDEX parked_domains_owner ON parked_domains (owner) WHERE owner IS NOT NULL;
