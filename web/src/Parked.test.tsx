// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { Parked } from "./Parked";
import type { ParkedDomain } from "./parked";
import type { StatusPage } from "./pages";

import { setLanguage } from "./i18n";
import { mockFetch } from "./test-utils";

const page = (id: string, name: string, kind: StatusPage["kind"]): StatusPage => ({
  id,
  name,
  kind,
  builtin: id.startsWith("builtin-"),
  default: id.startsWith("builtin-"),
  sha256: "a".repeat(64),
  files: [{ path: "index.html", size: 900 }],
  sites: [],
  parked: [],
  createdAt: null,
  updatedAt: null,
});
const pages = [
  page("builtin-maintenance", "Built-in maintenance page", "maintenance"),
  page("builtin-parking", "Built-in parking page", "parking"),
  page("p2", "For sale", "parking"),
];
const parkedDomain = (domain: string, tls: ParkedDomain["tls"]): ParkedDomain => ({
  domain,
  page: "builtin-parking",
  tls,
  createdAt: "2026-11-19T08:00:00Z",
  updatedAt: "2026-11-19T08:00:00Z",
});

// Harness keeps the address query in state, as the app does.
function Harness({ initial = "", admin = false, agency = false, maxSites = 0 }: { initial?: string; admin?: boolean; agency?: boolean; maxSites?: number }) {
  const [query, setQuery] = useState(new URLSearchParams(initial));
  return <Parked query={query} onQuery={setQuery} admin={admin} agency={agency} maxSites={maxSites} />;
}

const account = (id: number, username: string, role: string) => ({ id, username, role, disabled: false, totpEnabled: true, passkeys: 0, requireSecondFactor: true, maxSites: 0, invited: false, invitationExpiresAt: null, email: "", unconfirmedEmail: "", lastLoginAt: null });

describe("Parked", () => {
  it("lets an admin hand a parked domain to an agency (ADR-0088 addendum 1)", async () => {
    const user = userEvent.setup();
    let list: ParkedDomain[] = [parkedDomain("old.example", { enabled: false, active: false, notAfter: null })];
    const calls = mockFetch({
      "GET /api/v1/parked-domains": () => ({ body: { parkedDomains: list } }),
      "GET /api/v1/status-pages": { body: { pages } },
      "GET /api/v1/users": { body: { users: [account(1, "kim", "admin"), account(4, "studio", "agency"), account(6, "bob", "user")] } },
      "GET /api/v1/parked-domains/old.example/tls/certificate": { body: { certificate: null } },
      "PUT /api/v1/parked-domains/old.example/owner": (body) => {
        const b = body as { owner: number };
        list = [{ ...parkedDomain("old.example", { enabled: false, active: false, notAfter: null }), ...(b.owner === 4 ? { owner: "studio" } : {}), updatedAt: "2026-11-19T09:00:00Z" }];
        return { body: list[0] };
      },
    });
    render(<Harness initial="edit=old.example" admin />);
    const select = await screen.findByRole("combobox", { name: "Owner" });
    // Only agencies can own a parked domain.
    expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual(["Server (no agency)", "studio"]);
    await user.selectOptions(select, "4");
    const form = within(screen.getByRole("form", { name: "Agency" }));
    await user.click(form.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("old.example now belongs to studio.")).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/owner"))?.body).toEqual({ owner: 4 });
    const table = within(screen.getByRole("table", { name: "Parked domains" }));
    expect(table.getByRole("columnheader", { name: /Agency/ })).toBeInTheDocument();
    expect(table.getByText("studio")).toBeInTheDocument();
  });

  it("shows no owner to managers and agencies", async () => {
    mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parkedDomain("old.example", { enabled: false, active: false, notAfter: null })] } },
      "GET /api/v1/status-pages": { body: { pages } },
    });
    render(<Harness agency />);
    const table = within(await screen.findByRole("table", { name: "Parked domains" }));
    expect(table.queryByRole("columnheader", { name: /Agency/ })).toBeNull();
  });

  it("lets an agency make a site of a parked domain only below its maximum (ADR-0088)", async () => {
    const off = { enabled: false, active: false, notAfter: null };
    let sites: { name: string }[] = [];
    mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parkedDomain("old.example", off)] } },
      "GET /api/v1/status-pages": { body: { pages } },
      "GET /api/v1/sites": () => ({ body: { sites } }),
    });
    const { unmount } = render(<Harness agency maxSites={1} />);
    const table = within(await screen.findByRole("table", { name: "Parked domains" }));
    expect(await table.findByRole("link", { name: "Make a site of old.example" })).toHaveAttribute("href", "#/sites?new=1&domain=old.example&tls=0");
    unmount();

    // At its maximum: no link in the list, and the page says why.
    sites = [{ name: "blog" }];
    const second = render(<Harness agency maxSites={1} />);
    const full = within(await screen.findByRole("table", { name: "Parked domains" }));
    await vi.waitFor(() => expect(full.queryByRole("link", { name: "Make a site of old.example" })).toBeNull());
    second.unmount();

    render(<Harness agency maxSites={1} initial="edit=old.example" />);
    expect(await screen.findByText(/Ask an admin to raise it to make a site of old\.example/)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Make a site" })).toBeNull();
  });

  it("keeps the link for an agency when its sites cannot be counted", async () => {
    mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parkedDomain("old.example", { enabled: true, active: true, notAfter: null })] } },
      "GET /api/v1/status-pages": { body: { pages } },
      "GET /api/v1/sites": { status: 500, body: { error: { code: "internal", message: "boom" } } },
    });
    render(<Harness agency maxSites={0} />);
    const table = within(await screen.findByRole("table", { name: "Parked domains" }));
    expect(table.getByRole("link", { name: "Make a site of old.example" })).toBeInTheDocument();
  });

  it("parks a domain with HTTPS and offers only parking pages", async () => {
    const user = userEvent.setup();
    let list: ParkedDomain[] = [];
    const calls = mockFetch({
      "GET /api/v1/parked-domains": () => ({ body: { parkedDomains: list } }),
      "GET /api/v1/status-pages": { body: { pages } },
      "PUT /api/v1/parked-domains/old.example": (body) => {
        const b = body as { page: string; tls: boolean };
        list = [{ ...parkedDomain("old.example", { enabled: b.tls, active: false, notAfter: null }), page: b.page }];
        return { body: list[0] };
      },
    });
    render(<Harness initial="new=1" />);
    const form = within(await screen.findByRole("form", { name: "Park a domain" }));
    const select = form.getByRole("combobox", { name: "Page" });
    expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual(["Built-in parking page (default)", "For sale"]);

    await user.type(form.getByRole("textbox", { name: "Domain" }), "localhost");
    await user.click(form.getByRole("button", { name: "Park domain" }));
    expect(form.getByRole("alert")).toHaveTextContent("needs at least two parts");

    await user.clear(form.getByRole("textbox", { name: "Domain" }));
    await user.type(form.getByRole("textbox", { name: "Domain" }), "Old.Example");
    await user.selectOptions(select, "p2");
    await user.click(form.getByRole("button", { name: "Park domain" }));
    expect(await screen.findByText("old.example is parked. It is served over HTTP until its certificate is there.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ page: "p2", tls: true });

    const table = within(screen.getByRole("table", { name: "Parked domains" }));
    expect(table.getByRole("link", { name: "old.example" })).toBeInTheDocument();
    expect(table.getByText("For sale")).toBeInTheDocument();
    expect(table.getByText("Waiting for the certificate")).toBeInTheDocument();
  });

  it("shows a failed certificate, changes and unparks a domain", async () => {
    const user = userEvent.setup();
    let list = [parkedDomain("old.example", { enabled: true, active: false, notAfter: null, error: "acme: resolver: one or more domains had a problem: [old.example: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for old.example - check that a DNS record exists for this domain]", failedAt: "2026-11-19T09:00:00Z" })];
    const calls = mockFetch({
      "GET /api/v1/parked-domains": () => ({ body: { parkedDomains: list } }),
      "GET /api/v1/status-pages": { body: { pages } },
      "PUT /api/v1/parked-domains/old.example": (body) => {
        const b = body as { page: string; tls: boolean };
        list = [{ ...parkedDomain("old.example", { enabled: b.tls, active: false, notAfter: null }), page: b.page }];
        return { body: list[0] };
      },
      "DELETE /api/v1/parked-domains/old.example": () => {
        list = [];
        return { status: 204 };
      },
      "GET /api/v1/parked-domains/old.example/tls/certificate": { body: { certificate: null } },
    });
    render(<Harness initial="edit=old.example" />);
    // The edit view has the certificate card (Certificate.test.tsx tests it).
    expect(await screen.findByRole("region", { name: "Certificate" })).toBeInTheDocument();
    expect(await screen.findByText(/The last certificate attempt failed: no DNS record/)).toBeInTheDocument();

    await user.click(screen.getByRole("checkbox", { name: /HTTPS/ }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("old.example saved.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ page: "builtin-parking", tls: false });
    const table = within(screen.getByRole("table", { name: "Parked domains" }));
    expect(table.getByText("Off")).toBeInTheDocument();

    await user.click(table.getByRole("button", { name: "Unpark old.example" }));
    await user.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Unpark old.example" }));
    expect(await screen.findByText("No domain is parked.")).toBeInTheDocument();
  });

  it("links each domain to a new site filled in with it (ADR-0048)", async () => {
    mockFetch({
      "GET /api/v1/parked-domains": {
        body: { parkedDomains: [parkedDomain("soon.example", { enabled: false, active: false, notAfter: null }), parkedDomain("tls.example", { enabled: true, active: true, notAfter: null })] },
      },
      "GET /api/v1/status-pages": { body: { pages } },
    });
    render(<Harness />);
    expect(await screen.findByRole("link", { name: "Make a site of soon.example" })).toHaveAttribute("href", "#/sites?new=1&domain=soon.example&tls=0");
    expect(screen.getByRole("link", { name: "Make a site of tls.example" })).toHaveAttribute("href", "#/sites?new=1&domain=tls.example&tls=1");
  });

  it("explains a taken domain", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [] } },
      "GET /api/v1/status-pages": { body: { pages } },
      "PUT /api/v1/parked-domains/blog.example": { status: 409, body: { error: { code: "domain_taken", message: "taken" } } },
    });
    render(<Harness initial="new=1" />);
    const form = within(await screen.findByRole("form", { name: "Park a domain" }));
    await user.type(form.getByRole("textbox", { name: "Domain" }), "blog.example");
    await user.click(form.getByRole("button", { name: "Park domain" }));
    expect(await form.findByRole("alert")).toHaveTextContent("A site already uses this domain.");
  });

  it("explains the panel's reserved domain", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [] } },
      "GET /api/v1/status-pages": { body: { pages } },
      "PUT /api/v1/parked-domains/blog.example": { status: 409, body: { error: { code: "domain_reserved", message: "reserved" } } },
    });
    render(<Harness initial="new=1" />);
    const form = within(await screen.findByRole("form", { name: "Park a domain" }));
    await user.type(form.getByRole("textbox", { name: "Domain" }), "blog.example");
    await user.click(form.getByRole("button", { name: "Park domain" }));
    expect(await form.findByRole("alert")).toHaveTextContent("This domain is the panel's own address.");
  });
});

describe("Parked in German", () => {
  it("lists the parked domains in German", async () => {
    setLanguage("de");
    mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parkedDomain("old.example", { enabled: false, active: false, notAfter: null })] } },
      "GET /api/v1/status-pages": { body: { pages } },
    });
    render(<Harness />);
    expect(await screen.findByRole("table", { name: "Geparkte Domains" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Domain parken" })).toBeInTheDocument();
    expect(screen.getByText("Aus")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Parken von old.example beenden" })).toBeInTheDocument();
  });
});

describe("Parked bulk actions (ADR-0100)", () => {
  const off = { enabled: false, active: false, notAfter: null };
  const on = { enabled: true, active: true, notAfter: "2027-02-01T00:00:00Z" };

  it("changes the page of the selected domains and skips those that show it", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parkedDomain("a.example", off), { ...parkedDomain("b.example", on), page: "p2" }] } },
      "GET /api/v1/status-pages": { body: { pages } },
      "PUT /api/v1/parked-domains/a.example": { body: parkedDomain("a.example", off) },
    });
    render(<Harness />);
    await user.click(await screen.findByRole("button", { name: "Select" }));
    await user.click(screen.getByRole("checkbox", { name: "Select all domains shown" }));
    const bar = within(screen.getByRole("region", { name: "Selected domains" }));
    expect(bar.queryByRole("button", { name: "Change owner" })).not.toBeInTheDocument();
    expect(bar.getByRole("button", { name: "Renew certificate (1/2)" })).toBeEnabled();
    await user.click(bar.getByRole("button", { name: "Change page" }));
    const chooser = screen.getByRole("region", { name: "Change page" });
    await user.selectOptions(within(chooser).getByRole("combobox"), "p2");
    await user.click(within(chooser).getByRole("button", { name: "Apply to 1 of 2" }));
    const panel = screen.getByRole("region", { name: "Show page For sale" });
    expect(await within(panel).findByText(/1 done, 1 skipped/)).toBeInTheDocument();
    expect(panel).toHaveTextContent("shows this page already");
    expect(calls.find((c) => c.method === "PUT")).toEqual({ method: "PUT", path: "/api/v1/parked-domains/a.example", body: { page: "p2", tls: false } });
  });

  it("lets an admin hand domains to an agency and unparks after the typed count", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/parked-domains": { body: { parkedDomains: [parkedDomain("a.example", off), { ...parkedDomain("b.example", off), owner: "studio" }] } },
      "GET /api/v1/status-pages": { body: { pages } },
      "GET /api/v1/users": { body: { users: [account(1, "kim", "admin"), account(4, "studio", "agency")] } },
      "PUT /api/v1/parked-domains/a.example/owner": { body: { ...parkedDomain("a.example", off), owner: "studio" } },
      "DELETE /api/v1/parked-domains/a.example": { status: 204 },
      "DELETE /api/v1/parked-domains/b.example": { status: 204 },
    });
    render(<Harness admin />);
    await user.click(await screen.findByRole("button", { name: "Select" }));
    await user.click(screen.getByRole("checkbox", { name: "Select all domains shown" }));
    await user.click(within(screen.getByRole("region", { name: "Selected domains" })).getByRole("button", { name: "Change owner" }));
    const chooser = screen.getByRole("region", { name: "Change owner" });
    await user.selectOptions(await within(chooser).findByRole("combobox", { name: "Owner" }), "4");
    await user.click(within(chooser).getByRole("button", { name: "Apply to 1 of 2" }));
    const panel = screen.getByRole("region", { name: "Hand to studio" });
    expect(await within(panel).findByText(/1 done, 1 skipped/)).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/owner"))?.body).toEqual({ owner: 4 });
    await user.click(within(panel).getByRole("button", { name: "Close" }));
    await user.click(screen.getByRole("button", { name: "Select" }));
    await user.click(screen.getByRole("checkbox", { name: "Select all domains shown" }));
    await user.click(within(screen.getByRole("region", { name: "Selected domains" })).getByRole("button", { name: "Unpark" }));
    const unpark = screen.getByRole("region", { name: "Unpark" });
    await user.type(within(unpark).getByRole("textbox"), "2 domains");
    await user.click(within(unpark).getByRole("button", { name: "Unpark 2 domains" }));
    expect(await within(unpark).findByText(/2 done/)).toBeInTheDocument();
  });
});
