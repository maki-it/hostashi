// SPDX-License-Identifier: AGPL-3.0-or-later

// Backups (ADR-0008): the target, its host key, the schedule, runs,
// snapshots, restores and the import of a restored database dump. The
// agent keeps the secrets; nothing here ever sees a password or a key.

import { ApiError, request } from "./api";
import i18n, { areaErrorText } from "./i18n";

/** An S3 target (ADR-0081). The secret is write-only: the agent never returns it, empty keeps the stored one. */
export type S3Target = {
  endpoint: string;
  bucket: string;
  prefix?: string;
  region?: string;
  bucketLookup?: "" | "auto" | "dns" | "path";
  accessKeyId: string;
  secretAccessKey?: string;
  caCert?: string;
};

/** The one target of the server: SFTP (kind empty or sftp) or S3, whose SFTP fields are empty. */
export type Target = { kind?: "" | "sftp" | "s3"; user: string; host: string; port: number; path: string; s3?: S3Target };

export const isS3 = (t?: Target) => t?.kind === "s3";

export type Settings = {
  version: number;
  target?: Target;
  retention: { hourly: number; daily: number; weekly: number; monthly: number; yearly: number };
  // Hours between two scheduled runs; 24 is the daily run in the window.
  intervalHours: number;
  windowStart: number;
  windowEnd: number;
  readParts: number;
  // Days after which the snapshots of a deleted site are removed; 0 keeps
  // them until an administrator deletes them (ADR-0074).
  deletedSiteDays?: number;
};

// The intervals the agent accepts (ADR-0008, amendment 2026-11-25).
export const intervals = [1, 2, 3, 4, 6, 8, 12, 24];

type ItemResult = {
  kind: string;
  site?: string;
  database?: string;
  snapshotId?: string;
  dataAdded: number;
  files: number;
  bytes: number;
  partial?: boolean;
  error?: string;
  /** Set when a backup of the site on demand saved the item after the run (ADR-0008 addendum 1). */
  at?: string;
};

type Status = {
  running: boolean;
  started?: string;
  finished?: string;
  ok: boolean;
  error?: string;
  items: ItemResult[];
  lastPrune?: string;
  lastCheck?: string;
  lastReadCheck?: string;
  maintenanceOk: boolean;
  maintenance?: string;
  // Snapshots of deleted sites the last run removed (ADR-0074).
  removed?: { site: string; snapshots: number; expired?: boolean }[];
  removeError?: string;
  // Bytes all snapshots take in the target after the last run, compressed
  // and without duplicates; missing when unknown.
  repoSize?: number;
  // Excluded sites the last run left out (ADR-0084).
  skipped?: string[];
};

/** A site left out of the backups since a time (ADR-0084). */
export type Exclusion = { site: string; since: string };

export type BackupInfo = {
  settings: Settings;
  publicKey: string;
  hostKey: string;
  ready: boolean;
  status: Status;
  // No run finished within the interval plus two hours (ADR-0008, 8).
  overdue?: boolean;
  // An S3 secret is stored; its value never leaves the agent (ADR-0081).
  s3SecretSet?: boolean;
  // Sites left out of the backups (ADR-0084); missing from an older panel.
  excluded?: Exclusion[];
};

/** exclusionOf returns when a site was excluded from the backups, if it is. */
export const exclusionOf = (info: BackupInfo | null | undefined, site: string) => info?.excluded?.find((x) => x.site === site);

/** The result of a connection test (ADR-0081, recommendation 6). */
type TestResult = "ready" | "empty" | "auth" | "notFound" | "tls" | "network" | "wrongPassword" | "hostKey" | "error";

export type BackupTest = {
  running: boolean;
  started?: string;
  finished?: string;
  repository?: string;
  result?: TestResult;
  message?: string;
};

// The wording of the interval, as in the form.
export function everyText(hours: number) {
  if (hours > 0 && hours < 24) return i18n.t("backups.every", { count: hours });
  return i18n.t("backups.onceADay");
}

// The age after which a run counts as missing, as the panel computes it.
export const overdueHours = (hours: number) => (hours > 0 && hours < 24 ? hours : 24) + 2;

/** A snapshot; bytes and files are the size of its content when the backup ran, missing when restic did not record it. */
export type Snapshot = {
  id: string;
  time: string;
  kind: string;
  database?: string;
  bytes?: number;
  files?: number;
  /** "pre-restore": the safety snapshot a restore in place took first. */
  reason?: string;
  /** The id of the backup's first snapshot: a run's files and databases form one backup (ADR-0008 addendum 2). */
  backup?: string;
  /** A database that is restored as a copy only: on another server, or no longer the site's. */
  copyOnly?: boolean;
};

/** One backup: the snapshots of one run, the files first. */
export type Backup = {
  id: string;
  time: string;
  parts: Snapshot[];
  bytes: number;
  reason?: string;
};

// groupBackups puts the snapshots of one backup together, newest backup
// first; inside, the files come first, then the databases by name.
export function groupBackups(snaps: Snapshot[]): Backup[] {
  const byId = new Map<string, Backup>();
  for (const s of snaps) {
    const id = s.backup || s.id;
    const b: Backup = byId.get(id) ?? { id, time: s.time, parts: [], bytes: 0, ...(s.reason ? { reason: s.reason } : {}) };
    b.parts.push(s);
    b.bytes += s.bytes ?? 0;
    if (s.time < b.time) b.time = s.time;
    byId.set(id, b);
  }
  const rank = (s: Snapshot) => (s.kind === "files" ? "0" : "1" + (s.database ?? ""));
  return [...byId.values()]
    .map((b) => ({ ...b, parts: [...b.parts].sort((x, y) => rank(x).localeCompare(rank(y))) }))
    .sort((x, y) => (x.time < y.time ? 1 : x.time > y.time ? -1 : 0));
}

export type Restore = {
  id: string;
  /** The site restored into; source is the deleted site the snapshot is of. */
  site: string;
  source?: string;
  snapshot: string;
  kind: string;
  database?: string;
  dir: string;
  /** The dump's file name in dir: <db>.sql, or <db>.dump for PostgreSQL. */
  dumpFile?: string;
  state: "queued" | "running" | "done" | "failed";
  files: number;
  bytes: number;
  skipped?: number;
  error?: string;
  /** A restore in place (ADR-0008 addendum 1) and the safety snapshot it took first. */
  replace?: boolean;
  safetySnapshot?: string;
  /** The snapshots of a restore of several (ADR-0008 addendum 2), the files first. */
  parts?: RestorePart[];
};

export type RestorePart = {
  snapshot: string;
  kind: string;
  database?: string | undefined;
  dir: string;
  dumpFile?: string | undefined;
  safetySnapshot?: string | undefined;
  files: number;
  bytes: number;
  /** The part is written (files in place: also swapped in). */
  restored?: boolean;
};

/** restoreParts are the parts of a restore; a restore of one snapshot is its only part. */
export const restoreParts = (r: Restore): RestorePart[] =>
  r.parts?.length
    ? r.parts
    : [{ snapshot: r.snapshot, kind: r.kind, database: r.database, dir: r.dir, dumpFile: r.dumpFile, safetySnapshot: r.safetySnapshot, files: r.files, bytes: r.bytes }];

export type ImportJob = { id: string; database: string; state: "running" | "done" | "failed"; error?: string };

export type Site = { name: string; state: string };

/** A deleted site with snapshots, or (earlier) the snapshots of an earlier site whose name a newer site took (ADR-0074). */
export type DeletedSite = {
  name: string;
  earlier: boolean;
  snapshots: number;
  oldest: string;
  newest: string;
  /** Set while the snapshots are marked for removal by the next backup run. */
  markedAt?: string | null;
};

export const getBackups = () => request<BackupInfo>("GET", "/backups");
export const saveSettings = (s: Settings) => request<BackupInfo>("PUT", "/backups/settings", s);
export const scanHostKey = () => request<{ key: string; fingerprint: string }>("POST", "/backups/hostkey/scan");
export const confirmHostKey = (key: string) => request<BackupInfo>("PUT", "/backups/hostkey", { key });
/** Tests target, an S3 target that is not saved yet, or the saved target when target is missing. */
export const startTest = (target?: Target) => request<BackupTest>("POST", "/backups/test", target ? { target } : undefined);
export const getTest = () => request<BackupTest>("GET", "/backups/test");
export const runBackup = () => request<void>("POST", "/backups/run");
export const listSites = async () => (await request<{ sites: Site[] }>("GET", "/sites")).sites;
export const siteSnapshots = async (site: string) =>
  (await request<{ snapshots: Snapshot[] }>("GET", "/sites/" + encodeURIComponent(site) + "/backups")).snapshots;
/**
 * SiteBackupState is what everyone with a site may know about its backups
 * (ADR-0008 addendum 1): no error text, which can name the backup target.
 */
type SiteBackupState = {
  ready: boolean;
  running: boolean;
  overdue: boolean;
  intervalHours: number;
  /** The site's result in the last finished run; missing when that run left it out. */
  lastRun?: { at: string; ok: boolean };
};
export type SiteBackups = { snapshots: Snapshot[]; excluded?: Exclusion; state?: SiteBackupState };
/** siteBackups is a site's snapshots, if the site is left out of the backups since when (ADR-0084), and its backup state. */
export const siteBackups = (site: string) => request<SiteBackups>("GET", "/sites/" + encodeURIComponent(site) + "/backups");
/** SiteRun is a backup of one site on demand (ADR-0008 addendum 1); states as a restore. */
export type SiteRun = {
  id: string;
  site: string;
  state: "queued" | "running" | "done" | "failed";
  created: string;
  started?: string;
  finished?: string;
  items: ItemResult[];
  error?: string;
};
export const runSiteBackup = (site: string) => request<SiteRun>("POST", "/sites/" + encodeURIComponent(site) + "/backups/run");
export const getSiteRun = (id: string) => request<SiteRun>("GET", "/backups/site-runs/" + id);
export const startRestore = (site: string, snapshot: string, replace = false, include: string[] = []) =>
  request<Restore>(
    "POST",
    "/sites/" + encodeURIComponent(site) + "/backups/" + snapshot + "/restore",
    replace || include.length ? { ...(replace ? { replace } : {}), ...(include.length ? { include } : {}) } : undefined,
  );
export const listDeleted = async () => (await request<{ sites: DeletedSite[] }>("GET", "/backups/deleted")).sites;
export const deletedSnapshots = async (site: string) =>
  (await request<{ snapshots: Snapshot[] }>("GET", "/backups/deleted/" + encodeURIComponent(site))).snapshots;
export const startDeletedRestore = (site: string, snapshot: string, target: string, include: string[] = []) =>
  request<Restore>("POST", "/backups/deleted/" + encodeURIComponent(site) + "/" + snapshot + "/restore", include.length ? { target, include } : { target });
export const markRemoval = (site: string, confirm: string) =>
  request<unknown>("PUT", "/backups/deleted/" + encodeURIComponent(site) + "/removal", { confirm });
export const keepBackups = (site: string) => request<unknown>("DELETE", "/backups/deleted/" + encodeURIComponent(site) + "/removal");
export const excludeSite = (site: string) =>
  request<{ excluded: Exclusion[] }>("PUT", "/sites/" + encodeURIComponent(site) + "/backups/exclusion").then((r) => r.excluded);
export const includeSite = (site: string) =>
  request<{ excluded: Exclusion[] }>("DELETE", "/sites/" + encodeURIComponent(site) + "/backups/exclusion").then((r) => r.excluded);
export const getRestore = (id: string) => request<Restore>("GET", "/backups/restores/" + id);
export const createDatabase = (site: string, name: string, server = "") =>
  request<unknown>("POST", "/sites/" + encodeURIComponent(site) + "/databases", { name, ...(server ? { server } : {}) });
export const importDump = (restore: string, database: string, replace = false, dump = "") =>
  request<ImportJob>("POST", "/backups/restores/" + restore + "/import", {
    database,
    ...(dump ? { dump } : {}),
    ...(replace ? { replace } : {}),
  });
export const getImport = (id: string) => request<ImportJob>("GET", "/backups/imports/" + id);

// backupMessage turns an API error into a sentence in the current
// language. invalid_argument keeps the server's English reason.
export function backupMessage(err: unknown): string {
  if (err instanceof ApiError && err.code === "invalid_argument" && err.message) return err.message.charAt(0).toUpperCase() + err.message.slice(1) + ".";
  return areaErrorText("backups.errors", err);
}

// poll calls get every interval until done says so, at most max times.
export async function poll<T>(get: () => Promise<T>, done: (v: T) => boolean, interval = 2000, max = 900): Promise<T> {
  for (let i = 0; ; i++) {
    const v = await get();
    if (done(v) || i >= max) return v;
    await new Promise((r) => setTimeout(r, interval));
  }
}
