// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import {
  cronLabel,
  existsHere,
  checkDBRows,
  initialDBRows,
  hostProblem,
  newDBName,
  oldDBProblem,
  ttlLabel,
  importActive,
  newestImports,
  siteImport,
  type DBRow,
  type DumpLoad,
  type ImportJob,
  type PlanSite,
} from "./cloudpanel";

const site = (
  action: PlanSite["action"],
  codes: string[],
  exists = false,
): PlanSite => ({
  name: "shop",
  type: "php",
  domains: ["shop.example"],
  redirectFrom: [],
  docRoot: "/home/shop/htdocs/shop.example",
  php: "8.3",
  tls: "reissue",
  customSnippets: 0,
  cronJobs: 0,
  cronImport: 0,
  action,
  reasons: codes.map((code) => ({ code, msg: code })),
  exists,
  source: "/etc/nginx/sites-enabled/shop.example.conf",
});

describe("oldDBProblem", () => {
  it("takes names CloudPanel allows, but no option and no server schema", () => {
    for (const n of ["shop", "vr-magictouch", "Shop_DB", "1shop", "wp$1"])
      expect(oldDBProblem(n)).toBe("");
    expect(oldDBProblem("")).toBe("Enter the name on the old server.");
    for (const n of [
      "-shop",
      "shop.wp",
      "shop wp",
      "a;b",
      "shöp",
      "a".repeat(65),
    ])
      expect(oldDBProblem(n)).toMatch(/^Use 1 to 64/);
    expect(oldDBProblem("MySQL")).toBe(
      "This is a database of the server itself.",
    );
  });
});

describe("newDBName", () => {
  it("derives a Hostashi name from the old one", () => {
    expect(newDBName("shop-live")).toBe("shop_live");
    expect(newDBName(" Shop.Archive ")).toBe("shop_archive");
    expect(newDBName("1shop")).toBe("db_1shop");
    expect(newDBName("a".repeat(70))).toHaveLength(64);
  });
});

describe("checkDBRows", () => {
  const row = (from: string, to: string, create = false, key = 0): DBRow => ({
    key,
    from,
    to,
    create,
  });
  it("turns rows into the request and the databases to create", () => {
    expect(checkDBRows([])).toEqual({ maps: [], create: [], problem: "" });
    expect(
      checkDBRows(
        [row(" vr-magictouch ", "", true), row("shop", "shop", false, 1)],
        ["shop"],
      ),
    ).toEqual({
      maps: [
        { from: "vr-magictouch", to: "vr_magictouch" },
        { from: "shop", to: "shop" },
      ],
      create: ["vr_magictouch"],
      problem: "",
    });
  });
  it("names the row of the first problem", () => {
    expect(checkDBRows([row("ok", "ok"), row("-x", "b")]).problem).toMatch(
      /^Row 2: Use 1 to 64/,
    );
    expect(checkDBRows([row("-x", "a")]).problem).toMatch(
      /^Row 1: Use 1 to 64/,
    );
    expect(checkDBRows([row("a", "")]).problem).toBe(
      "Row 1: Choose the database here.",
    );
    expect(checkDBRows([row("a", "shop"), row("b", "shop")]).problem).toBe(
      "Row 2: shop is named twice.",
    );
    expect(checkDBRows([row("shop", "", true)], ["shop"]).problem).toBe(
      "Row 1: shop exists here already; choose it in the list.",
    );
    expect(checkDBRows([row("hostashi-x", "", true)]).problem).toMatch(
      /^Row 1: cannot create hostashi_x: /,
    );
    expect(
      checkDBRows([row("a-b", "", true), row("a_b", "", true)]).problem,
    ).toBe("Row 2: a_b is named twice.");
    expect(
      checkDBRows(
        Array.from({ length: 51 }, (_, i) => row(`a${i}`, `b${i}`, false, i)),
      ).problem,
    ).toBe("At most 50 databases per import.");
  });
});

describe("checkDBRows empty rows", () => {
  const row = (from: string, to: string, create = false, key = 0): DBRow => ({
    key,
    from,
    to,
    create,
  });
  it("leaves out rows without an old name", () => {
    expect(checkDBRows([row("", "", true)])).toEqual({
      maps: [],
      create: [],
      problem: "",
    });
    expect(
      checkDBRows([row("  ", "shop"), row("a", "shop", false, 1)], ["shop"]),
    ).toEqual({ maps: [{ from: "a", to: "shop" }], create: [], problem: "" });
    // The row number still counts the empty line.
    expect(checkDBRows([row("", "", true), row("a", "")]).problem).toBe(
      "Row 2: Choose the database here.",
    );
  });
});

describe("initialDBRows", () => {
  const keys = () => {
    let k = 0;
    return () => k++;
  };
  const strip = (rs: DBRow[]) =>
    rs.map(({ from, to, create }) => ({ from, to, create }));
  it("has no row without databases, here or found", () => {
    expect(initialDBRows([], [], keys())).toEqual([]);
  });
  it("offers the databases here under their own name when nothing was found", () => {
    expect(strip(initialDBRows([], ["a", "b"], keys()))).toEqual([
      { from: "a", to: "a", create: false },
      { from: "b", to: "b", create: false },
    ]);
  });
  it("maps found databases to the same or the derived name here", () => {
    expect(
      strip(
        initialDBRows(["shop", "Shop-Logs"], ["shop_logs", "shop"], keys()),
      ),
    ).toEqual([
      { from: "shop", to: "shop", create: false },
      { from: "Shop-Logs", to: "shop_logs", create: false },
    ]);
  });
  it("takes the only database here for the only one left", () => {
    expect(strip(initialDBRows(["typo3_live"], ["t3"], keys()))).toEqual([
      { from: "typo3_live", to: "t3", create: false },
    ]);
    expect(
      strip(initialDBRows(["shop", "typo3_live"], ["shop", "t3"], keys())),
    ).toEqual([
      { from: "shop", to: "shop", create: false },
      { from: "typo3_live", to: "t3", create: false },
    ]);
  });
  it("creates new databases when it cannot tell", () => {
    expect(strip(initialDBRows(["typo3_live"], [], keys()))).toEqual([
      { from: "typo3_live", to: "", create: true },
    ]);
    expect(strip(initialDBRows(["a", "b"], ["x"], keys()))).toEqual([
      { from: "a", to: "", create: true },
      { from: "b", to: "", create: true },
    ]);
  });
});

describe("hostProblem", () => {
  it("accepts IP addresses and DNS names", () => {
    expect(hostProblem("203.0.113.7", "22")).toBe("");
    expect(hostProblem("web2.example.net", "2222")).toBe("");
    expect(hostProblem("2001:db8::7", "22")).toBe("");
  });

  it("rejects bad hosts and ports", () => {
    expect(hostProblem("", "22")).toBe("Enter the old server's address.");
    expect(hostProblem("web2 .example", "22")).toBe(
      "Use an IP address or a lowercase DNS name.",
    );
    expect(hostProblem("-web2", "22")).toBe(
      "Use an IP address or a lowercase DNS name.",
    );
    expect(hostProblem("web2", "0")).toBe("Use a port from 1 to 65535.");
    expect(hostProblem("web2", "65536")).toBe("Use a port from 1 to 65535.");
    expect(hostProblem("web2", "22a")).toBe("Use a port from 1 to 65535.");
  });
});

describe("existsHere", () => {
  it("follows the plan's exists flag", () => {
    expect(
      existsHere(site("skip", ["site_exists", "domain_taken"], true)),
    ).toBe(true);
    // Review reasons stay in the plan after the site was created.
    expect(
      existsHere(
        site(
          "skip",
          [
            "site_exists",
            "domain_taken",
            "custom_snippets",
            "tls_name_mismatch",
          ],
          true,
        ),
      ),
    ).toBe(true);
    expect(existsHere(site("skip", ["domain_taken"]))).toBe(false);
    expect(existsHere(site("skip", ["site_exists", "user_twice"]))).toBe(false);
    expect(existsHere(site("import", []))).toBe(false);
  });
});

describe("cronLabel", () => {
  it("splits carried and manual jobs", () => {
    expect(cronLabel({ cronJobs: 3, cronImport: 3 })).toBe(
      "3: 3 created paused",
    );
    expect(cronLabel({ cronJobs: 3, cronImport: 1 })).toBe(
      "3: 1 created paused, 2 to set up by hand",
    );
    expect(cronLabel({ cronJobs: 2, cronImport: 0 })).toBe(
      "2: 2 to set up by hand",
    );
  });
});

describe("ttlLabel", () => {
  it("uses the largest whole unit", () => {
    expect(ttlLabel(0)).toBe("0 s");
    expect(ttlLabel(59)).toBe("59 s");
    expect(ttlLabel(90)).toBe("90 s");
    expect(ttlLabel(300)).toBe("5 min");
    expect(ttlLabel(5400)).toBe("90 min");
    expect(ttlLabel(3600)).toBe("1 h");
    expect(ttlLabel(86400)).toBe("1 d");
    expect(ttlLabel(90000)).toBe("25 h");
  });

  it("returns nothing for values that are not a TTL", () => {
    expect(ttlLabel(-1)).toBe("");
    expect(ttlLabel(Number.NaN)).toBe("");
  });
});

describe("siteImport", () => {
  const job = (over: Partial<ImportJob> = {}): ImportJob => ({
    id: "imp1",
    site: "shop",
    remoteUser: "shop",
    docRoot: "/home/shop/htdocs/shop.example",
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
  const load = (
    database: string,
    state?: "running" | "done" | "failed",
    over: Partial<DumpLoad> = {},
  ): DumpLoad => ({
    database,
    path: "cloudpanel-import-db/" + database + ".sql",
    ...(state && {
      job: { id: "j-" + database, state, started: "2026-12-03T10:05:00Z" },
    }),
    ...over,
  });
  const dumps = { dumps: ["cloudpanel-import-db/shop.sql"] };

  it("is none without an import", () => {
    expect(siteImport(undefined)).toEqual({ kind: "none" });
  });

  it("follows the steps of a running import", () => {
    expect(siteImport(job({ state: "queued" }))).toEqual({ kind: "queued" });
    expect(
      siteImport(job({ state: "queued", phase: "waiting", ahead: 3 })),
    ).toEqual({ kind: "waiting", ahead: 3 });
    expect(siteImport(job({ state: "queued", phase: "waiting" }))).toEqual({
      kind: "waiting",
      ahead: 0,
    });
    expect(siteImport(job({ state: "running", phase: "databases" }))).toEqual({
      kind: "databases",
    });
    // A running import before its first phase reports dumps first.
    expect(siteImport(job({ state: "running" }))).toEqual({
      kind: "databases",
    });
    expect(
      siteImport(
        job({ state: "running", phase: "files", files: 12, bytes: 3000 }),
      ),
    ).toEqual({ kind: "files", files: 12, bytes: 3000 });
  });

  it("tells why an import failed", () => {
    expect(siteImport(job({ state: "failed", error: "refused" }))).toEqual({
      kind: "failed",
      error: "refused",
    });
  });

  it("is imported once the files are copied without dumps", () => {
    expect(siteImport(job(), [])).toEqual({ kind: "imported" });
  });

  it("waits for and follows the loads of the dumps", () => {
    expect(siteImport(job(dumps), [])).toEqual({ kind: "loadWait" });
    expect(siteImport(job(dumps), [load("shop")])).toEqual({
      kind: "loadWait",
    });
    const running = load("shop", "running");
    running.job!.read = 50;
    running.job!.size = 200;
    expect(siteImport(job(dumps), [load("blog", "done"), running])).toEqual({
      kind: "loading",
      database: "shop",
      read: 50,
      size: 200,
    });
    expect(siteImport(job(dumps), [load("shop", "done")])).toEqual({
      kind: "imported",
    });
  });

  it("shows a failed load, also one that could not start", () => {
    const failed = load("shop", "failed");
    failed.job!.error = "ERROR 1142";
    expect(siteImport(job(dumps), [load("blog", "done"), failed])).toEqual({
      kind: "loadFailed",
      database: "shop",
      error: "ERROR 1142",
    });
    expect(
      siteImport(job(dumps), [
        load("shop", undefined, { error: "no such database" }),
      ]),
    ).toEqual({
      kind: "loadFailed",
      database: "shop",
      error: "no such database",
    });
  });

  it("counts a done import as imported while its loads are unknown", () => {
    expect(siteImport(job(dumps), undefined)).toEqual({ kind: "imported" });
  });

  it("tells which states still change", () => {
    expect(
      importActive({ kind: "loading", database: "x", read: 0, size: 0 }),
    ).toBe(true);
    expect(importActive({ kind: "queued" })).toBe(true);
    expect(importActive({ kind: "imported" })).toBe(false);
    expect(importActive({ kind: "failed" })).toBe(false);
    expect(importActive({ kind: "none" })).toBe(false);
  });

  it("keeps the newest import of each site", () => {
    const m = newestImports([
      job({ id: "b2", site: "blog" }),
      job({ id: "s2", site: "shop" }),
      job({ id: "b1", site: "blog" }),
    ]);
    expect([...m.entries()].map(([k, v]) => k + "=" + v.id)).toEqual([
      "blog=b2",
      "shop=s2",
    ]);
  });
});
