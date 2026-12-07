// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { BackupInfo } from "./backups";
import type { DoctorReport } from "./doctor";
import { setLanguage } from "./i18n";
import { attention, Overview } from "./Overview";
import type { Site } from "./sites";
import { mockFetch } from "./test-utils";

const site = (name: string, extra: Partial<Site> = {}): Site => ({
  name,
  pool: "default",
  state: "active",
  php: "8.4",
  phpPrograms: false,
  phpMode: "",
  disabled: false,
  disabledPage: "builtin-maintenance",
  maintenance: { enabled: false, page: "builtin-maintenance", allowIps: [] },
  domains: [name + ".example"],
  tls: { enabled: true, active: true, hsts: false, domains: [], notAfter: null },
  createdAt: "2026-11-19T08:00:00Z",
  updatedAt: "2026-11-19T08:00:00Z",
  ...extra,
});
const broken = site("wiki", { tls: { enabled: true, active: false, hsts: false, domains: [], notAfter: null, error: "acme: resolver: one or more domains had a problem: [wiki.example: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for wiki.example - check that a DNS record exists for this domain]" } });
const doctor: DoctorReport = {
  status: "fail",
  checkedAt: "2026-11-20T09:30:00Z",
  counts: { ok: 1, warn: 1, fail: 1 },
  checks: [
    { id: "system.os", status: "ok", summary: "supported" },
    { id: "system.quota", status: "warn", summary: "no project quota", hint: "Run the installer again." },
    { id: "site.tls", site: "wiki", status: "fail", summary: "certificate expired" },
  ],
};
const backups = (ok: boolean): BackupInfo =>
  ({
    ready: true,
    settings: { target: { user: "u1", host: "backup.example.net", port: 23, path: "hostashi" }, intervalHours: 24 },
    status: {
      running: false,
      started: "2026-11-20T02:00:00Z",
      finished: "2026-11-20T02:10:00Z",
      ok,
      error: ok ? "" : "repository locked",
      items: [
        { kind: "files", site: "shop", bytes: 3 * 2 ** 30, dataAdded: 2 * 2 ** 20 },
        { kind: "panel", bytes: 2 ** 30, dataAdded: 2 ** 20 },
      ],
      maintenanceOk: true,
      repoSize: 12 * 2 ** 30,
    },
  }) as unknown as BackupInfo;

describe("attention", () => {
  it("warns when no backup finished within the interval", () => {
    const late = { ...backups(true), overdue: true, settings: { intervalHours: 1 } } as unknown as BackupInfo;
    const items = attention({ backups: late });
    expect(items.map((i) => [i.key, i.tone])).toEqual([["backups-overdue", "warn"]]);
    expect(items[0]!.detail).toBe("No backup has finished in the last 3 hours.");
    expect(attention({ backups: backups(true) })).toEqual([]);
  });

  it("takes the doctor's problems, failures first, and a failed backup", () => {
    const items = attention({ sites: [broken], doctor, backups: backups(false) });
    expect(items.map((i) => i.word)).toEqual(["Failed", "Failed", "Warning"]);
    expect(items[0]!.title).toBe("The last backup failed");
    expect(items[1]!.title).toContain("site wiki: certificate expired");
    expect(items.some((i) => i.key === "tls-wiki")).toBe(false);
  });

  it("falls back to failed site certificates without health", () => {
    const items = attention({ sites: [site("shop"), broken] });
    expect(items).toHaveLength(1);
    expect(items[0]!.href).toBe("#/sites/wiki/domains");
    expect(items[0]!.detail).toBe("No DNS record");
  });
});

describe("attention for own certificates", () => {
  const inDays = (n: number) => new Date(Date.now() + n * 86_400_000 + 3_600_000).toISOString();
  const own = (name: string, days: number) =>
    site(name, { tls: { enabled: true, active: true, hsts: false, domains: [], notAfter: inDays(days), source: "custom", certSource: "custom" } });

  it("warns 30 days before and fails 7 days before, instead of the doctor", () => {
    const report: DoctorReport = { ...doctor, checks: [{ id: "site.tls", site: "shop", status: "warn", summary: "valid until soon" }] };
    const items = attention({ sites: [own("shop", 20), own("blog", 3), own("calm", 60), site("le")], doctor: report });
    expect(items.map((i) => [i.key, i.tone])).toEqual([
      ["owncert-blog", "err"],
      ["owncert-shop", "warn"],
    ]);
    expect(items[1]?.title).toContain("expires in 20 days");
  });

  it("covers parked domains too", () => {
    const parked = { domain: "soon.example", page: "builtin-parking", createdAt: "", updatedAt: "",
      tls: { enabled: true, active: true, notAfter: inDays(5), source: "custom" as const, certSource: "custom" as const } };
    expect(attention({ parked: [parked] }).map((i) => [i.key, i.tone])).toEqual([["owncert-park-soon.example", "err"]]);
  });

  it("says when it has expired", () => {
    expect(attention({ sites: [own("shop", -2)] })[0]?.title).toContain("has expired");
  });
});

describe("Overview", () => {
  it("shows what needs attention and the state at a glance", async () => {
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [site("shop"), broken, site("old", { disabled: true, type: "static" })] } },
      "GET /api/v1/doctor?lang=en": { body: doctor },
      "GET /api/v1/backups": { body: backups(true) },
      "GET /api/v1/parked-domains": { body: { parkedDomains: [] } },
      "GET /api/v1/pools": {
        body: {
          pools: [
            { name: "default", path: "/home", sites: 2, available: true, quota: "enforced", freeBytes: 10 * 2 ** 30, totalBytes: 40 * 2 ** 30, default: true },
            { name: "vol1", path: "/srv/vol1", sites: 1, available: false, default: false },
          ],
        },
      },
    });
    render(<Overview user={{ username: "kim", role: "admin", secondFactor: true } as never} />);
    const list = within(await screen.findByRole("region", { name: "Needs attention" }));
    expect(list.getAllByRole("listitem")).toHaveLength(2);
    expect(list.getByRole("link", { name: "Open wiki" })).toHaveAttribute("href", "#/sites/wiki");
    const sites = within(screen.getByRole("region", { name: "Sites" }));
    expect(sites.getByText("3")).toBeInTheDocument();
    expect(sites.getByText("1 disabled")).toBeInTheDocument();
    expect(sites.getByRole("link", { name: "All sites" })).toHaveAttribute("href", "#/sites");
    // Sites by type beside the count: two PHP sites and one static.
    expect(sites.getByText("PHP").nextElementSibling).toHaveTextContent("2");
    expect(sites.getByText("Static").nextElementSibling).toHaveTextContent("1");
    const backupCard = within(screen.getByRole("region", { name: "Backups" }));
    expect(backupCard.getByText("OK")).toBeInTheDocument();
    expect(backupCard.getByText("Target").nextElementSibling).toHaveTextContent("SFTP");
    expect(backupCard.getByText("Schedule").nextElementSibling).toHaveTextContent("once a day");
    // The last run's content and what all backups take in the target.
    const last = backupCard.getByText("Last backup size").nextElementSibling?.firstElementChild;
    expect(last).toHaveTextContent("4.0 GiB");
    expect(last).toHaveAttribute("data-tip", "Size of all content in the last run; 3.0 MiB of it was new");
    expect(backupCard.getByText("All backups").nextElementSibling).toHaveTextContent("12 GiB");
    const pools = within(screen.getByRole("region", { name: "Storage pools" }));
    expect(pools.getByRole("meter", { name: "default (default)" })).toHaveAttribute("aria-valuenow", "75");
    // The default pool carries a badge, not "(default)" in its name.
    expect(pools.getByText("Default")).toHaveClass("ui-badge");
    expect(pools.queryByText("default (default)")).not.toBeInTheDocument();
    expect(pools.getByText("Not available")).toBeInTheDocument();
    expect(pools.getByRole("link", { name: "Open storage pools" })).toHaveAttribute("href", "#/pools");
  });

  it("speaks German, with German numbers", async () => {
    setLanguage("de");
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [site("shop"), broken, site("old", { disabled: true })] } },
      "GET /api/v1/doctor?lang=de": { body: doctor },
      "GET /api/v1/backups": { body: backups(false) },
      "GET /api/v1/parked-domains": { body: { parkedDomains: [] } },
      "GET /api/v1/pools": {
        body: { pools: [{ name: "default", path: "/home", sites: 1, available: true, quota: "enforced", freeBytes: 2.5 * 2 ** 30, totalBytes: 10 * 2 ** 30, default: true }] },
      },
    });
    render(<Overview user={{ username: "kim", role: "admin", secondFactor: true } as never} />);
    const list = within(await screen.findByRole("region", { name: "Braucht Aufmerksamkeit" }));
    expect(list.getByText("Das letzte Backup ist fehlgeschlagen")).toBeInTheDocument();
    expect(list.getByRole("link", { name: "wiki öffnen" })).toHaveAttribute("href", "#/sites/wiki");
    expect(screen.getByRole("heading", { name: "Übersicht" })).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Sites" })).getByText("1 deaktiviert")).toBeInTheDocument();
    const pools = within(screen.getByRole("region", { name: "Storage-Pools" }));
    expect(pools.getByRole("meter", { name: "default (Standard)" })).toHaveAttribute("aria-valuetext", "7,5 GiB von 10 GiB belegt, 2,5 GiB frei · 1 Site");
    const backupCard = within(screen.getByRole("region", { name: "Backups" }));
    expect(backupCard.getByText("Größe letztes Backup").nextElementSibling).toHaveTextContent("4,0 GiB");
    expect(backupCard.getByText("Alle Backups").nextElementSibling).toHaveTextContent("12 GiB");
  });

  it("keeps the total size in place while it is unknown", async () => {
    const info = backups(true);
    delete info.status.repoSize;
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/doctor?lang=en": { body: doctor },
      "GET /api/v1/backups": { body: info },
      "GET /api/v1/parked-domains": { body: { parkedDomains: [] } },
      "GET /api/v1/pools": { body: { pools: [] } },
    });
    render(<Overview user={{ username: "kim", role: "admin", secondFactor: true } as never} />);
    const backupCard = within(await screen.findByRole("region", { name: "Backups" }));
    const total = backupCard.getByText("All backups").nextElementSibling?.firstElementChild;
    expect(total).toHaveTextContent("—");
    expect(total).toHaveAttribute("data-tip", "Measured by the next backup run");
  });

  it("asks only for what a user may see", async () => {
    const calls = mockFetch({
      "GET /api/v1/sites": { body: { sites: [site("shop")] } },
      "GET /api/v1/overview/sites": { body: { sites: [] } },
      "GET /api/v1/sites/shop/cron": { body: { statusKnown: true, jobs: [] } },
    });
    render(<Overview user={{ username: "uma", role: "user", secondFactor: true } as never} />);
    expect(await screen.findByText("Nothing needs attention.")).toBeInTheDocument();
    expect(calls.map((c) => c.path)).toEqual(["/api/v1/sites", "/api/v1/overview/sites", "/api/v1/sites/shop/cron"]);
    expect(screen.queryByRole("region", { name: "Health" })).not.toBeInTheDocument();
  });

  it("shows a user the virus finds and failing cron jobs of their sites", async () => {
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [site("shop")], marks: { shop: { openFindings: 2, cloneOf: "", staging: false } } } },
      "GET /api/v1/overview/sites": { body: { sites: [] } },
      "GET /api/v1/sites/shop/cron": {
        body: { statusKnown: true, jobs: [{ id: 1, schedule: "@daily", command: "./x.sh", timeoutSec: 0, nice: null, paused: false, createdAt: 1, updatedAt: 1, status: { running: false, result: "exit-code", exitStatus: 1, lastStart: 1795600000 } }] },
      },
    });
    render(<Overview user={{ username: "uma", role: "user", secondFactor: true } as never} />);
    expect(await screen.findByText("2 files flagged by the virus scan on site shop")).toBeInTheDocument();
    expect(screen.getByText("1 cron job of site shop fails")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open cron jobs" })).toHaveAttribute("href", "#/sites/shop/cron");
  });

  it("shows an agency its own sites, backups and traffic", async () => {
    const GiB = 2 ** 30;
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [site("shop"), site("blog"), site("docs"), site("gone", { state: "deleting" })] } },
      "GET /api/v1/parked-domains": { body: { parkedDomains: [] } },
      "GET /api/v1/overview/sites": {
        body: {
          sites: [
            { site: "shop", diskUsedBytes: 1 * GiB, diskLimitBytes: 5 * GiB, requests: 1000, outBytes: GiB, backup: { at: "2026-11-20T03:00:00Z", ok: true }, backupExcluded: false, deploy: { number: 3, state: "succeeded", at: "2026-11-20T08:00:00Z" } },
            { site: "blog", diskUsedBytes: 9.5 * GiB, diskLimitBytes: 10 * GiB, requests: 50, outBytes: 0, backup: { at: "2026-11-20T03:00:00Z", ok: false }, backupExcluded: false },
            { site: "docs", diskLimitBytes: 0, requests: 5000, outBytes: 0, backupExcluded: true },
          ],
        },
      },
      "GET /api/v1/sites/shop/cron": { body: { statusKnown: true, jobs: [] } },
      "GET /api/v1/sites/blog/cron": { body: { statusKnown: true, jobs: [] } },
      "GET /api/v1/sites/docs/cron": { body: { statusKnown: true, jobs: [] } },
    });
    render(<Overview user={{ username: "studio", role: "agency", secondFactor: true, siteQuota: { held: 4, max: 6 } } as never} />);
    const list = within(await screen.findByRole("region", { name: "Needs attention" }));
    expect(list.getByText("The last backup of site blog failed")).toBeInTheDocument();
    expect(list.getByText("Site blog uses 95 % of its disk limit")).toBeInTheDocument();
    expect(list.getByRole("link", { name: "Open limits" })).toHaveAttribute("href", "#/sites/blog/limits");
    expect(within(screen.getByRole("region", { name: "Sites" })).getByText("4 of at most 6 sites")).toBeInTheDocument();
    const backupCard = within(screen.getByRole("region", { name: "Backups" }));
    expect(backupCard.getByText("Failed", { selector: ".ui-badge" })).toBeInTheDocument();
    expect(backupCard.getByText("Excluded").nextElementSibling).toHaveTextContent("1");
    expect(within(screen.getByRole("region", { name: "Traffic" })).getByText("6,050")).toBeInTheDocument();
    // Problems first, then by traffic; a site being deleted is left out.
    const table = within(screen.getByRole("table", { name: "Your sites" }));
    const rows = table.getAllByRole("row").slice(1);
    expect(rows.map((r) => within(r).getAllByRole("link")[0]?.textContent)).toEqual(["blog", "docs", "shop"]);
    expect(table.getByText("#3 deployed")).toBeInTheDocument();
    expect(table.getByText("95 % full")).toBeInTheDocument();
    // Nothing of the server.
    expect(screen.queryByRole("region", { name: "Storage pools" })).not.toBeInTheDocument();
  });
});
