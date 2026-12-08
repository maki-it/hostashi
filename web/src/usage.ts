// SPDX-License-Identifier: AGPL-3.0-or-later

// Resource usage per site (ADR-0063): CPU, memory, disk I/O and web traffic
// of one site over a range, and all sites by their usage for admins.

import { request } from "./api";
import { formatNumber } from "./format";
import i18n from "./i18n";
import type { Range } from "./services";

export type SitePoint = {
  at: string;
  cpu: number; // percent of one core
  mem: number; // working set, bytes
  cache: number; // file cache, bytes
  tasks: number;
  ioRead: number; // bytes per second
  ioWrite: number;
  httpReq: number; // requests per second
  httpIn: number; // bytes per second
  httpOut: number;
  // The highest 15 s values of a 5 min or 1 h point; a 15 s point repeats its values.
  cpuMax: number;
  memMax: number;
  ioReadMax: number;
  ioWriteMax: number;
  httpInMax: number;
  httpOutMax: number;
};

// cpus is the number of CPU cores of the server, cores how many the site
// may use: its CPU limit, else all of them. 100 % is cores.
export type SiteUsage = { site: string; range: Range; step: number; cpus: number; cores: number; points: SitePoint[] };

export type SiteTotal = {
  site: string;
  cpuAvg: number;
  cpuMax: number;
  memAvg: number;
  memMax: number;
  ioReadBytes: number;
  ioWriteBytes: number;
  httpRequests: number;
  httpInBytes: number;
  httpOutBytes: number;
  cores: number; // as in SiteUsage
};

export type UsageSort = "cpu" | "memory" | "traffic" | "io";

export const getSiteUsage = (site: string, range: Range) =>
  request<SiteUsage>("GET", `/sites/${encodeURIComponent(site)}/usage?range=${range}`);

export const rankSites = (range: Range, sort: UsageSort = "cpu") =>
  request<{ range: Range; sort: UsageSort; cpus: number; sites: SiteTotal[] }>("GET", `/usage/sites?range=${range}&sort=${sort}`);

/** percent formats a share in percent: 12 %, 3.5 %, 0 %. */
export function percent(pct: number): string {
  return `${fixed(pct, pct >= 10 || pct === 0 ? 0 : 1)} %`;
}

/** ofCores turns percent of one core into percent of the cores a site may use. */
export const ofCores = (pctOfCore: number, cores: number) => pctOfCore / (cores > 0 ? cores : 1);

/** cores formats percent of one core as cores: 150 % is "1.5 cores". */
export function cores(pctOfCore: number): string {
  const n = pctOfCore / 100;
  const digits = n >= 10 || n === 0 ? 0 : n >= 1 ? 1 : 2;
  const one = Number(n.toFixed(digits)) === 1;
  return i18n.t("usage.core", { count: one ? 1 : 2, n: fixed(n, digits) });
}

/** count formats a number of requests with a k or M suffix. */
export function count(n: number): string {
  if (n >= 1e6) return i18n.t("usage.million", { n: fixed(n / 1e6, 1) });
  if (n >= 1e4) return i18n.t("usage.thousand", { n: fixed(n / 1e3, 0) });
  return fixed(n, 0);
}

/** fixed writes n with exactly the given decimals in the panel's language. */
export const fixed = (n: number, digits: number) => formatNumber(n, { minimumFractionDigits: digits, maximumFractionDigits: digits });


// SiteMemory splits a site's memory right now (what it is made of, which
// service and which process holds it), so a large number can be explained.
// inUse matches the usage chart: memory.current minus the inactive file
// cache, which the kernel frees first. processes + shared + cache + kernel
// is inUse.
export type MemoryParts = {
  processes: number; // anonymous memory of the processes: what PHP or the app allocated
  opcache: number; // PHP's OPcache in RAM (ADR-0090)
  shared: number; // other shared memory and tmpfs: the site's /tmp
  cache: number; // active file cache: site files read recently
  kernel: number; // kernel memory charged to the site
};

export type MemoryUnitKind = "php" | "cache" | "app" | "sessions" | "cron" | "files" | "deploy" | "ended" | "other";

export type MemoryUnit = MemoryParts & {
  kind: MemoryUnitKind;
  unit: string; // the systemd unit or slice, for example hostashi-php-8.4@shop.service
  inUse: number;
  opcacheMax?: number; // size of the OPcache of a PHP unit, absent when unknown
  opcacheCapped?: boolean; // part of the OPcache is charged elsewhere
};

export type MemoryProcess = {
  pid: number;
  kind: MemoryUnitKind; // the service it belongs to
  role: "master" | "worker" | "process";
  name: string; // the process name (comm), up to 15 characters
  private: number; // pages only this process has: what it costs on its own
  pss: number; // its fair share of everything it maps
  rss: number; // everything it maps, shared pages counted in full
  swap: number;
  startedAt: string;
};

export type SiteMemory = MemoryParts & {
  site: string;
  at: string;
  inUse: number;
  reclaimable: number; // inactive file cache, not in inUse
  limit: number; // the site's memory limit, 0 for none
  units: MemoryUnit[];
  processList: MemoryProcess[];
  truncated: boolean; // more processes than the list holds
};

export const getSiteMemory = (site: string) => request<SiteMemory>("GET", `/sites/${encodeURIComponent(site)}/memory`);

// PHPRequest is one finished PHP request from the site's request log
// (ADR-0096). memoryBytes is PHP's peak memory, what memory_limit counts;
// OPcache and shared memory are not in it.
export type PHPRequest = {
  at: string;
  method: string;
  path: string; // without query string; "" when the request did not come through the site's web server
  status: number;
  durationMicros: number;
  memoryBytes: number;
  cpuPercent: number;
};

export type PHPRequestWindow = "1h" | "24h";
export const phpRequestWindows: PHPRequestWindow[] = ["1h", "24h"];

export type SitePHPRequests = {
  site: string;
  at: string;
  windowSeconds: number;
  count: number;
  medianBytes: number;
  maxBytes: number;
  top: PHPRequest[]; // the heaviest first, at most 50
  skipped: number; // log lines that did not parse
  truncated: boolean; // the log held more than one read takes
  memoryLimit: number; // the site's memory_limit from the panel, in bytes
};

export const getSitePHPRequests = (site: string, window: PHPRequestWindow) =>
  request<SitePHPRequests>("GET", `/sites/${encodeURIComponent(site)}/php-requests?window=${window}`);
