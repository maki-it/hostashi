// SPDX-License-Identifier: AGPL-3.0-or-later

// The append-only audit log of the panel: who did what and when. Only
// administrators read it (scope audit:read).

import { request } from "./api";
import { compare } from "./format";
import i18n, { areaErrorText } from "./i18n";

export type AuditEntry = {
  id: number;
  at: string;
  /** null for a failed login and for accounts deleted since. */
  userId: number | null;
  /** The username at the time of the action; empty without an account. */
  actor: string;
  action: string;
  target: string;
  detail: Record<string, unknown>;
  /** The client's address; empty for work without a request. */
  ip: string;
  /** The fields an update changed; null for a side that did not exist. */
  diff: Record<string, { old: string | null; new: string | null }>;
};

export type AuditPage = { entries: AuditEntry[]; next: string | null };

/**
 * shortIp shortens a long IPv6 address for the narrow address column: the
 * first three groups (usually the network of a provider) and the last one,
 * with an ellipsis between them. IPv4 and short IPv6 addresses stay as they
 * are; the full address stays in the tooltip and is what gets copied.
 */
export function shortIp(ip: string, max = 20): string {
  if (!ip.includes(":") || ip.length <= max) return ip;
  const groups = ip.split(":");
  const last = groups[groups.length - 1] ?? "";
  // A trailing "::" or a zone keeps the address readable only in full.
  if (groups.length < 5 || last === "" || ip.includes("%")) return ip;
  const short = `${groups.slice(0, 3).join(":")}:…:${last}`;
  return short.length < ip.length ? short : ip;
}

/** The filters of the page, as the address keeps them. Dates are local days (YYYY-MM-DD). */
export type AuditFilter = { action?: string; actor?: string; target?: string; ip?: string; via?: string; bulk?: string; from?: string; to?: string };

const day = /^(\d{4})-(\d{2})-(\d{2})$/;

/** localDay turns a local day into the instant it starts, or null. */
export function localDay(s: string, plusDays = 0): Date | null {
  const m = day.exec(s);
  if (!m) return null;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]) + plusDays);
  return Number.isNaN(d.getTime()) ? null : d;
}

/**
 * auditQuery turns the filters into the API's query. The days are local
 * and "to" includes its whole day, so until is the start of the next one.
 */
export function auditQuery(f: AuditFilter): URLSearchParams {
  const q = new URLSearchParams();
  if (f.action) q.set("action", f.action);
  if (f.actor?.trim()) q.set("actor", f.actor.trim());
  if (f.target?.trim()) q.set("target", f.target.trim());
  if (f.ip?.trim()) q.set("ip", f.ip.trim());
  if (f.via === "mcp" || f.via === "token") q.set("via", f.via);
  if (f.bulk && /^[A-Za-z0-9_-]{22}$/.test(f.bulk)) q.set("bulk", f.bulk);
  const since = f.from ? localDay(f.from) : null;
  const until = f.to ? localDay(f.to, 1) : null;
  if (since) q.set("since", since.toISOString());
  if (until) q.set("until", until.toISOString());
  return q;
}

export function listAudit(f: AuditFilter, before?: string, limit = 50) {
  const q = auditQuery(f);
  q.set("limit", String(limit));
  if (before) q.set("before", before);
  return request<AuditPage>("GET", "/audit?" + q.toString());
}

export const auditActions = () => request<{ actions: string[] }>("GET", "/audit/actions").then((r) => r.actions);

/** exportUrl is the download address of the filtered log; the session cookie authorizes it. */
export function exportUrl(format: "csv" | "json", f: AuditFilter): string {
  const q = auditQuery(f);
  q.set("format", format);
  return "/api/v1/audit/export?" + q.toString();
}

/** actionGroups groups actions by their first part, for the filter: site, user, login, …, in the order of their names. */
export function actionGroups(actions: readonly string[]): { prefix: string; actions: string[] }[] {
  const groups = new Map<string, string[]>();
  for (const a of actions) {
    const prefix = a.split(".")[0] ?? a;
    groups.set(prefix, [...(groups.get(prefix) ?? []), a]);
  }
  return [...groups.entries()].sort(([a], [b]) => compare(actionGroupLabel(a), actionGroupLabel(b))).map(([prefix, list]) => ({ prefix, actions: list }));
}

/** detailPairs shows the detail object as key and value text, in a fixed order. */
export function detailPairs(detail: Record<string, unknown>): [string, string][] {
  return Object.keys(detail)
    .sort()
    .map((k) => {
      const v = detail[k];
      return [k, typeof v === "string" ? v : JSON.stringify(v)];
    });
}

/** diffRows lists the changed fields in a fixed order; a missing side shows as an empty value. */
export function diffRows(diff: AuditEntry["diff"] | undefined): { field: string; old: string; new: string }[] {
  return Object.keys(diff ?? {})
    .sort()
    .map((field) => ({ field, old: diff?.[field]?.old ?? "", new: diff?.[field]?.new ?? "" }));
}

/** actionGroupLabel names a group of actions, such as "Sites" for site.*; an unknown group keeps its prefix. */
export function actionGroupLabel(prefix: string): string {
  const key = `audit.groups.${prefix}`;
  return i18n.exists(key) ? (i18n.t as (k: string) => string)(key) : prefix;
}

/** auditMessage explains an error of the audit routes in the current language; invalid_query keeps the server's words. */
export const auditMessage = (err: unknown): string => areaErrorText("audit.errors", err);

/**
 * actionLabel names an action in words, such as "Site created" for
 * site.create. An action the catalog does not know yet keeps its code.
 */
export function actionLabel(action: string): string {
  for (const lang of [i18n.language, "en"]) {
    const names = i18n.getResource(lang, "translation", "audit.actions") as Record<string, string> | undefined;
    const name = names?.[action];
    if (name) return name;
  }
  return action;
}

/** failed tells whether an entry records something that was refused or went wrong. */
export function failed(e: Pick<AuditEntry, "action" | "detail">): boolean {
  if (e.action.endsWith(".failed") || ["token.denied", "token.rejected", "token.device.deny"].includes(e.action)) return true;
  return e.detail.result === "error";
}

/** How an entry was made, beside its account: with an API token or by an AI assistant. */
export type Origin = { kind: "token"; token: string } | { kind: "mcp"; token: string; tool: string } | null;

const text = (v: unknown): string => (typeof v === "string" ? v : "");

/** origin reads the token or assistant from the details (via, apiToken, tool). */
export function origin(detail: Record<string, unknown>): Origin {
  const token = text(detail.apiToken);
  if (detail.via === "mcp") return { kind: "mcp", token, tool: text(detail.tool) };
  if (detail.via === "token") return { kind: "token", token };
  return null;
}

/**
 * Who made an entry without an account: a Git webhook or a schedule
 * (detail.source), a client that was not signed in (an address, as for a
 * failed login), or the panel itself.
 */
export type Machine = "webhook" | "schedule" | "anonymous" | "system";

export function machine(e: Pick<AuditEntry, "detail" | "ip">): Machine {
  if (e.detail.source === "webhook") return "webhook";
  if (e.detail.source === "schedule") return "schedule";
  return e.ip ? "anonymous" : "system";
}

/**
 * detailRows are the details the Details column still has to show: the
 * address, the token, the bulk run and the source have places of their own, and a value
 * that the changes already show is not repeated.
 */
export function detailRows(e: Pick<AuditEntry, "actor" | "detail" | "diff">): [string, string][] {
  const shown = new Set(["ip", "via", "apiToken", "apiTokenId", "bulk", ...Object.keys(e.diff ?? {})]);
  if (e.detail.via === "mcp") shown.add("tool");
  if (!e.actor && (e.detail.source === "webhook" || e.detail.source === "schedule")) shown.add("source");
  return detailPairs(e.detail).filter(([k]) => !shown.has(k));
}

/** dayOf is the local day of an instant, as YYYY-MM-DD. */
export function dayOf(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** A row of the page: an entry, or several equal ones in a row, newest first. */
export type AuditRun = { entries: AuditEntry[] };
export type AuditDay = { day: string; runs: AuditRun[] };

// same tells whether two entries differ only in time and number: the
// same account did the same thing to the same target from the same
// address, with the same details and no changes.
const same = (a: AuditEntry, b: AuditEntry) =>
  a.action === b.action &&
  a.actor === b.actor &&
  a.userId === b.userId &&
  a.target === b.target &&
  a.ip === b.ip &&
  Object.keys(a.diff ?? {}).length === 0 &&
  Object.keys(b.diff ?? {}).length === 0 &&
  JSON.stringify(detailPairs(a.detail)) === JSON.stringify(detailPairs(b.detail));

/**
 * auditDays groups the entries by local day and folds equal entries that
 * follow each other into one run, such as twelve downloads of one file.
 * The order stays: newest first.
 */
export function auditDays(entries: readonly AuditEntry[]): AuditDay[] {
  const days: AuditDay[] = [];
  for (const e of entries) {
    const day = dayOf(e.at);
    let d = days.at(-1);
    if (!d || d.day !== day) {
      d = { day, runs: [] };
      days.push(d);
    }
    const run = d.runs.at(-1);
    const last = run?.entries.at(-1);
    if (run && last && same(last, e)) run.entries.push(e);
    else d.runs.push({ entries: [e] });
  }
  return days;
}
