// SPDX-License-Identifier: AGPL-3.0-or-later

import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import userEvent from "@testing-library/user-event";
import { matchItems, Search, searchItems } from "./Search";
import type { ParkedDomain } from "./parked";
import type { Site } from "./sites";
import { mockFetch } from "./test-utils";

const site = (name: string, extra: Partial<Site> = {}) =>
  ({ name, title: "", state: "active", php: "8.4", type: "php", domains: [`${name}.example.com`], account: true, ...extra }) as Site;

const parked = (domain: string) =>
  ({ domain, page: "default", tls: { enabled: false, active: false }, createdAt: "", updatedAt: "" }) as unknown as ParkedDomain;

describe("search items", () => {
  it("finds sites, their tabs and pages by every word", () => {
    const items = searchItems("admin", [site("blog"), site("shop", { title: "Müller Shop" })]);
    expect(matchItems(items, "blog logs").map((i) => i.label)).toEqual(["blog › Logs"]);
    expect(matchItems(items, "müller").map((i) => i.label)).toContain("Müller Shop");
    expect(matchItems(items, "shop.example").map((i) => i.group)).toContain("sites");
    expect(matchItems(items, "backups").map((i) => i.href)).toContain("#/backups");
    expect(matchItems(items, "blog php")[0]!.href).toBe("#/sites/blog/php");
    expect(matchItems(items, "blog lo").filter((i) => i.group === "sections")[0]!.label).toBe("blog › Logs");
  });

  it("leaves out tabs a site does not have and pages the role does not see", () => {
    const items = searchItems("user", [site("docs", { php: "", type: "static" })]);
    expect(matchItems(items, "docs php")).toEqual([]);
    expect(matchItems(items, "firewall")).toEqual([]);
    expect(matchItems(items, "account").map((i) => i.label)).toEqual(["Your account"]);
  });

  it("finds parked domains for the roles with the parked page", () => {
    for (const role of ["admin", "manager", "agency"]) {
      const hits = matchItems(searchItems(role, [site("blog")], [parked("old-shop.example")]), "old-shop");
      expect(hits.map((h) => [h.group, h.label, h.href])).toEqual([["parked", "old-shop.example", "#/parked?edit=old-shop.example"]]);
    }
    // "parked" finds them too, and the domain is escaped in the address.
    const hits = matchItems(searchItems("admin", [], [parked("a&b.example")]), "parked");
    expect(hits.filter((h) => h.group === "parked").map((h) => h.href)).toEqual(["#/parked?edit=a%26b.example"]);
  });

  it("never offers parked domains to a role without the parked page", () => {
    const items = searchItems("user", [], [parked("old-shop.example")]);
    expect(items.filter((i) => i.group === "parked")).toEqual([]);
    expect(matchItems(items, "old-shop")).toEqual([]);
  });

  it("lists sites before parked domains", () => {
    const hits = matchItems(searchItems("admin", [site("shop")], [parked("shop.example.org")]), "shop.example");
    expect(hits.slice(0, 2).map((h) => h.group)).toEqual(["sites", "parked"]);
  });

  it("finds each runtime on the Runtimes page", () => {
    const hits = matchItems(searchItems("admin", []), "python");
    expect(hits.map((h) => [h.label, h.href])).toEqual([["Runtimes › Python", "#/python"]]);
  });

  it("shows at most six hits per group", () => {
    const sites = Array.from({ length: 10 }, (_, i) => site(`site${i}`));
    expect(matchItems(searchItems("admin", sites), "site").filter((i) => i.group === "sites")).toHaveLength(6);
  });
});

describe("Search", () => {
  it("opens the chosen hit with Enter and closes with Esc", async () => {
    mockFetch({ "GET /api/v1/sites": { body: { sites: [site("blog")] } }, "GET /api/v1/parked-domains": { body: { parkedDomains: [] } } });
    const close = vi.fn();
    render(<Search role="admin" onClose={close} />);
    const input = screen.getByRole("combobox", { name: "Search sites, site sections and pages" });
    await userEvent.type(input, "blog cron");
    expect(await screen.findByRole("option", { name: /blog › Cron/ })).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(input, { key: "Enter" });
    expect(window.location.hash).toBe("#/sites/blog/cron");
    expect(close).toHaveBeenCalled();
    fireEvent.keyDown(input, { key: "Escape" });
    expect(close).toHaveBeenCalledTimes(2);
    window.location.hash = "";
  });

  it("opens a parked domain", async () => {
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parked("old-shop.example")] } },
    });
    render(<Search role="agency" onClose={vi.fn()} />);
    await userEvent.type(screen.getByRole("combobox"), "old-shop");
    await userEvent.click(await screen.findByRole("option", { name: /old-shop\.example/ }));
    expect(window.location.hash).toBe("#/parked?edit=old-shop.example");
    window.location.hash = "";
  });

  it("does not ask for parked domains as a user", async () => {
    const calls = mockFetch({ "GET /api/v1/sites": { body: { sites: [site("blog")] } } });
    render(<Search role="user" onClose={vi.fn()} />);
    await userEvent.type(screen.getByRole("combobox"), "blog");
    expect(await screen.findByRole("option", { name: /^blog\s*blog\.example\.com$/ })).toBeInTheDocument();
    expect(calls.map((c) => c.path)).toEqual(["/api/v1/sites"]);
  });

  it("still finds sites when the parked domains fail to load", async () => {
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [site("blog")] } },
      "GET /api/v1/parked-domains": { status: 500, body: { error: "boom" } },
    });
    render(<Search role="admin" onClose={vi.fn()} />);
    await userEvent.type(screen.getByRole("combobox"), "blog");
    expect(await screen.findByRole("option", { name: /^blog\s*blog\.example\.com$/ })).toBeInTheDocument();
  });
});
