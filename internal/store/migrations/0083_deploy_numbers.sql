-- SPDX-License-Identifier: AGPL-3.0-or-later
-- Deploy runs are numbered per site, from 1 (ADR-0062): the id is shared by
-- every site, so a site's first deploy could be #69. number counts the
-- runs (deploys and rollbacks) of one site; release_number is the number of
-- the deploy whose release a run made live, its own for a deploy, the
-- target's for a rollback, 0 when that deploy is no longer known.
-- The release directories keep their names: they are internal, and a new
-- name could clash with an existing directory.
ALTER TABLE site_deploys ADD COLUMN number INTEGER NOT NULL DEFAULT 0
    CHECK (number >= 0);
ALTER TABLE site_deploys ADD COLUMN release_number INTEGER NOT NULL DEFAULT 0
    CHECK (release_number >= 0);

-- Existing runs are numbered in their order; runs the history already
-- dropped are not counted.
UPDATE site_deploys SET number = (
    SELECT count(*) FROM site_deploys AS p
    WHERE p.site_id = site_deploys.site_id AND p.id <= site_deploys.id);

UPDATE site_deploys SET release_number = coalesce((
    SELECT t.number FROM site_deploys AS t
    WHERE t.site_id = site_deploys.site_id AND t.kind = 'deploy'
      AND t.release_dir = site_deploys.release_dir
    ORDER BY t.id DESC LIMIT 1), 0);

CREATE UNIQUE INDEX site_deploys_number ON site_deploys (site_id, number);
