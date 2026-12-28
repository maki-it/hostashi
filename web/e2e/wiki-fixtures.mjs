// SPDX-License-Identifier: AGPL-3.0-or-later

// Sample data for the wiki screenshots (wiki-shots.mjs). Made-up names on
// example.com/example.net only; nothing here comes from a real server.

import { execFileSync } from "node:child_process";

// The version the panel shows: the newest release tag, so the pictures do
// not keep an old number. SHOTS_VERSION overrides it; a checkout without
// tags falls back to a fixed one.
const MiB = 1024 ** 2;
const KiB = 1024;
const GiB = 1024 ** 3;
const version = (() => {
  if (process.env.SHOTS_VERSION) return process.env.SHOTS_VERSION;
  try {
    return execFileSync("git", ["describe", "--tags", "--abbrev=0"], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim().replace(/^v/, "");
  } catch {
    return "1.10.0";
  }
})();

const day = (d) => new Date(Date.UTC(2026, 10, 22 - d, 3, 12)).toISOString();

const tls = (domains, extra = {}) => ({ enabled: true, active: true, hsts: true, domains, notAfter: "2027-02-14T00:00:00Z", source: "letsencrypt", certSource: "letsencrypt", trusted: true, ...extra });

const site = (name, o) => ({
  name,
  title: "",
  pool: "default",
  state: "active",
  php: "",
  account: true,
  redirect: null,
  proxy: null,
  node: null,
  python: null,
  phpPrograms: false,
  phpMode: "",
  disabled: false,
  disabledPage: "builtin-maintenance",
  maintenance: { enabled: false, page: "builtin-maintenance", allowIps: [] },
  createdAt: day(40),
  updatedAt: day(2),
  ...o,
});

export const sites = [
  site("blog", {
    type: "php",
    php: "8.4",
    domains: ["blog.example.com", "www.blog.example.com"],
    redirectDomains: ["blog.example.net"],
    pendingDomains: null,
    www: { mode: "to-non-www", pairs: [{ bare: "blog.example.com", www: "www.blog.example.com" }], missing: [] },
    tls: tls(["blog.example.com", "www.blog.example.com", "blog.example.net"]),
  }),
  site("shop", { title: "Müller Online-Shop", type: "php", php: "8.3", domains: ["shop.example.com"], www: { mode: "off", pairs: [], missing: ["www.shop.example.com"] }, tls: tls(["shop.example.com"], { challenge: "dns" }) }),
  site("docs", { type: "static", domains: ["docs.example.com"], web: { dir: "public", spa: false, cache: true }, tls: tls(["docs.example.com"]) }),
  site("app", {
    type: "node",
    domains: ["app.example.com"],
    node: { version: "24", workdir: "htdocs", startKind: "npm", start: "start", port: 20000, stopped: false },
    tls: tls(["app.example.com"]),
  }),
  site("api", {
    type: "python",
    domains: ["api.example.com"],
    python: { version: "3.12", workdir: "htdocs", startKind: "wsgi", target: "mysite.wsgi:application", args: ["--workers", "3"], port: 20001, stopped: false },
    tls: tls(["api.example.com"]),
  }),
  site("intranet", { type: "proxy", account: false, domains: ["intranet.example.com"], proxy: { target: "http://10.0.0.5:8080", targetHost: false, insecure: false }, tls: tls(["intranet.example.com"]) }),
  // A wildcard below its own domain (ADR-0075), not yet on HTTPS.
  site("tenants", {
    type: "proxy",
    account: false,
    domains: ["apps.example.net", "*.apps.example.net"],
    servedElsewhere: ["status.apps.example.net"],
    wildcardsWithoutDns: ["*.apps.example.net"],
    proxy: { target: "http://10.0.0.7:8080", targetHost: false, insecure: false },
    tls: { enabled: false, active: false, hsts: false, domains: [], notAfter: null, source: "letsencrypt", certSource: "", trusted: false, challenge: "http" },
  }),
  site("old-domain", { type: "redirect", account: false, domains: ["example.net", "www.example.net"], redirect: { target: "https://www.example.com", status: 301, keepPath: true }, tls: tls(["example.net", "www.example.net"]) }),
  // A domain change that waits for its certificate (ADR-0068).
  site("news", {
    type: "php",
    php: "8.4",
    domains: ["news.example.com", "www.news.example.com"],
    redirectDomains: [],
    pendingDomains: {
      domains: ["news.example.org", "www.news.example.org"],
      redirectDomains: ["news.example.com", "www.news.example.com"],
      requestedAt: day(0),
      error: "acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for www.news.example.org",
      failedAt: day(0),
    },
    www: { mode: "to-non-www", pairs: [{ bare: "news.example.com", www: "www.news.example.com" }], missing: [] },
    tls: tls(["news.example.com", "www.news.example.com"]),
  }),
  site("staging", { type: "php", php: "8.4", domains: ["staging.example.com"], tls: tls([], { active: false, hsts: false, notAfter: null, error: "staging.example.com has no DNS record pointing to this server", failedAt: day(0) }) }),
];


const accounts = [
  { id: 1, username: "kim", role: "admin", disabled: false, totpEnabled: true, passkeys: 2, requireSecondFactor: true, invited: false, invitationExpiresAt: null, email: "kim@example.com", unconfirmedEmail: "", lastLoginAt: "2026-11-22T17:40:00Z" },
  { id: 2, username: "alex", role: "manager", disabled: false, totpEnabled: true, passkeys: 0, requireSecondFactor: true, invited: false, invitationExpiresAt: null, email: "alex@example.com", unconfirmedEmail: "", lastLoginAt: day(2) },
  { id: 3, username: "shop-team", role: "user", disabled: false, totpEnabled: false, passkeys: 1, requireSecondFactor: false, invited: false, invitationExpiresAt: null, email: "", unconfirmedEmail: "", lastLoginAt: day(9), sites: ["shop", "staging"] },
  { id: 4, username: "sam", role: "user", disabled: false, totpEnabled: false, passkeys: 0, requireSecondFactor: false, invited: true, invitationExpiresAt: "2026-11-23T18:00:00Z", email: "", unconfirmedEmail: "sam@example.com", lastLoginAt: null },
  // An invitation that expired before it was accepted.
  { id: 6, username: "trial-team", role: "user", disabled: false, totpEnabled: false, passkeys: 0, requireSecondFactor: false, invited: true, invitationExpiresAt: null, email: "", unconfirmedEmail: "", lastLoginAt: null, sites: ["blog"] },
  // An agency with its customers' sites (ADR-0088).
  {
    id: 5,
    username: "pixelwerk",
    role: "agency",
    disabled: false,
    totpEnabled: true,
    passkeys: 1,
    requireSecondFactor: true,
    maxSites: 8,
    invited: false,
    invitationExpiresAt: null,
    email: "hello@pixelwerk.example",
    unconfirmedEmail: "",
    lastLoginAt: day(1),
    sites: ["api", "app", "blog", "docs", "news"],
  },
];

const databases = [
  { name: "blog_wp", site: "blog", server: "localhost", users: ["blog_wp"], createdAt: day(40), sizeBytes: 48_300_000 },
  { name: "shop_main", site: "shop", server: "localhost", users: ["shop_app", "shop_report"], createdAt: day(38), sizeBytes: 612_000_000 },
  { name: "staging_wp", site: "staging", server: "localhost", users: ["staging_wp"], createdAt: day(5), sizeBytes: 21_700_000 },
];

const dbServers = [{ name: "localhost", local: true, default: true, engine: "MariaDB", version: "11.8.3", state: "ok", databases: 3, tlsMode: "off", tlsActive: false, checkedAt: day(0) }];

// The staging copy is left out of the backups on purpose (ADR-0084).
const excluded = [{ site: "staging", since: day(2) }];
const isExcluded = (site) => excluded.some((x) => x.site === site);

const backupItems = sites
  .filter((s) => s.account && !isExcluded(s.name))
  .map((s) => ({ kind: "files", site: s.name, snapshotId: "a1b2c3d4", dataAdded: 1_200_000, files: 2400, bytes: 180_000_000 }))
  .concat(databases.filter((d) => !isExcluded(d.site)).map((d) => ({ kind: "db", site: d.site, database: d.name, snapshotId: "e5f6a7b8", dataAdded: 400_000, files: 1, bytes: d.sizeBytes })));

const backups = {
  settings: { version: 3, target: { user: "backup", host: "backup.example.com", port: 22, path: "hostashi/web1" }, retention: { hourly: 0, daily: 7, weekly: 4, monthly: 6, yearly: 0 }, intervalHours: 24, windowStart: 2, windowEnd: 5, readParts: 12, deletedSiteDays: 0 },
  publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleExampleExampleExampleExampleExample hostashi-backup",
  hostKey: "SHA256:Ex4mpleHostKeyFingerprintOnlyForTheWikiPictures0",
  ready: true,
  excluded,
  status: { running: false, started: day(0), finished: day(0), ok: true, items: backupItems, skipped: ["staging"], lastPrune: day(0), lastCheck: day(3), lastReadCheck: day(3), maintenanceOk: true, repoSize: 4_350_000_000 },
};

// The site grew a little every day; the oldest snapshot is from before restic recorded sizes.
// Each run saves the files and then the database; together they form one
// backup (ADR-0008 addendum 2).
const later = (iso) => new Date(Date.parse(iso) + 60_000).toISOString();
const snapshots = [0, 1, 2, 3, 4, 5]
  .flatMap((d) => [
    { id: "dbsnap" + d + "abc", time: later(day(d)), kind: "db", database: "blog_wp", bytes: 24_600_000 - d * 100_000, files: 1, backup: "snap" + d + "abcd" },
    { id: "snap" + d + "abcd", time: day(d), kind: "files", bytes: 180_000_000 - d * 1_400_000, files: 2400 - d * 3, backup: "snap" + d + "abcd" },
  ])
  .concat([{ id: "snap6abcd", time: day(6), kind: "files", backup: "snap6abcd" }]);

const firewall = {
  enabled: true,
  state: { open: [{ proto: "tcp", from: 3000, sources: ["198.51.100.0/24"], note: "Staging preview" }], sshAllow: ["203.0.113.24", "198.51.100.0/24"], panelAllow: [] },
  pending: null,
  rolledBack: null,
  clientIp: "203.0.113.24",
  confirmWithin: 60,
};

// fail2ban's jails (ADR-0078): a customer locked out of a staging copy,
// and an address the repeat-offender jail blocks without end.
const inHours = (h) => new Date(Date.parse("2026-11-22T18:00:00Z") + h * 3_600_000).toISOString();
// The never-block list (ADR-0078 addendum 2).
const neverBlock = {
  entries: [
    { address: "198.51.100.7", note: "Office" },
    { address: "2001:db8:4d2::/48", note: "VPN" },
    { address: "203.0.113.0/24", note: "Monitoring" },
  ],
  yourAddress: "192.0.2.44",
  maxEntries: 100,
  maxNote: 100,
  minBits4: 16,
  minBits6: 32,
};

const fail2ban = {
  jails: [
    { name: "sshd", running: true, currentlyFailed: 2, totalFailed: 318, currentlyBanned: 1, totalBanned: 41 },
    { name: "hostashi-panel", running: true, currentlyFailed: 0, totalFailed: 3, currentlyBanned: 0, totalBanned: 0 },
    { name: "hostashi-site-auth", running: true, currentlyFailed: 1, totalFailed: 24, currentlyBanned: 1, totalBanned: 2 },
    { name: "hostashi-wp-login", running: true, currentlyFailed: 4, totalFailed: 187, currentlyBanned: 1, totalBanned: 12 },
    { name: "recidive", running: true, currentlyFailed: 0, totalFailed: 9, currentlyBanned: 1, totalBanned: 3 },
  ],
  addresses: [
    { address: "203.0.113.150", jails: ["hostashi-wp-login"], since: inHours(-0.1), until: inHours(0.9) },
    { address: "198.51.100.23", jails: ["hostashi-site-auth"], since: inHours(-0.2), until: inHours(0.8) },
    { address: "192.0.2.77", jails: ["sshd"], since: inHours(-0.4), until: inHours(0.6) },
    { address: "2001:db8:5::9", jails: ["recidive"], since: inHours(-30), until: inHours(138) },
  ],
  total: 4,
  page: 1,
  perPage: 50,
  truncated: false,
};

const node = { installed: [{ major: "24", version: "24.11.1" }], last: "", state: "idle", log: [], releases: [{ major: "24", version: "24.11.1", codename: "Krypton", end: "2028-04-30" }] };

const python = {
  installed: [
    { line: "3.13", version: "3.13.9", build: "20261111" },
    { line: "3.12", version: "3.12.12", build: "20261014" },
  ],
  last: "",
  state: "idle",
  log: [],
  releases: [
    { line: "3.11", version: "3.11.14", build: "20261111", end: "2027-10-31" },
    { line: "3.12", version: "3.12.12", build: "20261111", end: "2028-10-31" },
    { line: "3.13", version: "3.13.9", build: "20261111", end: "2029-10-31" },
    { line: "3.14", version: "3.14.0", build: "20261111", end: "2030-10-31" },
  ],
};

// The scope catalog of internal/auth/scopes.go, as an admin gets it.
const scopes = [
  { name: "audit:read", description: "Read and export the audit log of the panel (every account, site, action and the IP addresses involved)", highRisk: false },
  { name: "backups:read", description: "Read backup settings, status and snapshots", highRisk: false },
  { name: "backups:restore", description: "Restore a site's backups into its home", highRisk: true },
  { name: "backups:write", description: "Change backup settings, confirm the target's host key, start a backup", highRisk: false },
  { name: "cron:read", description: "List the cron jobs of sites with their last and next runs", highRisk: false },
  { name: "cron:write", description: "Create, change, pause, run and delete cron jobs (they run commands as the site user)", highRisk: true },
  { name: "databases:delete", description: "Delete databases and their data", highRisk: true },
  { name: "databases:read", description: "List databases and their users", highRisk: false },
  { name: "databases:write", description: "Create databases and users, set passwords, remove users", highRisk: false },
  { name: "db_servers:write", description: "Add, check and remove external database servers (stores their administrator password)", highRisk: true },
  { name: "doctor:read", description: "Run the read-only checks of hostashi doctor and read their results", highRisk: false },
  { name: "files:read", description: "List and download the files of sites", highRisk: false },
  { name: "files:write", description: "Upload, change, move, copy and delete the files of sites (this changes the sites' code)", highRisk: true },
  { name: "firewall:read", description: "Read the firewall's opened ports and the allowlists for SSH and the panel", highRisk: false },
  { name: "firewall:write", description: "Open ports and set the allowlists for SSH and the panel (a wrong list locks out until the rollback)", highRisk: true },
  { name: "limits:read", description: "Read the limit presets and the resource limits and disk use of sites", highRisk: false },
  { name: "limits:write", description: "Change the limit presets and the resource limits of sites", highRisk: false },
  { name: "git:write", description: "Set the Git repository, token, deploy key and build commands of sites (the commands run as the site user)", highRisk: true },
  { name: "logs:read", description: "Read and follow the access, error and PHP logs of sites (they hold visitors' IP addresses)", highRisk: false },
  { name: "mcp:use", description: "Let an AI assistant use the token through the MCP endpoint; it gets only the tools the token's other scopes allow", highRisk: false },
  { name: "metrics:read", description: "Read the Prometheus metrics endpoint", highRisk: false },
  { name: "migrations:read", description: "List uploaded CloudPanel scan reports and read their migration plans", highRisk: false },
  { name: "migrations:write", description: "Upload and delete CloudPanel scan reports", highRisk: false },
  { name: "node:install", description: "Install the Node.js LTS builds Hostashi pins from nodejs.org (downloads and unpacks them as root, checked against a fixed SHA-256)", highRisk: true },
  { name: "objectcache:read", description: "Read the object cache of sites: size, state and memory use", highRisk: false },
  { name: "objectcache:write", description: "Turn the object cache of sites on or off, flush it, and (admins and managers) change its size", highRisk: false },
  { name: "pagecache:purge", description: "Empty the page cache of sites, and nothing else (for a CMS that purges on save)", highRisk: false },
  { name: "pages:read", description: "List maintenance and parking pages and their files", highRisk: false },
  { name: "pages:write", description: "Upload, replace and delete maintenance and parking pages", highRisk: false },
  { name: "php:install", description: "Install more PHP versions from sury.org (runs apt as root with a fixed package list)", highRisk: true },
  { name: "python:install", description: "Install the CPython builds Hostashi pins from python-build-standalone (downloads and unpacks them as root, checked against a fixed SHA-256)", highRisk: true },
  { name: "services:read", description: "Read the state and restarts of the server's services and the dashboard's CPU, memory, disk and network figures", highRisk: false },
  { name: "services:write", description: "Start, stop, restart and reload the server's services where the service catalog allows it", highRisk: true },
  { name: "sites.maintenance:write", description: "Switch the maintenance mode of sites and park domains", highRisk: false },
  { name: "sites.snippets:write", description: "Change the custom nginx snippets of sites (checked against an allowlist)", highRisk: true },
  { name: "sites:delete", description: "Delete sites and their files", highRisk: true },
  { name: "sites:read", description: "List and read sites", highRisk: false },
  { name: "sites:write", description: "Create and change sites", highRisk: false },
  { name: "ssh:read", description: "List the SSH keys of sites with their fingerprints and access", highRisk: false },
  { name: "ssh:write", description: "Add, change and delete SSH keys of sites (a key with shell access is a login as the site user)", highRisk: true },
  { name: "system:read", description: "Read the server's hostname, time zone, clock, uptime and whether a reboot is pending", highRisk: false },
  { name: "system:write", description: "Change the server's time zone and hostname and reboot the server", highRisk: true },
]

const tokens = [
  { id: 4, name: "Deploy from CI", prefix: "hst_q7Lx2B", scopes: ["sites:read", "files:write", "pagecache:purge"], createdAt: day(20), expiresAt: "2027-02-20T00:00:00Z", neverExpires: false, lastUsedAt: day(0), lastUsedIp: "198.51.100.40", sites: ["blog"] },
  { id: 3, name: "Uptime monitoring", prefix: "hst_Mf09aZ", scopes: ["metrics:read"], createdAt: day(60), expiresAt: null, neverExpires: true, lastUsedAt: day(0), lastUsedIp: "203.0.113.80", sites: null },
  { id: 2, name: "hostashi CLI on laptop", prefix: "hst_Rk4pTe", scopes: ["sites:read", "sites:write", "databases:read", "backups:read", "services:read", "system:read"], createdAt: day(80), expiresAt: "2026-12-10T00:00:00Z", neverExpires: false, lastUsedAt: day(3), lastUsedIp: "203.0.113.24", sites: null },
  { id: 1, name: "Old script", prefix: "hst_Zp1cVb", scopes: ["sites:read"], createdAt: day(200), expiresAt: "2027-05-01T00:00:00Z", neverExpires: false, lastUsedAt: day(150), lastUsedIp: "203.0.113.24", revokedAt: day(120), sites: null },
];

const gitBase = {
  configured: false, url: "", branch: "main", deployDir: "htdocs", shared: [], commands: [], keep: 5, buildTimeoutMinutes: 15, submodules: false,
  auth: "none", tokenUser: "", hasToken: false, publicKey: "", hostKey: "", hostKeyFingerprint: "", webhook: false, webhookPath: "", updatedAt: "",
};

const git = {
  app: {
    ...gitBase,
    configured: true,
    url: "git@github.com:example/app.git",
    shared: [".env", "uploads"],
    commands: ["npm ci", "npm run build"],
    auth: "ssh",
    publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK8qX2mJt0vYz3cN5wR7uE1hB4dF6gL9pS2aQ8xV0nMc hostashi-app",
    hostKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl",
    hostKeyFingerprint: "SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU",
    webhook: true,
    webhookPath: "/api/v1/hooks/deploy/3f9c2a7e1b5d48c6a0e9f7b2d4c61a8e",
    updatedAt: day(3),
  },
};

const at = (d, h, m) => new Date(Date.UTC(2026, 10, 22 - d, h, m)).toISOString();

const deploys = {
  app: [
    { id: 34, number: 24, release: "34", releaseNumber: 24, kind: "deploy", source: "webhook", commit: "9b1e4c7a2f6d3e8b5a0c1d2e3f4a5b6c7d8e9f01", author: "Alex", message: "Show the order date in the list", state: "succeeded", error: "", createdAt: at(0, 9, 41), startedAt: at(0, 9, 41), finishedAt: at(0, 9, 43) },
    { id: 33, number: 23, release: "33", releaseNumber: 23, kind: "deploy", source: "webhook", commit: "4d2a9e1c7b3f5a8e6d0c2b4a6e8f1a3c5e7b9d02", author: "Alex", message: "Update dependencies", state: "failed", error: "a step of the deploy failed", createdAt: at(1, 16, 5), startedAt: at(1, 16, 5), finishedAt: at(1, 16, 7) },
    { id: 32, number: 22, release: "32", releaseNumber: 22, kind: "deploy", source: "panel", commit: "e7c3b1a9d5f2e8c4a6b0d2f4e6a8c1b3d5f7e9a3", author: "Kim", message: "New start page", state: "succeeded", error: "", createdAt: at(4, 11, 20), startedAt: at(4, 11, 20), finishedAt: at(4, 11, 22) },
    { id: 31, number: 21, release: "31", releaseNumber: 21, kind: "deploy", source: "api", commit: "1a3c5e7b9d2f4a6c8e0b2d4f6a8c0e2b4d6f8a04", author: "Kim", message: "First version", state: "succeeded", error: "", createdAt: at(9, 8, 2), startedAt: at(9, 8, 2), finishedAt: at(9, 8, 5) },
    // Cleaned up: more releases than the site keeps.
    { id: 30, number: 20, release: "30", releaseNumber: 20, kind: "deploy", source: "api", commit: "c5e7b9d2f4a6c8e0b2d4f6a8c0e2b4d6f8a01a35", author: "Kim", message: "Prototype", state: "succeeded", error: "", createdAt: at(12, 14, 30), startedAt: at(12, 14, 30), finishedAt: at(12, 14, 33), releaseRemoved: true },
    // A long history: the card lists the newest five and opens older ones on request.
    ...Array.from({ length: 19 }, (_, i) => {
      const n = 19 - i;
      const day = 13 + i * 2;
      return { id: n, number: n, release: String(n), releaseNumber: n, kind: "deploy", source: "webhook", commit: n.toString(16).padStart(2, "0").repeat(20), author: "Alex", message: "Change " + n, state: "succeeded", error: "", createdAt: at(day, 10, 0), startedAt: at(day, 10, 0), finishedAt: at(day, 10, 2), releaseRemoved: true };
    }),
  ],
};

const deployLogText = [
  "Fetching main from git@github.com:example/app.git",
  "Commit 9b1e4c7 by Alex: Show the order date in the list",
  "Wrote 214 files to .deploy/releases/34",
  "Linked shared paths: .env uploads",
  "$ npm ci",
  "added 312 packages in 9s",
  "$ npm run build",
  "> app@1.4.0 build",
  "> vite build",
  "✓ 87 modules transformed.",
  "dist/index.html  0.62 kB",
  "✓ built in 2.31s",
  "",
].join("\n");

const sha = (c) => c.repeat(64);

const compared = {
  only: false,
  skipped: 0,
  items: [
    { plugin: "", version: "6.9.1", state: "compared" },
    ...["akismet", "contact-form-7", "redis-cache", "wordpress-seo"].map((plugin) => ({ plugin, version: "5.6", state: "compared" })),
    { plugin: "pro-gallery", version: "7.0.2", state: "unknown" },
    { plugin: "blog-tools", version: "", state: "noversion" },
  ],
};

// The malware scan of blog: a changed file of WordPress and one in the
// uploads flagged last night, one in the quarantine, a false positive and a
// file that is gone (ADR-0064, ADR-0103).
const siteScan = {
  engine: "on",
  schedule: "weekly",
  nextScheduled: "2026-11-27T02:37:00Z",
  waitingForOther: false,
  wordpress: true,
  runs: [
    { id: 9, source: "schedule", state: "succeeded", error: "", found: 4, newFound: 2, dropped: 0, createdAt: at(0, 1, 37), startedAt: at(0, 1, 37), finishedAt: at(0, 1, 44), wordpress: compared },
    { id: 8, source: "panel", state: "succeeded", error: "", found: 2, newFound: 2, dropped: 0, createdAt: at(2, 14, 3), startedAt: at(2, 14, 3), finishedAt: at(2, 14, 9) },
    { id: 7, source: "schedule", state: "succeeded", error: "", found: 0, newFound: 0, dropped: 0, createdAt: at(7, 1, 37), startedAt: at(7, 1, 37), finishedAt: at(7, 1, 43) },
  ],
  findings: [
    { id: 22, path: "htdocs/wp-includes/load.php", signature: "Hostashi.WordPress.Modified", sha256: sha("5"), size: 57_104, state: "open", firstSeen: at(0, 1, 44), lastSeen: at(0, 1, 44), decidedAt: "", original: false },
    { id: 21, path: "htdocs/wp-includes/cache-old.php", signature: "Hostashi.WordPress.Added", sha256: sha("4"), size: 18_432, state: "open", firstSeen: at(0, 1, 44), lastSeen: at(0, 1, 44), decidedAt: "", original: false },
    { id: 18, path: "htdocs/wp-content/plugins/old-gallery/upload.php", signature: "Php.Malware.Mailer-6", sha256: sha("7"), size: 5_210, state: "quarantined", firstSeen: at(2, 14, 9), lastSeen: at(2, 14, 9), decidedAt: at(2, 14, 30), original: false },
    { id: 17, path: "htdocs/tools/eicar-test.txt", signature: "Eicar-Signature", sha256: sha("2"), size: 68, state: "ignored", firstSeen: at(2, 14, 9), lastSeen: at(0, 1, 44), decidedAt: at(2, 14, 31), original: false },
    { id: 12, path: "htdocs/tmp/x.php", signature: "Php.Trojan.Agent-1", sha256: sha("9"), size: 912, state: "gone", firstSeen: at(14, 1, 40), lastSeen: at(14, 1, 40), decidedAt: "", original: false },
  ],
};

const me = { username: "kim", role: "admin", secondFactor: true, secondFactorRequired: true, clientIp: "203.0.113.24" };

const homeFiles = [
  { name: ".ssh", type: "dir", size: 4096, modified: day(30), mode: "0700" },
  { name: "htdocs", type: "dir", size: 4096, modified: day(1), mode: "0755" },
  { name: "logs", type: "dir", size: 4096, modified: day(0), mode: "0755" },
  { name: "backup.tar.gz", type: "file", size: 48_000_000, modified: day(3), mode: "0600" },
];

// A WordPress upload folder with images for the file manager's preview.
export const uploadsPath = "htdocs/wp-content/uploads/2026/12";
const uploadFiles = [
  { name: "team-photo.png", type: "file", size: 412_604, modified: day(0), mode: "0644" },
  { name: "logo.svg", type: "file", size: 1_284, modified: day(2), mode: "0644" },
  { name: "brochure.pdf", type: "file", size: 2_310_442, modified: day(4), mode: "0644" },
];

// Application profiles (ADR-0069), as GET /api/v1/profiles lists them.
const wpRules = { configFiles: true, noPhpDirs: ["wp-content/uploads"], denyFiles: ["xmlrpc.php", "readme.html"], limitFiles: ["wp-login.php"] };
const wpChecklist = ["xmlrpc.php is blocked; allow it in the hardening settings if an app or plugin needs it.", "wp-login.php is rate limited per address."];
// The server block preview of blog (ADR-0069), as web.Preview renders it
// for its WordPress rules.
const serverBlock = String.raw`# Preview of the server block of site blog (read only).
# Paths below /placeholder are placeholders; the server uses its own.

# Generated by hostashi for site blog. Do not edit.

# Rate limit of the site's hardening rules (ADR-0017): per client address.
limit_req_zone $binary_remote_addr zone=hostashi_limit_626c6f67:1m rate=12r/m;
server {
    listen 80;
    listen [::]:80;
    listen unix:/placeholder/run/control.sock;
    server_name blog.example.com;
    access_log /placeholder/log/blog/access.log;
    access_log /placeholder/log/blog/traffic.log hostashi_traffic buffer=32k flush=5s;
    error_log /placeholder/log/blog/error.log warn;

    # HTTP-01 challenges of the panel's ACME client.
    location ^~ /.well-known/acme-challenge/ {
        root /placeholder/acme;
        default_type text/plain;
        try_files $uri =404;
    }

    # Health check of the agent after a reload, only through its Unix socket.
    # It never reaches the site's application, so a broken application does
    # not block configuration changes of other sites.
    location = /.hostashi/health {
        if ($remote_addr != "unix:") {
            return 404;
        }
        access_log off;
        default_type text/plain;
        return 200 "blog";
    }

    location / {
        return 301 https://$host$request_uri;
    }
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    http2 on;
    server_name blog.example.com;
    access_log /placeholder/log/blog/access.log;
    access_log /placeholder/log/blog/traffic.log hostashi_traffic buffer=32k flush=5s;
    error_log /placeholder/log/blog/error.log warn;
    ssl_certificate /placeholder/certs/blog/fullchain.pem;
    ssl_certificate_key /placeholder/certs/blog/privkey.pem;
    # Headers here apply to every response of the site (ADR-0056); a
    # location with its own add_header repeats them.
    add_header Strict-Transport-Security "max-age=31536000" always;
    root /placeholder/home/blog/htdocs;
    # Follows the site's post_max_size (ADR-0049).
    client_max_body_size 64m;

    # Hidden files stay hidden, except /.well-known (RFC 8615).
    location ~ /\.(?!well-known/) {
        return 404;
    }

    # Dumps, backups, logs, databases, keys and editor copies are never served (ADR-0017).
    location ~* "(?:\.sql|\.sql\.gz|\.sql\.bz2|\.sql\.xz|\.sql\.zst|\.dump|\.bak|\.backup|\.old|\.orig|\.save|\.swp|\.swo|~|\.log|\.env|\.ini|\.sqlite|\.sqlite3|\.db|\.pem|\.key|\.p12|\.pfx)$" {
        return 404;
    }

    # Blocked file endings (ADR-0017 Addendum 2).
    location ~* "(?:\.sh|\.zip)$" {
        return 404;
    }

    # PHP never runs in these folders (ADR-0017).
    location ~* "^/(?:wp-content/uploads)/.*\.(?:php|phtml|phar)$" {
        return 404;
    }

    location = /readme.html {
        return 404;
    }

    # At most 12 requests per minute per address (ADR-0017).
    location = /wp-login.php {
        limit_req zone=hostashi_limit_626c6f67 burst=10 nodelay;
        limit_req_status 429;
        try_files $fastcgi_script_name =404;
        fastcgi_pass unix:/placeholder/php/blog.sock;
        fastcgi_index index.php;
        fastcgi_param SCRIPT_FILENAME $realpath_root$fastcgi_script_name;
        fastcgi_param DOCUMENT_ROOT $realpath_root;
        fastcgi_param SCRIPT_NAME $fastcgi_script_name;
        fastcgi_param QUERY_STRING $query_string;
        fastcgi_param REQUEST_METHOD $request_method;
        fastcgi_param CONTENT_TYPE $content_type;
        fastcgi_param CONTENT_LENGTH $content_length;
        fastcgi_param REQUEST_URI $request_uri;
        fastcgi_param DOCUMENT_URI $document_uri;
        fastcgi_param SERVER_PROTOCOL $server_protocol;
        fastcgi_param REQUEST_SCHEME $scheme;
        fastcgi_param HTTPS $https if_not_empty;
        fastcgi_param GATEWAY_INTERFACE CGI/1.1;
        fastcgi_param SERVER_SOFTWARE nginx;
        fastcgi_param REMOTE_ADDR $remote_addr;
        fastcgi_param REMOTE_PORT $remote_port;
        fastcgi_param SERVER_ADDR $server_addr;
        fastcgi_param SERVER_PORT $server_port;
        fastcgi_param SERVER_NAME $server_name;
        # HTTP/3 requests have no Host header for nginx to pass on.
        fastcgi_param HTTP_HOST $host;
        fastcgi_param REDIRECT_STATUS 200;
        # httpoxy: never pass a client's Proxy header on as HTTP_PROXY.
        fastcgi_param HTTP_PROXY "";
        # Follows the site's max_execution_time (ADR-0049).
        fastcgi_read_timeout 70s;
    }
    index index.php index.html index.htm;

    location / {
        try_files $uri $uri/ /index.php$is_args$args;
    }

    location ~ \.php$ {
        try_files $fastcgi_script_name =404;
        fastcgi_pass unix:/placeholder/php/blog.sock;
        fastcgi_index index.php;
        fastcgi_param SCRIPT_FILENAME $realpath_root$fastcgi_script_name;
        fastcgi_param DOCUMENT_ROOT $realpath_root;
        fastcgi_param SCRIPT_NAME $fastcgi_script_name;
        fastcgi_param QUERY_STRING $query_string;
        fastcgi_param REQUEST_METHOD $request_method;
        fastcgi_param CONTENT_TYPE $content_type;
        fastcgi_param CONTENT_LENGTH $content_length;
        fastcgi_param REQUEST_URI $request_uri;
        fastcgi_param DOCUMENT_URI $document_uri;
        fastcgi_param SERVER_PROTOCOL $server_protocol;
        fastcgi_param REQUEST_SCHEME $scheme;
        fastcgi_param HTTPS $https if_not_empty;
        fastcgi_param GATEWAY_INTERFACE CGI/1.1;
        fastcgi_param SERVER_SOFTWARE nginx;
        fastcgi_param REMOTE_ADDR $remote_addr;
        fastcgi_param REMOTE_PORT $remote_port;
        fastcgi_param SERVER_ADDR $server_addr;
        fastcgi_param SERVER_PORT $server_port;
        fastcgi_param SERVER_NAME $server_name;
        # HTTP/3 requests have no Host header for nginx to pass on.
        fastcgi_param HTTP_HOST $host;
        fastcgi_param REDIRECT_STATUS 200;
        # httpoxy: never pass a client's Proxy header on as HTTP_PROXY.
        fastcgi_param HTTP_PROXY "";
        # Follows the site's max_execution_time (ADR-0049).
        fastcgi_read_timeout 70s;
    }
}

# www redirect (ADR-0065): www.blog.example.com goes to blog.example.com.
server {
    listen 80;
    listen [::]:80;
    server_name www.blog.example.com;
    access_log /placeholder/log/blog/access.log;
    access_log /placeholder/log/blog/traffic.log hostashi_traffic buffer=32k flush=5s;
    error_log /placeholder/log/blog/error.log warn;

    location ^~ /.well-known/acme-challenge/ {
        root /placeholder/acme;
        default_type text/plain;
        try_files $uri =404;
    }

    location / {
        return 301 https://blog.example.com$request_uri;
    }
}

server {
    listen 443 ssl;
    listen [::]:443 ssl;
    http2 on;
    server_name www.blog.example.com;
    access_log /placeholder/log/blog/access.log;
    access_log /placeholder/log/blog/traffic.log hostashi_traffic buffer=32k flush=5s;
    error_log /placeholder/log/blog/error.log warn;
    ssl_certificate /placeholder/certs/blog/fullchain.pem;
    ssl_certificate_key /placeholder/certs/blog/privkey.pem;
    add_header Strict-Transport-Security "max-age=31536000" always;

    location / {
        return 301 https://blog.example.com$request_uri;
    }
}
`;
const profileList = [
  { name: "static", title: "Static site", type: "static", hardening: { configFiles: true }, builtin: true },
  { name: "php", title: "Generic PHP", type: "php", hardening: { configFiles: true }, pageCache: "php", builtin: true },
  { name: "wordpress", title: "WordPress", type: "php", minPhp: "7.4", hardening: wpRules, pageCache: "wordpress", checklist: wpChecklist, builtin: true },
  { name: "woocommerce", title: "WooCommerce", type: "php", minPhp: "7.4", hardening: wpRules, pageCache: "woocommerce", checklist: wpChecklist, builtin: true },
  { name: "laravel", title: "Laravel", type: "php", minPhp: "8.2", webDir: "public", hardening: { configFiles: true }, builtin: true },
  { name: "symfony", title: "Symfony", type: "php", minPhp: "8.2", webDir: "public", hardening: { configFiles: true }, builtin: true },
  { name: "shopware6", title: "Shopware 6", type: "php", minPhp: "8.2", webDir: "public", hardening: { configFiles: true }, builtin: true },
  { name: "typo3", title: "TYPO3", type: "php", minPhp: "8.2", webDir: "public", hardening: { configFiles: true, noPhpDirs: ["fileadmin", "typo3temp"] }, builtin: true },
  { name: "drupal", title: "Drupal", type: "php", minPhp: "8.3", webDir: "web", hardening: { configFiles: true, noPhpDirs: ["sites/default/files"] }, builtin: true },
  // An own profile: a copy of WordPress that also blocks shell scripts and
  // zip archives by their ending.
  {
    name: "agency-wp",
    title: "Agency WordPress",
    type: "php",
    minPhp: "8.2",
    hardening: { ...wpRules, denyExtensions: [".sh", ".zip"] },
    pageCache: "wordpress",
    checklist: ["Install the agency's plugin set from the shared repository."],
    builtin: false,
  },
];
const allProfiles = {
  profiles: profileList,
  configFileSuffixes: [".sql", ".sql.gz", ".sql.bz2", ".sql.xz", ".sql.zst", ".dump", ".bak", ".backup", ".old", ".orig", ".save", ".swp", ".swo", "~", ".log", ".env", ".ini", ".sqlite", ".sqlite3", ".db", ".pem", ".key", ".p12", ".pfx"],
  limitPerMinute: 12,
  limitBurst: 10,
  maxPaths: 20,
  aiCrawlerAgents: ["GPTBot", "OAI-SearchBot", "ChatGPT-User", "ClaudeBot", "Claude-User", "Claude-SearchBot", "anthropic-ai", "PerplexityBot", "Perplexity-User", "CCBot", "Bytespider", "Amazonbot", "meta-externalagent", "meta-externalfetcher", "cohere-ai", "Diffbot", "DuckAssistBot", "MistralAI-User", "YouBot"],
  aiCrawlerPerMinute: 60,
  aiCrawlerBurst: 10,
};
const profileChoices = {
  profiles: profileList.filter((p) => p.type === "php"),
  configFileSuffixes: [".sql", ".sql.gz", ".sql.bz2", ".sql.xz", ".sql.zst", ".dump", ".bak", ".backup", ".old", ".orig", ".save", ".swp", ".swo", "~", ".log", ".env", ".ini", ".sqlite", ".sqlite3", ".db", ".pem", ".key", ".p12", ".pfx"],
  limitPerMinute: 12,
  limitBurst: 10,
  maxPaths: 20,
  aiCrawlerAgents: ["GPTBot", "OAI-SearchBot", "ChatGPT-User", "ClaudeBot", "Claude-User", "Claude-SearchBot", "anthropic-ai", "PerplexityBot", "Perplexity-User", "CCBot", "Bytespider", "Amazonbot", "meta-externalagent", "meta-externalfetcher", "cohere-ai", "Diffbot", "DuckAssistBot", "MistralAI-User", "YouBot"],
  aiCrawlerPerMinute: 60,
  aiCrawlerBurst: 10,
};

// Cron jobs of blog: WP-Cron every 5 minutes and a nightly export that
// writes some output (ADR-0028 Addendum 1). Times are Unix seconds.
const unix = (d, h = 0, min = 0) => Date.UTC(2026, 10, 22 - d, h, min) / 1000;
const cronJobs = [
  {
    id: 1, schedule: "*/5 * * * *", command: "php htdocs/wp-cron.php", timeoutSec: 0, nice: null, paused: false, createdAt: unix(9), updatedAt: unix(9),
    status: { running: false, result: "success", exitStatus: 0, lastStart: unix(0, 16, 55), lastEnd: unix(0, 16, 55) + 2, next: unix(0, 17, 0) },
  },
  {
    id: 2, schedule: "@daily", command: "php htdocs/wp-content/export.php --since=yesterday", timeoutSec: 0, nice: null, paused: false, createdAt: unix(9), updatedAt: unix(9),
    status: { running: false, result: "exit-code", exitStatus: 1, lastStart: unix(0), lastEnd: unix(0) + 14, next: unix(-1) },
  },
];
// The real cron of the WordPress site shop (ADR-0080), kept by the panel.
const shopCron = [
  {
    id: 4, schedule: "*/5 * * * *", command: "wp cron event run --due-now --quiet --path=htdocs", timeoutSec: 0, nice: null, paused: false, managed: "wordpress",
    createdAt: unix(9), updatedAt: unix(9),
    status: { running: false, result: "success", exitStatus: 0, lastStart: unix(0, 16, 55), lastEnd: unix(0, 16, 55) + 3, next: unix(0, 17, 0) },
  },
];
// The scheduler of the TYPO3 of news (ADR-0102), kept by the panel.
const newsCron = [{ ...shopCron[0], id: 9, command: "/usr/bin/php8.4 htdocs/vendor/bin/typo3 scheduler:run --no-interaction", managed: "typo3" }];
const cronOutputs = {
  1: { ran: true, lines: [], truncated: false },
  2: {
    ran: true,
    truncated: false,
    lines: [
      "Exporting orders since 2026-11-21 …",
      "  143 orders, 512 line items",
      "Writing exports/orders-2026-11-21.csv",
      "PHP Warning:  fopen(exports/orders-2026-11-21.csv): Failed to open stream: No such file or directory in /home/blog/htdocs/wp-content/export.php on line 88",
      "Export failed: cannot write exports/orders-2026-11-21.csv",
    ],
  },
};

// The last runs of the jobs (ADR-0028 Addendum 2), newest first: WP-Cron
// every 5 minutes, the export nightly with one earlier failure.
const runId = (job, i) => (String(job) + String(i)).padStart(32, "0");
const cronRuns = {
  1: Array.from({ length: 10 }, (_, i) => {
    const start = unix(0, 16, 55) - i * 300;
    return { id: runId(1, i), start, end: start + 2, running: false, result: "success", exitStatus: 0 };
  }),
  2: Array.from({ length: 10 }, (_, i) => {
    const start = unix(i);
    const failed = i === 0 || i === 4;
    return { id: runId(2, i), start, end: start + (failed ? 14 : 61 + i), running: false, result: failed ? "exit-code" : "success", exitStatus: failed ? 1 : 0 };
  }),
};
const cronRunOutput = (job, run) =>
  job === "2" && run !== runId(2, 0) && run !== runId(2, 4)
    ? { ran: true, truncated: false, lines: ["Exporting orders since the day before …", "  128 orders, 470 line items", "Writing exports/orders.csv", "Done."] }
    : cronOutputs[job];

// DNS accounts for DNS-01 certificates (ADR-0076).
const dnsProviders = [
  { id: "cloudflare", name: "Cloudflare", fields: [{ name: "apiToken", label: "API token", secret: true, optional: false }], hint: "An API token with Zone: Read and DNS: Edit on the needed zones only, never the global API key." },
  { id: "hetzner", name: "Hetzner", fields: [{ name: "apiToken", label: "API token (Hetzner Cloud)", secret: true, optional: false }], hint: "A read/write token of a separate Hetzner Cloud project that holds only DNS zones: a token of a project with servers can delete them." },
  {
    id: "inwx",
    name: "INWX",
    fields: [
      { name: "username", label: "Username", secret: false, optional: false },
      { name: "password", label: "Password", secret: true, optional: false },
      { name: "sharedSecret", label: "Two-factor shared secret", secret: true, optional: true },
    ],
    hint: "A sub-user with DNS rights only, if your account offers one.",
  },
];
const dnsAccounts = [
  { id: 1, label: "INWX main", provider: "inwx", zones: ["example.com", "acme.example.net"], settings: { username: "hostashi-dns" }, state: "ok", checkedAt: day(0), createdAt: day(5), updatedAt: day(0) },
  { id: 2, label: "Customer Cloudflare", provider: "cloudflare", zones: ["mueller-shop.example"], settings: {}, state: "error", lastError: "mueller-shop.example: 403 Forbidden: the token lacks Zone:DNS:Edit", checkedAt: day(1), createdAt: day(2), updatedAt: day(1) },
  { id: 3, label: "Hetzner", provider: "hetzner", zones: ["example.org"], settings: {}, state: "unchecked", createdAt: day(0), updatedAt: day(0) },
];

// The services of the server and the sites (ADR-0052).
const serviceRows = [
  { id: "nginx", unit: "nginx.service", installed: true, active: "active", sub: "running", memoryBytes: 50331648, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "restart", "reload"], restarts24h: 0 },
  { id: "mariadb", unit: "mariadb.service", installed: true, active: "active", sub: "running", memoryBytes: 432013312, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "stop", "restart"], confirm: ["stop"], restarts24h: 0 },
  { id: "ssh", unit: "ssh.service", installed: true, active: "active", sub: "running", memoryBytes: 9437184, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["reload"], restarts24h: 0 },
  { id: "fail2ban", unit: "fail2ban.service", installed: true, active: "active", sub: "running", memoryBytes: 32505856, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "stop", "restart", "reload"], restarts24h: 0 },
  { id: "firewall", unit: "hostashi-firewall.service", installed: true, active: "active", sub: "exited", memoryBytes: 0, memoryKnown: false, activeSince: day(6), startedAt: day(6), actions: ["reload"], restarts24h: 0 },
  { id: "adminer", unit: "hostashi-adminer.service", installed: true, active: "active", sub: "running", memoryBytes: 23068672, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "stop", "restart"], restarts24h: 0 },
  { id: "freshclam", unit: "clamav-freshclam.service", installed: true, active: "active", sub: "running", memoryBytes: 14680064, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "restart"], restarts24h: 0 },
  { id: "clamd", unit: "clamav-daemon.service", installed: true, active: "active", sub: "running", memoryBytes: 1237319680, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "restart"], restarts24h: 0 },
  { id: "clamonacc", unit: "clamav-clamonacc.service", installed: true, active: "active", sub: "running", memoryBytes: 12582912, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "restart"], restarts24h: 0 },
  { id: "panel", unit: "hostashi.service", installed: true, active: "active", sub: "running", memoryBytes: 39845888, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: [], restarts24h: 0 },
  { id: "agent", unit: "hostashi-agent.service", installed: true, active: "active", sub: "running", memoryBytes: 28311552, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: [], restarts24h: 0 },
  { id: "php", site: "blog", unit: "hostashi-php-8.3@blog.service", installed: true, active: "active", sub: "running", memoryBytes: 67108864, memoryKnown: true, activeSince: day(6), startedAt: day(6), actions: ["start", "restart", "reload"], restarts24h: 0 },
  { id: "php", site: "staging", unit: "hostashi-php-8.3@staging.service", installed: true, active: "inactive", sub: "dead", onDemand: true, actions: ["start", "restart", "reload"], restarts24h: 0 },
  { id: "node", site: "app", unit: "hostashi-node@app.service", installed: true, active: "active", sub: "running", memoryBytes: 88080384, memoryKnown: true, activeSince: day(2), startedAt: day(2), actions: ["start", "stop", "restart"], restarts24h: 0 },
  { id: "python", site: "api", unit: "hostashi-python@api.service", installed: true, active: "inactive", sub: "dead", actions: ["start", "stop", "restart"], restarts24h: 0 },
];

// Email from PHP (ADR-0097).
const dkimRSA = "v=DKIM1; k=rsa; p=MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAwq3XkW8fJ0Zp1sH7bQn2vT9yLcR4mE6aU5dG8kF3jN0oY2iP7rS1tV4wX9zA3bC6eD8fG1hJ4kL7mN0pQ3rS6tU9vW2xY5zA8bC1dE4fG7hJ0kL3mN6pQ9rS2tU5vW8xY1zA4bC7dE0fG3hJ6kL9mN2pQ5rS8tU1vW4xY7zA0bC3dE6fG9hJ2kL5mN8pQ1rS4tU7vW0xY3zA6bC9dE2fG5hJ8kL1mN4pQ7rS0tU3vW6xY9zA2bC5dE8fG1hJ4kL7mN0pQ3rS6tU9vW2xY5zA8bC1dE4fG7hJ0kL3mQIDAQAB";
function siteMail(site) {
  const on = site === "shop";
  return {
    enabled: on,
    paused: false,
    sender: "wordpress@" + site + ".example.com",
    perHour: 100,
    perDay: 500,
    domains: on ? [site + ".example.com", "www." + site + ".example.com", "example-company.com"] : [site + ".example.com", "www." + site + ".example.com"],
    sentHour: on ? 12 : 0,
    sentDay: on ? 87 : 0,
    records: on ? [{ name: "hostashi._domainkey.shop.example.com", value: dkimRSA }] : [],
    senderDomains: on
      ? [
          { domain: "example-company.com", verified: true, verifiedAt: "2026-12-09T15:20:00Z", createdAt: "2026-12-09T15:12:00Z", record: { name: "hostashi._domainkey.example-company.com", value: dkimRSA } },
          { domain: "newsletter.example.org", verified: false, createdAt: "2026-12-09T17:40:00Z", record: { name: "hostashi._domainkey.newsletter.example.org", value: dkimRSA } },
        ]
      : [],
    engine: { state: "on", firewall: true, running: true },
    updatedAt: on ? "2026-12-09T15:10:00Z" : undefined,
  };
}
const shopMailDNS = [
  { kind: "dkim", name: "hostashi._domainkey.shop.example.com", want: dkimRSA, found: [dkimRSA], status: "ok" },
  { kind: "spf", name: "shop.example.com", want: "v=spf1 ip4:203.0.113.10 ip6:2001:db8::10 include:_spf.mailhost.example ~all", found: ["v=spf1 include:_spf.mailhost.example ~all"], status: "unknown" },
  { kind: "dmarc", name: "_dmarc.shop.example.com", want: "v=DMARC1; p=none", found: [], status: "missing" },
];
const shopMailLog = [
  { id: 41, at: "2026-12-09T17:52:00Z", sender: "wordpress@shop.example.com", recipients: "anna@example.org", count: 1, size: 4120, messageId: "<a1@shop.example.com>", result: "sent" },
  { id: 40, at: "2026-12-09T17:31:00Z", sender: "wordpress@shop.example.com", recipients: "orders@shop.example.com,ben@example.net", count: 2, size: 18200, messageId: "<a2@shop.example.com>", result: "sent" },
  { id: 39, at: "2026-12-09T16:05:00Z", sender: "", recipients: "", count: 0, size: 900, messageId: "", result: "refused", reason: "the message has no recipients" },
];

// Notes per site (ADR-0099): the shop has both, the blog only an agency
// note, the other sites none.
const notes = {
  shop: {
    internal: {
      body: "Customer: Müller Handels GmbH, contact Jana Müller (jana.mueller@example.com, +49 30 1234567).\nContract: hosting + maintenance until 2027-06-30, invoices go to buchhaltung@example.com.\nAsk Jana before WooCommerce major updates: the payment plugin is custom.\nTicket history: https://support.example.com/customers/mueller",
      updatedAt: "2026-11-20T14:12:00Z",
      updatedBy: "kim",
    },
    agency: {
      body: "Child theme \"storefront-mueller\" in wp-content/themes, built by Pixelwerk.\nStaging: staging-shop.example.com, deploy after approval by Jana.",
      updatedAt: "2026-11-21T09:30:00Z",
      updatedBy: "pixelwerk",
    },
  },
  blog: { agency: { body: "Newsletter form posts to the CRM, see https://crm.example.com/forms/12.", updatedAt: "2026-11-18T16:05:00Z", updatedBy: "pixelwerk" } },
};
const noteOf = (site, kind) => ({ kind, body: "", maxLength: 10000, ...notes[site]?.[kind] });
const noteHead = (body) => {
  const line = body.split("\n")[0];
  return line.length > 120 ? line.slice(0, 120).trim() + "…" : line;
};
// The marks of the site list carry the start of each note.
const siteMarks = () =>
  Object.fromEntries(
    Object.entries(notes).map(([name, kinds]) => [name, { openFindings: 0, cloneOf: "", staging: false, notes: Object.fromEntries(Object.entries(kinds).map(([k, n]) => [k, noteHead(n.body)])) }]),
  );

// The audit log of a busy day: a deploy hook, an agency purging its
// page cache with an API token, an admin changing settings, a burst of
// downloads and a failed login.
const auditTokenDetail = { apiToken: "shop deploy", apiTokenId: "5", via: "token" };
const auditV6 = "2001:db8:8c11:e200:8003:284f:64cb:3518";
export const auditEntries = [
  { id: 60, at: "2026-11-22T17:51:53Z", userId: null, actor: "", action: "site.deploy", target: "docs", detail: { branch: "main", id: "197", number: "31", source: "webhook" }, ip: "192.0.2.73", diff: {} },
  { id: 59, at: "2026-11-22T17:40:12Z", userId: 1, actor: "kim", action: "settings.site_disk_warnings", target: "", detail: { critical: "99", enabled: "true", mail: "100", warning: "95", ip: "203.0.113.24" }, ip: "203.0.113.24", diff: { critical: { old: "95", new: "99" }, mail: { old: "90", new: "100" }, warning: { old: "80", new: "95" } } },
  { id: 58, at: "2026-11-22T17:39:41Z", userId: 1, actor: "kim", action: "login", target: "kim", detail: { method: "passkey", ip: "203.0.113.24" }, ip: "203.0.113.24", diff: {} },
  { id: 57, at: "2026-11-22T17:12:02Z", userId: null, actor: "", action: "login.failed", target: "admin", detail: { reason: "password" }, ip: "198.51.100.200", diff: {} },
  { id: 56, at: "2026-11-22T12:02:53Z", userId: 4, actor: "pixelwerk", action: "site.pagecache.purge", target: "shop", detail: auditTokenDetail, ip: "2001:db8:f700:b100:14dc:355f:ad70:1adb", diff: {} },
  { id: 55, at: "2026-11-22T12:02:37Z", userId: 4, actor: "pixelwerk", action: "site.pagecache.purge", target: "shop", detail: auditTokenDetail, ip: "2001:db8:f700:b100:14dc:355f:ad70:1adb", diff: {} },
  { id: 54, at: "2026-11-22T09:55:07Z", userId: 4, actor: "pixelwerk", action: "site.pagecache.purge", target: "shop", detail: auditTokenDetail, ip: "2001:db8:f700:b100:14dc:355f:ad70:1adb", diff: {} },
  { id: 53, at: "2026-11-22T08:20:00Z", userId: 1, actor: "kim", action: "site.php_settings.set", target: "blog", detail: { tool: "set_site_php_settings", via: "mcp", apiToken: "Claude", apiTokenId: "2" }, ip: auditV6, diff: { memory_limit: { old: "256M", new: "512M" } } },
  { id: 52, at: "2026-11-21T22:50:38Z", userId: 1, actor: "kim", action: "settings.mail", target: "mail.example.com", detail: { from: "noreply@example.com", password: "kept", port: "465", tls: "tls", username: "panel@example.com" }, ip: auditV6, diff: { replyTo: { old: "", new: "support@example.com" } } },
  ...Array.from({ length: 9 }, (_, i) => ({ id: 51 - i, at: `2026-11-21T11:08:${String(56 - i * 5).padStart(2, "0")}Z`, userId: 1, actor: "kim", action: "files.download", target: "blog", detail: { path: "htdocs/wp-content/uploads/logo.svg" }, ip: auditV6, diff: {} })),
  { id: 42, at: "2026-11-21T10:30:00Z", userId: 1, actor: "kim", action: "site.create", target: "docs", detail: { type: "static", domain: "docs.example.com" }, ip: auditV6, diff: {} },
  { id: 41, at: "2026-11-20T16:05:00Z", userId: null, actor: "lena", action: "user.delete", target: "lena", detail: { bulk: "q3Zr8wVb2kTn5yXc7pLm1A" }, ip: "203.0.113.24", diff: {} },
  { id: 40, at: "2026-11-20T03:00:00Z", userId: null, actor: "", action: "backup.site.run", target: "shop", detail: { source: "schedule" }, ip: "", diff: {} },
];
export const auditActionNames = [...new Set(auditEntries.map((e) => e.action))].sort();

const routes = [
  ["GET", /^\/sites\/([^/]+)\/notes\/(internal|agency)$/, (m) => noteOf(m[1], m[2])],
  ["GET", /^\/audit$/, () => ({ entries: auditEntries, next: "39" })],
  ["GET", /^\/audit\/actions$/, () => ({ actions: auditActionNames })],
  ["GET", /^\/sites\/intranet\/snippets$/, () => ({
    server: "location /ws/ {\n    proxy_pass http://10.0.0.5:8080;\n    proxy_read_timeout 1h;\n}\n",
    root: "proxy_read_timeout 120s;\n",
    updatedAt: "2026-12-01T15:40:00Z",
  })],
  ["GET", /^\/sites\/blog\/snippets$/, () => ({ server: "", root: "", updatedAt: "2026-11-19T08:00:00Z" })],
  ["GET", /^\/sites\/blog\/ssh-keys$/, () => ({
    keys: [
      { id: 1, label: "kim laptop", access: "shell", public: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl kim@laptop", fingerprint: "SHA256:q3mJt0vYz3cN5wR7uE1hB4dF6gL9pS2aQ8xV0nMcK1o", createdAt: unix(40), updatedAt: unix(40) },
      { id: 2, label: "deploy (GitHub Actions)", access: "sftp", public: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK8qX2mJt0vYz3cN5wR7uE1hB4dF6gL9pS2aQ8xV0nMc deploy", fingerprint: "SHA256:Zx8kQ2mN5pL7aB3cD9eF1gH4iJ6kL0mN2oP5qR8sT1u", createdAt: unix(12), updatedAt: unix(12) },
      { id: 3, label: "old agency key", access: "sftp", public: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleExampleExampleExampleExampleExample agency", fingerprint: "SHA256:Hc6JVq7mR2xK9pLt4Wz8Bn3sYt5uV7wX9yZ1aB3cD5e", createdAt: unix(200), updatedAt: unix(200) },
    ],
  })],
  ["GET", /^\/ssh\/host-keys$/, () => ({ keys: [{ type: "ssh-ed25519", fingerprint: "SHA256:hostKeyExampleExampleExampleExample00000" }] })],
  ["GET", /^\/sites\/blog\/cron$/, () => ({ jobs: cronJobs, statusKnown: true })],
  ["GET", /^\/sites\/shop\/cron$/, () => ({ jobs: shopCron, statusKnown: true })],
  ["GET", /^\/sites\/news\/cron$/, () => ({ jobs: newsCron, statusKnown: true })],
  ["GET", /^\/sites\/[^/]+\/cron$/, () => ({ jobs: [], statusKnown: true })],
  ["GET", /^\/sites\/blog\/cron\/(\d+)\/output$/, (m, q) => (q?.get?.("run") ? cronRunOutput(m[1], q.get("run")) : cronOutputs[m[1]])],
  ["GET", /^\/sites\/blog\/cron\/(\d+)\/runs$/, (m) => ({ runs: cronRuns[m[1]] ?? [] })],
  ["GET", /^\/sites\/([^/]+)\/object-cache$/, (m) => ({
    enabled: true,
    memoryMb: 64,
    minMb: 32,
    maxMb: 1024,
    memoryLimitBytes: 1024 * 1024 * 1024,
    socket: `/run/hostashi-valkey/${m[1]}/valkey.sock`,
    status: { state: "active", paused: false, usedBytes: 8 * 1024 * 1024 },
  })],
  ["GET", /^\/sites\/([^/]+)\/page-cache$/, () => ({
    enabled: true,
    preset: "wordpress",
    minutes: 10,
    sizeMB: 256,
    exclude: ["/members*"],
    choices: { presets: ["wordpress", "woocommerce", "php"], minutes: [1, 5, 10, 15, 30, 60], sizesMB: [64, 128, 256, 512, 1024, 2048, 4096], maxExclude: 50 },
  })],
  ["GET", /^\/sites\/([^/]+)\/files$/, (_, q) =>
    q.get("path") === uploadsPath
      ? { path: uploadsPath, entries: uploadFiles, truncated: false, unnamed: 0 }
      : { path: "", entries: homeFiles, truncated: false, unnamed: 0 }],
  [
    "POST",
    /^\/sites\/([^/]+)\/permissions\/reset$/,
    () => ({ checked: 18_342, changed: 211, skipped: 1, skippedPaths: [{ path: "htdocs/wp-content/uploads/nfs", reason: "on another file system" }] }),
  ],
  ["GET", /^\/auth\/me$/, () => me],
  ["GET", /^\/setup$/, () => ({ required: false })],
  ["GET", /^\/sites$/, () => ({ sites, marks: siteMarks() })],
  ["GET", /^\/sites\/([^/]+)$/, (m) => sites.find((s) => s.name === m[1])],
  [
    "GET",
    /^\/pools$/,
    () => ({
      pools: [
        { name: "default", path: "/home", sites: 4, available: true, quota: "enforced", freeBytes: 21_474_836_480, totalBytes: 40_802_189_312, default: true },
        { name: "vol1", path: "/srv/vol1", sites: 1, available: true, quota: "enforced", freeBytes: 182_536_110_080, totalBytes: 214_748_364_800, default: false },
      ],
    }),
  ],
  ["GET", /^\/settings\/php-on-demand$/, () => ({ onDemand: true })],
  ["GET", /^\/sites\/[a-z0-9_-]+\/php-mode$/, () => ({ mode: "", serverOnDemand: true, onDemand: true })],
  [
    "GET",
    /^\/sites\/[a-z0-9_-]+\/php\/settings$/,
    () => {
      const d = { memoryLimit: 268435456, uploadMaxFilesize: 67108864, postMaxSize: 67108864, maxExecutionTime: 60, maxInputTime: 60, maxInputVars: 3000, maxFileUploads: 20, timezone: "UTC", displayErrors: false, errorReporting: "production", sessionGcMaxlifetime: 1440, shortOpenTag: false };
      const b = (min, max) => ({ min, max });
      return {
        settings: {},
        effective: d,
        defaults: d,
        bounds: { memoryLimit: b(32 << 20, 4096 << 20), uploadMaxFilesize: b(1 << 20, 2048 << 20), postMaxSize: b(1 << 20, 2048 << 20), maxExecutionTime: b(10, 3600), maxInputTime: b(10, 3600), maxInputVars: b(1000, 100000), maxFileUploads: b(1, 500), sessionGcMaxlifetime: b(60, 2592000) },
        errorReportingPresets: ["production", "development", "errors"],
        memoryLimitBytes: 0,
        phpWorkers: 5,
      };
    },
  ],
  // Email from PHP (ADR-0097): the shop sends, the other sites do not.
  ["GET", /^\/sites\/([a-z0-9_-]+)\/mail$/, (m) => siteMail(m[1])],
  ["GET", /^\/sites\/shop\/mail\/dns$/, () => ({ domain: "shop.example.com", records: shopMailDNS })],
  ["GET", /^\/sites\/shop\/mail\/log$/, () => shopMailLog],
  ["GET", /^\/php\/install$/, () => ({ state: "idle", log: [], repository: true, newer: [] })],
  ["GET", /^\/php\/versions$/, () => ({ installed: ["8.3", "8.4"], supported: ["8.3", "8.4", "8.5"], legacy: ["7.4", "8.1", "8.2"], distro: "8.4" })],
  ["GET", /^\/parked-domains$/, () => ({ parkedDomains: [] })],
  ["GET", /^\/status-pages$/, () => ({ pages: [] })],
  ["GET", /^\/node$/, () => node],
  ["GET", /^\/python$/, () => python],
  ["GET", /^\/tokens$/, () => ({ tokens })],
  ["GET", /^\/scopes$/, () => ({ scopes })],
  ["GET", /^\/auth\/passkeys$/, () => ({ passkeys: [] })],
  ["GET", /^\/settings\/api-ip-allowlist$/, () => ({ entries: ["198.51.100.0/24", "203.0.113.24/32"] })],
  ["POST", /^\/tokens\/\d+\/rotate$/, () => ({ ...tokens[2], prefix: "hst_W3nHs8", createdAt: day(0), expiresAt: "2027-02-20T00:00:00Z", lastUsedAt: null, lastUsedIp: "", token: "hst_W3nHs8yUq1LmZ7cTb5Xr0VdK9pNa2EfGj4hRi6oSw3B", warnings: [] })],
  ["POST", /^\/tokens$/, () => ({ ...tokens[0], id: 5, name: "Backup check", scopes: ["backups:read"], sites: null, lastUsedAt: null, lastUsedIp: "", token: "hst_8bXk2mQv7RtLp0wZ4nYc1sDf6gHj9aEuKo3iTq5Vx2M", warnings: [] })],
  ["GET", /^\/account\/email$/, () => ({ email: "kim@example.com", pending: "", mail_enabled: true })],
  ["GET", /^\/account\/notifications$/, () => ({ mail_enabled: true, email: "kim@example.com", categories: [{ id: "backups", enabled: true }, { id: "certificates", enabled: true }, { id: "services", enabled: true }] })],
  ["GET", /^\/users$/, () => ({ users: accounts })],
  ["GET", /^\/users\/policy$/, () => ({ requireSecondFactor: false })],
  ["POST", /^\/users\/(\d+)\/invitation$/, () => ({ invitation: { token: "wQ3p8Zr5Kx2Vn7Lm4Tb9Hc6Yf1Jd0Sa3Ue8Gi5Oq2", expiresAt: "2026-11-23T18:00:00Z", emailedTo: "trial@example.com" } })],
  ["GET", /^\/users\/(\d+)\/grants$/, (m) => ({ sites: accounts.find((a) => a.id === Number(m[1]))?.sites ?? [] })],
  // The parked domains an agency owns (ADR-0088 addendum 1).
  ["GET", /^\/users\/(\d+)\/parked-domains$/, (m) => ({ parkedDomains: Number(m[1]) === 5 ? ["old-shop.example.com", "summer-sale.example.com"] : [] })],
  ["GET", /^\/databases$/, () => ({ databases })],
  ["GET", /^\/sites\/([^/]+)\/databases$/, (m) => ({ databases: databases.filter((d) => d.site === m[1]) })],
  ["GET", /^\/db-servers$/, () => ({ servers: dbServers })],
  ["GET", /^\/backups$/, () => backups],
  ["POST", /^\/backups\/test$/, () => ({ $status: 202, body: { running: true, started: day(0) } })],
  ["GET", /^\/backups\/test$/, () => ({ running: false, started: day(0), finished: day(0), repository: "s3:https://fsn1.your-objectstorage.com/maki-backups/web1", result: "ready" })],
  ["GET", /^\/firewall$/, () => firewall],
  ["GET", /^\/firewall\/bans$/, () => fail2ban],
  ["GET", /^\/firewall\/never-block$/, () => neverBlock],
  ["GET", /^\/dbtool$/, () => ({ available: true, minutes: [30, 120] })],
  ["GET", /^\/malware-scan$/, () => ({ state: "on", version: "1.4.6+dfsg-1", signatures: at(0, 13, 12), error: "", realtime: "off", realtimeActive: false, memTotal: 8 * 1024 ** 3 })],
  ["GET", /^\/sites\/[^/]+\/malware-scan$/, () => siteScan],
  ["POST", /^\/sites\/[^/]+\/malware-scans$/, () => ({ id: 42, source: "panel", state: "queued", error: "", found: 0, newFound: 0, dropped: 0, createdAt: at(0, 18, 0), startedAt: "", finishedAt: "", paths: ["htdocs", "backup.tar.gz"] })],
  ["GET", /^\/system$/, () => ({ hostname: "web1", transientHostname: "web1", timezone: "Europe/Berlin", time: "2026-11-22T18:00:00Z", uptimeSeconds: 1_234_567, ntpSynchronized: true, rebootRequired: false, cloudInit: false, updates: { installed: "0.13.0", available: "0.13.0", update: false, auto: false, listedAt: "2026-11-22T06:12:00Z", runtimes: "20261122050000", runtimesAuto: true }, host: { os: "Debian GNU/Linux 13 (trixie)", kernel: "6.12.57+deb13-amd64", arch: "x86_64", cpus: 4, cpuModel: "AMD EPYC-Genoa Processor", memoryBytes: 8_221_904_896, ipv4: ["203.0.113.10"], ipv6: ["2001:db8:1234::1"], nat: false } })],
  ["GET", /^\/system\/timezones$/, () => ({ zones: ["Europe/Berlin", "UTC"] })],
  ["GET", /^\/settings\/metrics$/, () => ({ enabled: true })],
  ["GET", /^\/settings\/site-disk-warnings$/, () => ({ enabled: true, warning: 80, critical: 95, mail: 90, defaults: { enabled: true, warning: 80, critical: 95, mail: 90 } })],
  ["GET", /^\/settings\/branding$/, () => sampleBrand],
  ["GET", /^\/settings\/logs$/, () => ({ days: 14, minDays: 1, maxDays: 365, defaultDays: 14 })],
  ["GET", /^\/sites\/([^/]+)\/git$/, (m) => git[m[1]] ?? gitBase],
  ["GET", /^\/sites\/([^/]+)\/deploys$/, (m) => deploys[m[1]] ?? []],
  ["GET", /^\/sites\/[^/]+\/deploys\/\d+\/log$/, () => ({ log: deployLogText, truncated: false })],
  ["POST", /^\/sites\/[^/]+\/git\/hostkey\/scan$/, () => ({ key: git.app.hostKey, fingerprint: git.app.hostKeyFingerprint })],
  ["POST", /^\/sites\/[^/]+\/git\/webhook$/, () => ({ id: "3f9c2a7e1b5d48c6a0e9f7b2d4c61a8e", path: git.app.webhookPath, secret: "q8Zt1vLx4mN7pR0sW3yB6cE9fH2jK5aD8gU1iO4lT7w" })],
  ["GET", /^\/sites\/[^/]+\/app\/env$/, () => ({ names: ["DATABASE_URL", "SESSION_SECRET"] })],
  ["GET", /^\/sites\/[^/]+\/app$/, () => ({ state: "active", subState: "running", restarts: 0, usedBytes: 86_000_000, since: day(1) })],
  ["GET", /^\/sites\/[^/]+\/backups$/, () => ({ snapshots, state: { ready: true, running: false, overdue: false, intervalHours: 24, lastRun: { at: snapshots[0]?.time ?? day(0), ok: true } } })],
  ["PUT", /^\/sites\/[^/]+\/backups\/exclusion$/, () => ({ excluded })],
  ["GET", /^\/sites\/([^/]+)\/usage$/, (m, q) => siteUsage(m[1], q.get("range") || "1h")],
  ["GET", /^\/dashboard$/, (m, q) => dashboard(q.get("range") || "1h")],
  ["GET", /^\/dashboard\/hostashi$/, (m, q) => hostashiUsage(q.get("range") || "1h")],
  [
    "GET",
    /^\/usage\/sites$/,
    (m, q) => ({
      range: q.get("range") || "1h",
      sort: q.get("sort") || "cpu",
      cpus: 4,
      sites: [
        { site: "shop", cpuAvg: 14, cpuMax: 61, memAvg: 380 * MiB, memMax: 512 * MiB, ioReadBytes: 210 * MiB, ioWriteBytes: 95 * MiB, httpRequests: 18400, httpInBytes: 12 * MiB, httpOutBytes: 1.6 * GiB, cores: 2 },
        { site: "blog", cpuAvg: 4, cpuMax: 22, memAvg: 160 * MiB, memMax: 240 * MiB, ioReadBytes: 40 * MiB, ioWriteBytes: 18 * MiB, httpRequests: 5200, httpInBytes: 3 * MiB, httpOutBytes: 410 * MiB, cores: 1 },
        { site: "docs", cpuAvg: 0.4, cpuMax: 2, memAvg: 0, memMax: 0, ioReadBytes: 2 * MiB, ioWriteBytes: 0, httpRequests: 900, httpInBytes: 0.5 * MiB, httpOutBytes: 95 * MiB, cores: 4 },
      ],
    }),
  ],
  ["GET", /^\/sites\/([^/]+)\/memory$/, (m) => siteMemory(m[1])],
  ["GET", /^\/sites\/([^/]+)\/php-requests$/, (m, q) => sitePHPRequests(m[1], q?.get?.("window") ?? "1h")],
  ["GET", /^\/sites\/[^/]+\/limits$/, () => ({ set: true, preset: "", limits: { diskBytes: 10 * 1024 ** 3 }, appliedAt: 1, applyError: "", updatedAt: 1, usage: { enforced: true, bytes: 1_400_000_000, inodes: 21_400, bytesPercent: 13, inodesPercent: 0, level: "ok" } })],
  ["DELETE", /^\/sites\/[^/]+\/backups\/exclusion$/, () => ({ excluded: [] })],
  ["GET", /^\/backups\/deleted$/, () => ({ sites: [{ name: "oldshop", earlier: false, snapshots: 4, oldest: day(20), newest: day(9) }] })],
  ["GET", /^\/backups\/deleted\/[^/]+$/, () => ({ snapshots: [9, 10, 13].map((d) => ({ id: "old" + d + "abcd", time: day(d), kind: "files" })).concat([{ id: "olddb9abc", time: later(day(9)), kind: "db", database: "oldshop_wp", backup: "old9abcd", copyOnly: true }]) })],
  ["GET", /^\/sites\/([^/]+)\/headers$/, (m) => ({
    // A staging copy is not indexed (ADR-0070).
    headers: { noSniff: true, frameOptions: "SAMEORIGIN", referrerPolicy: "strict-origin-when-cross-origin", ...(m[1] === "staging" && { noIndex: true }) },
    defaults: { noSniff: true, frameOptions: "SAMEORIGIN", referrerPolicy: "strict-origin-when-cross-origin" },
    referrerPolicies: ["no-referrer", "same-origin", "strict-origin", "strict-origin-when-cross-origin"],
    permissionsPolicyStrict: "camera=(), microphone=(), geolocation=()",
    maxValueBytes: 4096,
  })],
  ["GET", /^\/sites\/[^/]+\/profile$/, () => ({
    profile: "wordpress",
    hardening: { configFiles: true, noPhpDirs: ["wp-content/uploads"], denyFiles: ["readme.html"], limitFiles: ["wp-login.php"], denyExtensions: [".sh", ".zip"], aiCrawlers: "limit" },
    defaults: profileList[2].hardening,
    changed: true,
    choices: profileChoices,
    updatedAt: day(1),
  })],
  ["POST", /^\/sites\/[^/]+\/profile\/preview$/, () => ({ config: serverBlock })],
  ["GET", /^\/profiles$/, () => allProfiles],
  // shop has WordPress already, for the reinstall.
  ["GET", /^\/sites\/shop\/wordpress\/dumps$/, () => ({
    dumps: [
      { name: "20261122T173905Z-before-update.sql", time: "2026-11-22T17:39:05Z", size: 18874368 },
      { name: "20261115T091210Z-before-update.sql", time: "2026-11-15T09:12:10Z", size: 18350080 },
      { name: "20261102T201544Z-before-update.sql", time: "2026-11-02T20:15:44Z", size: 17825792 },
    ],
  })],
  ["GET", /^\/sites\/shop\/wordpress\/overview$/, () => ({
    overview: {
      version: "7.1.4",
      coreUpdate: "7.1.5",
      plugins: [
        { name: "akismet", title: "Akismet Anti-spam: Spam Protection", status: "active", version: "5.5", update: "5.6", autoUpdate: true },
        { name: "woocommerce", title: "WooCommerce", status: "active", version: "10.3.4", update: "10.3.5" },
        { name: "contact-form-7", title: "Contact Form 7", status: "active", version: "6.1.3" },
        { name: "hello", title: "Hello Dolly", status: "inactive", version: "1.7.2" },
      ],
      themes: [
        { name: "storefront", title: "Storefront", status: "active", version: "4.6.1" },
        { name: "twentytwentyfive", title: "Twenty Twenty-Five", status: "inactive", version: "1.3", update: "1.4" },
      ],
    },
    checked: "2026-11-22T17:40:00Z",
    updates: 4,
    stale: false,
    task: { kind: "inspect", state: "succeeded", started: "2026-11-22T17:39:52Z" },
  })],
  ["GET", /^\/sites\/shop\/wordpress$/, () => ({ state: "succeeded", installed: true, empty: false, database: "shop_wp", cron: { enabled: true, jobId: 4 }, objectCache: { connected: true }, log: "Success: WordPress installed successfully.\nwordpress installed: https://shop.example.com\n" })],
  // news runs TYPO3 (ADR-0102).
  ["GET", /^\/sites\/news\/typo3$/, () => typo3Status],
  ["GET", /^\/sites\/[^/]+\/typo3$/, () => ({ installed: false, scheduler: { installed: false, enabled: false }, backendLocked: false })],
  ["GET", /^\/sites\/news\/wordpress$/, () => ({ state: "none", installed: false, empty: false })],
  ["GET", /^\/sites\/[^/]+\/wordpress$/, () => ({ state: "none", installed: false, empty: true })],
  ["POST", /^\/sites\/[^/]+\/wordpress$/, () => ({ state: "running", database: "blog_wp", adminPassword: "Vq7mR2xK9pLt4Wz8Bn3sHc6J" })],
  ["GET", /^\/sites\/[^/]+\/access$/, () => ({
    ipMode: "deny",
    ips: ["198.51.100.23", "203.0.113.0/26"],
    password: true,
    paths: ["/wp-admin", "/wp-login.php"],
    bypass: ["192.0.2.0/28"],
    users: [
      { name: "kim", createdAt: day(12), updatedAt: day(12) },
      { name: "office", createdAt: day(3), updatedAt: day(1) },
    ],
    limits: { ips: 256, paths: 20, bypass: 64, users: 50, minPassword: 12, maxPassword: 72 },
    clientAddress: "192.0.2.10",
    updatedAt: day(1),
  })],
  ["POST", /^\/sites\/[^/]+\/access\/users$/, () => ({ name: "agency", password: "Vq7mR2xK9pLt4Wz8Bn3sHc6J" })],
  ["GET", /^\/dns-providers$/, () => ({ providers: dnsProviders })],
  ["GET", /^\/dns-accounts$/, () => ({ accounts: dnsAccounts })],
  ["GET", /^\/panel\/tls$/, () => ({ ...tls(["panel.example.com"]), domain: "panel.example.com" })],
  ["GET", /^\/panel\/tls\/certificate$/, () => ({
    certificate: { domains: ["panel.example.com"], issuer: "Let's Encrypt (E7)", notBefore: "2026-11-16T03:12:00Z", notAfter: "2027-02-14T00:00:00Z", fingerprint: "9d2e7b1a".repeat(8), trusted: true },
  })],
  ["GET", /^\/settings\/panel-real-ip$/, () => ({ realIp: {}, headers: ["X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP"], cloudflare: [], cloudflareDate: "2026-11-16", maxRanges: 64 })],
  ["GET", /^\/health$/, () => ({ status: "ok", version })],
  ["GET", /^\/sites\/([^/]+)\/services$/, (m) => ({ services: serviceRows.filter((r) => r.site === m[1]) })],
  [
    "GET",
    /^\/services\/events/,
    () => ({
      events: [
        { at: day(1), service: "clamonacc", kind: "action", detail: "restart", user: "kim" },
        { at: day(4), service: "mariadb", kind: "crash-restart", restarts: 1 },
      ],
    }),
  ],
  ["GET", /^\/services$/, () => ({ services: serviceRows })],
  ["GET", /^\/doctor$/, () => ({
    status: "warn",
    checkedAt: day(0),
    counts: { ok: 3, warn: 1, fail: 0 },
    checks: [
      { id: "panel.tls", status: "warn", summary: "certificate for panel.example.com valid until 2026-12-10 (17 days); the last renewal failed: no DNS record", hint: "See System → Panel certificate. Let's Encrypt needs the panel's host name to point at this server; an own certificate is never renewed automatically: upload a new one." },
      { id: "system.disk", status: "ok", summary: "31.2 GiB of 38.0 GiB free" },
      { id: "service.nginx", status: "ok", summary: "nginx is running" },
      { id: "site.tls", site: "blog", status: "ok", summary: "certificate valid until 2027-02-14 (81 days)" },
    ],
  })],
  // A staging copy of blog (ADR-0070); every other site is no copy.
  ["GET", /^\/sites\/staging\/clone$/, () => ({
    source: "blog",
    staging: true,
    state: "done",
    refresh: false,
    filesDone: true,
    config: "done",
    databases: [{ source: "blog_wp", target: "staging_wp", done: true }],
    startedAt: day(1),
    finishedAt: day(1),
  })],
  // Moves (ADR-0082): no site was moved; a shot answers a running move itself.
  ["GET", /^\/sites\/[^/]+\/move$/, () => ({ $status: 404, body: { error: { code: "no_move", message: "the site has no move to show or cancel" } } })],
  ["GET", /^\/pools\/moved$/, () => ({ homes: movedHomes })],
  ["GET", /^\/sites\/[^/]+\/clone$/, () => ({ $status: 404, body: { error: { code: "not_a_clone", message: "the site is no staging clone of an existing site" } } })],
  ["POST", /^\/sites\/[^/]+\/clone$/, () => ({ site: sites.find((x) => x.name === "staging"), access: { user: "staging", password: "Vq7mR2xK9pLt4Wz8Bn3sHc6J" } })],
  ["GET", /^\/sites\/[^/]+\/real-ip$/, () => ({ realIp: {}, headers: ["X-Forwarded-For", "X-Real-IP"], cloudflare: [], cloudflareDate: "2026-11-16", maxRanges: 64 })],
  ["GET", /^\/sites\/([^/]+)\/tls\/certificate$/, (m) => {
    const t = sites.find((x) => x.name === m[1])?.tls;
    return { certificate: t?.active ? { domains: t.domains, issuer: "Let's Encrypt (E7)", notBefore: "2026-11-16T03:12:00Z", notAfter: t.notAfter, fingerprint: "4f1c9a0b".repeat(8), trusted: true } : null };
  }],
];

/** answer returns { status?, body } for a request, or undefined. */
// A running move in its final pass, for the shot of the move's card.
export const runningMove = {
  fromPool: "default",
  toPool: "vol1",
  phase: "syncing",
  running: true,
  stopped: true,
  cancelRequested: false,
  pass: { final: true, dirs: 412, files: 9_874, links: 3, bytes: 1_342_177_280, skipped: 0 },
  startedAt: "2026-11-22T17:52:00Z",
};

const movedHomes = [
  { pool: "default", name: "blog-20261118T201500Z", site: "blog", movedAt: "2026-11-18T20:15:00Z", expiresAt: "2026-11-25T20:15:00Z" },
  { pool: "vol1", name: "docs-20261121T071000Z", site: "docs", movedAt: "2026-11-21T07:10:00Z", expiresAt: "2026-11-28T07:10:00Z" },
];

export function answer(method, path, query) {
  for (const [m, re, fn] of routes) {
    if (m !== method) continue;
    const match = path.match(re);
    if (match) {
      const body = fn(match, query);
      if (body?.$status) return { status: body.$status, body: body.body };
      return body === undefined ? undefined : { body };
    }
  }
  return undefined;
}

// An own brand (ADR-0104) of a made-up agency.
export const sampleBrand = {
  name: "Northwind Hosting",
  color: "#7a3cc8",
  supportUrl: "mailto:support@northwind.example",
  imprintUrl: "https://northwind.example/imprint",
  privacyUrl: "https://northwind.example/privacy",
  hideDocs: false,
  logo: "/api/branding/logo?v=1",
};
export const sampleLogo =
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="16" fill="#7a3cc8"/><path d="M14 40c8-14 14-14 20-6s10 6 16-6" fill="none" stroke="#fff" stroke-width="6" stroke-linecap="round"/><circle cx="46" cy="18" r="5" fill="#ffd166"/></svg>';

// The shop's overview after an update of which one item failed.
export const typo3Status = {
  installed: true,
  mode: "composer",
  version: "13.4.38",
  scheduler: { installed: true, enabled: true, jobId: 9 },
  backendLocked: false,
  release: { latest: "13.4.42", security: false, ended: false, freeUntil: "2027-12-31T00:00:00+01:00", paidUntil: "2030-12-31T00:00:00+01:00", checkedAt: "2026-11-22T14:05:00Z" },
};
export const updatedOverview = {
  overview: {
    version: "7.1.5",
    plugins: [
      { name: "akismet", title: "Akismet Anti-spam: Spam Protection", status: "active", version: "5.6", autoUpdate: true },
      { name: "woocommerce", title: "WooCommerce", status: "active", version: "10.3.4", update: "10.3.5" },
      { name: "contact-form-7", title: "Contact Form 7", status: "active", version: "6.1.3" },
      { name: "hello", title: "Hello Dolly", status: "inactive", version: "1.7.2" },
    ],
    themes: [
      { name: "storefront", title: "Storefront", status: "active", version: "4.6.1" },
      { name: "twentytwentyfive", title: "Twenty Twenty-Five", status: "inactive", version: "1.3", update: "1.4" },
    ],
  },
  checked: "2026-11-22T17:41:30Z",
  updates: 2,
  stale: false,
  task: {
    kind: "update",
    state: "failed",
    started: "2026-11-22T17:39:00Z",
    error: "1 of 3 updates failed",
    log: "Success: WordPress updated successfully.\nWarning: woocommerce: Download failed. Not Found\nError: 1 of 3 updates failed\n",
    update: {
      dump: "20261122T173905Z-before-update.sql",
      items: [
        { kind: "core", name: "wordpress", oldVersion: "7.1.4", newVersion: "7.1.5" },
        { kind: "plugin", name: "akismet", oldVersion: "5.5", newVersion: "5.6" },
        { kind: "plugin", name: "woocommerce", error: "Download failed. Not Found" },
      ],
    },
  },
};

// One site's usage over a range: a quiet shop with a busy quarter hour.
function siteUsage(site, range) {
  const step = { "1h": 15, "24h": 300, "7d": 3600, "30d": 3600 }[range] ?? 15;
  const n = { "1h": 240, "24h": 288, "7d": 168, "30d": 720 }[range] ?? 240;
  const end = Date.parse("2026-11-22T18:00:00Z");
  const points = Array.from({ length: n }, (_, i) => {
    const busy = i > n * 0.55 && i < n * 0.7 ? 1 : 0;
    const wave = 0.5 + 0.5 * Math.sin(i / 7);
    const mem = (150 + 60 * wave + 70 * busy) * MiB;
    const cpu = 4 + 6 * wave + 35 * busy;
    return {
      at: new Date(end - (n - 1 - i) * step * 1000).toISOString(),
      cpu, cpuMax: cpu * 1.6, mem, memMax: mem * 1.1, cache: 220 * MiB, tasks: 6 + 3 * busy,
      ioRead: 2000 * wave, ioReadMax: 4000, ioWrite: 30000 * wave, ioWriteMax: 60000,
      httpReq: 0.4 + 2 * busy, httpIn: 900 + 3000 * busy, httpInMax: 5000, httpOut: 40000 + 150000 * busy, httpOutMax: 250000,
    };
  });
  return { site, range, step, cpus: 4, cores: 1, points };
}

// The server's load (ADR-0052): a quiet server with a nightly backup that
// reads the storage pool and writes the root disk for a while.
function dashboard(range) {
  const step = { "1h": 15, "24h": 300, "7d": 3600, "30d": 3600 }[range] ?? 15;
  const n = { "1h": 240, "24h": 288, "7d": 168, "30d": 720 }[range] ?? 240;
  const end = Date.parse("2026-11-22T18:00:00Z");
  const points = Array.from({ length: n }, (_, i) => {
    const busy = i > n * 0.55 && i < n * 0.68 ? 1 : 0;
    const wave = 0.5 + 0.5 * Math.sin(i / 9);
    const cpu = 6 + 5 * wave + 30 * busy;
    const iowait = 0.4 + 4 * busy;
    const mem = (2.6 + 0.3 * wave + 0.6 * busy) * GiB;
    const rootR = 40 * KiB + 30 * KiB * wave + 2 * MiB * busy;
    const rootW = 300 * KiB + 200 * KiB * wave + 9 * MiB * busy;
    const poolR = 120 * KiB * wave + 22 * MiB * busy;
    const poolW = 60 * KiB + 80 * KiB * wave;
    const disk = (name, used, total, read, write, b) => ({
      name, used, total, io: true, read, write, busy: b, readMax: read * 1.8, writeMax: write * 2.2, busyMax: Math.min(100, b * 1.7),
    });
    return {
      at: new Date(end - (n - 1 - i) * step * 1000).toISOString(),
      cpuBusy: cpu, cpuBusyMax: cpu * 1.5, cpuIowait: iowait, cpuIowaitMax: iowait * 2, cpuSteal: 0,
      load1: 0.3 + 0.4 * wave + 2.1 * busy, load1Max: 0.6 + 0.5 * wave + 3 * busy,
      memUsed: mem, memUsedMax: mem * 1.05, memTotal: 16 * GiB, swapUsed: 0.2 * GiB, swapTotal: 2 * GiB,
      disks: [
        disk("root", 21 * GiB, 38 * GiB, rootR, rootW, 1.5 + 2 * wave + 18 * busy),
        disk("vol1", 214 * GiB, 492 * GiB, poolR, poolW, 0.8 + 1.5 * wave + 41 * busy),
      ],
      net: [{ name: "eth0", rx: 90 * KiB + 60 * KiB * wave, tx: 600 * KiB + 500 * KiB * wave + 3 * MiB * busy, rxMax: 160 * KiB + 80 * KiB * wave, txMax: 900 * KiB + 600 * KiB * wave + 4 * MiB * busy }],
    };
  });
  return { range, step, points };
}

// Hostashi's own CPU and memory (ADR-0052 addendum 4): a quiet panel and
// agent, and a nightly backup plus a virus scan in the middle of the range.
function hostashiUsage(range) {
  const step = { "1h": 15, "24h": 300, "7d": 3600, "30d": 3600 }[range] ?? 15;
  const n = { "1h": 240, "24h": 288, "7d": 168, "30d": 720 }[range] ?? 240;
  const end = Date.parse("2026-11-22T18:00:00Z");
  const points = Array.from({ length: n }, (_, i) => {
    const wave = 0.5 + 0.5 * Math.sin(i / 7);
    const job = i > n * 0.4 && i < n * 0.52 ? 1 : 0;
    const now = i === n - 1;
    const part = (name, cpu, mem, units = 1) => ({ part: name, cpu, cpuMax: cpu * 1.6, mem, memMax: mem * 1.08, units });
    return {
      at: new Date(end - (n - 1 - i) * step * 1000).toISOString(),
      parts: [
        part("panel", 1.2 + 1.5 * wave, 58 * MiB + 6 * MiB * wave),
        part("agent", 0.6 + 0.8 * wave + 3 * job, 34 * MiB + 2 * MiB * wave + 20 * MiB * job),
        part("jobs", 42 * job + (now ? 18 : 0), 180 * MiB * job + (now ? 96 * MiB : 0), job ? 2 : now ? 1 : 0),
      ],
    };
  });
  return { range, step, cpus: 4, points };
}

// What a site's memory is made of right now: PHP-FPM with one heavy
// worker, an object cache and an SFTP session.
function siteMemory(site) {
  const at = "2026-11-22T18:00:00Z";
  const ago = (s) => new Date(Date.parse(at) - s * 1000).toISOString();
  const unit = (kind, name, processes, opcache, shared, cache, kernel, extra = {}) => ({ kind, unit: name, processes, opcache, shared, cache, kernel, inUse: processes + opcache + shared + cache + kernel, ...extra });
  const units = [
    unit("php", `hostashi-php-8.3@${site}.service`, 104 * MiB, 64 * MiB, 6 * MiB, 30 * MiB, 10 * MiB, { opcacheMax: 128 * MiB }),
    unit("cache", `hostashi-valkey@${site}.service`, 12 * MiB, 0, 0, 16 * MiB, 1 * MiB),
    unit("sessions", "user-1003.slice", 2 * MiB, 0, 2 * MiB, 0, 1 * MiB),
    unit("ended", `hostashi-site-${site}.slice`, 0, 0, 3 * MiB, 140 * MiB, 1 * MiB),
  ];
  const sum = (k) => units.reduce((a, u) => a + u[k], 0);
  const proc = (pid, kind, role, name, priv, pss, rss, started) => ({ pid, kind, role, name, private: priv, pss, rss, swap: 0, startedAt: ago(started) });
  return {
    site,
    at,
    inUse: sum("inUse"),
    processes: sum("processes"),
    opcache: sum("opcache"),
    shared: sum("shared"),
    cache: sum("cache"),
    kernel: sum("kernel"),
    reclaimable: 180 * MiB,
    limit: 1024 * MiB,
    units,
    processList: [
      proc(48211, "php", "worker", "php-fpm8.3", 62 * MiB, 81 * MiB, 134 * MiB, 41),
      proc(48377, "php", "worker", "php-fpm8.3", 27.5 * MiB, 44 * MiB, 97 * MiB, 18),
      proc(48402, "php", "worker", "php-fpm8.3", 11.2 * MiB, 26 * MiB, 79 * MiB, 6),
      proc(1822, "php", "master", "php-fpm8.3", 8.9 * MiB, 19 * MiB, 46 * MiB, 86400 * 2),
      proc(1907, "cache", "process", "valkey-server", 12.1 * MiB, 12.4 * MiB, 15 * MiB, 86400 * 2),
      proc(51230, "sessions", "process", "sftp-server", 1.3 * MiB, 1.9 * MiB, 7 * MiB, 900),
    ],
    truncated: false,
  };
}

// The PHP requests of a WooCommerce shop with the most memory (ADR-0096):
// an export and an import in the admin near the limit, then the usual
// heavy pages.
function sitePHPRequests(site, window) {
  const at = "2026-11-22T18:00:00Z";
  const ago = (s) => new Date(Date.parse(at) - s * 1000).toISOString();
  const r = (sec, method, path, status, ms, mib, cpu) => ({ at: ago(sec), method, path, status, durationMicros: ms * 1000, memoryBytes: Math.round(mib * MiB), cpuPercent: cpu });
  const day = window === "24h";
  const top = [
    r(1260, "POST", "/wp-admin/admin-ajax.php", 200, 8420, 231.4, 97),
    ...(day ? [r(30500, "POST", "/wp-admin/admin.php", 500, 12100, 256, 99)] : []),
    r(2410, "GET", "/wp-admin/edit.php", 200, 1830, 118.6, 88),
    r(380, "GET", "/shop/", 200, 1240, 74.2, 91),
    r(95, "GET", "/wp-json/wc/store/v1/products", 200, 640, 58.9, 84),
    r(2950, "POST", "/wp-cron.php", 200, 3960, 52.3, 45),
    r(1700, "GET", "/product/espresso-blend-500g/", 200, 410, 41.7, 79),
    r(620, "GET", "/feed/", 200, 290, 36.1, 92),
    r(3300, "GET", "", 200, 520, 31.8, 87),
  ];
  return {
    site,
    at,
    windowSeconds: day ? 86400 : 3600,
    count: day ? 28412 : 1286,
    medianBytes: Math.round(day ? 4.2 * MiB : 4.1 * MiB),
    maxBytes: top.reduce((a, x) => Math.max(a, x.memoryBytes), 0),
    top,
    skipped: 0,
    truncated: false,
    memoryLimit: 256 * MiB,
  };
}
