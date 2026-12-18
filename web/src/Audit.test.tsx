// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { Audit } from "./Audit";
import { setLanguage } from "./i18n";
import { actionGroups, actionLabel, auditDays, auditQuery, dayOf, detailPairs, detailRows, diffRows, exportUrl, failed, localDay, machine, origin, shortIp, type AuditEntry } from "./audit";

const entry = (id: number, over: Partial<AuditEntry> = {}): AuditEntry => ({
  id,
  at: "2026-11-21T10:00:00Z",
  userId: 1,
  actor: "kim",
  action: "site.create",
  target: "shop",
  detail: {},
  ip: "",
  diff: {},
  ...over,
});

// stubAudit answers the audit routes and records the queries of the list.
function stubAudit(pages: (q: URLSearchParams) => { entries: AuditEntry[]; next: string | null }) {
  const lists: URLSearchParams[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL) => {
      const url = new URL(String(input), "https://panel.test");
      let body: unknown;
      if (url.pathname === "/api/v1/audit/actions") body = { actions: ["login", "login.failed", "site.cert.upload", "site.create"] };
      else if (url.pathname === "/api/v1/audit") {
        lists.push(url.searchParams);
        body = pages(url.searchParams);
      } else throw new Error("unexpected request " + url.pathname);
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    }),
  );
  return lists;
}

function Harness({ initial = "" }: { initial?: string }) {
  const [query, setQuery] = useState(new URLSearchParams(initial));
  return <Audit query={query} onQuery={setQuery} />;
}

// rows are the entries of the table, without its header and day rows.
const rows = () =>
  within(screen.getByRole("table", { name: "Audit log" }))
    .getAllByRole("row")
    .slice(1)
    .filter((r) => !r.classList.contains("ui-audit-day"))
    .map((r) => r.textContent ?? "");

describe("Audit", () => {
  it("lists entries with details and pages to older ones", async () => {
    const user = userEvent.setup();
    const lists = stubAudit((q) =>
      q.get("before") === "2"
        ? { entries: [entry(1, { action: "login.failed", actor: "", userId: null, target: "=evil", detail: { ip: "192.0.2.7" }, ip: "192.0.2.7" })], next: null }
        : {
            entries: [
              entry(3, { actor: "anna", userId: null }),
              entry(2, { detail: { php: "8.4", ip: "192.0.2.1" }, ip: "192.0.2.1", diff: { php: { old: "8.3", new: "8.4" }, hsts: { old: null, new: "true" } } }),
            ],
            next: "2",
          },
    );
    render(<Harness />);

    await screen.findByRole("table", { name: "Audit log" });
    expect(rows()[0]).toContain("anna (deleted)");
    expect(rows()[1]).toContain("192.0.2.1");
    // The address shows once, in its own column, not again in the details.
    expect(rows()[1]).not.toContain("ip192.0.2.1");
    const changes = within(screen.getByRole("table", { name: "Audit log" })).getByLabelText("Changes");
    expect(changes.textContent).toContain("php8.3 →  changed to 8.4");
    expect(changes.textContent).toContain("hsts(none) →  changed to true");

    await user.click(screen.getByRole("button", { name: "Show older entries" }));
    await waitFor(() => expect(rows()).toHaveLength(3));
    expect(rows()[2]).toContain("Sign-in failed");
    expect(rows()[2]).toContain("Failed");
    expect(rows()[2]).toContain("Not signed in");
    expect(rows()[2]).toContain("=evil");
    expect(screen.queryByRole("button", { name: "Show older entries" })).not.toBeInTheDocument();
    expect(lists.at(-1)?.get("before")).toBe("2");
  });

  it("filters through the address and exports the same filter", async () => {
    const user = userEvent.setup();
    const lists = stubAudit(() => ({ entries: [], next: null }));
    render(<Harness initial="target=shop&ip=192.0.2.9" />);

    expect(await screen.findByText("No entry matches the filters.")).toBeInTheDocument();
    expect(lists[0]?.get("target")).toBe("shop");
    expect(lists[0]?.get("ip")).toBe("192.0.2.9");

    await user.selectOptions(screen.getByRole("combobox", { name: "Action" }), "site");
    await waitFor(() => expect(lists.at(-1)?.get("action")).toBe("site"));

    const csv = screen.getByRole("link", { name: "CSV" });
    expect(csv.getAttribute("href")).toContain("format=csv");
    expect(csv.getAttribute("href")).toContain("action=site");
    expect(csv.getAttribute("href")).toContain("target=shop");
    expect(screen.getByRole("link", { name: "JSON" }).getAttribute("href")).toContain("format=json");
  });

  it("offers a group filter only for groups with several actions", async () => {
    stubAudit(() => ({ entries: [], next: null }));
    render(<Harness />);
    await screen.findByText("The audit log is empty.");
    await screen.findByRole("option", { name: "All: Sites" });
    expect(screen.getByRole("option", { name: "All: Logins" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Site certificate uploaded" })).toHaveValue("site.cert.upload");
  });
});

describe("Audit of a bulk action", () => {
  it("shows only the run's entries until the filter is dropped", async () => {
    const user = userEvent.setup();
    const lists = stubAudit(() => ({ entries: [entry(1)], next: null }));
    render(<Harness initial="bulk=AAAAAAAAAAAAAAAAAAAA-_" />);
    await screen.findByRole("table", { name: "Audit log" });
    expect(lists.at(-1)?.get("bulk")).toBe("AAAAAAAAAAAAAAAAAAAA-_");
    expect(screen.getByText("Entries of one bulk action")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show all entries" }));
    await waitFor(() => expect(lists.at(-1)?.has("bulk")).toBe(false));
    expect(screen.queryByText("Entries of one bulk action")).not.toBeInTheDocument();
  });
});

describe("Audit in German", () => {
  it("names the columns and the action groups", async () => {
    setLanguage("de");
    stubAudit(() => ({ entries: [entry(1)], next: null }));
    render(<Harness />);
    const table = await screen.findByRole("table", { name: "Audit-Log" });
    expect(within(table).getByRole("columnheader", { name: "Ereignis" })).toBeInTheDocument();
    expect(within(table).getByText("Site angelegt")).toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Sites" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Alle: Sites" })).toBeInTheDocument();
  });
});

describe("audit helpers", () => {
  it("turns local days into a time range that includes the last day", () => {
    const q = auditQuery({ from: "2026-11-01", to: "2026-11-21", actor: " kim ", target: "" });
    expect(q.get("since")).toBe(new Date(2026, 10, 1).toISOString());
    expect(q.get("until")).toBe(new Date(2026, 10, 22).toISOString());
    expect(q.get("actor")).toBe("kim");
    expect(q.has("target")).toBe(false);
    expect(auditQuery({ from: "21.11.2026" }).has("since")).toBe(false);
    expect(localDay("2026-12-31", 1)?.getFullYear()).toBe(2027);
  });

  it("filters for AI assistants only with via=mcp", () => {
    expect(auditQuery({ via: "mcp" }).get("via")).toBe("mcp");
    expect(auditQuery({ via: "token" }).get("via")).toBe("token");
    expect(auditQuery({ via: "" }).has("via")).toBe(false);
    expect(auditQuery({ via: "other" }).has("via")).toBe(false);
  });

  it("filters for one bulk action only with an id of the right form", () => {
    expect(auditQuery({ bulk: "AAAAAAAAAAAAAAAAAAAA-_" }).get("bulk")).toBe("AAAAAAAAAAAAAAAAAAAA-_");
    expect(auditQuery({ bulk: "short" }).has("bulk")).toBe(false);
    expect(auditQuery({ bulk: "AAAAAAAAAAAAAAAAAAAA+/" }).has("bulk")).toBe(false);
  });

  it("orders the changes and fills a missing side", () => {
    expect(diffRows({ z: { old: "1", new: null }, a: { old: null, new: "x" } })).toEqual([
      { field: "a", old: "", new: "x" },
      { field: "z", old: "1", new: "" },
    ]);
    expect(diffRows(undefined)).toEqual([]);
  });

  it("builds the export address", () => {
    expect(exportUrl("csv", {})).toBe("/api/v1/audit/export?format=csv");
  });

  it("groups actions and shows details", () => {
    expect(actionGroups(["user.create", "login", "site.create", "site.delete"])).toEqual([
      { prefix: "login", actions: ["login"] },
      { prefix: "site", actions: ["site.create", "site.delete"] },
      { prefix: "user", actions: ["user.create"] },
    ]);
    expect(detailPairs({ z: "1", a: 2, b: { c: true } })).toEqual([
      ["a", "2"],
      ["b", '{"c":true}'],
      ["z", "1"],
    ]);
  });

  it("shortens long IPv6 addresses only", () => {
    expect(shortIp("192.0.2.1")).toBe("192.0.2.1");
    expect(shortIp("255.255.255.255")).toBe("255.255.255.255");
    expect(shortIp("2001:db8::1")).toBe("2001:db8::1");
    expect(shortIp("::ffff:192.0.2.1")).toBe("::ffff:192.0.2.1");
    expect(shortIp("2a01:4f8:c012:3456:789a:bcde:f012:3456")).toBe("2a01:4f8:c012:…:3456");
    expect(shortIp("fe80::1234:5678:9abc:def0:1111")).toBe("fe80::1234:…:1111");
    expect(shortIp("2001:db8:1234:5678:9abc::")).toBe("2001:db8:1234:5678:9abc::");
    expect(shortIp("fe80::1234:5678:9abc:def0%eth0")).toBe("fe80::1234:5678:9abc:def0%eth0");
    expect(shortIp("")).toBe("");
  });

  it("names actions in words and keeps unknown ones as code", () => {
    expect(actionLabel("site.pagecache.purge")).toBe("Page cache emptied");
    expect(actionLabel("site.brand_new")).toBe("site.brand_new");
    setLanguage("de");
    expect(actionLabel("site.pagecache.purge")).toBe("Seiten-Cache geleert");
    setLanguage("en");
  });

  it("marks refused and failed entries", () => {
    expect(failed({ action: "login.failed", detail: {} })).toBe(true);
    expect(failed({ action: "token.rejected", detail: {} })).toBe(true);
    expect(failed({ action: "service.action", detail: { result: "error" } })).toBe(true);
    expect(failed({ action: "service.action", detail: { result: "ok" } })).toBe(false);
  });

  it("moves token, source and changed values out of the details", () => {
    const e = entry(1, {
      actor: "",
      detail: { ip: "192.0.2.1", via: "mcp", apiToken: "Claude", apiTokenId: "2", tool: "purge", source: "webhook", php: "8.4", branch: "main" },
      diff: { php: { old: "8.3", new: "8.4" } },
    });
    expect(detailRows(e)).toEqual([["branch", "main"]]);
    expect(origin(e.detail)).toEqual({ kind: "mcp", token: "Claude", tool: "purge" });
    expect(origin({ via: "token", apiToken: "deploy" })).toEqual({ kind: "token", token: "deploy" });
    expect(origin({})).toBeNull();
    expect(machine(e)).toBe("webhook");
    expect(machine({ detail: {}, ip: "192.0.2.1" })).toBe("anonymous");
    expect(machine({ detail: {}, ip: "" })).toBe("system");
  });

  it("groups by day and folds equal entries that follow each other", () => {
    const dl = (id: number, at: string) => entry(id, { action: "files.download", at, detail: { path: "a.svg" } });
    const days = auditDays([
      dl(5, "2026-11-21T12:00:03Z"),
      dl(4, "2026-11-21T12:00:02Z"),
      entry(3, { at: "2026-11-21T11:00:00Z" }),
      dl(2, "2026-11-21T10:00:00Z"),
      dl(1, "2026-11-19T10:00:00Z"),
    ]);
    expect(days.map((d) => d.day)).toEqual([dayOf("2026-11-21T12:00:03Z"), dayOf("2026-11-19T10:00:00Z")]);
    expect(days[0]?.runs.map((r) => r.entries.map((e) => e.id))).toEqual([[5, 4], [3], [2]]);
    // Changes are never folded: each one says something else.
    const ch = (id: number) => entry(id, { diff: { php: { old: "8.3", new: "8.4" } } });
    expect(auditDays([ch(2), ch(1)])[0]?.runs).toHaveLength(2);
  });

  it("shows a run once with its count and opens it", async () => {
    const user = userEvent.setup();
    const dl = (id: number) => entry(id, { action: "files.download", at: `2026-11-21T10:00:0${id}Z`, detail: { path: "a.svg" } });
    stubAudit(() => ({ entries: [dl(3), dl(2), dl(1)], next: null }));
    render(<Harness />);
    await screen.findByRole("table", { name: "Audit log" });
    expect(rows()).toHaveLength(1);
    await user.click(screen.getByRole("button", { name: "3 times" }));
    expect(rows()).toHaveLength(3);
    await user.click(screen.getByRole("button", { name: "Fold" }));
    expect(rows()).toHaveLength(1);
  });

  it("marks an entry of a bulk action and filters by its run", async () => {
    const user = userEvent.setup();
    const bulk = "AAAAAAAAAAAAAAAAAAAAAA";
    const lists = stubAudit(() => ({ entries: [entry(1, { detail: { bulk, php: "8.4" } })], next: null }));
    render(<Harness />);
    await screen.findByRole("table", { name: "Audit log" });
    expect(rows()[0]).not.toContain(bulk);
    await user.click(screen.getByRole("button", { name: "Show only this bulk action" }));
    await waitFor(() => expect(lists.at(-1)?.get("bulk")).toBe(bulk));
    expect(screen.getByText("Entries of one bulk action")).toBeInTheDocument();
  });

  it("filters by a value of a row and resets the filters", async () => {
    const user = userEvent.setup();
    const lists = stubAudit(() => ({ entries: [entry(1, { ip: "192.0.2.1" })], next: null }));
    render(<Harness />);
    await screen.findByRole("table", { name: "Audit log" });
    await user.click(screen.getByRole("button", { name: "Show only entries by kim" }));
    await waitFor(() => expect(lists.at(-1)?.get("actor")).toBe("kim"));
    await user.click(screen.getByRole("button", { name: "Show only entries for shop" }));
    await user.click(screen.getByRole("button", { name: "Show only entries from address 192.0.2.1" }));
    await waitFor(() => expect(lists.at(-1)?.get("ip")).toBe("192.0.2.1"));
    expect(lists.at(-1)?.get("target")).toBe("shop");
    await user.click(screen.getByRole("button", { name: "Reset filters" }));
    await waitFor(() => expect(lists.at(-1)?.has("actor")).toBe(false));
    expect(screen.queryByRole("button", { name: "Reset filters" })).not.toBeInTheDocument();
  });

  it("shows a long IPv6 address short, in full in the tooltip, and copies it in full", async () => {
    const user = userEvent.setup();
    const ip = "2a01:4f8:c012:3456:789a:bcde:f012:3456";
    stubAudit(() => ({ entries: [entry(1, { ip }), entry(2, { ip: "192.0.2.1" })], next: null }));
    render(<Harness />);

    await screen.findByRole("table", { name: "Audit log" });
    expect(rows()[0]).toContain("2a01:4f8:c012:…:3456");
    expect(rows()[0]).not.toContain(ip);
    expect(rows()[1]).toContain("192.0.2.1");
    expect(screen.getByRole("button", { name: `Show only entries from address ${ip}` })).toHaveTextContent("2a01:4f8:c012:…:3456");
    const button = screen.getByRole("button", { name: `Copy IP address ${ip}` });
    await user.click(button);
    expect(await navigator.clipboard.readText()).toBe(ip);
    expect(await within(button).findByRole("status")).toHaveProperty("textContent", "Copied");
  });
});
