// SPDX-License-Identifier: AGPL-3.0-or-later

// The TYPO3 of a PHP site (ADR-0102): types and API calls.

import { request } from "./api";

export type TYPO3Task = {
  kind: "cache-flush" | "backend-lock" | "backend-unlock";
  state: "running" | "succeeded" | "failed";
  error?: "command_failed" | "timeout" | "killed" | "out_of_memory" | "not_started";
  startedAt: string;
  // Written by the site's own code.
  log?: string;
};

export type TYPO3Release = {
  latest: string;
  security: boolean;
  ended: boolean;
  freeUntil: string;
  paidUntil?: string;
  checkedAt: string;
};

// enabled: the cron job jobId of the panel runs the scheduler. ownJobId is
// a cron job of the person that does.
export type TYPO3Scheduler = { installed: boolean; enabled: boolean; jobId?: number; paused?: boolean; ownJobId?: number };

export type TYPO3Status = {
  installed: boolean;
  mode?: "composer" | "classic";
  version?: string;
  scheduler: TYPO3Scheduler;
  backendLocked: boolean;
  release?: TYPO3Release;
  task?: TYPO3Task;
};

const path = (site: string) => `/sites/${encodeURIComponent(site)}/typo3`;

export const getTYPO3 = (site: string) => request<TYPO3Status>("GET", path(site));

export const flushTYPO3Caches = (site: string) => request<TYPO3Task>("POST", path(site) + "/cache/flush");

export const setTYPO3Scheduler = (site: string, enabled: boolean) => request<TYPO3Status>("PUT", path(site) + "/scheduler", { enabled });

export const setTYPO3BackendLock = (site: string, locked: boolean) => request<TYPO3Task>("PUT", path(site) + "/backend-lock", { locked });
