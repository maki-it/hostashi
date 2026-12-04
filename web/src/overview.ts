// SPDX-License-Identifier: AGPL-3.0-or-later

// The overview of the sites a role looks after: disk, traffic, last backup
// and last deploy of each, for managers, agencies and users. The server
// answers only for the sites the account may see.

import { request } from "./api";

/**
 * The last backup run's result for one site. It carries no error text: that
 * can name the backup target, which only admins see.
 */
export type SiteBackupSummary = { at: string; ok: boolean };

/** The newest deploy run of a site (ADR-0062). */
export type SiteDeploySummary = { number: number; state: string; at: string };

export type SiteSummary = {
  site: string;
  // The last measurement of the site's home; missing until the agent has
  // measured it. diskLimitBytes is 0 without a disk limit.
  diskUsedBytes?: number;
  diskLimitBytes: number;
  // Web traffic over the last 24 hours.
  requests: number;
  outBytes: number;
  // Missing while the site has no backup yet.
  backup?: SiteBackupSummary;
  // The site is left out of the backups (ADR-0084).
  backupExcluded: boolean;
  // Missing for a site without Git deploys.
  deploy?: SiteDeploySummary;
};

export type SitesSummary = { sites: SiteSummary[] };

export const getSitesSummary = () => request<SitesSummary>("GET", "/overview/sites");
