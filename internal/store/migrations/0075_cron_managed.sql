-- SPDX-License-Identifier: AGPL-3.0-or-later
-- A cron job Hostashi manages (ADR-0080 part 3): 'wordpress' is the real
-- cron of a WordPress site, which the WordPress switch adds and removes.
-- The person can pause it but not change or delete it. At most one per
-- kind and site.
ALTER TABLE cron_jobs ADD COLUMN managed TEXT NOT NULL DEFAULT ''
    CHECK (managed IN ('', 'wordpress'));

CREATE UNIQUE INDEX cron_jobs_managed ON cron_jobs (site_id, managed) WHERE managed != '';
