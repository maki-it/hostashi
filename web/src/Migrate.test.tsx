// SPDX-License-Identifier: AGPL-3.0-or-later

import {
  act,
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Migrate } from "./Migrate";
import type { ImportJob, Plan, PlanSite, SourceInfo } from "./cloudpanel";
import { setLanguage } from "./i18n";
import { mockFetch } from "./test-utils";

const base = "/api/v1/migrations/cloudpanel";
const readySource: SourceInfo = {
  source: { host: "203.0.113.7", port: 22 },
  publicKey: "ssh-ed25519 AAAA hostashi",
  authorizedKeysLine:
    'restrict,command="sftp-server -R" ssh-ed25519 AAAA hostashi',
  hostKey: "SHA256:abc",
  ready: true,
};

const planSite = (
  name: string,
  action: PlanSite["action"],
  reasons: PlanSite["reasons"] = [],
): PlanSite => ({
  name,
  type: "php",
  domains: [name + ".example"],
  redirectFrom: ["www." + name + ".example"],
  docRoot: "/home/" + name + "/htdocs/" + name + ".example",
  php: "8.2",
  tls: "reissue",
  customSnippets: action === "review" ? 2 : 0,
  cronJobs: 1,
  cronImport: 1,
  action,
  reasons,
  source: "/etc/nginx/sites-enabled/" + name + ".conf",
});

const plan = (sites: PlanSite[]): Plan => ({
  sites,
  summary: {
    sites: sites.length,
    import: sites.filter((s) => s.action === "import").length,
    review: sites.filter((s) => s.action === "review").length,
    skip: sites.filter((s) => s.action === "skip").length,
  },
});

const exists = [
  { code: "site_exists", msg: "a site named shop exists on this server" },
  {
    code: "domain_taken",
    msg: "the domain shop.example belongs to a site on this server",
  },
];

const noCutover = {
  status: 404,
  body: { error: { code: "not_found", message: "the site has no cut-over" } },
};

// Harness keeps the address query in state, as the app does.
function Harness({ initial = "" }: { initial?: string }) {
  const [query, setQuery] = useState(new URLSearchParams(initial));
  return <Migrate query={query} onQuery={setQuery} />;
}

afterEach(() => {
  vi.useRealTimers();
});

describe("Migrate", () => {
  it("connects the old server and confirms its host key", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      [`GET ${base}/source`]: {
        body: { source: null, hostKey: "", ready: false },
      },
      [`PUT ${base}/source`]: (b) => ({
        body: { ...readySource, source: b, hostKey: "", ready: false },
      }),
      [`POST ${base}/source/hostkey/scan`]: {
        body: { key: "ssh-ed25519 KEY", fingerprint: "SHA256:abc" },
      },
      [`PUT ${base}/source/hostkey`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
    });
    render(<Migrate />);
    const card = within(
      await screen.findByRole("region", { name: "Old server" }),
    );
    expect(await screen.findByText("No report yet.")).toBeInTheDocument();

    await user.type(
      card.getByRole("textbox", { name: /^Address/ }),
      "web2 .example",
    );
    await user.click(card.getByRole("button", { name: "Connect old server" }));
    expect(card.getByRole("alert")).toHaveTextContent("Use an IP address");
    expect(calls.some((c) => c.method === "PUT")).toBe(false);

    await user.clear(card.getByRole("textbox", { name: /^Address/ }));
    await user.type(
      card.getByRole("textbox", { name: /^Address/ }),
      "203.0.113.7",
    );
    await user.click(card.getByRole("button", { name: "Connect old server" }));
    expect(
      await card.findByLabelText("authorized_keys line"),
    ).toHaveTextContent('command="sftp-server -R"');
    expect(calls).toContainEqual({
      method: "PUT",
      path: `${base}/source`,
      body: { host: "203.0.113.7", port: 22, parallel: 2 },
    });

    const hk = within(
      screen.getByRole("region", { name: "Host key of the old server" }),
    );
    await user.click(hk.getByRole("button", { name: "Fetch the host key" }));
    expect(await hk.findByText("SHA256:abc")).toBeInTheDocument();
    await user.click(hk.getByRole("button", { name: "Trust this key" }));
    expect(await hk.findByText(/^Trusted:/)).toBeInTheDocument();
    expect(calls).toContainEqual({
      method: "PUT",
      path: `${base}/source/hostkey`,
      body: { key: "ssh-ed25519 KEY" },
    });
    expect(screen.getByText(/The connection is ready/)).toBeInTheDocument();
  });

  it("sets how many imports run at the same time", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      [`GET ${base}/source`]: {
        body: {
          ...readySource,
          source: { host: "203.0.113.7", port: 22, parallel: 3 },
        },
      },
      [`PUT ${base}/source`]: {
        body: {
          ...readySource,
          source: { host: "203.0.113.7", port: 22, parallel: 4 },
        },
      },
      [`GET ${base}/reports`]: { body: { reports: [] } },
    });
    render(<Migrate />);
    const card = within(
      await screen.findByRole("region", { name: "Old server" }),
    );
    const select = card.getByRole("combobox", {
      name: /^Imports at the same time/,
    });
    expect(select).toHaveValue("3");
    await user.selectOptions(select, "4");
    await user.click(card.getByRole("button", { name: "Save" }));
    expect(await card.findByText("Saved.")).toBeInTheDocument();
    expect(calls).toContainEqual({
      method: "PUT",
      path: `${base}/source`,
      body: { host: "203.0.113.7", port: 22, parallel: 4 },
    });
  });

  it("shows the SQL for the dump user once", async () => {
    const user = userEvent.setup();
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`POST ${base}/source/database`]: {
        body: {
          user: "hostashi_import",
          password: "pw123",
          sql: "CREATE OR REPLACE USER 'hostashi_import'@'127.0.0.1' IDENTIFIED BY 'pw123';",
        },
      },
      [`GET ${base}/reports`]: { body: { reports: [] } },
    });
    render(<Migrate />);
    await user.click(
      await screen.findByRole("button", { name: "Create the database user" }),
    );
    const notice = within(
      await screen.findByRole("region", {
        name: "Run this SQL on the old server now",
      }),
    );
    expect(notice.getByLabelText("SQL for the old server")).toHaveTextContent(
      "IDENTIFIED BY 'pw123'",
    );
    await user.click(notice.getByRole("button", { name: "I have run it" }));
    expect(screen.queryByText(/pw123/)).not.toBeInTheDocument();
    const card = within(
      screen.getByRole("region", { name: "Database access" }),
    );
    expect(card.getByText("hostashi_import")).toBeInTheDocument();

    // A second password needs a confirmation: the SQL must run again.
    await user.click(card.getByRole("button", { name: "Make a new password" }));
    expect(
      card.getByText(/A new password replaces the old one/),
    ).toBeInTheDocument();
  });

  it("creates a reviewed site from the plan and imports it", async () => {
    const user = userEvent.setup();
    let sites = [
      {
        ...planSite("shop", "review", [
          {
            code: "custom_snippets",
            msg: "2 nginx directives need a one-time review",
          },
        ]),
        pageCache: "php",
        profile: "wordpress",
      },
      planSite("old", "skip", [
        {
          code: "type_unsupported",
          msg: 'site type "nodejs" is not supported by Hostashi yet',
        },
      ]),
    ];
    let polls = 0;
    const job = (state: ImportJob["state"]): ImportJob => ({
      id: "imp1",
      site: "shop",
      remoteUser: "shop",
      docRoot: "/home/shop/htdocs/shop.example",
      dir: "cloudpanel-import",
      state,
      created: "2026-11-19T10:00:00Z",
      files: state === "done" ? 120 : 0,
      bytes: state === "done" ? 3 * 1024 * 1024 : 0,
      unchanged: 0,
      deleted: 0,
      skipped: 0,
      databases: [{ from: "shop_live", to: "shop" }],
      ...(state === "done"
        ? {
            finished: "2026-11-19T10:01:00Z",
            dumps: ["cloudpanel-import-db/shop-20261119T100100Z.sql"],
          }
        : {}),
    });
    const report = { id: "r1", sites: 2, createdAt: "2026-11-19T09:00:00Z" };
    let reports: (typeof report)[] = [];
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: () => ({ body: { reports } }),
      [`POST ${base}/reports`]: () => {
        reports = [report];
        return { status: 201, body: report };
      },
      [`GET ${base}/reports/r1`]: () => ({
        body: { ...report, plan: plan(sites) },
      }),
      "GET /api/v1/php/versions": {
        body: {
          installed: ["8.3", "8.4"],
          supported: ["8.3", "8.4", "8.5"],
          legacy: ["8.2"],
        },
      },
      [`POST ${base}/reports/r1/sites/shop`]: () => {
        // The plan keeps the review reasons next to the skip ones.
        sites = [
          {
            ...sites[0]!,
            action: "skip",
            reasons: [...exists, ...sites[0]!.reasons],
            exists: true,
          },
          sites[1]!,
        ];
        return { status: 201, body: sites[0] };
      },
      "GET /api/v1/databases": {
        body: {
          databases: [{ name: "shop", site: "shop", users: [], createdAt: "" }],
        },
      },
      [`GET ${base}/imports?site=shop`]: { body: { imports: [] } },
      [`GET ${base}/sites/shop/cutover`]: noCutover,
      [`POST ${base}/reports/r1/sites/shop/import`]: {
        status: 202,
        body: job("queued"),
      },
      [`POST ${base}/sites/shop/activate`]: {
        body: {
          site: "shop",
          previous: "htdocs-before-import-20261119T100500Z",
        },
      },
      [`GET ${base}/imports/imp1/loads`]: {
        body: {
          loads: [
            {
              database: "shop",
              path: "cloudpanel-import-db/shop-20261119T100100Z.sql",
              job: {
                id: "j1",
                state: "failed",
                error: "line 12: ERROR 1227",
                started: "2026-11-19T10:01:05Z",
              },
            },
          ],
        },
      },
      [`POST ${base}/imports/imp1/load`]: {
        status: 202,
        body: {
          loads: [
            {
              database: "shop",
              path: "cloudpanel-import-db/shop-20261119T100100Z.sql",
              job: {
                id: "j2",
                state: "done",
                started: "2026-11-19T10:02:00Z",
                finished: "2026-11-19T10:02:30Z",
              },
            },
          ],
        },
      },
      [`GET ${base}/imports/imp1`]: () => ({
        body: job(polls++ === 0 ? "running" : "done"),
      }),
    });
    render(<Harness initial="report=r1" />);

    expect(
      await screen.findByText("2 sites: 0 ready, 1 to review, 1 skipped."),
    ).toBeInTheDocument();
    const table = within(screen.getByRole("table", { name: "Plan" }));
    const rows = table.getAllByRole("row").slice(1);
    // Sites to review come first, skipped ones last with their reason.
    expect(
      within(rows[0]!).getByRole("link", { name: "shop" }),
    ).toHaveAttribute("href", "#/import?report=r1&site=shop");
    expect(
      within(rows[0]!).getByText("2 nginx directives need a one-time review."),
    ).toBeInTheDocument();
    expect(
      within(rows[1]!).getByText(
        'Site type "nodejs" is not supported by Hostashi yet.',
      ),
    ).toBeInTheDocument();
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Status" }),
      "skip",
    );
    expect(table.getAllByRole("row")).toHaveLength(2);
    expect(table.queryByRole("link", { name: "shop" })).not.toBeInTheDocument();

    cleanup();
    render(<Harness initial="report=r1&site=shop" />);
    expect(
      await screen.findByRole("list", { name: "Reasons for shop" }),
    ).toHaveTextContent("2 nginx directives need a one-time review.");

    // A review needs the confirmation; PHP 8.2 is not installed here.
    const create = within(
      screen.getByRole("region", { name: "Create the site" }),
    );
    await user.click(create.getByRole("button", { name: "Create shop" }));
    expect(create.getByRole("alert")).toHaveTextContent(
      "Confirm that you checked",
    );
    expect(calls.some((c) => c.path === `${base}/reports/r1/sites/shop`)).toBe(
      false,
    );
    const select = await create.findByRole("combobox", {
      name: "PHP version for shop",
    });
    expect(
      within(select)
        .getAllByRole("option")
        .map((o) => o.textContent),
    ).toEqual(["8.2 (not installed)", "8.3", "8.4"]);
    await user.selectOptions(select, "8.4");
    await user.click(
      create.getByRole("checkbox", {
        name: /I checked the points above for shop/,
      }),
    );
    expect(create.getByText(/gets the WordPress profile/)).toBeInTheDocument();
    // The proposed page cache is on unless the admin unticks it.
    const cache = create.getByRole("checkbox", {
      name: "Switch on the page cache (Other PHP application preset)",
    });
    expect(cache).toBeChecked();
    await user.click(cache);
    await user.click(create.getByRole("button", { name: "Create shop" }));
    expect(calls).toContainEqual({
      method: "POST",
      path: `${base}/reports/r1/sites/shop`,
      body: { reviewed: true, php: "8.4", pageCache: false },
    });

    // Created: the plan now skips it because it is here; import it.
    const files = within(
      await screen.findByRole("region", { name: "Files and databases" }),
    );
    expect(
      screen.queryByRole("region", { name: "Create the site" }),
    ).not.toBeInTheDocument();
    // One row per database of the site, under the same name on the old server.
    const old = await files.findByRole("textbox", {
      name: "Database on the old server, row 1",
    });
    expect(old).toHaveValue("shop");
    expect(
      files.getByRole("combobox", { name: "Database here, row 1" }),
    ).toHaveValue("shop");
    await user.clear(old);
    await user.type(old, "-shop");
    await user.click(files.getByRole("button", { name: "Import shop" }));
    expect(files.getByRole("alert")).toHaveTextContent(
      "Row 1: Use 1 to 64 characters",
    );
    await user.clear(old);
    await user.type(old, "Shop-Live");
    // A second row takes no database twice.
    await user.click(files.getByRole("button", { name: "Add database" }));
    await user.type(
      files.getByRole("textbox", { name: "Database on the old server, row 2" }),
      "shop_log",
    );
    await user.selectOptions(
      files.getByRole("combobox", { name: "Database here, row 2" }),
      "shop",
    );
    await user.click(files.getByRole("button", { name: "Import shop" }));
    expect(files.getByRole("alert")).toHaveTextContent(
      "Row 2: shop is named twice.",
    );
    await user.click(files.getByRole("button", { name: "Remove row 2" }));
    await user.click(files.getByRole("button", { name: "Import shop" }));
    expect(calls).toContainEqual({
      method: "POST",
      path: `${base}/reports/r1/sites/shop/import`,
      body: { databases: [{ from: "Shop-Live", to: "shop" }] },
    });
    const status = within(
      await files.findByRole("region", { name: "Import of shop" }),
    );
    expect(await status.findByText(/^Copying/)).toBeInTheDocument();
    await waitFor(() => expect(status.getByText(/^Done/)).toBeInTheDocument(), {
      timeout: 5000,
    });
    expect(status.getByText("120 files, 3 MiB")).toBeInTheDocument();
    const loads = within(status.getByRole("group", { name: "Database loads" }));
    expect(await loads.findByText("Failed")).toBeInTheDocument();
    expect(loads.getByText(/line 12: ERROR 1227/)).toBeInTheDocument();
    await user.click(
      loads.getByRole("button", { name: "Load the dumps again" }),
    );
    expect(await loads.findByText("Loaded")).toBeInTheDocument();
    expect(
      loads.queryByRole("button", { name: "Load the dumps again" }),
    ).not.toBeInTheDocument();
    expect(calls).toContainEqual({
      method: "POST",
      path: `${base}/imports/imp1/load`,
      body: undefined,
    });
    expect(
      status.getByText("cloudpanel-import-db/shop-20261119T100100Z.sql"),
    ).toBeInTheDocument();
    expect(
      files.getByRole("button", { name: "Import shop again" }),
    ).toBeInTheDocument();

    // After the final sync the imported files become the web root.
    await user.click(
      status.getByRole("button", { name: "Use imported files as web root" }),
    );
    await user.click(
      status.getByRole("button", { name: "Use imported files for shop" }),
    );
    expect(
      screen.getByText(
        "1 cron job was created paused. Start it after the DNS switch.",
      ),
    ).toBeInTheDocument();
    expect(
      await status.findByText(/kept as htdocs-before-import-20261119T100500Z/),
    ).toBeInTheDocument();
    expect(calls).toContainEqual({
      method: "POST",
      path: `${base}/sites/shop/activate`,
      body: undefined,
    });
  });

  it("uploads a report and opens its plan", async () => {
    const user = userEvent.setup();
    const report = { id: "r1", sites: 2, createdAt: "2026-11-19T09:00:00Z" };
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      [`POST ${base}/reports`]: { status: 201, body: report },
    });
    window.location.hash = "";
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    await user.click(card.getByRole("button", { name: "Upload report" }));
    expect(card.getByRole("alert")).toHaveTextContent(
      "Choose the report file.",
    );

    const text = '{"format":"hostashi-cloudpanel-scan/1","sites":[]}';
    await user.upload(
      card.getByLabelText("Report file"),
      new File([text], "hostashi-scan.json", { type: "application/json" }),
    );
    await user.click(card.getByRole("button", { name: "Upload report" }));
    await waitFor(() =>
      expect(window.location.hash).toBe("#/import?report=r1"),
    );
    expect(calls).toContainEqual({
      method: "POST",
      path: `${base}/reports`,
      body: JSON.parse(text),
    });
  });

  it("scans the old server from the panel and opens the plan", async () => {
    const user = userEvent.setup();
    const report = { id: "r9", sites: 3, createdAt: "2026-11-29T10:00:00Z" };
    const scan = { id: "0123456789abcdef", created: "2026-11-29T09:59:00Z" };
    let polls = 0;
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      [`GET ${base}/scans`]: { body: { scans: [] } },
      [`POST ${base}/scans`]: {
        status: 202,
        body: { ...scan, state: "queued" },
      },
      [`GET ${base}/scans/${scan.id}`]: () => ({
        body: { ...scan, state: ++polls > 1 ? "done" : "running", size: 1234 },
      }),
      [`POST ${base}/scans/${scan.id}/report`]: { status: 201, body: report },
    });
    window.location.hash = "";
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    await user.click(
      card.getByRole("checkbox", { name: /Measure the space of each site/ }),
    );
    await user.click(card.getByRole("button", { name: "Scan old server" }));
    expect(await card.findByRole("status")).toHaveTextContent(
      /Waiting|Scanning/,
    );
    await waitFor(
      () => expect(window.location.hash).toBe("#/import?report=r9"),
      { timeout: 8000 },
    );
    expect(calls).toContainEqual({
      method: "POST",
      path: `${base}/scans`,
      body: { skipUsage: true },
    });
    expect(
      calls.filter((c) => c.path === `${base}/scans/${scan.id}/report`),
    ).toHaveLength(1);
  }, 15000);

  it("shows why a scan failed and offers another", async () => {
    const user = userEvent.setup();
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      [`GET ${base}/scans`]: { body: { scans: [] } },
      [`POST ${base}/scans`]: {
        status: 202,
        body: {
          id: "0123456789abcdef",
          state: "queued",
          created: "2026-11-29T09:59:00Z",
        },
      },
      [`GET ${base}/scans/0123456789abcdef`]: {
        body: {
          id: "0123456789abcdef",
          state: "failed",
          created: "2026-11-29T09:59:00Z",
          error: "connect to 203.0.113.7:22: i/o timeout",
        },
      },
    });
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    await user.click(card.getByRole("button", { name: "Scan old server" }));
    expect(
      await card.findByText(
        "connect to 203.0.113.7:22: i/o timeout",
        {},
        { timeout: 5000 },
      ),
    ).toBeInTheDocument();
    expect(card.getByRole("button", { name: "Scan again" })).toBeEnabled();
  }, 10000);

  it("shows a scan that is still running after a reload and opens its plan", async () => {
    const report = { id: "r9", sites: 3, createdAt: "2026-11-29T10:00:00Z" };
    const scan = { id: "0123456789abcdef", created: "2026-11-29T09:59:00Z" };
    let polls = 0;
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      [`GET ${base}/scans`]: {
        body: { scans: [{ ...scan, state: "running", skipUsage: true }] },
      },
      [`GET ${base}/scans/${scan.id}`]: () => ({
        body: {
          ...scan,
          state: ++polls > 1 ? "done" : "running",
          finished: new Date().toISOString(),
          size: 1234,
        },
      }),
      [`POST ${base}/scans/${scan.id}/report`]: { status: 201, body: report },
    });
    window.location.hash = "";
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    expect(await card.findByRole("status")).toHaveTextContent("Scanning");
    expect(
      card.getByRole("button", { name: "Scan old server" }),
    ).toBeDisabled();
    expect(
      card.getByRole("checkbox", { name: /Measure the space of each site/ }),
    ).not.toBeChecked();
    await waitFor(
      () => expect(window.location.hash).toBe("#/import?report=r9"),
      { timeout: 8000 },
    );
    expect(
      calls.some((c) => c.method === "POST" && c.path === `${base}/scans`),
    ).toBe(false);
  }, 15000);

  it("shows how far a running scan got", async () => {
    const scan = {
      id: "0123456789abcdef",
      created: "2026-11-29T21:40:00Z",
      started: "2026-11-29T21:40:02Z",
      state: "running",
    };
    let polls = 0;
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      [`GET ${base}/scans`]: {
        body: {
          scans: [
            { ...scan, progress: { step: "config", done: 12, total: 40 } },
          ],
        },
      },
      [`GET ${base}/scans/${scan.id}`]: () => ({
        body: {
          ...scan,
          progress: {
            step: "usage",
            done: 2,
            total: 5,
            item: "shop",
            files: 12345,
            bytes: 3 * 1024 ** 3,
          },
          poll: ++polls,
        },
      }),
    });
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    expect(await card.findByRole("status")).toHaveTextContent(
      "Reading the configuration",
    );
    expect(
      card.getByRole("progressbar", { name: "Configuration" }),
    ).toHaveAttribute("aria-valuetext", "12 of 40 vhosts");
    expect(card.getByRole("status")).toHaveTextContent(/started/);

    const bar = await card.findByRole(
      "progressbar",
      { name: "Space of the sites" },
      { timeout: 5000 },
    );
    expect(bar).toHaveAttribute("aria-valuetext", "2 of 5 site users");
    expect(bar).toHaveAttribute("aria-valuenow", "40");
    expect(card.getByRole("status")).toHaveTextContent(
      "Measuring the space of the sites",
    );
    expect(card.getByText(/12,345 files, 3 GiB so far/)).toBeInTheDocument();
    expect(card.getByText("/home/shop")).toBeInTheDocument();
  }, 10000);

  it("shows the running scan when another one is refused", async () => {
    const user = userEvent.setup();
    const scan = {
      id: "0123456789abcdef",
      created: "2026-11-29T09:59:00Z",
      state: "running",
    };
    let listed = 0;
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      // Started from another tab after this page loaded.
      [`GET ${base}/scans`]: () => ({
        body: { scans: listed++ ? [scan] : [] },
      }),
      [`POST ${base}/scans`]: {
        status: 409,
        body: {
          error: { code: "scan_running", message: "a scan is in progress" },
        },
      },
      [`GET ${base}/scans/${scan.id}`]: { body: scan },
    });
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    await waitFor(() => expect(listed).toBe(1));
    await user.click(card.getByRole("button", { name: "Scan old server" }));
    expect(await card.findByRole("status")).toHaveTextContent("Scanning");
    expect(card.queryByRole("alert")).toBeNull();
  });

  it("does not pick up an old or collected scan after a reload", async () => {
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      [`GET ${base}/scans`]: {
        body: {
          scans: [
            {
              id: "0123456789abcdef",
              created: "2026-11-27T09:59:00Z",
              finished: "2026-11-27T10:00:00Z",
              state: "done",
              size: 10,
            },
          ],
        },
      },
    });
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    await new Promise((r) => setTimeout(r, 50));
    expect(card.queryByRole("status")).toBeNull();
    expect(card.getByRole("button", { name: "Scan old server" })).toBeEnabled();
  });

  it("asks for the host key before the panel can scan", async () => {
    mockFetch({
      [`GET ${base}/source`]: {
        body: { ...readySource, hostKey: "", ready: false },
      },
      [`GET ${base}/reports`]: { body: { reports: [] } },
    });
    render(<Harness />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    expect(
      card.getByText(/Trust the old server's host key first/),
    ).toBeInTheDocument();
    expect(card.queryByRole("button", { name: "Scan old server" })).toBeNull();
  });

  it("shows the last import of a created site", async () => {
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const done: ImportJob = {
      id: "imp9",
      site: "shop",
      remoteUser: "shop",
      docRoot: "/home/shop/htdocs/shop.example",
      dir: "cloudpanel-import",
      state: "failed",
      created: "2026-11-19T10:00:00Z",
      finished: "2026-11-19T10:00:05Z",
      files: 0,
      bytes: 0,
      unchanged: 0,
      deleted: 0,
      skipped: 0,
      error: "the old server refused the key",
    };
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: {
        body: {
          ...report,
          plan: plan([
            { ...planSite("shop", "skip"), reasons: exists, exists: true },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports?site=shop`]: {
        body: { imports: [{ ...done, skippedPaths: undefined }] },
      },
      [`GET ${base}/sites/shop/cutover`]: noCutover,
      [`GET ${base}/imports/imp9`]: { body: done },
    });
    render(<Harness initial="report=r1&site=shop" />);
    const status = within(
      await screen.findByRole("region", { name: "Import of shop" }),
    );
    expect(await status.findByText(/^Failed/)).toBeInTheDocument();
    expect(status.getByRole("alert")).toHaveTextContent(
      "the old server refused the key",
    );
    expect(
      await screen.findByRole("button", { name: "Import shop again" }),
    ).toBeInTheDocument();
    // A failed import cannot be made the web root.
    expect(
      status.queryByRole("button", { name: "Use imported files as web root" }),
    ).not.toBeInTheDocument();
  });

  it("shows the running step of an import instead of Created", async () => {
    const report = { id: "r1", sites: 5, createdAt: "2026-12-03T09:00:00Z" };
    const created = (name: string) => ({
      ...planSite(name, "skip"),
      reasons: exists,
      exists: true,
    });
    const job = (site: string, over: Partial<ImportJob>): ImportJob => ({
      id: "imp-" + site,
      site,
      remoteUser: site,
      docRoot: "/home/" + site + "/htdocs/" + site + ".example",
      dir: "cloudpanel-import",
      state: "done",
      created: "2026-12-03T10:00:00Z",
      files: 0,
      bytes: 0,
      unchanged: 0,
      deleted: 0,
      skipped: 0,
      ...over,
    });
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          ...report,
          plan: plan([
            created("shop"),
            created("blog"),
            created("wiki"),
            created("news"),
            created("old"),
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      [`GET ${base}/imports`]: {
        body: {
          imports: [
            job("shop", {
              state: "running",
              phase: "files",
              files: 1234,
              bytes: 2048,
            }),
            job("blog", { dumps: ["cloudpanel-import-db/blog.sql"] }),
            job("wiki", {
              state: "failed",
              error: "the old server refused the key",
            }),
            job("news", {}),
            // An older import of shop does not count.
            job("shop", { id: "imp-shop-old", state: "failed" }),
          ],
        },
      },
      [`GET ${base}/imports/imp-blog/loads`]: {
        body: {
          loads: [
            {
              database: "blog",
              path: "cloudpanel-import-db/blog.sql",
              job: {
                id: "j1",
                state: "running",
                started: "2026-12-03T10:05:00Z",
                read: 512,
                size: 2048,
              },
            },
          ],
        },
      },
    });
    render(<Harness initial="report=r1" />);
    const table = within(await screen.findByRole("table", { name: "Plan" }));
    const row = (name: string) =>
      within(table.getByRole("link", { name }).closest("tr")!);
    await waitFor(() =>
      expect(row("shop").getByText("Copying files…")).toBeInTheDocument(),
    );
    expect(row("shop").getByText("1,234 files, 2 KiB")).toBeInTheDocument();
    expect(row("blog").getByText("Importing database…")).toBeInTheDocument();
    expect(
      row("blog").getByText("blog: 25 % (512 B of 2 KiB)"),
    ).toBeInTheDocument();
    expect(row("wiki").getByText("Import failed")).toBeInTheDocument();
    expect(
      row("wiki").getByText("the old server refused the key"),
    ).toBeInTheDocument();
    expect(row("news").getByText("Imported")).toBeInTheDocument();
    // A created site without an import stays "Created".
    expect(row("old").getByText("Created")).toBeInTheDocument();
  });

  it("filters the plan by the import state", async () => {
    const user = userEvent.setup();
    const created = (name: string) => ({
      ...planSite(name, "skip"),
      reasons: exists,
      exists: true,
    });
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          id: "r1",
          sites: 2,
          createdAt: "2026-12-03T09:00:00Z",
          plan: plan([created("shop"), created("blog")]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      [`GET ${base}/imports`]: {
        body: {
          imports: [
            {
              id: "i1",
              site: "shop",
              remoteUser: "shop",
              docRoot: "/home/shop/htdocs/shop.example",
              dir: "cloudpanel-import",
              state: "queued",
              created: "2026-12-03T10:00:00Z",
              files: 0,
              bytes: 0,
              unchanged: 0,
              deleted: 0,
              skipped: 0,
            },
            {
              id: "i2",
              site: "blog",
              remoteUser: "blog",
              docRoot: "/home/blog/htdocs/blog.example",
              dir: "cloudpanel-import",
              state: "queued",
              phase: "waiting",
              ahead: 2,
              created: "2026-12-03T10:00:00Z",
              files: 0,
              bytes: 0,
              unchanged: 0,
              deleted: 0,
              skipped: 0,
            },
          ],
        },
      },
    });
    render(<Harness initial="report=r1" />);
    const table = within(await screen.findByRole("table", { name: "Plan" }));
    expect(await table.findByText("Waiting to import")).toBeInTheDocument();
    // A job that waits for a free slot says how many start before it.
    expect(table.getByText("Waiting in line")).toBeInTheDocument();
    expect(table.getByText("2 imports before it")).toBeInTheDocument();
    await user.selectOptions(
      screen.getByRole("combobox", { name: "Status" }),
      "importing",
    );
    expect(table.getByRole("link", { name: "shop" })).toBeInTheDocument();
    expect(table.getByRole("link", { name: "blog" })).toBeInTheDocument();
  });

  it("reads the dump loads again until they are done", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const done: ImportJob = {
      id: "imp9",
      site: "shop",
      remoteUser: "shop",
      docRoot: "/home/shop/htdocs/shop.example",
      dir: "cloudpanel-import",
      state: "done",
      created: "2026-11-19T10:00:00Z",
      finished: "2026-11-19T10:00:05Z",
      files: 3,
      bytes: 30,
      unchanged: 0,
      deleted: 0,
      skipped: 0,
      databases: [{ from: "shop", to: "shop" }],
      dumps: ["cloudpanel-import-db/shop.sql"],
    };
    const load = (state?: "running" | "done") => ({
      database: "shop",
      path: "cloudpanel-import-db/shop.sql",
      ...(state && {
        job: {
          id: "j1",
          state,
          started: "2026-11-19T10:00:10Z",
          ...(state === "done" && { finished: "2026-11-19T10:00:20Z" }),
        },
      }),
    });
    // The panel starts the loads a few seconds after the import is done.
    const answers = [[], [load()], [load("running")], [load("done")]];
    let stage = 0;
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          ...report,
          plan: plan([
            { ...planSite("shop", "skip"), reasons: exists, exists: true },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports`]: { body: { imports: [done] } },
      [`GET ${base}/imports?site=shop`]: { body: { imports: [done] } },
      [`GET ${base}/sites/shop/cutover`]: noCutover,
      [`GET ${base}/sites/shop/leftovers`]: { body: { leftovers: [] } },
      [`GET ${base}/imports/imp9`]: { body: done },
      [`GET ${base}/imports/imp9/loads`]: () => ({
        body: { loads: answers[stage] },
      }),
    });
    render(<Harness initial="report=r1&site=shop" />);
    const status = within(
      await screen.findByRole("region", { name: "Import of shop" }),
    );
    const loads = within(
      await status.findByRole("group", { name: "Database loads" }),
    );
    expect(
      await loads.findByText(
        "The dumps are loaded into the databases shortly.",
      ),
    ).toBeInTheDocument();
    for (const word of ["Not started", "Loading…", "Loaded"]) {
      stage++;
      await act(async () => {
        await vi.advanceTimersByTimeAsync(3000);
      });
      expect(await loads.findByText(word)).toBeInTheDocument();
    }
    // Once all loads are done, they are not read again.
    const reads = () =>
      calls.filter((c) => c.path === `${base}/imports/imp9/loads`).length;
    const before = reads();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(9000);
    });
    expect(reads()).toBe(before);
  });

  it("creates the databases a site does not have yet and shows their passwords once", async () => {
    const user = userEvent.setup();
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    let dbs: {
      name: string;
      site: string;
      users: string[];
      createdAt: string;
    }[] = [];
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: {
        body: {
          ...report,
          plan: plan([
            {
              ...planSite("shop", "skip"),
              reasons: exists,
              exists: true,
              databases: [
                {
                  name: "Shop-Live",
                  source: "/home/shop/htdocs/shop.example/wp-config.php",
                },
              ],
            },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/databases": () => ({ body: { databases: dbs } }),
      "POST /api/v1/sites/shop/databases": (b) => {
        const name = (b as { name: string }).name;
        dbs = [...dbs, { name, site: "shop", users: [name], createdAt: "" }];
        return {
          status: 201,
          body: {
            name,
            site: "shop",
            users: [name],
            createdAt: "",
            password: "pw-" + name,
          },
        };
      },
      [`GET ${base}/imports?site=shop`]: { body: { imports: [] } },
      [`GET ${base}/sites/shop/cutover`]: noCutover,
      [`POST ${base}/reports/r1/sites/shop/import`]: {
        status: 409,
        body: {
          error: { code: "conflict", message: "an import of shop is running" },
        },
      },
    });
    render(<Harness initial="report=r1&site=shop" />);
    const files = within(
      await screen.findByRole("region", { name: "Files and databases" }),
    );
    // The scan found the database in wp-config.php; without databases here,
    // the row creates one named after the old.
    const old = await files.findByRole("textbox", {
      name: "Database on the old server, row 1",
    });
    expect(old).toHaveValue("Shop-Live");
    expect(
      files.getByText(/Found in the old site's configuration/),
    ).toHaveTextContent("htdocs/shop.example/wp-config.php");
    expect(
      files.getByRole("option", { name: "Create new: shop_live" }),
    ).toBeInTheDocument();
    expect(
      files.getByText(/created with a user of the same name/),
    ).toBeInTheDocument();
    await user.click(files.getByRole("button", { name: "Import shop" }));
    expect(calls).toContainEqual({
      method: "POST",
      path: "/api/v1/sites/shop/databases",
      body: { name: "shop_live", user: "shop_live" },
    });
    expect(calls).toContainEqual({
      method: "POST",
      path: `${base}/reports/r1/sites/shop/import`,
      body: { databases: [{ from: "Shop-Live", to: "shop_live" }] },
    });
    // The import failed, but the database exists now: the row chooses it,
    // and its password is shown once.
    expect(await files.findByRole("alert")).toBeInTheDocument();
    expect(
      files.getByRole("combobox", { name: "Database here, row 1" }),
    ).toHaveValue("shop_live");
    const created = within(
      screen.getByRole("region", { name: "New databases" }),
    );
    expect(created.getByText("pw-shop_live")).toBeInTheDocument();
    await user.click(created.getByRole("button", { name: "I have saved it" }));
    expect(
      screen.queryByRole("region", { name: "New databases" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("pw-shop_live")).not.toBeInTheDocument();
  });

  it("imports only the files of a site without databases", async () => {
    const user = userEvent.setup();
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: {
        body: {
          ...report,
          plan: plan([
            {
              ...planSite("shop", "skip"),
              type: "static",
              reasons: exists,
              exists: true,
              databases: [],
            },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports?site=shop`]: { body: { imports: [] } },
      [`GET ${base}/sites/shop/cutover`]: noCutover,
      [`POST ${base}/reports/r1/sites/shop/import`]: {
        status: 202,
        body: {
          id: "i1",
          site: "shop",
          state: "queued",
          created: "2026-11-19T09:00:00Z",
          files: 0,
          bytes: 0,
          unchanged: 0,
          deleted: 0,
          skipped: 0,
        },
      },
      [`GET ${base}/imports/i1`]: {
        body: {
          id: "i1",
          site: "shop",
          state: "queued",
          created: "2026-11-19T09:00:00Z",
          files: 0,
          bytes: 0,
          unchanged: 0,
          deleted: 0,
          skipped: 0,
        },
      },
    });
    render(<Harness initial="report=r1&site=shop" />);
    const files = within(
      await screen.findByRole("region", { name: "Files and databases" }),
    );
    expect(
      await files.findByText("No databases: only the files are copied."),
    ).toBeInTheDocument();
    expect(
      files.queryByRole("textbox", {
        name: "Database on the old server, row 1",
      }),
    ).not.toBeInTheDocument();
    // An empty row added by mistake does not block the import.
    await user.click(files.getByRole("button", { name: "Add database" }));
    await user.click(files.getByRole("button", { name: "Import shop" }));
    await waitFor(() =>
      expect(calls).toContainEqual({
        method: "POST",
        path: `${base}/reports/r1/sites/shop/import`,
        body: { databases: [] },
      }),
    );
    expect(files.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("creates an imported site on a chosen storage pool", async () => {
    const user = userEvent.setup();
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const GiB = 2 ** 30;
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: {
        body: {
          ...report,
          plan: plan([
            { ...planSite("shop", "import"), php: "8.3", homeBytes: 20 * GiB },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/pools": {
        body: {
          pools: [
            {
              name: "default",
              path: "/home",
              sites: 22,
              available: true,
              quota: "enforced",
              freeBytes: 14 * GiB,
              totalBytes: 38 * GiB,
            },
            {
              name: "vol1",
              path: "/srv/vol1",
              sites: 0,
              available: true,
              quota: "enforced",
              freeBytes: 180 * GiB,
              totalBytes: 200 * GiB,
            },
          ],
        },
      },
      [`POST ${base}/reports/r1/sites/shop`]: {
        status: 201,
        body: planSite("shop", "skip"),
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports?site=shop`]: { body: { imports: [] } },
      [`GET ${base}/sites/shop/cutover`]: noCutover,
    });
    render(<Harness initial="report=r1&site=shop" />);
    const select = await screen.findByLabelText(/^Storage pool for shop/);
    expect(screen.getByText("The old home uses 20 GiB.")).toBeInTheDocument();
    // 14 GiB free on the default pool: too small for the old home.
    expect(
      screen.getByText(/Pool default has less free space/),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create shop" })).toBeDisabled();
    await user.selectOptions(select, "vol1");
    await user.click(screen.getByRole("button", { name: "Create shop" }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === "POST")?.body).toMatchObject({
        pool: "vol1",
      }),
    );
  });

  it("creates a Node.js site with another Node.js line", async () => {
    const user = userEvent.setup();
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const api: PlanSite = {
      ...planSite("api", "review", [
        { code: "node_start", msg: "the app stays stopped" },
      ]),
      type: "nodejs",
      php: "",
      node: "24",
      customSnippets: 0,
    };
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: { body: { ...report, plan: plan([api]) } },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/pools": { body: { pools: [] } },
      "GET /api/v1/node": {
        body: {
          installed: [
            { major: "22", version: "22.23.5" },
            { major: "24", version: "24.22.3" },
          ],
          last: "",
          state: "idle",
          log: [],
          releases: ["22", "24", "26"].map((major) => ({
            major,
            version: major + ".0.0",
            codename: "",
            end: "2029-04-30",
          })),
        },
      },
      [`POST ${base}/reports/r1/sites/api`]: {
        status: 201,
        body: { ...api, action: "skip", reasons: exists, exists: true },
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports?site=api`]: { body: { imports: [] } },
      [`GET ${base}/sites/api/cutover`]: noCutover,
    });
    render(<Harness initial="report=r1&site=api" />);
    expect(await screen.findByText("Node.js")).toBeInTheDocument();
    const select = await screen.findByLabelText(/^Node.js for api/);
    // The release list arrives after the select first renders with the
    // installed lines only, so wait for it.
    expect(
      await within(select).findByRole("option", {
        name: "Node.js 26 (not installed)",
      }),
    ).toBeInTheDocument();
    await user.selectOptions(select, "22");
    await user.click(screen.getByLabelText(/I checked the points above/));
    await user.click(screen.getByRole("button", { name: "Create api" }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === "POST")?.body).toEqual({
        reviewed: true,
        node: "22",
      }),
    );
  });

  it("creates a Python site with another Python line", async () => {
    const user = userEvent.setup();
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const blog: PlanSite = {
      ...planSite("blog", "review", [
        { code: "python_start", msg: "the app stays stopped" },
      ]),
      type: "python",
      php: "",
      python: "3.13",
      customSnippets: 0,
    };
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: { body: { ...report, plan: plan([blog]) } },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/pools": { body: { pools: [] } },
      "GET /api/v1/python": {
        body: {
          installed: [
            { line: "3.12", version: "3.12.16", build: "20261110" },
            { line: "3.13", version: "3.13.9", build: "20261110" },
          ],
          last: "",
          state: "idle",
          log: [],
          releases: ["3.12", "3.13", "3.14"].map((line) => ({
            line,
            version: line + ".0",
            build: "20261110",
            end: "2030-10-31",
          })),
        },
      },
      [`POST ${base}/reports/r1/sites/blog`]: {
        status: 201,
        body: { ...blog, action: "skip", reasons: exists, exists: true },
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports?site=blog`]: { body: { imports: [] } },
      [`GET ${base}/sites/blog/cutover`]: noCutover,
    });
    render(<Harness initial="report=r1&site=blog" />);
    expect(await screen.findByText("Python")).toBeInTheDocument();
    const select = await screen.findByLabelText(/^Python for blog/);
    // The select shows before the Python versions have loaded.
    expect(
      await within(select).findByRole("option", {
        name: "Python 3.14 (not installed)",
      }),
    ).toBeInTheDocument();
    await user.selectOptions(select, "3.12");
    await user.click(screen.getByLabelText(/I checked the points above/));
    await user.click(screen.getByRole("button", { name: "Create blog" }));
    await waitFor(() =>
      expect(calls.find((c) => c.method === "POST")?.body).toEqual({
        reviewed: true,
        python: "3.12",
      }),
    );
  });

  it("tells that a created Python site needs its packages", async () => {
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const blog: PlanSite = {
      ...planSite("blog", "skip", exists),
      exists: true,
      type: "python",
      php: "",
      python: "3.13",
      customSnippets: 0,
    };
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: { body: { ...report, plan: plan([blog]) } },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports?site=blog`]: { body: { imports: [] } },
      [`GET ${base}/sites/blog/cutover`]: noCutover,
    });
    render(<Harness initial="report=r1&site=blog" />);
    expect(
      await screen.findByText(/install its packages into ~\/\.venv over SSH/),
    ).toBeInTheDocument();
  });

  it("shows a created reverse proxy site without a file import", async () => {
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const portal: PlanSite = {
      ...planSite("portal", "skip", exists),
      exists: true,
      type: "proxy",
      php: "",
      proxy: "http://10.0.0.5:8080",
      customSnippets: 1,
    };
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: { body: { ...report, plan: plan([portal]) } },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      [`GET ${base}/sites/portal/cutover`]: noCutover,
    });
    render(<Harness initial="report=r1&site=portal" />);
    expect(await screen.findByText("Reverse proxy")).toBeInTheDocument();
    expect(screen.getByText("http://10.0.0.5:8080")).toBeInTheDocument();
    expect(
      screen.getByText(/no files or databases to copy/),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("heading", { name: "Files and databases" }),
    ).not.toBeInTheDocument();
    // Its nginx directives are reviewed like those of other sites (ADR-0086).
    expect(
      screen.getByRole("heading", { name: "Custom nginx" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Old files")).not.toBeInTheDocument();
  });

  it("reviews the custom nginx of a created site and saves it as snippets", async () => {
    const user = userEvent.setup();
    const report = { id: "r1", sites: 1, createdAt: "2026-11-19T09:00:00Z" };
    const calls = mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports`]: { body: { reports: [report] } },
      [`GET ${base}/reports/r1`]: {
        body: {
          ...report,
          plan: plan([
            {
              ...planSite("shop", "skip"),
              customSnippets: 3,
              reasons: exists,
              exists: true,
            },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], supported: ["8.3"], legacy: [] },
      },
      "GET /api/v1/databases": { body: { databases: [] } },
      [`GET ${base}/imports?site=shop`]: { body: { imports: [] } },
      [`GET ${base}/sites/shop/cutover`]: noCutover,
      [`GET ${base}/reports/r1/sites/shop/snippets-draft`]: {
        body: {
          server: "add_header X-Frame-Options SAMEORIGIN;\n",
          root: "",
          items: [
            {
              context: "server: add_header",
              source: "/etc/nginx/sites-enabled/shop.conf",
              line: 10,
              slot: "server",
              action: "kept",
            },
            {
              context: "server: pagespeed",
              source: "/etc/nginx/sites-enabled/shop.conf",
              line: 12,
              action: "dropped",
              reason: "the PageSpeed module is not shipped (ADR-0017)",
            },
          ],
        },
      },
      "PUT /api/v1/sites/shop/snippets": (b) => ({ body: b }),
    });
    render(<Harness initial="report=r1&site=shop" />);
    await user.click(
      await screen.findByRole("button", { name: "Review custom nginx" }),
    );

    const items = within(
      await screen.findByRole("list", { name: "Directives of shop" }),
    );
    expect(
      items.getByText(/Left out\. The PageSpeed module is not shipped/),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("textbox", { name: /Inside the server block/ }),
    ).toHaveValue("add_header X-Frame-Options SAMEORIGIN;\n");

    await user.click(
      screen.getByRole("button", { name: "Save as snippets of shop" }),
    );
    expect(
      await screen.findByText("Snippets saved and active on shop."),
    ).toBeInTheDocument();
    expect(calls.at(-1)).toEqual({
      method: "PUT",
      path: "/api/v1/sites/shop/snippets",
      body: { server: "add_header X-Frame-Options SAMEORIGIN;\n", root: "" },
    });
  });

  it("shows the space and files of each old home and their total", async () => {
    const GiB = 1024 ** 3;
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          id: "r1",
          sites: 3,
          createdAt: "2026-11-30T08:00:00Z",
          plan: plan([
            {
              ...planSite("shop", "import"),
              homeBytes: 2 * GiB,
              homeInodes: 12345,
            },
            {
              ...planSite("blog", "review"),
              homeBytes: GiB / 2,
              homeInodes: 1,
            },
            { ...planSite("old", "skip"), docRoot: "" },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], available: [] },
      },
    });
    render(<Harness initial="report=r1" />);
    expect(
      await screen.findByText(
        "3 sites: 1 ready, 1 to review, 1 skipped. Together 2.5 GiB in 12,346 files.",
      ),
    ).toBeInTheDocument();
    const table = screen.getByRole("table", { name: "Plan" });
    expect(
      within(table).getByRole("columnheader", { name: /Space/ }),
    ).toBeInTheDocument();
    expect(within(table).getByText("2 GiB, 12,345 files")).toBeInTheDocument();
    expect(within(table).getByText("512 MiB, 1 file")).toBeInTheDocument();
    expect(within(table).getByText("Not measured")).toBeInTheDocument();
  });

  it("leaves the space out of a plan whose scan did not measure the homes", async () => {
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          id: "r1",
          sites: 1,
          createdAt: "2026-11-30T08:00:00Z",
          plan: plan([planSite("shop", "import")]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], available: [] },
      },
    });
    render(<Harness initial="report=r1" />);
    expect(
      await screen.findByText("1 sites: 1 ready, 0 to review, 0 skipped."),
    ).toBeInTheDocument();
    const table = screen.getByRole("table", { name: "Plan" });
    expect(
      within(table).queryByRole("columnheader", { name: /Space/ }),
    ).not.toBeInTheDocument();
  });

  it("shows the space of the old home on the site page", async () => {
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          id: "r1",
          sites: 1,
          createdAt: "2026-11-30T08:00:00Z",
          plan: plan([
            {
              ...planSite("shop", "import"),
              homeBytes: 3 * 1024 ** 2,
              homeInodes: 42,
            },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], available: [] },
      },
      "GET /api/v1/pools": { body: { pools: [] } },
    });
    render(<Harness initial="report=r1&site=shop" />);
    const facts = within(await screen.findByLabelText("Plan for shop"));
    expect(facts.getByText("Space of the home")).toBeInTheDocument();
    expect(facts.getByText("3 MiB, 42 files")).toBeInTheDocument();
  });

  it("explains a rejected report", async () => {
    const user = userEvent.setup();
    mockFetch({
      [`GET ${base}/source`]: {
        body: { source: null, hostKey: "", ready: false },
      },
      [`GET ${base}/reports`]: { body: { reports: [] } },
      [`POST ${base}/reports`]: {
        status: 422,
        body: { error: { code: "invalid_report", message: "unknown format" } },
      },
    });
    render(<Migrate />);
    const card = within(
      await screen.findByRole("region", { name: "Scan reports" }),
    );
    await user.upload(
      card.getByLabelText("Report file"),
      new File(["{}"], "x.json", { type: "application/json" }),
    );
    await user.click(card.getByRole("button", { name: "Upload report" }));
    expect(await card.findByRole("alert")).toHaveTextContent(
      "This is not a valid scan report: unknown format.",
    );
  });
});

describe("Migrate in German", () => {
  it("shows the plan with German states and the cron summary", async () => {
    setLanguage("de");
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          id: "r1",
          sites: 2,
          createdAt: "2026-11-20T10:00:00Z",
          plan: plan([planSite("shop", "import"), planSite("blog", "review")]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], available: [] },
      },
    });
    render(<Harness initial="report=r1" />);
    expect(
      await screen.findByText(
        "2 Sites: 1 bereit, 1 zu prüfen, 0 übersprungen.",
      ),
    ).toBeInTheDocument();
    const table = screen.getByRole("table", { name: "Plan" });
    expect(within(table).getByText("Bereit")).toBeInTheDocument();
    expect(within(table).getByText("Prüfen")).toBeInTheDocument();
  });

  it("shows the space of the old homes in German", async () => {
    setLanguage("de");
    mockFetch({
      [`GET ${base}/source`]: { body: readySource },
      [`GET ${base}/reports/r1`]: {
        body: {
          id: "r1",
          sites: 1,
          createdAt: "2026-11-30T08:00:00Z",
          plan: plan([
            {
              ...planSite("shop", "import"),
              homeBytes: 1536 * 1024 ** 2,
              homeInodes: 1234,
            },
          ]),
        },
      },
      "GET /api/v1/php/versions": {
        body: { installed: ["8.3"], available: [] },
      },
    });
    render(<Harness initial="report=r1" />);
    expect(
      await screen.findByText(
        "1 Sites: 1 bereit, 0 zu prüfen, 0 übersprungen. Zusammen 1,5 GiB in 1.234 Dateien.",
      ),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole("table", { name: "Plan" })).getByText(
        "1,5 GiB, 1.234 Dateien",
      ),
    ).toBeInTheDocument();
  });
});
