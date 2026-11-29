-- SPDX-License-Identifier: AGPL-3.0-or-later
-- A run whose release directory was deleted when old releases were
-- cleaned up (ADR-0062): it cannot be rolled back to any more. Set from
-- the releases the agent reports after a prune, never cleared.
ALTER TABLE site_deploys ADD COLUMN release_removed INTEGER NOT NULL DEFAULT 0
    CHECK (release_removed IN (0, 1));
