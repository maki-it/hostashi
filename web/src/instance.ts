// SPDX-License-Identifier: AGPL-3.0-or-later

// Moving a whole Hostashi instance to a new server (ADR-0094): the old
// server's grant and freeze, and the new server's source, import, final
// sync and close.

import { request } from "./api";

/** The old server's side: the grant for the new server and the freeze. */
export type Grant = {
  active: boolean;
  from?: string;
  expires?: string;
  fingerprint?: string;
  hostKey?: string;
  frozen: boolean;
  /** The new server took over; this panel stays frozen. */
  finished?: boolean;
};

/** The new server's view of the old server. */
export type InstanceSource = {
  host?: string;
  port?: number;
  code?: string;
  hostKey?: string;
  ready: boolean;
};

export type ImportJob = {
  state: "queued" | "running" | "done" | "failed";
  step?: string;
  error?: string;
  created: string;
  finished?: string;
  bytes?: number;
  size?: number;
  sealed?: number;
  certs?: number;
  backup?: boolean;
};

export type ManifestSite = { name: string; type: string; php?: string; pool: string; home?: string };

export type Manifest = {
  version: string;
  createdAt: string;
  sites: ManifestSite[];
  pools: string[];
  php: string[];
};

export type Problem = { code: string; detail?: string };

export type RunProgress = { step: string; running: boolean; done: number; total: number; site?: string };

export type FinalStatus = { total: number; synced: Record<string, string>; pending: string[] };

/** The new server's state of the migration; empty state before a start. */
export type ImportStatus = {
  state?: "importing" | "imported" | "sites_ready" | "copied" | "closed";
  job?: ImportJob;
  manifest?: Manifest;
  problems: Problem[];
  error?: string;
  run?: RunProgress;
  final?: FinalStatus;
  warnings?: string[];
};

const base = "/migrations/instance";

export const getGrant = () => request<Grant>("GET", `${base}/grant`);
export const allowMigration = (code: string, from: string, days: number) => request<Grant>("PUT", `${base}/grant`, { code, from, days });
export const cancelMigration = () => request<Grant>("DELETE", `${base}/grant`);
export const finishMigration = () => request<Grant>("POST", `${base}/finish`);

export const getInstanceSource = () => request<InstanceSource>("GET", `${base}/source`);
export const setInstanceSource = (host: string, port: number) => request<InstanceSource>("PUT", `${base}/source`, { host, port });
export const setInstanceHostKey = (key: string) => request<InstanceSource>("PUT", `${base}/source/hostkey`, { key });
export const deleteInstanceSource = () => request<InstanceSource>("DELETE", `${base}/source`);

export const getInstanceImport = () => request<ImportStatus>("GET", `${base}/import`);
export const startInstanceImport = () => request<ImportStatus>("POST", `${base}/import`);
export const applyInstanceImport = () => request<ImportStatus>("POST", `${base}/import/apply`);
export const resumeInstanceImport = () => request<ImportStatus>("POST", `${base}/import/resume`);
export const startFinalSync = (sites: string[]) => request<ImportStatus>("POST", `${base}/import/final`, { sites });
export const closeInstanceImport = () => request<ImportStatus>("POST", `${base}/import/close`);

/** The side this panel is on, from what it answers. */
export type Side = "none" | "old" | "new";

export function sideOf(grant: Grant, status: ImportStatus, source: InstanceSource): Side {
  if (grant.frozen || grant.active) return "old";
  if (status.state || source.host) return "new";
  return "none";
}

/** Whether the new server waits on something that moves by itself. */
export function busy(status: ImportStatus): boolean {
  if (status.run?.running) return true;
  const job = status.job;
  return status.state === "importing" && !!job && (job.state === "queued" || job.state === "running");
}
