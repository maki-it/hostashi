// SPDX-License-Identifier: AGPL-3.0-or-later

import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { Doctor, SITE_PAGE } from "./Doctor";
import type { DoctorReport } from "./doctor";
import { setLanguage } from "./i18n";
import { mockFetch } from "./test-utils";

const report: DoctorReport = {
  status: "fail",
  checkedAt: "2026-11-20T09:30:00Z",
  counts: { ok: 2, warn: 1, fail: 1 },
  checks: [
    { id: "system.os", status: "ok", summary: "Debian GNU/Linux 13 (trixie) is supported" },
    { id: "system.quota", status: "warn", summary: "/home: no project quota, sites get no disk limit", hint: "Run the installer again." },
    { id: "site.disk", site: "shop", status: "ok", summary: "disk space: 1.0 GiB of 10.0 GiB (10 %)" },
    { id: "site.tls", site: "shop", status: "fail", summary: "certificate expired on 2026-11-01", hint: "The renewal did not work." },
  ],
};

// Harness keeps the address query in state, as the app does.
function Harness({ initial = "" }: { initial?: string }) {
  const [query, setQuery] = useState(new URLSearchParams(initial));
  return <Doctor query={query} onQuery={setQuery} />;
}

const rowTexts = (name: string) =>
  within(screen.getByRole("table", { name }))
    .getAllByRole("row")
    .slice(1)
    .map((r) => r.textContent ?? "");

// Many sites, one with a problem, to see the page fold the rest away.
function manySites(n: number): DoctorReport {
  const checks: DoctorReport["checks"] = [{ id: "system.os", status: "ok", summary: "Debian GNU/Linux 13 (trixie) is supported" }];
  for (let i = 0; i < n; i++) {
    const site = "site" + String(i).padStart(4, "0");
    checks.push({ id: "site.disk", site, status: "ok", summary: "disk space: 1.0 GiB of 10.0 GiB (10 %)" });
    checks.push({ id: "site.tls", site, status: i === 7 ? "warn" : "ok", summary: i === 7 ? "certificate valid until 2026-12-01 (5 days)" : "certificate valid" });
  }
  return { status: "warn", checkedAt: "2026-11-20T09:30:00Z", counts: { ok: checks.length - 1, warn: 1, fail: 0 }, checks };
}

describe("Doctor", () => {
  it("shows the server's problems and one row per site with problems", async () => {
    mockFetch({ "GET /api/v1/doctor?lang=en": { body: report } });
    render(<Harness />);

    expect(await screen.findByText("1 check failed, 1 warning.")).toBeInTheDocument();
    const server = rowTexts("Server checks");
    expect(server).toHaveLength(1);
    expect(server[0]).toContain("Disk limits");
    expect(server[0]).toContain("Run the installer again.");
    expect(screen.queryByText("Operating system")).not.toBeInTheDocument();

    const sites = rowTexts("Sites");
    expect(sites).toHaveLength(1);
    expect(sites[0]).toContain("shop");
    expect(sites[0]).toContain("Certificate");
    expect(sites[0]).toContain("The renewal did not work.");
    expect(sites[0]).toContain("Failed");
    expect(sites[0]).not.toContain("disk space");
    expect(screen.getByRole("link", { name: "shop" })).toHaveAttribute("href", "#/sites/shop");
  });

  it("unfolds the server's OK checks and all checks of a site", async () => {
    const user = userEvent.setup();
    mockFetch({ "GET /api/v1/doctor?lang=en": { body: report } });
    render(<Harness />);

    await user.click(await screen.findByRole("button", { name: "Show 1 OK check" }));
    expect(rowTexts("Server checks")).toHaveLength(2);
    expect(rowTexts("Server checks")[1]).toContain("Operating system");
    await user.click(screen.getByRole("button", { name: "Hide OK checks" }));
    expect(rowTexts("Server checks")).toHaveLength(1);

    const more = screen.getByRole("button", { name: "2 checks" });
    expect(more).toHaveAttribute("aria-expanded", "false");
    await user.click(more);
    expect(more).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByText("disk space: 1.0 GiB of 10.0 GiB (10 %)")).toBeInTheDocument();
  });

  it("speaks German", async () => {
    setLanguage("de");
    mockFetch({ "GET /api/v1/doctor?lang=de": { body: report } });
    render(<Harness />);

    expect(await screen.findByText("1 Prüfung fehlgeschlagen, 1 Warnung.")).toBeInTheDocument();
    expect(rowTexts("Server-Prüfungen")[0]).toContain("Speicherlimits");
    expect(rowTexts("Sites")[0]).toContain("Zertifikat");
    expect(rowTexts("Sites")[0]).toContain("Fehlgeschlagen");
    expect(screen.getByRole("button", { name: "1 OK-Prüfung zeigen" })).toBeInTheDocument();
  });

  // The server writes summaries and hints; switching the language asks
  // for them again.
  it("loads the texts again in the new language", async () => {
    const german = {
      ...report,
      checks: report.checks.map((c) =>
        c.id === "system.quota" ? { ...c, summary: "/home: kein Project Quota, Sites bekommen kein Speicherlimit" } : c,
      ),
    };
    const calls = mockFetch({ "GET /api/v1/doctor?lang=en": { body: report }, "GET /api/v1/doctor?lang=de": { body: german } });
    render(<Harness />);
    expect(await screen.findByText("/home: no project quota, sites get no disk limit")).toBeInTheDocument();

    act(() => setLanguage("de"));
    expect(await screen.findByText("/home: kein Project Quota, Sites bekommen kein Speicherlimit")).toBeInTheDocument();
    expect(calls.map((c) => c.path)).toEqual(["/api/v1/doctor?lang=en", "/api/v1/doctor?lang=de"]);
  });

  it("keeps checks with the same ID apart", async () => {
    const logged = vi.spyOn(console, "error").mockImplementation(() => undefined);
    mockFetch({
      "GET /api/v1/doctor?lang=en": {
        body: {
          ...report,
          checks: [
            { id: "system.disk", status: "warn", summary: "/: 3.7 GiB free of 39.2 GiB (9 %)" },
            { id: "system.disk", status: "warn", summary: "/srv/vol1: 3.1 GiB free of 39.1 GiB (8 %)" },
          ],
        },
      },
    });
    render(<Harness />);

    await screen.findByRole("table", { name: "Server checks" });
    expect(rowTexts("Server checks")).toHaveLength(2);
    expect(logged.mock.calls.flat().join(" ")).not.toContain("same key");
    logged.mockRestore();
  });

  it("leaves the panel's settings to the System page", async () => {
    const calls = mockFetch({ "GET /api/v1/doctor?lang=en": { body: report } });
    render(<Harness />);

    expect(await screen.findByText("1 check failed, 1 warning.")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: /Panel certificate/ })).toBeNull();
    expect(screen.queryByRole("region", { name: "Real visitor address of the panel" })).toBeNull();
    expect(calls.map((c) => c.path)).toEqual(["/api/v1/doctor?lang=en"]);
  });

  it("links the panel certificate check to the System page", async () => {
    mockFetch({
      "GET /api/v1/doctor?lang=en": {
        body: { ...report, checks: [{ id: "panel.tls", status: "warn", summary: "certificate for panel.example.com valid until 2026-12-10 (15 days)", hint: "See System → Panel certificate." }] },
      },
    });
    render(<Harness />);

    expect(await screen.findByText("Panel certificate")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "System" })).toHaveAttribute("href", "#/system");
  });

  it("links the jails check to the blocked addresses", async () => {
    mockFetch({
      "GET /api/v1/doctor?lang=en": {
        body: { ...report, checks: [{ id: "service.fail2ban.jails", status: "warn", summary: "not running: sshd", hint: "Check the jails." }] },
      },
    });
    render(<Harness />);

    expect(await screen.findByText("Brute-force protection jails")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Firewall" })).toHaveAttribute("href", "#/firewall?tab=blocked");
  });

  it("folds the sites without problems away and finds any site", async () => {
    const user = userEvent.setup();
    mockFetch({ "GET /api/v1/doctor?lang=en": { body: manySites(250) } });
    render(<Harness />);

    await screen.findByRole("table", { name: "Sites" });
    expect(rowTexts("Sites")).toHaveLength(1);
    expect(rowTexts("Sites")[0]).toContain("site0007");
    expect(screen.getByText("249 sites without problems.")).toBeInTheDocument();
    expect(screen.getByText("The check is OK.")).toBeInTheDocument();

    await user.type(screen.getByLabelText("Find a site"), "site012");
    expect(rowTexts("Sites")).toHaveLength(10);
    expect(rowTexts("Sites")[0]).toContain("2 checks, all OK");

    await user.clear(screen.getByLabelText("Find a site"));
    await user.click(screen.getByRole("button", { name: "Show all sites" }));
    // The site with a problem comes first, then the first page.
    const rows = rowTexts("Sites");
    expect(rows).toHaveLength(SITE_PAGE);
    expect(rows[0]).toContain("site0007");
    expect(screen.getByText("100 of 250 sites shown.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show 100 more" }));
    await user.click(screen.getByRole("button", { name: "Show 50 more" }));
    expect(rowTexts("Sites")).toHaveLength(250);
  });

  it("checks again", async () => {
    const user = userEvent.setup();
    let current = report;
    const calls = mockFetch({ "GET /api/v1/doctor?lang=en": () => ({ body: current }) });
    render(<Harness />);
    await screen.findByRole("table", { name: "Sites" });

    current = { status: "ok", checkedAt: "2026-11-20T09:31:00Z", counts: { ok: 1, warn: 0, fail: 0 }, checks: [report.checks[0]!] };
    await user.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByText("Everything is fine.")).toBeInTheDocument();
    expect(screen.getByText("The check is OK.")).toBeInTheDocument();
    expect(screen.queryByRole("table", { name: "Sites" })).toBeNull();
    expect(calls.filter((c) => c.path === "/api/v1/doctor?lang=en").length).toBe(2);
  });

  it("explains an agent that does not answer", async () => {
    mockFetch({ "GET /api/v1/doctor?lang=en": { status: 503, body: { error: { code: "agent_unavailable", message: "x" } } } });
    render(<Harness />);
    expect(await screen.findByRole("alert")).toHaveTextContent("The checks could not be run. Try again.");
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});
