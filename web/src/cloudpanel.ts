// SPDX-License-Identifier: AGPL-3.0-or-later

// CloudPanel import (ADR-0017, ADR-0026): the scan report of the old
// server, its plan per site, the SSH source and the import jobs.

import { ApiError, RawJSON, request } from "./api";
import { nameProblem } from "./databases";
import i18n, { apiErrorText, areaErrorText } from "./i18n";

export type PlanAction = "import" | "review" | "skip";
export type PlanReason = { code: string; msg: string };

export type PlanSite = {
  name: string;
  type: string;
  domains: string[];
  redirectFrom: string[];
  // The www redirect the new site gets for the old www host (ADR-0065).
  wwwRedirect?: "to-www" | "to-non-www";
  docRoot: string;
  php: string;
  proxy?: string; // target of a reverse proxy site, which gets no account
  node?: string; // Node.js line of a Node.js site
  python?: string; // Python line of a Python site
  tls: "none" | "reissue" | "copy";
  customSnippets: number;
  cronJobs: number;
  cronImport: number; // of cronJobs, created paused with the site
  pageCache?: string; // page cache preset proposed for a site that had a cache in front
  profile?: string; // application profile the new site gets, missing for the default (ADR-0069)
  homeBytes?: number; // what the old home uses, missing if not measured
  homeInodes?: number; // files and directories in the old home, missing if not measured
  // Databases the old site's configuration names (wp-config.php, TYPO3, .env).
  databases?: PlanDatabase[];
  action: PlanAction;
  reasons: PlanReason[];
  // The plan skips the site only because it is here already: it was created
  // from the plan (or by hand), and the import copies the old files into it.
  exists?: boolean;
  source: string;
};

export type PlanDatabase = { name: string; source: string };

export type Plan = {
  sites: PlanSite[];
  summary: { sites: number; import: number; review: number; skip: number };
};

export type Report = {
  id: string;
  sites: number;
  createdAt: string;
  plan?: Plan;
};

export type SourceInfo = {
  source: { host: string; port: number; parallel?: number } | null;
  publicKey?: string;
  authorizedKeysLine?: string;
  hostKey: string;
  ready: boolean;
  dbUser?: string;
};

export type DBCredentials = { user: string; password: string; sql: string };
export type DBMap = { from: string; to: string };

export type ImportJob = {
  id: string;
  site: string;
  remoteUser: string;
  docRoot: string;
  dir: string;
  state: "queued" | "running" | "done" | "failed";
  phase?: "databases" | "files" | "waiting";
  // ahead: imports of other sites that start before this waiting one.
  ahead?: number;
  created: string;
  started?: string;
  finished?: string;
  files: number;
  bytes: number;
  unchanged: number;
  deleted: number;
  skipped: number;
  skippedPaths?: string[];
  databases?: DBMap[];
  dumps?: string[];
  error?: string;
};

const reports = "/migrations/cloudpanel/reports";
const reportPath = (id: string) => reports + "/" + encodeURIComponent(id);
const sitePath = (id: string, name: string) =>
  reportPath(id) + "/sites/" + encodeURIComponent(name);
const source = "/migrations/cloudpanel/source";

// The report is sent as the file's own JSON text: the panel checks it.
export const uploadReport = (text: string) =>
  request<Report>("POST", reports, new RawJSON(text));
export const listReports = async () =>
  (await request<{ reports: Report[] }>("GET", reports)).reports;
export const getReport = (id: string) => request<Report>("GET", reportPath(id));
export const deleteReport = (id: string) =>
  request<void>("DELETE", reportPath(id));

// A scan of the old server that the panel runs itself over the locked
// SSH key (ADR-0026 Addendum 1). Once done, collectScan stores its report
// like an upload.
export type ScanJob = {
  id: string;
  state: "queued" | "running" | "done" | "failed";
  created: string;
  started?: string;
  finished?: string;
  skipUsage?: boolean;
  size?: number;
  collected?: boolean;
  error?: string;
  progress?: ScanProgress;
};

// How far a running scan got: connecting, reading the vhosts (done of
// total) or measuring the homes (done of total, with the count of the
// home being measured).
export type ScanProgress = {
  step: "connect" | "config" | "usage";
  done: number;
  total: number;
  item?: string;
  bytes?: number;
  files?: number;
};

const scans = "/migrations/cloudpanel/scans";
export const startScan = (skipUsage: boolean) =>
  request<ScanJob>("POST", scans, skipUsage ? { skipUsage } : {});
export const listScans = () =>
  request<{ scans: ScanJob[] }>("GET", scans).then((r) => r.scans);
export const getScan = (id: string) =>
  request<ScanJob>("GET", scans + "/" + encodeURIComponent(id));
export const collectScan = (id: string) =>
  request<Report>("POST", scans + "/" + encodeURIComponent(id) + "/report");

// The agent removes a report nobody collected after a day.
const reportKeptMs = 24 * 60 * 60 * 1000;

// resumableScan picks the scan the import page should show again after a
// reload: the newest one, if it is still waiting or running, or finished
// with a report the panel has not stored yet.
export function resumableScan(
  all: ScanJob[],
  now = Date.now(),
): ScanJob | null {
  const s = all[0];
  if (!s) return null;
  if (s.state === "queued" || s.state === "running") return s;
  if (
    s.state === "done" &&
    !s.collected &&
    s.finished &&
    now - Date.parse(s.finished) < reportKeptMs
  )
    return s;
  return null;
}

export const createFromPlan = (
  id: string,
  name: string,
  reviewed: boolean,
  php: string,
  pageCache?: boolean,
  pool = "",
  node = "",
  python = "",
) =>
  request<PlanSite>("POST", sitePath(id, name), {
    reviewed,
    ...(php ? { php } : {}),
    ...(node ? { node } : {}),
    ...(python ? { python } : {}),
    ...(pageCache === undefined ? {} : { pageCache }),
    ...(pool ? { pool } : {}),
  });
export const startImport = (id: string, name: string, databases: DBMap[]) =>
  request<ImportJob>("POST", sitePath(id, name) + "/import", { databases });
// listImports returns a site's imports, newest first, without skippedPaths.
export const listImports = async (site: string) =>
  (
    await request<{ imports: ImportJob[] }>(
      "GET",
      "/migrations/cloudpanel/imports?site=" + encodeURIComponent(site),
    )
  ).imports;
// activateImport makes the imported files the site's web root; the old
// web root is kept under the returned name.
export const activateImport = (site: string) =>
  request<{ site: string; previous: string }>(
    "POST",
    "/migrations/cloudpanel/sites/" + encodeURIComponent(site) + "/activate",
  );
// DumpLoad is the load of one copied dump into its database (ADR-0025).
export type DumpLoad = {
  database: string;
  path: string;
  // size and read: the dump file and how much of it the load has read.
  job?: {
    id: string;
    state: "running" | "done" | "failed";
    error?: string;
    started: string;
    finished?: string;
    size?: number;
    read?: number;
  };
  error?: string; // why the load could not start
};
const importPath = (id: string) =>
  "/migrations/cloudpanel/imports/" + encodeURIComponent(id);
export const listLoads = async (id: string) =>
  (await request<{ loads: DumpLoad[] }>("GET", importPath(id) + "/loads"))
    .loads;
export const startLoads = async (id: string) =>
  (await request<{ loads: DumpLoad[] }>("POST", importPath(id) + "/load"))
    .loads;
export const getImport = (id: string) =>
  request<ImportJob>(
    "GET",
    "/migrations/cloudpanel/imports/" + encodeURIComponent(id),
  );

// DNS cut-over of an imported site (ADR-0031): the person points the
// domains at this server; the panel checks them every minute and turns
// HTTPS on once all of them resolve only here.
export type CutoverState = "waiting" | "switched" | "failed" | "canceled";
export type DomainAnswer = {
  domain: string;
  addrs: string[];
  here: boolean;
  ttl?: number; // seconds, when the panel reports it
  error?: string;
};
export type Cutover = {
  site: string;
  state: CutoverState;
  startedAt: string;
  deadline: string;
  checkedAt?: string;
  doneAt?: string;
  server: string[];
  answers: DomainAnswer[];
  error?: string;
};
const cutoverPath = (site: string) =>
  "/migrations/cloudpanel/sites/" + encodeURIComponent(site) + "/cutover";
// getCutover returns null when the site has no cut-over yet.
export async function getCutover(site: string): Promise<Cutover | null> {
  try {
    return await request<Cutover>("GET", cutoverPath(site));
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
}
export const startCutover = (site: string) =>
  request<Cutover>("POST", cutoverPath(site));
export const cancelCutover = (site: string) =>
  request<Cutover>("DELETE", cutoverPath(site));

// ttlLabel writes a TTL in seconds the short way: 300 is "5 min".
export function ttlLabel(s: number): string {
  if (!Number.isFinite(s) || s < 0) return "";
  if (s < 60 || s % 60 !== 0) return s + " s";
  if (s < 3600 || s % 3600 !== 0) return s / 60 + " min";
  if (s < 86400 || s % 86400 !== 0) return s / 3600 + " h";
  return s / 86400 + " d";
}

// cutoverMessage explains the errors of the cut-over routes.
export function cutoverMessage(err: unknown): string {
  if (
    err instanceof ApiError &&
    ["cutover_running", "site_state", "not_found"].includes(err.code)
  ) {
    return areaErrorText("migrate.cutoverErrors", err);
  }
  return migrationMessage(err);
}

export const getSource = () => request<SourceInfo>("GET", source);
export const setSource = (host: string, port: number, parallel: number) =>
  request<SourceInfo>("PUT", source, { host, port, parallel });

// Imports that copy at the same time (ADR-0026 Addendum 2); the agent
// takes the default for a source saved without a number.
export const defaultParallel = 2;
export const maxParallel = 4;
export const deleteSource = () => request<SourceInfo>("DELETE", source);
export const scanSourceHostKey = () =>
  request<{ key: string; fingerprint: string }>(
    "POST",
    source + "/hostkey/scan",
  );
export const trustSourceHostKey = (key: string) =>
  request<SourceInfo>("PUT", source + "/hostkey", { key });
export const newDBPassword = () =>
  request<DBCredentials>("POST", source + "/database");

// A site the plan skips only because it exists here was created from the
// plan (or by hand): the import copies the old files into it. The server
// decides, since only it knows which reasons skip a site and which only
// ask for a review.
export const existsHere = (s: PlanSite) =>
  s.action === "skip" && s.exists === true;

const hostRe =
  /^(?=.{1,253}$)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$/;
const ipv4Re =
  /^(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)(\.(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)){3}$/;

// hostProblem mirrors CloudPanelSource.Validate loosely; the agent decides.
export function hostProblem(host: string, port: string): string {
  if (host === "") return i18n.t("migrate.source.noAddress");
  if (!ipv4Re.test(host) && !host.includes(":") && !hostRe.test(host))
    return i18n.t("migrate.source.badHost");
  if (!/^\d{1,5}$/.test(port) || Number(port) < 1 || Number(port) > 65535)
    return i18n.t("migrate.source.badPort");
  return "";
}

// A database on the old server was named by CloudPanel, not by Hostashi:
// upper case and "-" occur there. Mirrors agentapi.ValidateForeignDBName.
const oldDBNameRe = /^[A-Za-z0-9_$][A-Za-z0-9_$-]{0,63}$/;
const serverSchemas = [
  "mysql",
  "information_schema",
  "performance_schema",
  "sys",
  "test",
];

// oldDBProblem checks the name of a database on the old server.
export function oldDBProblem(name: string): string {
  if (name === "") return i18n.t("migrate.dbMap.enterOld");
  if (!oldDBNameRe.test(name)) return i18n.t("migrate.dbMap.oldChars");
  if (serverSchemas.includes(name.toLowerCase()))
    return i18n.t("migrate.dbMap.reserved");
  return "";
}

// DBRow is one line of the import form: a database on the old server and
// the site's database here its dump is loaded into. With create set, the
// database here is new: the panel creates it, named after the old one,
// before the import starts.
export type DBRow = { key: number; from: string; to: string; create: boolean };

// newDBName derives a name for the database here from the old one: lower
// case, anything but letters, digits and _ becomes _, and a name that does
// not start with a letter gets "db_" in front.
export function newDBName(old: string): string {
  let n = old
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9_]/g, "_");
  if (!/^[a-z]/.test(n)) n = "db_" + n;
  return n.slice(0, 64);
}

// targetName is the database here a row loads into.
export const targetName = (r: DBRow) =>
  r.create ? (r.from.trim() === "" ? "" : newDBName(r.from)) : r.to;

// initialDBRows fills the import form. A database the old site's
// configuration names goes into the database here of the same name, into
// the only one here when exactly one of each is left, or into a new one.
// Without any found, each database here gets a row under its own name;
// without either, there is no row: only the files are copied.
export function initialDBRows(
  found: string[],
  here: string[],
  key: () => number,
): DBRow[] {
  if (found.length === 0)
    return here.map((n) => ({ key: key(), from: n, to: n, create: false }));
  const used = new Set<string>();
  const target = found.map((f) => {
    const t = here.find((n) => !used.has(n) && (n === f || n === newDBName(f)));
    if (t) used.add(t);
    return t;
  });
  const freeHere = here.filter((n) => !used.has(n));
  const open = target.filter((t) => t === undefined).length;
  return found.map((f, i) => {
    let to = target[i];
    if (to === undefined && open === 1 && freeHere.length === 1)
      to = freeHere[0];
    return to === undefined
      ? { key: key(), from: f, to: "", create: true }
      : { key: key(), from: f, to, create: false };
  });
}

// checkDBRows turns the rows into the request and the databases to create
// first. The first problem names its row. here lists the site's databases:
// a new one must not clash with them. A row without an old name is left
// out: it is an empty line, not a database.
export function checkDBRows(
  rows: DBRow[],
  here: string[] = [],
): { maps: DBMap[]; create: string[]; problem: string } {
  const fail = (problem: string) => ({ maps: [], create: [], problem });
  if (rows.length > 50) return fail(i18n.t("migrate.dbMap.tooMany"));
  const seen = new Set<string>();
  const maps: DBMap[] = [];
  const create: string[] = [];
  for (const [i, r] of rows.entries()) {
    const at = (problem: string) =>
      fail(i18n.t("migrate.dbMap.row", { row: i + 1, problem }));
    const from = r.from.trim();
    if (from === "") continue;
    const p = oldDBProblem(from);
    if (p) return at(p);
    const to = targetName(r);
    if (to === "") return at(i18n.t("migrate.dbMap.chooseHere"));
    if (r.create) {
      if (here.includes(to))
        return at(i18n.t("migrate.dbMap.exists", { name: to }));
      const np = nameProblem("database", to);
      if (np)
        return at(i18n.t("migrate.dbMap.newName", { name: to, problem: np }));
    }
    if (seen.has(to)) return at(i18n.t("migrate.dbMap.twice", { name: to }));
    seen.add(to);
    maps.push({ from, to });
    if (r.create) create.push(to);
  }
  return { maps, create, problem: "" };
}

// cronLabel says what happens to the old site's cron jobs.
export function cronLabel(
  s: Pick<PlanSite, "cronJobs" | "cronImport">,
): string {
  const n = s.cronImport ?? 0;
  const rest = s.cronJobs - n;
  const parts: string[] = [];
  if (n > 0) parts.push(i18n.t("migrate.site.cronCreated", { count: n }));
  if (rest > 0) parts.push(i18n.t("migrate.site.cronByHand", { count: rest }));
  return i18n.t("migrate.site.cronSummary", {
    total: s.cronJobs,
    parts: parts.join(", "),
  });
}

/** migrationMessage explains an error of the import routes in the current language. */
export function migrationMessage(err: unknown): string {
  if (err instanceof ApiError) {
    // These codes carry the server's detail, which stays English (ADR-0071).
    if (err.code === "invalid_report" || err.code === "skipped")
      return i18n.t(`migrate.errors.${err.code}`, { message: err.message });
    return areaErrorText("migrate.errors", err);
  }
  return apiErrorText(err);
}

// Finishing an import: remove what the import left in the site's home.

export type LeftoverKind = "import" | "dumps" | "webroot" | "wpconfig";
export type Leftover = {
  path: string;
  kind: LeftoverKind;
  bytes: number;
  files: number;
  modified: string;
};

const finishPath = (site: string) =>
  "/migrations/cloudpanel/sites/" + encodeURIComponent(site);

export const listLeftovers = async (site: string) =>
  (
    await request<{ leftovers: Leftover[] }>(
      "GET",
      finishPath(site) + "/leftovers",
    )
  ).leftovers;
export const removeLeftovers = async (
  site: string,
  paths: string[],
  confirm: string,
) =>
  (
    await request<{ removed: string[] }>(
      "POST",
      finishPath(site) + "/leftovers/remove",
      { paths, confirm },
    )
  ).removed;

// listAllImports returns the kept imports of all sites, newest first.
export const listAllImports = async () =>
  (
    await request<{ imports: ImportJob[] }>(
      "GET",
      "/migrations/cloudpanel/imports",
    )
  ).imports;

// SiteImport is where the import of a created site stands: what runs now,
// or how the last one ended. The plan shows it instead of "Created".
export type SiteImport =
  | { kind: "none" }
  | { kind: "queued" }
  | { kind: "waiting"; ahead: number }
  | { kind: "databases" }
  | { kind: "files"; files: number; bytes: number }
  | { kind: "loadWait" }
  | { kind: "loading"; database: string; read: number; size: number }
  | { kind: "imported" }
  | { kind: "failed"; error?: string | undefined }
  | { kind: "loadFailed"; database: string; error?: string | undefined };

// siteImport reads the newest import of a site and the loads of its dumps.
// loads is undefined when they are not known; a done import then counts as
// imported, since its files are copied.
export function siteImport(job?: ImportJob, loads?: DumpLoad[]): SiteImport {
  if (!job) return { kind: "none" };
  switch (job.state) {
    case "queued":
      return job.phase === "waiting"
        ? { kind: "waiting", ahead: job.ahead ?? 0 }
        : { kind: "queued" };
    case "running":
      return job.phase === "files"
        ? { kind: "files", files: job.files, bytes: job.bytes }
        : { kind: "databases" };
    case "failed":
      return { kind: "failed", error: job.error };
  }
  if (!job.dumps?.length || loads === undefined) return { kind: "imported" };
  // The panel starts the loads by itself shortly after the import is done.
  if (loads.length === 0) return { kind: "loadWait" };
  const running = loads.find((l) => l.job?.state === "running");
  if (running)
    return {
      kind: "loading",
      database: running.database,
      read: running.job?.read ?? 0,
      size: running.job?.size ?? 0,
    };
  const failed = loads.find(
    (l) => l.job?.state === "failed" || (!l.job && l.error),
  );
  if (failed)
    return {
      kind: "loadFailed",
      database: failed.database,
      error: failed.job?.error ?? failed.error,
    };
  if (loads.some((l) => !l.job)) return { kind: "loadWait" };
  return { kind: "imported" };
}

// importActive tells whether the state still changes on its own.
export const importActive = (s: SiteImport) =>
  ["queued", "waiting", "databases", "files", "loadWait", "loading"].includes(
    s.kind,
  );

// newestImports keeps the newest import of each site of a newest first list.
export function newestImports(list: ImportJob[]): Map<string, ImportJob> {
  const out = new Map<string, ImportJob>();
  for (const j of list) if (!out.has(j.site)) out.set(j.site, j);
  return out;
}
