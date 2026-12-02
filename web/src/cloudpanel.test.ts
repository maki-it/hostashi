// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { cronLabel, existsHere, checkDBRows, hostProblem, newDBName, oldDBProblem, ttlLabel, type DBRow, type PlanSite } from "./cloudpanel";

const site = (action: PlanSite["action"], codes: string[], exists = false): PlanSite => ({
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
    for (const n of ["shop", "vr-magictouch", "Shop_DB", "1shop", "wp$1"]) expect(oldDBProblem(n)).toBe("");
    expect(oldDBProblem("")).toBe("Enter the name on the old server.");
    for (const n of ["-shop", "shop.wp", "shop wp", "a;b", "shöp", "a".repeat(65)]) expect(oldDBProblem(n)).toMatch(/^Use 1 to 64/);
    expect(oldDBProblem("MySQL")).toBe("This is a database of the server itself.");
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
  const row = (from: string, to: string, create = false, key = 0): DBRow => ({ key, from, to, create });
  it("turns rows into the request and the databases to create", () => {
    expect(checkDBRows([])).toEqual({ maps: [], create: [], problem: "" });
    expect(checkDBRows([row(" vr-magictouch ", "", true), row("shop", "shop", false, 1)], ["shop"])).toEqual({
      maps: [
        { from: "vr-magictouch", to: "vr_magictouch" },
        { from: "shop", to: "shop" },
      ],
      create: ["vr_magictouch"],
      problem: "",
    });
  });
  it("names the row of the first problem", () => {
    expect(checkDBRows([row("ok", "ok"), row("", "b")]).problem).toBe("Row 2: Enter the name on the old server.");
    expect(checkDBRows([row("-x", "a")]).problem).toMatch(/^Row 1: Use 1 to 64/);
    expect(checkDBRows([row("a", "")]).problem).toBe("Row 1: Choose the database here.");
    expect(checkDBRows([row("a", "shop"), row("b", "shop")]).problem).toBe("Row 2: shop is named twice.");
    expect(checkDBRows([row("shop", "", true)], ["shop"]).problem).toBe("Row 1: shop exists here already; choose it in the list.");
    expect(checkDBRows([row("hostashi-x", "", true)]).problem).toMatch(/^Row 1: cannot create hostashi_x: /);
    expect(checkDBRows([row("a-b", "", true), row("a_b", "", true)]).problem).toBe("Row 2: a_b is named twice.");
    expect(checkDBRows(Array.from({ length: 51 }, (_, i) => row(`a${i}`, `b${i}`, false, i))).problem).toBe("At most 50 databases per import.");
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
    expect(hostProblem("web2 .example", "22")).toBe("Use an IP address or a lowercase DNS name.");
    expect(hostProblem("-web2", "22")).toBe("Use an IP address or a lowercase DNS name.");
    expect(hostProblem("web2", "0")).toBe("Use a port from 1 to 65535.");
    expect(hostProblem("web2", "65536")).toBe("Use a port from 1 to 65535.");
    expect(hostProblem("web2", "22a")).toBe("Use a port from 1 to 65535.");
  });
});

describe("existsHere", () => {
  it("follows the plan's exists flag", () => {
    expect(existsHere(site("skip", ["site_exists", "domain_taken"], true))).toBe(true);
    // Review reasons stay in the plan after the site was created.
    expect(existsHere(site("skip", ["site_exists", "domain_taken", "custom_snippets", "tls_name_mismatch"], true))).toBe(true);
    expect(existsHere(site("skip", ["domain_taken"]))).toBe(false);
    expect(existsHere(site("skip", ["site_exists", "user_twice"]))).toBe(false);
    expect(existsHere(site("import", []))).toBe(false);
  });
});

describe("cronLabel", () => {
  it("splits carried and manual jobs", () => {
    expect(cronLabel({ cronJobs: 3, cronImport: 3 })).toBe("3: 3 created paused");
    expect(cronLabel({ cronJobs: 3, cronImport: 1 })).toBe("3: 1 created paused, 2 to set up by hand");
    expect(cronLabel({ cronJobs: 2, cronImport: 0 })).toBe("2: 2 to set up by hand");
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
