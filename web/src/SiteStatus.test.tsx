// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { groupsForSite } from "./SiteNav";
import { QuickActions, SiteActions, StatusTiles } from "./SiteStatus";
import type { Site } from "./sites";
import { mockFetch } from "./test-utils";

const blog: Site = {
  name: "blog",
  pool: "default",
  state: "active",
  php: "8.4",
  phpPrograms: false,
  phpMode: "",
  disabled: false,
  disabledPage: "builtin-maintenance",
  maintenance: { enabled: false, page: "builtin-maintenance", allowIps: [] },
  domains: ["blog.example.com"],
  tls: { enabled: true, active: true, hsts: true, domains: ["blog.example.com"], notAfter: "2027-02-14T00:00:00Z" },
  createdAt: "2026-11-19T08:00:00Z",
  updatedAt: "2026-11-19T08:00:00Z",
};
const GiB = 1024 ** 3;
const base = "/api/v1/sites/blog";
const limits = { set: true, preset: "", limits: { diskBytes: 10 * GiB }, appliedAt: 1, applyError: "", updatedAt: 1, usage: { enforced: true, bytes: 2 * GiB, inodes: 12000, bytesPercent: 20, inodesPercent: 2, level: "ok" } };
const job = { schedule: "@daily", timeoutSec: 0, nice: null, createdAt: 1, updatedAt: 1 };

function routes(extra: Record<string, { status?: number; body?: unknown }> = {}) {
  return mockFetch({
    ["GET " + base + "/limits"]: { body: limits },
    ["GET " + base + "/malware-scan"]: {
      body: { engine: "on", schedule: "weekly", nextScheduled: "", runs: [], findings: [{ id: 1, path: "htdocs/x.php", signature: "S", sha256: "", size: 1, state: "open", firstSeen: "", lastSeen: "", decidedAt: "" }] },
    },
    ["GET " + base + "/cron"]: {
      body: { statusKnown: true, jobs: [{ ...job, id: 1, command: "./backup.sh", paused: false, status: { running: false, result: "exit-code", exitStatus: 3, lastStart: 1795600000 } }] },
    },
    ["GET " + base + "/git"]: { body: { configured: false } },
    ["GET " + base + "/databases"]: { body: { databases: [] } },
    ...extra,
  });
}

describe("StatusTiles", () => {
  it("shows each part of the site and marks what needs a look", async () => {
    routes();
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin={false} />);
    const tiles = within(screen.getByRole("list", { name: "Status of blog" }));

    const https = tiles.getByRole("link", { name: /HTTPS/ });
    expect(https).toHaveTextContent("Valid until 14 Feb 2027");
    expect(https).toHaveAttribute("href", "#/sites/blog/https");
    expect(https).not.toHaveAttribute("data-tone");

    expect(await tiles.findByRole("link", { name: /Disk/ })).toHaveTextContent("2 GiB of 10 GiB");
    const virus = await tiles.findByRole("link", { name: /Virus scan/ });
    expect(virus).toHaveTextContent("1 file flagged");
    expect(virus).toHaveAttribute("data-tone", "err");
    const cron = await tiles.findByRole("link", { name: /Cron/ });
    expect(cron).toHaveTextContent("1 job failed");
    expect(cron).toHaveTextContent("./backup.sh");
    expect(cron).toHaveAttribute("data-tone", "warn");
    // No Git tile without a repository, no backup tile for non-admins.
    expect(tiles.queryByRole("link", { name: /Git deploy/ })).toBeNull();
    expect(tiles.queryByRole("link", { name: /Backup/ })).toBeNull();
  });

  it("lists the databases of the site with their size", async () => {
    const db = (name: string, sizeBytes?: number) => ({ name, site: "blog", server: "localhost", users: [name], createdAt: "2026-11-19T08:00:00Z", ...(sizeBytes === undefined ? {} : { sizeBytes }) });
    routes({
      ["GET " + base + "/limits"]: {
        body: { ...limits, limits: { diskBytes: 10 * GiB, databaseBytes: 2 * GiB }, databaseUsage: { bytes: 1.7 * GiB, databases: 4, percent: 85, level: "warning", measuredAt: 1 } },
      },
      ["GET " + base + "/databases"]: { body: { databases: [db("blog_wp", GiB), db("blog_shop", 0.5 * GiB), db("blog_log", 0.2 * GiB), db("blog_ext")] } },
    });
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin={false} />);
    const tile = await within(screen.getByRole("list", { name: "Status of blog" })).findByRole("link", { name: /Databases/ });
    expect(tile).toHaveTextContent("4 databases");
    expect(tile).toHaveTextContent("1.7 GiB of 2 GiB · blog_wp, blog_shop, blog_log and 1 more");
    expect(tile).toHaveAttribute("href", "#/databases?site=blog");
    expect(tile).toHaveAttribute("data-tone", "warn");
  });

  it("offers to create the first database", async () => {
    routes();
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin={false} />);
    const tile = await within(screen.getByRole("list", { name: "Status of blog" })).findByRole("link", { name: /Databases/ });
    expect(tile).toHaveTextContent("No databases");
    expect(tile).toHaveTextContent("Create a database");
    expect(tile).toHaveAttribute("href", "#/databases?new=1&site=blog");
    expect(tile).not.toHaveAttribute("data-tone");
  });

  it("leaves the tile out for a static site without a database", async () => {
    routes();
    const docs: Site = { ...blog, type: "static", php: "" };
    render(<StatusTiles site={docs} groups={groupsForSite(docs)} admin={false} />);
    const tiles = within(screen.getByRole("list", { name: "Status of blog" }));
    expect(await tiles.findByRole("link", { name: /Cron/ })).toBeInTheDocument();
    expect(tiles.queryByRole("link", { name: /Databases/ })).toBeNull();
  });

  it("shows the databases a static site has", async () => {
    routes({ ["GET " + base + "/databases"]: { body: { databases: [{ name: "notes", site: "blog", server: "localhost", users: [], createdAt: "2026-11-19T08:00:00Z", sizeBytes: 1024 }] } } });
    const docs: Site = { ...blog, type: "static", php: "" };
    render(<StatusTiles site={docs} groups={groupsForSite(docs)} admin={false} />);
    expect(await within(screen.getByRole("list", { name: "Status of blog" })).findByRole("link", { name: /Databases/ })).toHaveTextContent("1 database");
  });

  it("names external databases without a size", async () => {
    routes({ ["GET " + base + "/databases"]: { body: { databases: [{ name: "crm", site: "blog", server: "db1", users: [], createdAt: "2026-11-19T08:00:00Z" }] } } });
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin={false} />);
    const tile = await within(screen.getByRole("list", { name: "Status of blog" })).findByRole("link", { name: /Databases/ });
    expect(tile).toHaveTextContent("1 database");
    expect(tile.querySelector(".ui-tile-sub")).toHaveTextContent(/^crm$/);
  });

  it("shows the backup and the last deploy to an administrator", async () => {
    routes({
      "GET /api/v1/backups": { body: { ready: true, overdue: false, status: { running: false, ok: true, finished: new Date(Date.now() - 3 * 3600e3).toISOString(), items: [{ kind: "files", site: "blog" }], maintenanceOk: true } } },
      ["GET " + base + "/git"]: { body: { configured: true, branch: "main" } },
      ["GET " + base + "/deploys"]: { body: [{ id: 2, commit: "3f2a1c9e00", state: "succeeded", createdAt: "2026-11-24T10:00:00Z", finishedAt: "2026-11-24T10:01:00Z" }] },
    });
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin />);
    const tiles = within(screen.getByRole("list", { name: "Status of blog" }));
    const backup = await tiles.findByRole("link", { name: /Backup/ });
    expect(backup).toHaveTextContent("3 hours ago");
    expect(backup).toHaveAttribute("href", "#/backups?site=blog");
    expect(await tiles.findByRole("link", { name: /Git deploy/ })).toHaveTextContent("main @ 3f2a1c9");
  });

  it("says a site the last run left out has no backup yet", async () => {
    const finished = new Date(Date.now() - 6 * 3600e3).toISOString();
    routes({
      "GET /api/v1/backups": { body: { ready: true, overdue: false, settings: { intervalHours: 6 }, status: { running: false, ok: true, finished, items: [{ kind: "files", site: "shop" }], maintenanceOk: true } } },
      ["GET " + base + "/backups"]: { body: { snapshots: [] } },
    });
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin />);
    const tiles = within(screen.getByRole("list", { name: "Status of blog" }));
    const backup = await tiles.findByRole("link", { name: /Backup/ });
    expect(backup).toHaveTextContent("No backup yet");
    expect(backup).toHaveTextContent("It is backed up in the next run, every 6 hours");
    expect(backup).not.toHaveTextContent("6 hours ago");
  });

  it("dates a site the last run left out by its newest snapshot", async () => {
    routes({
      "GET /api/v1/backups": { body: { ready: true, overdue: false, settings: { intervalHours: 24 }, status: { running: false, ok: true, finished: new Date().toISOString(), items: [], maintenanceOk: true } } },
      ["GET " + base + "/backups"]: {
        body: {
          snapshots: [
            { id: "b", time: new Date(Date.now() - 2 * 86400e3).toISOString(), kind: "files" },
            { id: "a", time: new Date(Date.now() - 3 * 86400e3).toISOString(), kind: "files" },
            { id: "c", time: new Date(Date.now() - 3600e3).toISOString(), kind: "database", database: "blog" },
          ],
        },
      },
    });
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin />);
    const tiles = within(screen.getByRole("list", { name: "Status of blog" }));
    const backup = await tiles.findByRole("link", { name: /Backup/ });
    expect(backup).toHaveTextContent("2 days ago");
    expect(backup).toHaveTextContent("Not in the last run");
  });

  it("shows a site excluded from backups without a warning", async () => {
    routes({
      "GET /api/v1/backups": {
        body: { ready: true, overdue: true, excluded: [{ site: "blog", since: "2026-12-01T10:00:00Z" }], status: { running: false, ok: false, finished: "2026-11-01T01:00:00Z", items: [], maintenanceOk: true } },
      },
    });
    render(<StatusTiles site={blog} groups={groupsForSite(blog)} admin />);
    const backup = await within(screen.getByRole("list", { name: "Status of blog" })).findByRole("link", { name: /Backup/ });
    expect(backup).toHaveTextContent("Disabled");
    expect(backup).toHaveTextContent("Backups turned off for this site");
    expect(backup).not.toHaveAttribute("data-tone");
    expect(backup).toHaveAttribute("href", "#/backups?site=blog");
  });

  it("marks a certificate that failed", () => {
    routes();
    render(<StatusTiles site={{ ...blog, tls: { ...blog.tls, active: false, error: "acme: resolver: one or more domains had a problem: [blog.example: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for blog.example - check that a DNS record exists for this domain]" } }} groups={groupsForSite(blog)} admin={false} />);
    const https = screen.getByRole("link", { name: /HTTPS/ });
    expect(https).toHaveTextContent("Certificate failed");
    expect(https).toHaveTextContent("No DNS record");
    expect(https).toHaveAttribute("data-tone", "err");
  });
});

describe("QuickActions", () => {
  it("opens the site and its most used tabs", () => {
    render(<QuickActions site={blog} groups={groupsForSite(blog)} />);
    expect(screen.getByRole("link", { name: "Open site" })).toHaveAttribute("href", "https://blog.example.com");
    expect(screen.getByRole("link", { name: "File manager" })).toHaveAttribute("href", "#/sites/blog/files");
    expect(screen.getByRole("link", { name: "SSH & SFTP" })).toHaveAttribute("href", "#/sites/blog/ssh");
    expect(screen.getByRole("link", { name: "Databases" })).toHaveAttribute("href", "#/databases?site=blog");
  });
});

describe("SiteActions", () => {
  it("opens with the keyboard and goes to a tab", async () => {
    const user = userEvent.setup();
    const onTab = vi.fn();
    const onCard = vi.fn();
    render(<SiteActions site={blog} groups={groupsForSite(blog, false, true)} staff admin onTab={onTab} onCard={onCard} />);
    const button = screen.getByRole("button", { name: "Actions" });
    expect(button).toHaveAttribute("aria-expanded", "false");
    button.focus();
    await user.keyboard("{ArrowDown}");
    const menu = screen.getByRole("menu", { name: "Actions for blog" });
    expect(within(menu).getAllByRole("menuitem").map((i) => i.textContent)).toEqual(["Rename…", "Copy site…", "Move to another pool…", "Change domains…", "Databases…", "Restart PHP…", "Reset file permissions…"]);
    expect(within(menu).getByRole("menuitem", { name: "Rename…" })).toHaveFocus();
    await user.keyboard("{ArrowDown}{ArrowDown}{ArrowDown}{Enter}");
    expect(onTab).toHaveBeenCalledWith("domains");
    expect(screen.queryByRole("menu")).toBeNull();
    // Rename opens its card on the overview.
    await user.click(screen.getByRole("button", { name: "Actions" }));
    await user.click(screen.getByRole("menuitem", { name: "Rename…" }));
    expect(onCard).toHaveBeenCalledWith("rename");
    expect(onTab).toHaveBeenLastCalledWith("overview");
    // The site's services have their own tab.
    await user.click(screen.getByRole("button", { name: "Actions" }));
    await user.click(screen.getByRole("menuitem", { name: "Restart PHP…" }));
    expect(onTab).toHaveBeenLastCalledWith("services");
  });

  it("gives the services tab to administrators of sites with an account", () => {
    const tabs = (s: typeof blog, admin: boolean) => groupsForSite(s, false, admin).flatMap((g) => g.tabs.map((t) => t.id));
    expect(tabs(blog, true)).toContain("services");
    expect(groupsForSite(blog, false, true).find((g) => g.tabs.some((t) => t.id === "services"))?.id).toBe("ops");
    expect(tabs(blog, false)).not.toContain("services");
    expect(tabs({ ...blog, type: "proxy", account: false, php: "" }, true)).not.toContain("services");
  });

  it("closes with Escape and leaves out copying for users", async () => {
    const user = userEvent.setup();
    render(<SiteActions site={blog} groups={groupsForSite(blog)} staff={false} admin={false} onTab={() => undefined} onCard={() => undefined} />);
    await user.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.queryByRole("menuitem", { name: "Copy site…" })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: "Move to another pool…" })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: "Restart PHP…" })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: "Change domains…" })).toBeNull();
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("menu")).toBeNull();
    expect(screen.getByRole("button", { name: "Actions" })).toHaveFocus();
  });
});
