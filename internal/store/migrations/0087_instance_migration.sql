-- SPDX-License-Identifier: AGPL-3.0-or-later
-- ADR-0094: the state of moving a whole instance to a new server, one row
-- at most. On the new server (role target) it follows the import from
-- "importing" to "imported" and the steps after it; on the old server
-- (role source) the freeze before the final sync. The import of the old
-- panel's state keeps this panel's row (InstanceTables: Keep), so nothing
-- here points at users or sites: actor is a name, not an id.
CREATE TABLE instance_migration (
    id         INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
    role       TEXT    NOT NULL CHECK (role IN ('source', 'target')),
    state      TEXT    NOT NULL CHECK (length(state) BETWEEN 1 AND 32 AND state NOT GLOB '*[^a-z_]*'),
    peer       TEXT    NOT NULL DEFAULT '' CHECK (length(peer) <= 255),
    actor      TEXT    NOT NULL DEFAULT '' CHECK (length(actor) <= 64),
    error      TEXT    NOT NULL DEFAULT '' CHECK (length(error) <= 2048),
    started_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;
