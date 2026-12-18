// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { SiteNotes } from "./SiteNotes";
import type { Site } from "./sites";
import { mockFetch } from "./test-utils";

const blog: Site = {
  name: "blog",
  pool: "default",
  state: "active",
  php: "8.4",
  phpPrograms: false,
  phpMode: "",
  disabled: false,
  disabledPage: "builtin-maintenance",
  maintenance: { enabled: false, page: "builtin-maintenance", allowIps: [] },
  domains: ["blog.example.com"],
  tls: { enabled: true, active: true, hsts: true, domains: ["blog.example.com"], notAfter: "" },
  createdAt: "2026-11-19T08:00:00Z",
  updatedAt: "2026-11-19T08:00:00Z",
};

const internal = { kind: "internal", body: "Contact: jane@example.com\nhttps://example.com/ticket/1", maxLength: 10000, updatedAt: "2026-12-17T10:00:00Z", updatedBy: "kim" };
const emptyAgency = { kind: "agency", body: "", maxLength: 10000 };

describe("SiteNotes", () => {
  it("shows both notes to admins and managers, with links", async () => {
    mockFetch({ "GET /api/v1/sites/blog/notes/internal": { body: internal }, "GET /api/v1/sites/blog/notes/agency": { body: emptyAgency } });
    render(<SiteNotes site={blog} kinds={["internal", "agency"]} />);
    expect(await screen.findByRole("link", { name: "jane@example.com" })).toHaveAttribute("href", "mailto:jane@example.com");
    expect(screen.getByRole("link", { name: "https://example.com/ticket/1" })).toHaveAttribute("rel", "noopener noreferrer");
    expect(screen.getByRole("region", { name: "Internal note" })).toHaveTextContent("Last changed by kim");
    expect(screen.getByRole("region", { name: "Agency note" })).toHaveTextContent("No note yet.");
    expect(screen.getByRole("button", { name: "Add note" })).toBeInTheDocument();
  });

  it("shows only the agency note to an agency and nothing to a user", async () => {
    const calls = mockFetch({ "GET /api/v1/sites/blog/notes/agency": { body: { ...emptyAgency, body: "Child theme" } } });
    const { unmount } = render(<SiteNotes site={blog} kinds={["agency"]} />);
    expect(await screen.findByText("Child theme")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Internal note" })).toBeNull();
    expect(calls.map((c) => c.path)).toEqual(["/api/v1/sites/blog/notes/agency"]);
    unmount();

    const { container } = render(<SiteNotes site={blog} kinds={[]} />);
    expect(container).toBeEmptyDOMElement();
  });

  it("saves an edited note and removes an emptied one", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/sites/blog/notes/agency": { body: emptyAgency },
      "PUT /api/v1/sites/blog/notes/agency": (b) => ({ body: { ...emptyAgency, body: ((b as { body: string }).body ?? "").trim(), updatedAt: "2026-12-17T11:00:00Z", updatedBy: "ada" } }),
    });
    render(<SiteNotes site={blog} kinds={["agency"]} />);
    await user.click(await screen.findByRole("button", { name: "Add note" }));
    const box = screen.getByRole("textbox", { name: "Note" });
    expect(screen.getByRole("button", { name: "Save note" })).toBeDisabled();
    await user.type(box, "Theme by Ada");
    expect(screen.getByText(/12 of 10000 characters/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Save note" }));
    expect(await screen.findByText("The note is saved.")).toBeInTheDocument();
    expect(screen.getByText("Theme by Ada")).toBeInTheDocument();
    expect(calls.at(-1)).toEqual({ method: "PUT", path: "/api/v1/sites/blog/notes/agency", body: { body: "Theme by Ada" } });

    await user.click(screen.getByRole("button", { name: "Edit note" }));
    await user.clear(screen.getByRole("textbox", { name: "Note" }));
    await user.click(screen.getByRole("button", { name: "Save note" }));
    await waitFor(() => expect(screen.getByText("The note is removed.")).toBeInTheDocument());
    expect(screen.getByText("No note yet.")).toBeInTheDocument();
  });

  it("refuses a note over the limit before sending it", async () => {
    const user = userEvent.setup();
    mockFetch({ "GET /api/v1/sites/blog/notes/agency": { body: { ...emptyAgency, maxLength: 5 } } });
    render(<SiteNotes site={blog} kinds={["agency"]} />);
    await user.click(await screen.findByRole("button", { name: "Add note" }));
    await user.type(screen.getByRole("textbox", { name: "Note" }), "abcdef");
    expect(screen.getByText("The note has more than 5 characters.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save note" })).toBeDisabled();
  });
});
