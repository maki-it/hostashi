// SPDX-License-Identifier: AGPL-3.0-or-later

// Screenshots for the wiki (ADR-0043). Starts the panel's frontend with
// Vite, answers every API call with the sample data in wiki-fixtures.mjs,
// and writes one PNG per entry of `shots` to website/docs/docs/images/.
//
//   cd web && node e2e/wiki-shots.mjs [name ...]
//
// No server, agent or root is needed, and no real data ends up in a
// picture. CHROMIUM_PATH selects a browser binary. An API call without
// sample data fails the run, so a page that changed its calls is noticed.

import { mkdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { chromium } from "playwright";
import { createServer } from "vite";
import { answer, runningMove, sampleBrand, sampleLogo, sites as allSites, typo3Status, updatedOverview, uploadsPath } from "./wiki-fixtures.mjs";

const root = resolve(import.meta.dirname, "..");
// SHOTS_OUT, SHOTS_SCHEME (light, dark), SHOTS_WIDTH and SHOTS_LOCALE
// (a browser locale such as de-DE) take previews of the same pages
// elsewhere, for example dark, at phone width or in German.
const out = process.env.SHOTS_OUT ? resolve(process.env.SHOTS_OUT) : resolve(root, "../website/docs/docs/images");
const scheme = process.env.SHOTS_SCHEME === "dark" ? "dark" : "light";
const width = Number(process.env.SHOTS_WIDTH) || 1280;
const locale = process.env.SHOTS_LOCALE || "en-GB";

// Each shot opens a hash route, optionally does something, and takes the
// page (or one element) as it is then; full takes the whole page, height
// a taller window for one shot.
// siteAction opens an entry of a site's Actions menu.
const siteAction = async (page, item) => {
  await page.getByRole("button", { name: /^Actions/ }).click();
  await page.getByRole("menuitem", { name: item }).click();
};

// pickSites selects four sites of the list for the bulk action shots.
const pickSites = async (page) => {
  await page.getByRole("button", { name: /^(Select|Auswählen)$/ }).click();
  for (const n of ["blog", "Müller Online-Shop", "docs", "news"]) {
    console.log("pick", n);
    await page.getByRole("checkbox", { name: new RegExp(`^(Select ${n}|${n} auswählen)$`) }).check({ timeout: 5000 });
  }
};

// branded opens the page with an own brand, as the server writes it into
// index.html (internal/ui/brand.go).
const branded = async (page) => {
  const { name, logo, supportUrl, imprintUrl, privacyUrl } = sampleBrand;
  const colors = (accent, on) => `--accent:${accent};--focus:${accent};--primary:${accent};--on-primary:${on};--active-bar:${accent};--brand:#7a3cc8;--on-brand:#ffffff`;
  await page.route("**/api/branding/logo*", (route) => route.fulfill({ contentType: "image/svg+xml", body: sampleLogo }));
  await page.route("**/api/branding/theme.css*", (route) =>
    route.fulfill({ contentType: "text/css", body: `:root:root[data-theme="default"]{${colors("#7a3cc8", "#ffffff")}}:root:root[data-theme="default"][data-scheme="dark"]{${colors("#a77edb", "#0d1f1a")}}@media (prefers-color-scheme:dark){:root:root[data-theme="default"]:not([data-scheme="light"]){${colors("#a77edb", "#0d1f1a")}}}` }),
  );
  await page.route(/:5179\/$/, async (route) => {
    const meta = JSON.stringify({ name, logo, supportUrl, imprintUrl, privacyUrl }).replaceAll('"', "&quot;");
    const head = `<meta name="hostashi-brand" content="${meta}" /><link rel="stylesheet" id="hostashi-theme" href="/api/branding/theme.css" />`;
    const html = await server.transformIndexHtml("/", readFileSync(resolve(root, "index.html"), "utf8"));
    return route.fulfill({ contentType: "text/html", body: html.replace("</head>", head + "</head>") });
  });
};

// selectAll turns on the select mode of a list and selects the rows shown.
const selectAll = async (page, name) => {
  await page.getByRole("button", { name: /^(Select|Auswählen)$/ }).first().click();
  await page.getByRole("checkbox", { name }).check({ timeout: 5000 });
};

// An agency with its own parked domains (ADR-0088 addendum 1).
const agencyMe = { username: "studio", role: "agency", secondFactor: true, secondFactorRequired: true, clientIp: "203.0.113.24", siteQuota: { held: 2, max: 5 } };
const agencyParked = [
  { domain: "old-shop.example.com", page: "builtin-parking", mine: true, tls: { enabled: true, active: true, notAfter: "2027-02-14T08:00:00Z", source: "letsencrypt", certSource: "letsencrypt", trusted: true, renewPending: false }, createdAt: "2026-11-20T09:12:00Z", updatedAt: "2026-11-20T09:12:00Z" },
  { domain: "summer-sale.example.com", page: "builtin-parking", mine: true, tls: { enabled: true, active: false, notAfter: null, source: "letsencrypt", certSource: "", trusted: true, renewPending: false }, createdAt: "2026-11-22T17:40:00Z", updatedAt: "2026-11-22T17:40:00Z" },
];
const parkingPages = [{ id: "builtin-parking", name: "Parking", kind: "parking", builtin: true, default: true, sha256: "", files: [], sites: [], parked: agencyParked.map((p) => p.domain), createdAt: null, updatedAt: null }];
// It holds two sites, the number in its siteQuota.
const agencyAnswers = {
  "**/api/v1/auth/me": agencyMe,
  "**/api/v1/parked-domains": { parkedDomains: agencyParked },
  "**/api/v1/status-pages": { pages: parkingPages },
  "**/api/v1/sites": { sites: allSites.slice(0, 2) },
};

// The admin's view: who owns which parked domain (ADR-0088 addendum 1).
const adminParked = [
  { ...agencyParked[0], mine: false, owner: "pixelwerk" },
  { domain: "coming-soon.example.org", page: "builtin-parking", mine: false, tls: { enabled: true, active: true, notAfter: "2027-01-30T08:00:00Z", source: "letsencrypt", certSource: "letsencrypt", trusted: true, renewPending: false }, createdAt: "2026-10-02T11:00:00Z", updatedAt: "2026-10-02T11:00:00Z" },
  { ...agencyParked[1], mine: false, owner: "pixelwerk" },
];
const adminAnswers = {
  "**/api/v1/parked-domains": { parkedDomains: adminParked },
  "**/api/v1/status-pages": { pages: parkingPages },
  "**/api/v1/parked-domains/coming-soon.example.org/tls/certificate": { certificate: null },
};

// Handing parked domains to an agency on the users page: free ones, those of
// pixelwerk and one of another agency, which is not offered.
const usersAnswers = {
  "**/api/v1/parked-domains": {
    parkedDomains: [
      ...adminParked,
      { ...adminParked[1], domain: "new-brand.example.net" },
      { ...adminParked[1], domain: "launch.example.de", owner: "studio" },
    ],
  },
};

// The overview of an agency: a summary of its own sites only.
const GiB = 1024 ** 3;
const agencySites = ["api", "app", "blog", "docs", "news"];
const agencySummary = {
  sites: [
    { site: "blog", diskUsedBytes: 9.3 * GiB, diskLimitBytes: 10 * GiB, requests: 48210, outBytes: 3.1 * GiB, backup: { at: "2026-11-22T15:02:00Z", ok: true }, backupExcluded: false },
    { site: "app", diskUsedBytes: 1.2 * GiB, diskLimitBytes: 5 * GiB, requests: 12904, outBytes: 0.4 * GiB, backup: { at: "2026-11-22T15:02:00Z", ok: true }, backupExcluded: false, deploy: { number: 14, state: "succeeded", at: "2026-11-22T16:10:00Z" } },
    { site: "api", diskUsedBytes: 0.6 * GiB, diskLimitBytes: 5 * GiB, requests: 30877, outBytes: 0.2 * GiB, backup: { at: "2026-11-22T15:02:00Z", ok: true }, backupExcluded: false, deploy: { number: 6, state: "failed", at: "2026-11-22T17:20:00Z" } },
    { site: "docs", diskUsedBytes: 0.12 * GiB, diskLimitBytes: 0, requests: 2210, outBytes: 0.05 * GiB, backupExcluded: true },
    { site: "news", diskUsedBytes: 2.4 * GiB, diskLimitBytes: 10 * GiB, requests: 9120, outBytes: 0.9 * GiB, backup: { at: "2026-11-22T15:02:00Z", ok: false }, backupExcluded: false },
  ],
};
const agencyOverview = {
  "**/api/v1/auth/me": { ...agencyMe, siteQuota: { held: 5, max: 8 } },
  "**/api/v1/sites": { sites: allSites.filter((x) => agencySites.includes(x.name)), marks: {} },
  "**/api/v1/overview/sites": agencySummary,
  "**/api/v1/parked-domains": { parkedDomains: agencyParked },
};

// A user with two sites sees their backup state (ADR-0008 addendum 1).
const userSites = ["blog", "news"];
const userAnswers = {
  "**/api/v1/auth/me": { username: "gina", role: "user", secondFactor: true, secondFactorRequired: false, clientIp: "203.0.113.24" },
  "**/api/v1/sites": { sites: allSites.filter((x) => userSites.includes(x.name)), marks: {} },
  "**/api/v1/overview/sites": { sites: agencySummary.sites.filter((x) => userSites.includes(x.site)) },
};

// scrollToNotes brings the notes of a site to the top (ADR-0099).
const scrollToNotes = async (page) => {
  await page.getByRole("heading", { name: /^(Internal note|Interne Notiz|Agency note|Agentur-Notiz)$/ }).first().evaluate((h) => {
    h.style.scrollMarginTop = "96px";
    h.scrollIntoView({ block: "start" });
  });
};

const shots = [
  { name: "site-notes", hash: "#/sites/shop", ready: "text=/Last changed by|Zuletzt geändert von/", act: scrollToNotes },
  {
    name: "site-notes-edit",
    hash: "#/sites/shop",
    ready: "text=/Last changed by|Zuletzt geändert von/",
    act: async (page) => {
      await page.getByRole("button", { name: /^(Edit note|Notiz bearbeiten)$/ }).first().click();
      await scrollToNotes(page);
    },
  },
  {
    name: "site-notes-agency",
    hash: "#/sites/shop",
    ready: "text=/Last changed by|Zuletzt geändert von/",
    answers: { ...agencyAnswers, "**/api/v1/sites": { sites: allSites.slice(0, 2), marks: { shop: { openFindings: 0, cloneOf: "", staging: false, notes: { agency: "Child theme" } } } } },
    act: scrollToNotes,
  },
  { name: "sites-notes", hash: "#/sites", ready: "table" },
  { name: "sites-user", hash: "#/sites", ready: "text=/Last backup|Letztes Backup/", answers: userAnswers },
  { name: "site-backup-user", hash: "#/sites/blog", ready: "text=/Backup/", answers: userAnswers },
  {
    name: "backups-site-run-user",
    hash: "#/backups?site=blog",
    ready: "text=/Back up now|Jetzt sichern/",
    answers: {
      ...userAnswers,
      "**/api/v1/sites/blog/backups/run": { id: "0123456789abcdef", site: "blog", state: "queued", created: "2026-11-22T16:00:00Z", items: [] },
      "**/api/v1/backups/site-runs/0123456789abcdef": { id: "0123456789abcdef", site: "blog", state: "done", created: "2026-11-22T16:00:00Z", items: [] },
    },
    act: async (page) => {
      await page.getByRole("button", { name: /^(Back up now|Jetzt sichern)$/ }).click();
      await page.getByText(/is backed up|ist gesichert/).waitFor();
    },
  },
  {
    name: "site-backup-now",
    hash: "#/sites/blog",
    ready: "text=/Actions|Aktionen/",
    answers: {
      ...userAnswers,
      "**/api/v1/sites/blog/backups/run": { id: "0123456789abcdef", site: "blog", state: "queued", created: "2026-11-22T16:00:00Z", items: [] },
      "**/api/v1/backups/site-runs/0123456789abcdef": { id: "0123456789abcdef", site: "blog", state: "done", created: "2026-11-22T16:00:00Z", items: [] },
    },
    act: async (page) => {
      await page.getByRole("button", { name: /^(Actions|Aktionen)/ }).click();
      await page.getByRole("menuitem", { name: /^(Create backup|Backup erstellen)$/ }).click();
      await page.getByText(/is backed up|ist gesichert/).waitFor();
      await page.evaluate(() => window.scrollTo(0, 0));
    },
  },
  {
    name: "site-restore-menu",
    hash: "#/sites/blog",
    ready: "text=/Actions|Aktionen/",
    answers: userAnswers,
    act: async (page) => {
      await page.getByRole("button", { name: /^(Actions|Aktionen)/ }).click();
      await page.getByRole("menuitem", { name: /^(Restore backup…|Backup wiederherstellen…)$/ }).waitFor();
    },
  },
  {
    name: "backups-restore-steps-user",
    hash: "#/backups?site=blog",
    ready: "table",
    answers: {
      ...userAnswers,
      "**/api/v1/sites/blog/backups/snap1abcd/restore": { id: "0123456789abcdef", site: "blog", snapshot: "snap1abcd", kind: "files", dir: "restore-x", state: "queued", files: 0, bytes: 0, replace: true },
      // The safety backups are taken; the files are being swapped in.
      "**/api/v1/backups/restores/0123456789abcdef": {
        id: "0123456789abcdef",
        site: "blog",
        snapshot: "snap1abcd",
        kind: "files",
        dir: "restore-x",
        state: "running",
        files: 0,
        bytes: 0,
        replace: true,
        parts: [
          { snapshot: "snap1abcd", kind: "files", dir: "restore-x", files: 2397, bytes: 178600000, safetySnapshot: "5afe7e2c" + "0".repeat(56) },
          { snapshot: "dbsnap1abc", kind: "db", database: "blog_wp", dir: "restore-x-db", dumpFile: "blog_wp.sql", files: 1, bytes: 24500000, safetySnapshot: "5afedb00" + "0".repeat(56), restored: true },
        ],
      },
    },
    act: async (page) => {
      await page.getByRole("button", { name: /^(Restore the backup of|Backup vom)/ }).nth(1).click();
      await page.getByRole("radio", { name: /Replace the live site|Live-Site ersetzen/ }).check();
      await page.getByRole("textbox", { name: /to confirm|zur Bestätigung/i }).fill("blog");
      await page.getByRole("button", { name: /^(Replace now|Jetzt ersetzen)$/ }).click();
      await page.locator(".ui-step-running").waitFor();
      await page.evaluate(() => window.scrollTo(0, 0));
    },
  },
  {
    name: "backups-restore-in-place-user",
    hash: "#/backups?site=blog",
    ready: "table",
    height: 1100,
    answers: userAnswers,
    act: async (page) => {
      await page.getByRole("button", { name: /^(Restore the backup of|Backup vom)/ }).nth(1).click();
      await page.getByRole("radio", { name: /Replace the live site|Live-Site ersetzen/ }).check();
      await page.getByRole("textbox", { name: /to confirm|zur Bestätigung/i }).fill("blog");
      await page.getByRole("radio", { name: /Replace the live site|Live-Site ersetzen/ }).evaluate((h) => h.closest("form").scrollIntoView({ block: "center" }));
    },
  },
  {
    name: "backups-restore-in-place-done-user",
    hash: "#/backups?site=blog",
    ready: "table",
    height: 1100,
    answers: {
      ...userAnswers,
      "**/api/v1/sites/blog/backups": {
        snapshots: [
          { id: "5afedb00" + "0".repeat(56), time: "2026-11-22T15:59:00Z", kind: "db", database: "blog_wp", bytes: 24_700_000, files: 1, reason: "pre-restore", backup: "5afe7e2c" + "0".repeat(56) },
          { id: "5afe7e2c" + "0".repeat(56), time: "2026-11-22T15:58:00Z", kind: "files", bytes: 181_200_000, files: 2405, reason: "pre-restore", backup: "5afe7e2c" + "0".repeat(56) },
          { id: "dbsnap0abc", time: "2026-11-22T03:13:00Z", kind: "db", database: "blog_wp", bytes: 24_600_000, files: 1, backup: "snap0abcd" },
          { id: "snap0abcd", time: "2026-11-22T03:12:00Z", kind: "files", bytes: 180_000_000, files: 2400, backup: "snap0abcd" },
          { id: "dbsnap1abc", time: "2026-11-21T03:13:00Z", kind: "db", database: "blog_wp", bytes: 24_500_000, files: 1, backup: "snap1abcd" },
          { id: "snap1abcd", time: "2026-11-21T03:12:00Z", kind: "files", bytes: 178_600_000, files: 2397, backup: "snap1abcd" },
          { id: "dbsnap2abc", time: "2026-11-20T03:13:00Z", kind: "db", database: "blog_wp", bytes: 24_400_000, files: 1, backup: "snap2abcd" },
          { id: "snap2abcd", time: "2026-11-20T03:12:00Z", kind: "files", bytes: 177_200_000, files: 2394, backup: "snap2abcd" },
        ],
        state: { ready: true, running: false, overdue: false, intervalHours: 24, lastRun: { at: "2026-11-22T03:12:00Z", ok: true } },
      },
      "**/api/v1/sites/blog/backups/snap1abcd/restore": { id: "0123456789abcdef", site: "blog", snapshot: "snap1abcd", kind: "files", dir: "restore-x", state: "queued", files: 0, bytes: 0, replace: true },
      "**/api/v1/backups/restores/0123456789abcdef": {
        id: "0123456789abcdef",
        site: "blog",
        snapshot: "snap1abcd",
        kind: "files",
        dir: "restore-x",
        state: "done",
        files: 2398,
        bytes: 203100000,
        replace: true,
        safetySnapshot: "5afe7e2c" + "0".repeat(56),
        parts: [
          { snapshot: "snap1abcd", kind: "files", dir: "restore-x", files: 2397, bytes: 178600000, safetySnapshot: "5afe7e2c" + "0".repeat(56) },
          { snapshot: "dbsnap1abc", kind: "db", database: "blog_wp", dir: "restore-x-db", dumpFile: "blog_wp.sql", files: 1, bytes: 24500000, safetySnapshot: "5afedb00" + "0".repeat(56) },
        ],
      },
      "**/api/v1/backups/restores/0123456789abcdef/import": { id: "fedcba9876543210", database: "blog_wp", state: "running" },
      "**/api/v1/backups/imports/fedcba9876543210": { id: "fedcba9876543210", database: "blog_wp", state: "done" },
    },
    act: async (page) => {
      await page.getByRole("button", { name: /^(Restore the backup of|Backup vom)/ }).nth(2).click();
      await page.getByRole("radio", { name: /Replace the live site|Live-Site ersetzen/ }).check();
      await page.getByRole("textbox", { name: /to confirm|zur Bestätigung/i }).fill("blog");
      await page.getByRole("button", { name: /^(Replace now|Jetzt ersetzen)$/ }).click();
      await page.getByText(/replaced by the backup|durch das Backup vom/).waitFor();
    },
  },
  { name: "overview-agency", hash: "#/", ready: "text=/Your sites|Deine Sites/", full: true, answers: agencyOverview },
  { name: "parked-owner", hash: "#/parked", ready: "table", answers: adminAnswers },
  { name: "parked-owner-edit", hash: "#/parked?edit=coming-soon.example.org", ready: "text=/Owner|Besitzer/", answers: adminAnswers, height: 1200 },
  { name: "parked-agency", hash: "#/parked", ready: "table", answers: agencyAnswers },
  { name: "parked-agency-new", hash: "#/parked?new=1", ready: "form", answers: agencyAnswers },
  {
    name: "site-delete-park-agency",
    hash: "#/sites/shop",
    ready: "text=/Delete and park domains|Löschen und Domains parken/",
    answers: agencyAnswers,
    act: async (page) => {
      await page.getByRole("button", { name: /^(Delete and park domains|Löschen und Domains parken)$/ }).click();
      await page.getByRole("group", { name: /Domains to park|Zu parkende Domains/ }).evaluate((h) => {
        h.style.scrollMarginTop = "120px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  { name: "audit-log", hash: "#/audit", ready: "table", full: true },
  {
    name: "audit-log-run",
    hash: "#/audit?actor=kim",
    ready: "table",
    full: true,
    act: async (page) => {
      await page.getByRole("button", { name: /^9( times|-mal)/ }).click();
      await page.evaluate(() => window.scrollTo(0, 0));
    },
  },
  { name: "sites", hash: "#/sites", ready: "table" },
  { name: "sites-type-filter", hash: "#/sites?type=php%3A8.4", ready: "table" },
  { name: "runtimes-php", hash: "#/php", ready: "a[href*=\"type=php\"]" },
  // Bulk actions in the list of sites (ADR-0100).
  { name: "sites-bulk-select", hash: "#/sites", ready: "table", act: async (page) => page.getByRole("button", { name: /^(Select|Auswählen)$/ }).click() },
  {
    name: "sites-bulk-bar",
    hash: "#/sites",
    ready: "table",
    act: async (page) => {
      await pickSites(page);
      await page.getByRole("button", { name: /^(More|Mehr)$/ }).click();
    },
  },
  {
    name: "sites-bulk-result",
    hash: "#/sites",
    ready: "table",
    full: true,
    act: async (page) => {
      await page.route("**/api/v1/sites/*/page-cache/purge", (route) =>
        route.request().url().includes("/news/")
          ? route.fulfill({ status: 422, contentType: "application/json", body: JSON.stringify({ error: { code: "invalid_argument", message: "the page cache of this site is off" } }) })
          : route.fulfill({ status: 204 }),
      );
      await pickSites(page);
      await page.getByRole("button", { name: /^(Purge page cache|Seiten-Cache leeren)/ }).click();
      await page.waitForSelector("text=/not started|nicht gestartet/");
    },
  },
  {
    name: "sites-bulk-php",
    hash: "#/sites",
    ready: "table",
    act: async (page) => {
      await pickSites(page);
      await page.getByRole("button", { name: /^(Change PHP version|PHP-Version ändern)/ }).click();
    },
  },
  {
    name: "sites-bulk-disable",
    hash: "#/sites",
    ready: "table",
    full: true,
    act: async (page) => {
      await pickSites(page);
      await page.getByRole("button", { name: /^(More|Mehr)$/ }).click();
      await page.getByRole("menuitem", { name: /^(Disable sites|Sites deaktivieren)/ }).click();
    },
  },
  // Bulk actions in the other lists (ADR-0100).
  {
    name: "databases-bulk-delete",
    hash: "#/databases",
    ready: "table",
    full: true,
    act: async (page) => {
      await selectAll(page, /^(Select all databases shown|Alle gezeigten Datenbanken auswählen)$/);
      await page.getByRole("region", { name: /^(Selected databases|Ausgewählte Datenbanken)$/ }).getByRole("button", { name: /^(Delete|Löschen)/ }).click();
    },
  },
  {
    name: "users-bulk",
    hash: "#/users",
    ready: "table",
    act: async (page) => selectAll(page, /^(Select all accounts shown|Alle gezeigten Konten auswählen)$/),
  },
  {
    name: "account-tokens-bulk",
    hash: "#/account",
    ready: "text=API tokens",
    act: async (page) => {
      await page.getByRole("heading", { name: "API tokens" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
      await selectAll(page, /^(Select all tokens shown|Alle gezeigten Tokens auswählen)$/);
      await page.getByRole("region", { name: /^(Selected tokens|Ausgewählte Tokens)$/ }).getByRole("button", { name: /^(Revoke|Widerrufen)/ }).click();
      await page.getByRole("heading", { name: "API tokens" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "parked-bulk",
    hash: "#/parked",
    ready: "table",
    answers: adminAnswers,
    act: async (page) => {
      await selectAll(page, /^(Select all domains shown|Alle gezeigten Domains auswählen)$/);
      await page.getByRole("button", { name: /^(Change owner|Inhaber ändern)$/ }).click();
      await page.waitForSelector("text=/Owner|Inhaber/");
    },
  },
  {
    name: "firewall-bans-bulk",
    hash: "#/firewall?tab=blocked",
    ready: "text=/Blocked addresses|Gesperrte Adressen/",
    act: async (page) => {
      await selectAll(page, /^(Select all addresses on this page|Alle Adressen dieser Seite auswählen)$/);
      await page.getByRole("region", { name: /^(Selected addresses|Ausgewählte Adressen)$/ }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -96);
      });
    },
  },
  // Bulk actions in the lists of one site (ADR-0100).
  {
    name: "site-cron-bulk",
    hash: "#/sites/blog/cron",
    ready: "text=/Add cron job|Cron-Job hinzufügen/",
    act: async (page) => selectAll(page, /^(Select all cron jobs|Alle Cron-Jobs auswählen)$/),
  },
  {
    name: "site-malware-bulk",
    hash: "#/sites/blog/malware",
    ready: "text=/Flagged files|Auffällige Dateien/",
    act: async (page) => {
      await selectAll(page, /^(Select all files shown|Alle gezeigten Dateien auswählen)$/);
      await page.getByRole("region", { name: /^(Selected files|Ausgewählte Dateien)$/ }).getByRole("button", { name: /^(Quarantine|Quarantäne)/ }).click();
      await page.getByRole("region", { name: /^(Selected files|Ausgewählte Dateien)$/ }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -160);
      });
    },
  },
  {
    name: "site-ssh-bulk",
    hash: "#/sites/blog/ssh",
    ready: "text=/kim laptop/",
    act: async (page) => {
      await page.getByRole("button", { name: /^(Select|Auswählen)$/ }).click();
      await page.getByRole("checkbox", { name: /^(Select old agency key|old agency key auswählen)$/ }).check();
      await page.getByRole("checkbox", { name: /^(Select deploy \(GitHub Actions\)|deploy \(GitHub Actions\) auswählen)$/ }).check();
    },
  },
  {
    name: "site-access-bulk",
    hash: "#/sites/blog/access",
    ready: "text=/Access protection|Zugriffsschutz/",
    act: async (page) => {
      await selectAll(page, /^(Select all users|Alle Benutzer auswählen)$/);
      await page.getByRole("region", { name: /^(Selected users|Ausgewählte Benutzer)$/ }).getByRole("button", { name: /^(Remove|Entfernen)/ }).click();
      await page.getByRole("region", { name: /^(Selected users|Ausgewählte Benutzer)$/ }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -160);
      });
    },
  },
  {
    name: "dashboard-io",
    hash: "#/",
    ready: "text=/Disk I\\/O|Datenträger-I\\/O/",
    act: async (page) => {
      await page.getByRole("heading", { name: /^(Disk I\/O|Datenträger-I\/O)/ }).evaluate((h) => {
        h.style.scrollMarginTop = "96px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  {
    name: "dashboard",
    hash: "#/",
    ready: "text=/Disk I\\/O|Datenträger-I\\/O/",
    height: 1200,
    act: async (page) => {
      await page.getByRole("heading", { name: /^(Server load|Serverlast)/ }).evaluate((h) => {
        h.style.scrollMarginTop = "96px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  {
    name: "system-hostashi-usage",
    hash: "#/system?tab=panel",
    ready: "text=/Hostashi's own use|Verbrauch von Hostashi/",
    height: 1000,
    act: async (page) => {
      await page.getByRole("heading", { name: /^(Hostashi's own use|Verbrauch von Hostashi)/ }).evaluate((h) => {
        h.style.scrollMarginTop = "96px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  {
    name: "site-memory",
    hash: "#/sites/shop/usage",
    ready: "text=/Memory breakdown|Speicheraufteilung/",
    height: 1100,
    act: async (page) => {
      // The sticky top bar would hide the heading: keep it below the bar.
      await page.getByRole("heading", { name: /^(Memory breakdown|Speicheraufteilung)$/ }).evaluate((h) => {
        h.style.scrollMarginTop = "96px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  {
    name: "site-php-requests",
    hash: "#/sites/shop/usage",
    ready: "text=/Memory per request|Speicher pro Request/",
    height: 1000,
    act: async (page) => {
      await page.getByRole("heading", { name: /^(Memory per request|Speicher pro Request)$/ }).evaluate((h) => {
        h.style.scrollMarginTop = "96px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  { name: "services", hash: "#/services", ready: "text=/clamonacc/", full: true },
  { name: "site-services", hash: "#/sites/blog/services", ready: "text=PHP-FPM" },
  {
    name: "site-new",
    hash: "#/sites?new=1",
    ready: "form",
    // Name and display name follow the first domain.
    act: async (page) => page.getByLabel(/^Domains/).fill("www.shop.example.com\nshop.example.com"),
  },
  {
    name: "site-new-profile",
    hash: "#/sites?new=1",
    ready: "text=Application",
    full: true,
    act: async (page) => {
      await page.getByLabel(/^Domains/).fill("shop.example.com");
      await page.getByLabel(/^Application/).selectOption("laravel");
    },
  },
  {
    name: "site-delete-backups",
    hash: "#/sites/blog",
    // Also in German, for previews with SHOTS_LOCALE=de-DE.
    ready: "text=/Delete site|Site löschen/",
    act: async (page) => {
      await page.getByRole("button", { name: /^(Delete|Löschen)$/ }).click();
      await page.getByRole("checkbox", { name: /backups/i }).check();
      await page.getByRole("textbox", { name: /blog/ }).fill("blog");
      await page.getByRole("heading", { name: /^(Delete site|Site löschen)$/ }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "php-on-demand",
    hash: "#/php",
    ready: "text=/Start PHP on demand|PHP bei Bedarf starten/",
    act: async (page) => {
      await page.getByRole("heading", { name: /^(Start PHP on demand|PHP bei Bedarf starten)$/ }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-php-mode",
    hash: "#/sites/shop/php",
    ready: "text=/PHP of this site|PHP dieser Site/",
    full: true,
  },
  {
    name: "site-mail",
    hash: "#/sites/shop/mail",
    ready: "text=/Sending email|E-Mail-Versand/",
    height: 1500,
    act: async (page) => {
      await page.getByText(/^(DKIM \(TXT\))$/).first().waitFor();
      await page.getByRole("heading", { name: /^(Sending email|E-Mail-Versand)/ }).evaluate((h) => {
        h.style.scrollMarginTop = "96px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  {
    name: "site-rename",
    hash: "#/sites/shop",
    ready: "text=Actions",
    full: true,
    act: (page) => siteAction(page, "Rename…"),
  },
  {
    name: "site-clone",
    hash: "#/sites/blog",
    ready: "text=Actions",
    act: async (page) => {
      await siteAction(page, "Copy site…");
      await page.getByLabel(/^System name of the copy/).fill("staging");
      await page.getByLabel(/^Domain of the copy/).fill("staging.example.com");
      await page.getByRole("heading", { name: "Copy this site" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-clone-password",
    hash: "#/sites/blog",
    ready: "text=Actions",
    act: async (page) => {
      await siteAction(page, "Copy site…");
      await page.getByLabel(/^System name of the copy/).fill("staging");
      await page.getByLabel(/^Domain of the copy/).fill("staging.example.com");
      await page.getByRole("button", { name: "Create staging copy" }).click();
      await page.getByRole("heading", { name: "Save the password of the copy now" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-staging",
    hash: "#/sites/staging",
    ready: "text=Refresh from blog",
    act: async (page) => {
      await page.getByRole("button", { name: "Refresh from blog" }).click();
      await page.getByLabel(/to confirm/).fill("stag");
    },
  },
  {
    name: "site-search-engines",
    hash: "#/sites/staging/web",
    ready: "text=Ask search engines not to index the site",
    act: async (page) => page.getByRole("heading", { name: "Search engines" }).evaluate((h) => h.scrollIntoView({ block: "center" })),
  },
  { name: "site-domains", hash: "#/sites/blog/domains", ready: "text=Domains" },
  {
    name: "site-cron-output",
    hash: "#/sites/blog/cron",
    ready: "text=Add cron job",
    full: true,
    act: async (page) => {
      await page.getByRole("button", { name: /^Failed/ }).click();
      await page.getByText("Export failed", { exact: false }).waitFor();
    },
  },
  { name: "site-hardening", hash: "#/sites/blog/hardening", ready: "text=/Save profile and rules|Profil und Regeln speichern/", full: true },
  { name: "profiles", hash: "#/profiles", ready: "table", full: true },
  { name: "profile-copy", hash: "#/profiles?copy=wordpress", ready: "text=/Add profile|Profil hinzufügen/", full: true },
  {
    name: "profile-import",
    hash: "#/profiles?import=1",
    ready: "text=Import profile",
    act: async (page) => {
      await page
        .getByLabel(/^YAML$/)
        .fill("version: 1\nname: agency-shop\ntitle: Agency shop\ntype: php\nminPhp: \"8.2\"\nhardening:\n  configFiles: true\n  denyFiles:\n    - xmlrpc.php\npageCache: woocommerce\n");
    },
  },
  {
    name: "site-hardening-preview",
    hash: "#/sites/blog/hardening",
    ready: "text=Save profile and rules",
    act: async (page) => {
      await page.getByText("Show the server block").click();
      await page.getByLabel("Server block").waitFor();
      await page.getByText("Show the server block").evaluate((s) => s.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-wordpress",
    hash: "#/sites/blog/wordpress",
    ready: "text=Install WordPress",
    full: true,
    act: async (page) => {
      await page.getByLabel("Site title").fill("Kim's blog");
      await page.getByLabel(/Admin user/).fill("kim");
      await page.getByLabel("Admin email").fill("kim@example.com");
      await page.getByRole("heading", { name: "WordPress", exact: true }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-wordpress-password",
    hash: "#/sites/blog/wordpress",
    ready: "text=Install WordPress",
    act: async (page) => {
      await page.getByLabel(/Admin user/).fill("kim");
      await page.getByLabel("Admin email").fill("kim@example.com");
      await page.getByRole("button", { name: "Install WordPress" }).click();
      await page.getByRole("heading", { name: "Save the WordPress admin password now" }).waitFor();
    },
  },
  {
    name: "site-wordpress-installed",
    hash: "#/sites/shop/wordpress",
    ready: "text=WordPress is installed.",
    act: async (page) => {
      await page.getByRole("table", { name: "Plugins" }).waitFor();
    },
  },
  {
    name: "site-wordpress-overview",
    hash: "#/sites/shop/wordpress",
    ready: "text=WordPress overview",
    act: async (page) => {
      await page.getByRole("table", { name: "Plugins" }).waitFor();
      await page.getByRole("heading", { name: "WordPress overview" }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -110);
      });
    },
  },
  {
    name: "site-wordpress-select",
    hash: "#/sites/shop/wordpress",
    ready: "text=WordPress overview",
    act: async (page) => {
      await page.getByRole("checkbox", { name: "Select WooCommerce" }).check();
      await page.getByRole("checkbox", { name: "Select Contact Form 7" }).check();
      await page.getByRole("heading", { name: "WordPress overview" }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -110);
      });
    },
  },
  {
    name: "site-wordpress-update-result",
    hash: "#/sites/shop/wordpress",
    ready: "text=WordPress overview",
    answers: { "**/api/v1/sites/shop/wordpress/overview": updatedOverview },
    act: async (page) => {
      await page.getByText("1 of 3 updates failed.").waitFor();
      await page.getByRole("heading", { name: "WordPress overview" }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -110);
      });
    },
  },
  {
    name: "site-wordpress-restore",
    hash: "#/sites/shop/wordpress",
    ready: "text=WordPress overview",
    act: async (page) => {
      const table = page.getByRole("table", { name: "Database dumps" });
      await table.getByRole("button", { name: "Restore" }).first().click();
      await page.getByLabel(/to confirm/).fill("shop");
      await page.getByRole("heading", { name: "Database dumps" }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -110);
      });
    },
  },
  {
    name: "site-wordpress-cron",
    hash: "#/sites/shop/wordpress",
    ready: "text=Scheduled events",
    act: async (page) => {
      await page.getByRole("table", { name: "Plugins" }).waitFor();
    },
  },
  { name: "site-typo3", hash: "#/sites/news/typo3", ready: "text=/Flush caches|Caches leeren/" },
  // A line without free updates, a failed task and a locked backend.
  {
    name: "site-typo3-old",
    hash: "#/sites/news/typo3",
    ready: "text=/Flush caches|Caches leeren/",
    full: true,
    height: 1150,
    answers: {
      "**/api/v1/sites/news/typo3": {
        ...typo3Status,
        mode: "classic",
        version: "12.4.41",
        scheduler: { installed: false, enabled: false },
        backendLocked: true,
        release: { latest: "12.4.45", security: true, ended: true, freeUntil: "2026-04-30T00:00:00+02:00", paidUntil: "2029-04-30T00:00:00+02:00", checkedAt: "2026-11-22T14:05:00Z" },
        task: { kind: "cache-flush", state: "failed", error: "command_failed", startedAt: "2026-11-22T17:52:00Z", log: "Uncaught Exception: Connection refused\n" },
      },
    },
  },
  { name: "site-cron-wordpress", hash: "#/sites/shop/cron", ready: "text=Add cron job" },
  {
    name: "site-wordpress-reinstall",
    hash: "#/sites/shop/wordpress",
    ready: "text=WordPress is installed.",
    height: 1060,
    act: async (page) => {
      await page.getByRole("button", { name: "Reinstall WordPress" }).click();
      await page.getByLabel(/Admin user/).fill("kim");
      await page.getByLabel("Admin email").fill("kim@example.com");
      await page.getByLabel(/to confirm/).fill("shop");
      await page.getByRole("heading", { name: "WordPress", exact: true }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -110);
      });
    },
  },
  {
    name: "site-domain-change",
    hash: "#/sites/blog/domains",
    ready: "text=Change primary domain",
    full: true,
    act: async (page) => {
      await page.getByRole("button", { name: "Change primary domain" }).click();
      await page.getByLabel(/New primary domain/).fill("example.com");
      await page.getByRole("heading", { name: "Change primary domain" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-domain-change-wordpress",
    hash: "#/sites/shop/domains",
    ready: "text=Change primary domain",
    full: true,
    act: async (page) => {
      await page.getByRole("button", { name: "Change primary domain" }).click();
      await page.getByLabel(/New primary domain/).fill("shop.example.org");
      await page.getByRole("checkbox", { name: /Change WordPress's addresses/ }).waitFor();
      await page.getByRole("heading", { name: "Change primary domain" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-wordpress-rewrite-failed",
    hash: "#/sites/shop/wordpress",
    ready: "text=WordPress's addresses were not changed",
    answers: {
      "**/api/v1/sites/shop/wordpress": {
        state: "succeeded",
        installed: true,
        empty: false,
        database: "shop_wp",
        cron: { enabled: true, jobId: 4 },
        objectCache: { connected: true },
        rewrite: {
          from: "shop.example.net",
          url: "https://shop.example.com",
          requestedAt: "2026-11-22T17:50:00Z",
          error: "Table 'shop_wp.wp_posts' is marked as crashed and should be repaired",
          dump: "20261122T175000Z-before-update.sql",
          failedAt: "2026-11-22T17:51:00Z",
        },
      },
    },
  },
  { name: "site-domain-pending", hash: "#/sites/news/domains", ready: "text=Domain change waiting for its certificate", full: true },
  {
    name: "site-permissions",
    hash: "#/sites/blog/files",
    ready: "text=Reset file permissions",
    act: async (page) => {
      await page.getByRole("button", { name: "Reset file permissions" }).click();
      await page.getByLabel(/to confirm/).fill("blog");
      await page.getByRole("heading", { name: "Reset file permissions" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-permissions-done",
    hash: "#/sites/blog/files",
    ready: "text=Reset file permissions",
    act: async (page) => {
      await page.getByRole("button", { name: "Reset file permissions" }).click();
      await page.getByLabel(/to confirm/).fill("blog");
      await page.getByRole("button", { name: "Reset file permissions of blog" }).click();
      await page.getByRole("list", { name: "Skipped entries" }).waitFor();
      await page.getByRole("heading", { name: "Reset file permissions" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-www",
    hash: "#/sites/blog/domains",
    ready: "text=www redirect",
    act: async (page) => page.getByRole("heading", { name: "www redirect" }).evaluate((h) => h.scrollIntoView({ block: "start" })),
  },
  {
    name: "site-www-add",
    hash: "#/sites/shop/domains",
    ready: "text=www redirect",
    act: async (page) => page.getByRole("heading", { name: "www redirect" }).evaluate((h) => h.scrollIntoView({ block: "start" })),
  },
  { name: "site-cache", hash: "#/sites/blog/cache", ready: "text=Save page cache", full: true },
  {
    name: "site-cache-wordpress",
    hash: "#/sites/shop/cache",
    ready: "text=WordPress uses this cache through the plugin Redis Object Cache.",
    act: async (page) =>
      page.getByRole("heading", { name: "Object cache" }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -110);
      }),
  },
  { name: "site-access", hash: "#/sites/blog/access", ready: "text=Access protection", full: true },
  {
    name: "site-access-password",
    hash: "#/sites/blog/access",
    ready: "text=Access protection",
    act: async (page) => {
      await page.getByRole("textbox", { name: "User name" }).fill("agency");
      await page.getByRole("button", { name: "Add user" }).click();
      await page.getByRole("heading", { name: "Save this password now" }).waitFor();
    },
  },
  { name: "site-node", hash: "#/sites/app/web", ready: "text=Start command" },
  { name: "site-python", hash: "#/sites/api/web", ready: "text=Start command" },
  {
    name: "site-python-version",
    hash: "#/sites/api/web",
    ready: "text=Start command",
    act: async (page) => {
      await page.getByLabel("Python version").selectOption("3.13");
      await page.getByLabel(/to confirm/).fill("ap");
      await page.getByText("The environment .venv is rebuilt").evaluate((h) => h.scrollIntoView({ block: "center" }));
    },
  },
  {
    name: "site-python-venv",
    hash: "#/sites/api/web",
    ready: "text=Recreate environment",
    act: async (page) => {
      await page.getByRole("button", { name: "Recreate environment" }).click();
      await page.getByRole("heading", { name: "Python environment" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-new-python",
    hash: "#/sites?new=1",
    ready: "form",
    act: async (page) => {
      await page.getByLabel(/^Name/).fill("api");
      await page.getByLabel(/^Domains/).fill("api.example.com");
      await page.getByRole("radio", { name: /^Python/ }).click();
      await page.getByRole("radio", { name: /ASGI with uvicorn/ }).click();
      await page.getByRole("radio", { name: /^Python A Django/ }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  { name: "python-versions", hash: "#/python", ready: "table" },
  { name: "site-proxy", hash: "#/sites/intranet/web", ready: "text=Pass requests to" },
  { name: "site-nginx-snippets", hash: "#/sites/intranet/nginx", ready: "pre", full: true },
  { name: "site-nginx-snippets-empty", hash: "#/sites/blog/nginx", ready: "text=/no custom snippets|keine eigenen Snippets/" },
  {
    name: "site-proxy-nginx",
    hash: "#/sites/intranet/nginx",
    ready: "text=/Edit snippets|Snippets bearbeiten/",
    full: true,
    act: async (page) => {
      await page.getByRole("button", { name: /^(Edit snippets|Snippets bearbeiten)$/ }).click();
      await page.getByRole("textbox").first().waitFor();
    },
  },
  {
    name: "site-new-wildcard",
    hash: "#/sites?new=1",
    ready: "form",
    act: async (page) => {
      await page.getByLabel(/^Name/).fill("tenants");
      await page.getByLabel(/^Domains/).fill("apps.example.net\n*.apps.example.net");
      await page.getByLabel(/^Reverse proxy/).check();
      await page.getByLabel(/^Pass requests to/).fill("http://10.0.0.7:8080");
      await page.getByLabel(/^Pass requests to/).blur();
      await page.getByText("Pass requests to", { exact: true }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  { name: "site-domains-wildcard", hash: "#/sites/tenants/domains", ready: "text=also deeper names", full: true },
  { name: "site-https-wildcard", hash: "#/sites/tenants/https", ready: "text=Check by Let's Encrypt", full: true },
  {
    name: "site-type-change",
    hash: "#/sites/docs/web",
    ready: "text=Change type",
    act: async (page) => {
      await page.getByRole("button", { name: "Change type" }).click();
      await page.getByRole("radio", { name: /^PHP/ }).click();
      await page.getByRole("heading", { name: "Change type" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  { name: "site-git", hash: "#/sites/app/git", ready: "text=/Deploy now|Jetzt deployen/", full: true },
  {
    name: "site-git-log",
    hash: "#/sites/app/git",
    ready: "text=Deploy now",
    act: async (page) => {
      await page.getByRole("button", { name: "Show log" }).first().click();
      await page.getByLabel("Log of deploy 24").waitFor();
    },
  },
  { name: "site-git-setup", hash: "#/sites/docs/git", ready: "form", full: true },
  {
    name: "site-git-hostkey",
    hash: "#/sites/app/git",
    ready: "text=Deploy now",
    act: async (page) => {
      await page.getByRole("button", { name: "Read the host key again" }).click();
      await page.getByRole("heading", { name: "Deploy key and host key" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "site-git-webhook",
    hash: "#/sites/app/git",
    ready: "text=Deploy now",
    act: async (page) => {
      await page.getByRole("button", { name: "New secret" }).click();
      await page.getByRole("heading", { name: "Webhook" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  { name: "site-malware", hash: "#/sites/blog/malware", ready: "text=/Flagged files|Auffällige Dateien/", full: true },
  {
    name: "files-virus-scan",
    hash: "#/sites/blog/files",
    ready: "text=backup.tar.gz",
    act: async (page) => {
      await page.getByLabel("Select htdocs").check();
      await page.getByLabel("Select backup.tar.gz").check();
      await page.getByRole("region", { name: "Selection" }).getByRole("button", { name: "Scan for viruses" }).waitFor();
    },
  },
  {
    name: "files-virus-scan-started",
    hash: "#/sites/blog/files",
    ready: "text=backup.tar.gz",
    act: async (page) => {
      await page.getByLabel("Select htdocs").check();
      await page.getByLabel("Select backup.tar.gz").check();
      await page.getByRole("region", { name: "Selection" }).getByRole("button", { name: "Scan for viruses" }).click();
      await page.getByText("Virus scan of 2 items started.").waitFor();
    },
  },
  { name: "system-server", hash: "#/system", ready: "text=/Public IPv4|Öffentliche IPv4/" },
  {
    name: "system-malware",
    hash: "#/system?tab=logs",
    ready: "text=ClamAV 1.4.6+dfsg-1",
    act: async (page) => page.getByRole("heading", { name: "Virus scan" }).evaluate((h) => h.scrollIntoView({ block: "start" })),
  },
  {
    name: "system-updates",
    hash: "#/system",
    ready: "text=Automatic updates",
  },
  {
    name: "system-site-disk-warnings",
    hash: "#/system?tab=panel",
    ready: "text=/Warn when a site fills its limits|Warnen, wenn eine Site ihre Limits füllt/",
    act: async (page) =>
      page.getByRole("heading", { name: /^(Site disk warnings|Speicherwarnungen der Sites)/ }).evaluate((h) => {
        h.style.scrollMarginTop = "96px";
        h.scrollIntoView({ block: "start" });
      }),
  },
  { name: "system-branding", hash: "#/system?tab=branding", height: 1600, before: branded, ready: "text=/Accent colour|Akzentfarbe/" },
  {
    name: "login-branding",
    hash: "#/",
    before: async (page) => {
      await branded(page);
      await page.route("**/api/v1/auth/me", (route) => route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: { code: "unauthenticated", message: "sign in" } }) }));
    },
    ready: "text=Northwind Hosting",
    act: async (page) => {
      await page.getByLabel(/^(Username|Benutzername)$/).fill("anna");
      await page.getByLabel(/^(Password|Passwort)$/).fill("correct horse battery");
    },
  },
  {
    name: "system-metrics",
    hash: "#/system?tab=panel",
    ready: "text=Serve /metrics",
    act: async (page) => page.getByRole("heading", { name: "Metrics" }).evaluate((h) => h.scrollIntoView({ block: "start" })),
  },
  {
    name: "system-panel",
    hash: "#/system?tab=panel",
    ready: "text=Real IP of the panel",
    act: async (page) => page.getByRole("heading", { name: /^Panel certificate/ }).evaluate((h) => h.scrollIntoView({ block: "start" })),
  },
  { name: "health-panel-tls", hash: "#/health", ready: "table" },
  { name: "dns-accounts", hash: "#/dns", ready: "table", full: true },
  {
    name: "dns-account-new",
    hash: "#/dns?new=1",
    ready: "form",
    full: true,
    act: async (page) => page.getByLabel("Provider").selectOption("inwx"),
  },
  { name: "site-https-dns", hash: "#/sites/shop/https", ready: "text=Check by Let's Encrypt", full: true },
  { name: "users", hash: "#/users", ready: "table" },
  // Who reaches which site: all of them for managers, the granted ones for
  // users and agencies.
  { name: "users-site-filter", hash: "#/users?site=shop", ready: "table" },
  { name: "user-agency", hash: "#/users?user=pixelwerk", ready: "text=/Maximum|Höchstzahl/", full: true },
  {
    name: "user-agency-parked",
    hash: "#/users?user=pixelwerk",
    ready: "text=/Parked|Geparkt/",
    answers: usersAnswers,
    act: async (page) => {
      await page.getByRole("group", { name: /Sites pixelwerk may work on|Sites, an denen pixelwerk arbeiten darf/ }).evaluate((h) => {
        h.style.scrollMarginTop = "120px";
        h.scrollIntoView({ block: "start" });
      });
    },
  },
  {
    name: "user-invite-agency",
    hash: "#/users?new=1",
    ready: "form",
    answers: usersAnswers,
    height: 1150,
    act: async (page) => {
      await page.getByLabel(/^(Username|Benutzername)$/).fill("brandhaus");
      await page.getByLabel(/^(Role|Rolle)$/).selectOption("agency");
      await page.getByRole("checkbox", { name: /new-brand\.example\.net/ }).check();
    },
  },
  { name: "user-manager", hash: "#/users?user=alex", ready: "text=/every site|jede Site/" },
  // An invitation that expired is sent again from the account's page.
  { name: "user-invite-again", hash: "#/users?user=trial-team", ready: "form[aria-label]" },
  {
    name: "user-invite-again-sent",
    hash: "#/users?user=trial-team",
    ready: "form[aria-label]",
    act: async (page) => {
      await page.getByRole("textbox", { name: /Email|E-Mail/ }).fill("trial@example.com");
      await page.getByRole("button", { name: /Send new invitation|Neue Einladung senden/ }).click();
      await page.getByRole("textbox", { name: /Invitation link|Einladungslink/ }).waitFor();
    },
  },
  { name: "databases", hash: "#/databases", ready: "table" },
  { name: "backups", hash: "#/backups", ready: "table" },
  { name: "backups-deleted", hash: "#/backups?deleted=oldshop", ready: "text=Restore into" },
  {
    // Excluding a site (ADR-0084): the confirmation, then an excluded site.
    name: "backups-exclude",
    hash: "#/backups?site=shop",
    ready: "text=/Disable backups|Backups deaktivieren/",
    act: async (page) => {
      await page.getByRole("button", { name: /^(Disable backups|Backups deaktivieren)…$/ }).click();
      await page.getByRole("heading", { name: /^(Backups of this site|Backups dieser Site)$/ }).evaluate((h) => h.scrollIntoView({ block: "center" }));
    },
  },
  {
    name: "backups-excluded",
    hash: "#/backups?site=staging",
    ready: "text=/Backups of this site are disabled|Backups dieser Site sind deaktiviert/",
    full: true,
  },
  { name: "site-backup-excluded", hash: "#/sites/staging", ready: "text=/Backups turned off for this site|Backups für diese Site aus/" },
  {
    name: "backups-deleted-remove",
    hash: "#/backups?deleted=oldshop",
    ready: "text=Delete backups",
    act: async (page) => {
      await page.getByLabel(/to confirm/).fill("oldshop");
      await page.getByRole("heading", { name: "Delete backups" }).evaluate((h) => h.scrollIntoView({ block: "center" }));
    },
  },
  {
    name: "backups-target",
    hash: "#/backups?tab=config",
    ready: "text=Target and schedule",
    act: async (page) => page.getByRole("heading", { name: "Target and schedule" }).evaluate((h) => h.scrollIntoView({ block: "start" })),
  },
  {
    name: "backups-hourly",
    hash: "#/backups?tab=config",
    ready: "text=Target and schedule",
    act: async (page) => {
      await page.getByLabel("Run backups").selectOption("1");
      await page.getByLabel("Hourly").fill("48");
      await page.getByLabel("Yearly").fill("3");
      await page.getByRole("group", { name: "Keep snapshots" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    // An S3 target (ADR-0081), tested with "Test connection".
    name: "backups-s3",
    hash: "#/backups?tab=config",
    ready: "input[name=backup-kind][value=s3]:checked",
    height: 1500,
    answers: {
      "**/api/v1/backups": {
        settings: {
          version: 3,
          target: { kind: "s3", user: "", host: "", port: 0, path: "", s3: { endpoint: "fsn1.your-objectstorage.com", bucket: "maki-backups", prefix: "web1", region: "fsn1", accessKeyId: "EXAMPLEKEYID0123ABCD" } },
          retention: { hourly: 0, daily: 7, weekly: 4, monthly: 6, yearly: 0 },
          intervalHours: 24,
          windowStart: 2,
          windowEnd: 5,
          readParts: 12,
          deletedSiteDays: 0,
        },
        publicKey: "",
        hostKey: "",
        ready: true,
        s3SecretSet: true,
        status: { running: false, ok: true, items: [], maintenanceOk: true },
      },
    },
    act: async (page) => {
      await page.getByRole("button", { name: /Test connection|Verbindung testen/ }).click();
      await page.locator(".ui-notice.ui-tone-ok").first().waitFor();
      await page.getByRole("group").first().evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    // Moving from SFTP to S3 starts a new repository: type the bucket.
    name: "backups-s3-move",
    hash: "#/backups?tab=config",
    ready: "input[name=backup-kind][value=s3]",
    act: async (page) => {
      await page.locator("input[name=backup-kind][value=s3]").check();
      await page.locator("form select").first().selectOption("hetzner");
      const inputs = page.locator("form fieldset").first().locator("input.ui-input");
      // endpoint, region, bucket, prefix, key ID, secret
      await inputs.nth(2).fill("maki-backups");
      await inputs.nth(4).fill("EXAMPLEKEYID0123ABCD");
      await inputs.nth(5).fill("example-secret");
      await page.locator(".ui-notice.ui-tone-warn").first().evaluate((n) => n.scrollIntoView({ block: "center" }));
    },
  },
  { name: "firewall", hash: "#/firewall", ready: "text=Allowlists" },
  {
    name: "firewall-bans",
    hash: "#/firewall?tab=blocked",
    ready: "text=Blocked addresses",
    act: async (page) => {
      await page.getByRole("button", { name: "Unblock 198.51.100.23" }).click();
      await page.getByRole("heading", { name: "Blocked addresses" }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -96);
      });
    },
  },
  {
    name: "firewall-never-block",
    hash: "#/firewall?tab=blocked",
    ready: "text=/Never block|Nie sperren/",
    act: async (page) => {
      // A new entry with a range that is wide but allowed shows the hint.
      await page.getByRole("button", { name: /^(Add entry|Eintrag hinzufügen)$/ }).click();
      const rows = page.locator(".ui-neverblock-row");
      await rows.last().locator("input").first().fill("10.20.0.0/16");
      await page.getByRole("heading", { name: /^(Never block|Nie sperren)$/ }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -96);
      });
    },
  },
  {
    name: "firewall-api-tokens",
    hash: "#/firewall",
    ready: "text=Allowed addresses",
    act: async (page) => {
      await page.getByRole("heading", { name: "API tokens" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "account-tokens",
    hash: "#/account",
    ready: "table",
    act: async (page) => {
      await page.getByRole("heading", { name: "API tokens" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "account-token-new",
    hash: "#/account",
    ready: "table",
    act: async (page) => {
      await page.getByRole("button", { name: "New token" }).click();
      await page.getByLabel(/^Name/).fill("Backup check");
      await page.getByRole("button", { name: "Only reading" }).click();
      await page.getByRole("heading", { name: "New API token" }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "account-token-ai",
    hash: "#/account",
    ready: "table",
    act: async (page) => {
      await page.getByRole("button", { name: /^(New token|Neues Token)$/ }).click();
      await page.getByLabel(/^Name/).fill("Claude");
      await page.getByRole("button", { name: /^(AI assistant \(read-only\)|KI-Assistent \(nur lesen\))$/ }).click();
      await page.getByRole("heading", { name: /^(New API token|Neues API-Token)$/ }).evaluate((h) => h.scrollIntoView({ block: "start" }));
    },
  },
  {
    name: "account-token-ai-writes",
    hash: "#/account",
    ready: "table",
    act: async (page) => {
      await page.getByRole("button", { name: /^(New token|Neues Token)$/ }).click();
      await page.getByLabel(/^Name/).fill("Claude");
      await page.getByRole("button", { name: /^(AI assistant \(read-only\)|KI-Assistent \(nur lesen\))$/ }).click();
      await page.getByRole("checkbox", { name: /pagecache:purge/ }).check();
      await page.getByText(/^(An AI assistant may change|Ein KI-Assistent kann)/).evaluate((h) => h.scrollIntoView({ block: "center" }));
    },
  },
  {
    name: "account-token-created",
    hash: "#/account",
    ready: "table",
    act: async (page) => {
      await page.getByRole("button", { name: "New token" }).click();
      await page.getByLabel(/^Name/).fill("Backup check");
      await page.getByRole("button", { name: "Create token" }).click();
      await page.getByRole("heading", { name: "Save this token now" }).waitFor();
    },
  },
  {
    name: "account-token-rotate",
    hash: "#/account",
    ready: "table",
    act: async (page) => {
      await page.getByRole("button", { name: /^(Rotate hostashi CLI on laptop|hostashi CLI on laptop rotieren)$/ }).click();
      await page.getByRole("checkbox", { name: /sites:read/ }).waitFor();
      await page.getByRole("heading", { name: /^(Rotate the token|Token „hostashi CLI on laptop“ rotieren)/ }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -96);
      });
    },
  },
  {
    name: "account-token-rotated",
    hash: "#/account",
    ready: "table",
    act: async (page) => {
      await page.getByRole("button", { name: /^(Rotate hostashi CLI on laptop|hostashi CLI on laptop rotieren)$/ }).click();
      await page.getByRole("checkbox", { name: /sites:read/ }).waitFor();
      await page.getByRole("button", { name: /^(Rotate token|Token rotieren)$/ }).click();
      await page.getByRole("heading", { name: /^(Save the new token now|Speichere das neue Token jetzt)$/ }).evaluate((h) => {
        h.scrollIntoView({ block: "start" });
        window.scrollBy(0, -96);
      });
    },
  },
  {
    name: "site-move",
    hash: "#/sites/shop",
    ready: "text=/Actions|Aktionen/",
    full: true,
    act: async (page) => {
      await page.getByRole("button", { name: /^(Actions|Aktionen)$/ }).click();
      await page.getByRole("menuitem", { name: /pool/i }).click();
      await page.getByRole("textbox", { name: /shop/ }).fill("shop");
    },
  },
  {
    name: "site-move-status",
    hash: "#/sites/shop",
    answers: { "**/api/v1/sites/shop/move": runningMove },
    ready: "text=/Final pass|Letzter Durchlauf/",
    act: async (page) => page.getByRole("list", { name: /move|Umzugs/ }).evaluate((h) => h.scrollIntoView({ block: "center" })),
  },
  { name: "pools-moved", hash: "#/pools", ready: "table", full: true },
  {
    name: "files-image-preview",
    hash: "#/sites/blog/files?path=" + encodeURIComponent(uploadsPath),
    ready: "table",
    before: (page) => serveImages(page),
    act: async (page) => {
      await page.getByRole("button", { name: /team-photo\.png/ }).first().click();
      await page.getByRole("img", { name: /team-photo\.png/ }).waitFor();
    },
  },
];

// The images of the upload folder: an SVG logo, and a PNG drawn from an
// SVG in the browser, so that no extra picture file lives in the repository.
const logoSvg = `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="120" viewBox="0 0 320 120">
<rect x="8" y="8" width="104" height="104" rx="22" fill="#ff6f61"/>
<text x="60" y="84" font-family="sans-serif" font-size="72" font-weight="700" text-anchor="middle" fill="#0d1f1a">B</text>
<text x="132" y="76" font-family="sans-serif" font-size="44" font-weight="700" fill="#1f6b55">Bakery</text>
</svg>`;
const sceneSvg = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="800" viewBox="0 0 1200 800">
<defs><linearGradient id="sky" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ffd8a8"/><stop offset="1" stop-color="#ff8f70"/></linearGradient></defs>
<rect width="1200" height="800" fill="url(#sky)"/><circle cx="880" cy="300" r="120" fill="#fff4d6"/>
<path d="M0 560 L240 380 L420 520 L640 300 L900 560 L1200 420 L1200 800 L0 800 Z" fill="#1f6b55"/>
<path d="M0 660 L300 540 L560 640 L820 520 L1200 640 L1200 800 L0 800 Z" fill="#0d1f1a" opacity="0.85"/>
</svg>`;
let scenePng;
async function serveImages(page) {
  if (!scenePng) {
    const p = await browser.newPage({ viewport: { width: 1200, height: 800 } });
    await p.setContent(`<body style="margin:0">${sceneSvg}</body>`);
    scenePng = await p.screenshot({ type: "png" });
    await p.close();
  }
  await page.route("**/api/v1/sites/blog/files/content?**", (route) => {
    const path = new URL(route.request().url()).searchParams.get("path") ?? "";
    return route.fulfill({ contentType: "application/octet-stream", body: path.endsWith(".svg") ? logoSvg : scenePng });
  });
}

const only = process.argv.slice(2);
// The panel shows the host name it runs under; map an example one.
const host = "panel.example.com";
const server = await createServer({ root, configFile: resolve(root, "vite.config.ts"), server: { port: 5179, strictPort: true, allowedHosts: [host] }, logLevel: "error" });
await server.listen();

const browser = await chromium.launch({
  ...(process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {}),
  // The page of `branded` is answered here, so for Chromium it does not come
  // from 127.0.0.1 and may not load the rest from there.
  args: [`--host-resolver-rules=MAP ${host} 127.0.0.1`, "--disable-features=LocalNetworkAccessChecks"],
});
const context = await browser.newContext({ viewport: { width, height: width < 600 ? 844 : 820 }, deviceScaleFactor: 2, colorScheme: scheme, locale, timezoneId: "Europe/Berlin" });
const missing = new Set();
await context.route("**/api/v1/**", async (route) => {
  const req = route.request();
  const url = new URL(req.url());
  const path = url.pathname.replace(/^\/api\/v1/, "");
  const res = answer(req.method(), path, url.searchParams);
  if (!res) {
    missing.add(req.method() + " " + path);
    return route.fulfill({ status: 404, contentType: "application/json", body: JSON.stringify({ error: { code: "not_found", message: "no sample data" } }) });
  }
  return route.fulfill({ status: res.status ?? 200, contentType: "application/json", body: JSON.stringify(res.body ?? {}) });
});

mkdirSync(out, { recursive: true });
let failed = false;
try {
  for (const s of shots) {
    if (only.length && !only.includes(s.name)) continue;
    const page = await context.newPage();
    if (s.height) await page.setViewportSize({ width, height: s.height });
    if (s.before) await s.before(page);
    // A shot can answer some calls itself, for a state the sample data
    // does not have.
    for (const [glob, body] of Object.entries(s.answers ?? {})) {
      await page.route(glob, (route) => route.fulfill({ contentType: "application/json", body: JSON.stringify(body) }));
    }
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    await page.clock.setFixedTime(new Date("2026-11-22T18:00:00Z"));
    // A shot that no longer finds its page is reported and the run goes
    // on, so one run lists every shot the UI has outgrown.
    try {
      await page.goto(`http://${host}:5179/` + s.hash);
      await page.waitForSelector(s.ready, { timeout: 10000 });
      if (s.act) await s.act(page);
      await page.waitForLoadState("networkidle");
      await page.screenshot({ path: resolve(out, s.name + ".png"), animations: "disabled", fullPage: s.full === true });
      console.log("wrote images/" + s.name + ".png");
    } catch (e) {
      failed = true;
      console.error(s.name + ": " + String(e).split("\n").slice(0, 25).join("\n"));
    }
    if (errors.length) {
      failed = true;
      console.error(s.name + ": " + errors.join("\n"));
    }
    await page.close();
  }
} finally {
  await browser.close();
  await server.close();
}
if (missing.size) {
  console.error("API calls without sample data:\n  " + [...missing].sort().join("\n  "));
  failed = true;
}
process.exit(failed ? 1 : 0);
