// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { ServerDashboard } from "./Dashboard";
import { setLanguage } from "./i18n";
import { Services } from "./Services";
import {
  bytes,
  eventText,
  rate,
  stateWord,
  type HostPoint,
  type ServiceRow,
} from "./services";
import { mockFetch } from "./test-utils";

const rows: ServiceRow[] = [
  {
    id: "nginx",
    unit: "nginx.service",
    installed: true,
    active: "active",
    sub: "running",
    activeSince: "2026-11-21T08:00:00Z",
    memoryBytes: 52428800,
    memoryKnown: true,
    actions: ["start", "restart", "reload"],
    restarts24h: 0,
  },
  {
    id: "mariadb",
    unit: "mariadb.service",
    installed: true,
    active: "active",
    actions: ["start", "stop", "restart"],
    confirm: ["stop"],
    restarts24h: 2,
  },
  {
    id: "panel",
    unit: "hostashi-panel.service",
    installed: true,
    active: "active",
    actions: [],
    restarts24h: 0,
  },
  {
    id: "php",
    site: "blog",
    unit: "hostashi-php-8.4@blog.service",
    installed: true,
    active: "failed",
    result: "exit-code",
    actions: ["start", "restart", "reload"],
    restarts24h: 0,
  },
];

const events = [
  {
    at: "2026-11-21T09:00:00Z",
    service: "mariadb",
    kind: "crash-restart",
    restarts: 2,
  },
];

describe("services helpers", () => {
  it("words states, events and sizes", () => {
    expect(stateWord({ installed: false })).toEqual({
      word: "Not installed",
      tone: "off",
    });
    expect(stateWord({ installed: true, active: "failed" }).tone).toBe("err");
    expect(
      stateWord({ installed: true, active: "inactive", onDemand: true }),
    ).toEqual({ word: "Idle", tone: "off" });
    expect(stateWord({ installed: true, active: "inactive" }).word).toBe(
      "Stopped",
    );
    expect(
      eventText({
        at: "",
        service: "nginx",
        kind: "action",
        detail: "reload",
        user: "kim",
      }),
    ).toBe("Reload by kim");
    expect(
      eventText({
        at: "",
        service: "nginx",
        kind: "crash-restart",
        restarts: 3,
      }),
    ).toBe("Restarted by systemd 3 times after a crash");
    expect(eventText({ at: "", service: "nginx", kind: "recovered" })).toBe(
      "Running again after a failure",
    );
    expect(bytes(52428800)).toBe("50 MiB");
    expect(bytes(1536)).toBe("1.5 KiB");
    expect(rate(125000)).toBe("1.0 Mbit/s");
  });
});

describe("Services", () => {
  it("lists services with state, restarts and only the allowed actions", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/services": { body: { services: rows } },
      "GET /api/v1/services/events?limit=50": { body: { events } },
    });
    render(<Services />);

    await user.click(await screen.findByRole("radio", { name: /^All/ }));
    const table = await screen.findByRole("table", { name: "Server" });
    const [, nginx, mariadb, panel] = within(table).getAllByRole("row");
    const [, php] = within(
      screen.getByRole("table", { name: "Sites" }),
    ).getAllByRole("row");
    expect(nginx).toHaveTextContent("Web server (nginx)");
    expect(nginx).toHaveTextContent("50 MiB");
    // Start is hidden while it runs; nginx has no Stop at all.
    expect(
      within(nginx!).queryByRole("button", {
        name: "Start Web server (nginx)",
      }),
    ).not.toBeInTheDocument();
    expect(
      within(nginx!).getByRole("button", { name: "Reload Web server (nginx)" }),
    ).toBeEnabled();
    expect(
      within(nginx!).queryByRole("button", { name: /Stop/ }),
    ).not.toBeInTheDocument();
    expect(mariadb).toHaveTextContent("2");
    // A running MariaDB offers Stop in place of Start.
    expect(
      within(mariadb!).getByRole("button", { name: "Stop MariaDB" }),
    ).toBeEnabled();
    expect(
      within(mariadb!).queryByRole("button", { name: "Start MariaDB" }),
    ).not.toBeInTheDocument();
    // A failed PHP-FPM offers Start.
    expect(
      within(php!).getByRole("button", { name: /^Start PHP/ }),
    ).toBeEnabled();
    expect(panel).toHaveTextContent("Managed by Hostashi");
    expect(php).toHaveTextContent("Failed");
    expect(within(php!).getByRole("link", { name: "blog" })).toHaveAttribute(
      "href",
      "#/sites/blog",
    );
    expect(
      screen.getByText("Restarted by systemd 2 times after a crash", {
        exact: false,
      }),
    ).toBeInTheDocument();
  });

  it("lists a site's stopped app with its state", async () => {
    const user = userEvent.setup();
    const app: ServiceRow = {
      id: "node",
      site: "shop",
      unit: "hostashi-node@shop.service",
      installed: true,
      active: "inactive",
      actions: ["start", "stop", "restart"],
      restarts24h: 0,
    };
    mockFetch({
      "GET /api/v1/services": { body: { services: [app] } },
      "GET /api/v1/services/events?limit=50": { body: { events: [] } },
    });
    render(<Services />);

    await user.click(await screen.findByRole("radio", { name: /^Sites/ }));
    const [, row] = within(
      screen.getByRole("table", { name: "Sites" }),
    ).getAllByRole("row");
    expect(row).toHaveTextContent("Node.js app");
    expect(row).toHaveTextContent("Stopped");
    expect(
      within(row!).getByRole("button", { name: /^Start Node\.js app/ }),
    ).toBeEnabled();
  });

  it("lists the 10 newest events and shows older ones on demand", async () => {
    const user = userEvent.setup();
    const many = Array.from({ length: 25 }, (_, i) => ({
      at: new Date(Date.UTC(2026, 10, 21, 9, 0, 0) - i * 60_000).toISOString(),
      service: "nginx",
      kind: "action",
      detail: "reload",
      user: `u${i}`,
    }));
    mockFetch({
      "GET /api/v1/services": { body: { services: rows } },
      "GET /api/v1/services/events?limit=50": { body: { events: many } },
    });
    render(<Services />);

    const list = await screen.findByRole("list", { name: "Recent events" });
    expect(within(list).getAllByRole("listitem")).toHaveLength(10);
    expect(within(list).getByText(/by u0\b/)).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Show fewer" }),
    ).not.toBeInTheDocument();

    await user.click(
      screen.getByRole("button", { name: "Show 10 older events" }),
    );
    expect(within(list).getAllByRole("listitem")).toHaveLength(20);
    await user.click(
      screen.getByRole("button", { name: "Show 5 older events" }),
    );
    expect(within(list).getAllByRole("listitem")).toHaveLength(25);
    expect(
      screen.queryByRole("button", { name: /older event/ }),
    ).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Show fewer" }));
    expect(within(list).getAllByRole("listitem")).toHaveLength(10);
  });

  it("groups the server and the sites and filters the problems", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/services": { body: { services: rows } },
      "GET /api/v1/services/events?limit=50": { body: { events } },
    });
    render(<Services />);

    // With problems, the page opens on them.
    expect(
      await screen.findByRole("radio", { name: /^Problems/ }),
    ).toHaveAttribute("aria-checked", "true");
    const problems = within(screen.getByRole("table", { name: "Problems" }))
      .getAllByRole("row")
      .slice(1);
    // The failed PHP-FPM and MariaDB, which systemd restarted today.
    expect(
      problems.map(
        (r) =>
          within(r).getAllByRole("cell")[0]!.querySelector("strong")
            ?.textContent,
      ),
    ).toEqual(["MariaDB", "PHP-FPM · blog"]);
    expect(screen.queryByRole("table", { name: "Server" })).toBeNull();

    await user.click(screen.getByRole("radio", { name: /^All/ }));
    expect(screen.getByRole("region", { name: "Sites" })).toHaveTextContent(
      "1 of 1 with a problem",
    );
    await user.type(
      screen.getByRole("searchbox", { name: "Filter services" }),
      "blog",
    );
    expect(screen.getByRole("table", { name: "Server" })).toHaveTextContent(
      "No server service matches the filter.",
    );
    expect(
      within(screen.getByRole("table", { name: "Sites" })).getAllByRole("row"),
    ).toHaveLength(2);
  });

  it("asks to type the action before stopping MariaDB", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/services": { body: { services: rows } },
      "GET /api/v1/services/events?limit=50": { body: { events: [] } },
      "POST /api/v1/services/mariadb/stop": { body: rows[1] },
    });
    render(<Services />);

    await user.click(
      await screen.findByRole("button", { name: "Stop MariaDB" }),
    );
    const dialog = screen.getByRole("alertdialog", { name: "Stop MariaDB?" });
    const go = within(dialog).getByRole("button", { name: "Stop MariaDB" });
    expect(go).toBeDisabled();
    await user.type(
      within(dialog).getByLabelText("Type stop mariadb to confirm"),
      "stop mariadb",
    );
    await user.click(go);

    expect(await screen.findByText("Stop: MariaDB done.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({
      confirm: "stop mariadb",
    });
  });

  it("speaks German, with the typed phrase unchanged", async () => {
    setLanguage("de");
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/services": { body: { services: rows } },
      "GET /api/v1/services/events?limit=50": { body: { events: [] } },
    });
    render(<Services />);

    expect(
      await screen.findByRole("heading", { name: "Dienste" }),
    ).toBeInTheDocument();
    await user.click(
      await screen.findByRole("button", { name: "MariaDB stoppen" }),
    );
    const dialog = screen.getByRole("alertdialog", {
      name: "MariaDB stoppen?",
    });
    expect(
      within(dialog).getByLabelText("Zum Bestätigen stop mariadb eintippen"),
    ).toBeInTheDocument();
    expect(within(dialog).getByText("stop mariadb")).toHaveClass(
      "ui-confirm-phrase",
    );
  });

  it("runs a reload at once and shows a refusal", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/services": { body: { services: rows } },
      "GET /api/v1/services/events?limit=50": { body: { events: [] } },
      "POST /api/v1/services/nginx/reload": {
        status: 409,
        body: {
          error: {
            code: "failed_precondition",
            message: "nginx -t rejected the configuration",
          },
        },
      },
    });
    render(<Services />);
    await user.click(await screen.findByRole("radio", { name: /^Server/ }));

    await user.click(
      await screen.findByRole("button", { name: "Reload Web server (nginx)" }),
    );
    expect(await screen.findByText(/nginx -t rejected/)).toBeInTheDocument();
  });

  it("shows only a site's services on its page", async () => {
    mockFetch({
      "GET /api/v1/sites/blog/services": { body: { services: [rows[3]] } },
    });
    render(<Services site="blog" />);
    const table = await screen.findByRole("table", { name: "Services" });
    expect(within(table).getAllByRole("row")).toHaveLength(2);
    expect(
      screen.queryByText(/systemd restarts a crashed service/),
    ).not.toBeInTheDocument();
  });
});

const point = (at: string, busy: number): HostPoint => ({
  at,
  cpuBusy: busy,
  cpuIowait: 1,
  cpuSteal: 0,
  load1: 0.42,
  memUsed: 2 * 1024 ** 3,
  cpuBusyMax: busy,
  cpuIowaitMax: 1,
  load1Max: 0.42,
  memUsedMax: 2 * 1024 ** 3,
  memTotal: 8 * 1024 ** 3,
  swapUsed: 0,
  swapTotal: 0,
  disks: [
    { name: "/", used: 36 * 1024 ** 3, total: 38 * 1024 ** 3, io: true, read: 1000, write: 3000, busy: 12, readMax: 1000, writeMax: 9000, busyMax: 40 },
    { name: "data", used: 1, total: 2, io: false, read: 0, write: 0, busy: 0, readMax: 0, writeMax: 0, busyMax: 0 },
  ],
  net: [{ name: "eth0", rx: 1000, tx: 2000, rxMax: 1000, txMax: 2000 }],
});

describe("ServerDashboard", () => {
  it("says when no disk has I/O counters", async () => {
    const p = point("2026-11-21T09:00:00Z", 20);
    p.disks = p.disks.map((d) => ({ ...d, io: false }));
    mockFetch({
      "GET /api/v1/dashboard?range=1h": { body: { range: "1h", step: 15, points: [p] } },
    });
    render(<ServerDashboard />);

    expect(
      await screen.findByText("These file systems have no I/O counters (btrfs, ZFS)."),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("figure", { name: "Disk reads and writes per second" }),
    ).not.toBeInTheDocument();
  });

  it("draws the charts and switches the range", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/dashboard?range=1h": {
        body: {
          range: "1h",
          step: 15,
          points: [
            point("2026-11-21T09:00:00Z", 20),
            point("2026-11-21T09:00:15Z", 40),
          ],
        },
      },
      "GET /api/v1/dashboard?range=7d": {
        body: { range: "7d", step: 3600, points: [] },
      },
    });
    render(<ServerDashboard />);

    expect(
      await screen.findByRole("figure", { name: "CPU use in percent" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("meter", { name: "/" })).toHaveAttribute(
      "aria-valuenow",
      "95",
    );
    expect(
      screen.getByRole("figure", { name: "Load average over 1 minute" }),
    ).toBeInTheDocument();
    expect(screen.getByText("now 0.42")).toBeInTheDocument();
    // Disk I/O sums the disks with counters; the busy share is the busiest disk's.
    expect(
      screen.getByRole("figure", { name: "Disk reads and writes per second" }),
    ).toBeInTheDocument();
    expect(screen.getByText("now 12 % busy")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "7d" }));
    expect(
      await screen.findByRole("heading", { name: "Server load, last 7 days" }),
    ).toBeInTheDocument();
    // An empty range keeps a figure per chart, so the card keeps its height.
    expect(
      screen.getAllByText(
        "No data yet. The panel takes a sample every 15 seconds.",
      ),
    ).toHaveLength(5);
    expect(screen.getAllByRole("figure")).toHaveLength(5);
    expect(calls.map((c) => c.path)).toContain("/api/v1/dashboard?range=7d");
  });

  it("keeps the charts of the previous range while the next one loads", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/dashboard?range=1h": {
        body: {
          range: "1h",
          step: 15,
          points: [
            point("2026-11-21T09:00:00Z", 20),
            point("2026-11-21T09:00:15Z", 40),
          ],
        },
      },
    });
    const base = globalThis.fetch;
    let release = () => {};
    vi.stubGlobal("fetch", (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).endsWith("range=24h")) {
        const body = JSON.stringify({
          range: "24h",
          step: 300,
          points: [
            point("2026-11-20T09:00:00Z", 10),
            point("2026-11-21T09:00:00Z", 30),
          ],
        });
        return new Promise<Response>((resolve) => {
          release = () =>
            resolve(
              new Response(body, {
                status: 200,
                headers: { "Content-Type": "application/json" },
              }),
            );
        });
      }
      return base(input, init);
    });
    render(<ServerDashboard />);
    expect(
      await screen.findByRole("figure", { name: "CPU use in percent" }),
    ).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "24h" }));
    // The old charts stay, marked busy, under the old title.
    expect(screen.getByRole("button", { name: "24h" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    expect(
      screen.getByRole("heading", { name: "Server load, last hour" }),
    ).toBeInTheDocument();
    expect(screen.getAllByRole("figure")).toHaveLength(5);
    expect(
      screen
        .getByRole("figure", { name: "CPU use in percent" })
        .closest("[aria-busy]"),
    ).toHaveAttribute("aria-busy", "true");

    release();
    expect(
      await screen.findByRole("heading", {
        name: "Server load, last 24 hours",
      }),
    ).toBeInTheDocument();
    expect(
      screen
        .getByRole("figure", { name: "CPU use in percent" })
        .closest("[aria-busy]"),
    ).toHaveAttribute("aria-busy", "false");
  });
});
