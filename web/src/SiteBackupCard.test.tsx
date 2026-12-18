// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import { describe, expect, it, vi } from "vitest";
import { canBackUp, SiteBackupCard } from "./SiteBackupCard";
import { groupsForSite } from "./SiteNav";
import { SiteActions } from "./SiteStatus";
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
const state = { ready: true, running: false, overdue: false, intervalHours: 24 };
const job = { id: "0123456789abcdef", site: "blog", state: "queued", created: "2026-12-06T13:00:00Z", items: [] };

describe("canBackUp", () => {
  it("needs backups set up and the site not left out", () => {
    expect(canBackUp(null)).toBe(false);
    expect(canBackUp({ snapshots: [] })).toBe(false);
    expect(canBackUp({ snapshots: [], state: { ...state, ready: false } })).toBe(false);
    expect(canBackUp({ snapshots: [], state, excluded: { site: "blog", since: "2026-12-01T00:00:00Z" } })).toBe(false);
    expect(canBackUp({ snapshots: [], state })).toBe(true);
  });
});

describe("Create backup in the Actions menu", () => {
  it("offers it to a user once backups are set up and opens its card", async () => {
    const user = userEvent.setup();
    const onCard = vi.fn();
    const calls = mockFetch({ "GET /api/v1/sites/blog/backups": { body: { snapshots: [], state } } });
    render(<SiteActions site={blog} groups={groupsForSite(blog)} staff={false} admin={false} onTab={() => undefined} onCard={onCard} />);
    await waitFor(() => expect(calls).toHaveLength(1));
    await user.click(screen.getByRole("button", { name: "Actions" }));
    await user.click(screen.getByRole("menuitem", { name: "Create backup" }));
    expect(onCard).toHaveBeenCalledWith("backup");
  });

  it.each([
    ["backups are not set up", { snapshots: [], state: { ...state, ready: false } }],
    ["the site is left out of backups", { snapshots: [], state, excluded: { site: "blog", since: "2026-12-01T00:00:00Z" } }],
  ])("leaves it out when %s", async (_, body) => {
    const user = userEvent.setup();
    const calls = mockFetch({ "GET /api/v1/sites/blog/backups": { body } });
    render(<SiteActions site={blog} groups={groupsForSite(blog)} staff={false} admin={false} onTab={() => undefined} onCard={() => undefined} />);
    await waitFor(() => expect(calls).toHaveLength(1));
    await user.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.getByRole("menuitem", { name: "Rename…" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Create backup" })).toBeNull();
  });

  it("leaves it out, and asks nothing, for a site without an account", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({});
    const proxy: Site = { ...blog, type: "proxy", account: false, php: "" };
    render(<SiteActions site={proxy} groups={groupsForSite(proxy)} staff admin onTab={() => undefined} onCard={() => undefined} />);
    await user.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.queryByRole("menuitem", { name: "Create backup" })).toBeNull();
    expect(calls).toHaveLength(0);
  });
});

describe("Restore backup in the Actions menu", () => {
  it("links to the site's backups once there are any", async () => {
    const user = userEvent.setup();
    const snapshots = [{ id: "a".repeat(64), time: "2026-12-06T03:00:00Z", kind: "files" }];
    const calls = mockFetch({ "GET /api/v1/sites/blog/backups": { body: { snapshots, state } } });
    render(<SiteActions site={blog} groups={groupsForSite(blog)} staff={false} admin={false} onTab={() => undefined} onCard={() => undefined} />);
    await waitFor(() => expect(calls).toHaveLength(1));
    await user.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.getByRole("menuitem", { name: "Restore backup…" })).toHaveAttribute("href", "#/backups?site=blog");
  });

  it("leaves it out without backups", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({ "GET /api/v1/sites/blog/backups": { body: { snapshots: [], state } } });
    render(<SiteActions site={blog} groups={groupsForSite(blog)} staff={false} admin={false} onTab={() => undefined} onCard={() => undefined} />);
    await waitFor(() => expect(calls).toHaveLength(1));
    await user.click(screen.getByRole("button", { name: "Actions" }));
    expect(screen.queryByRole("menuitem", { name: "Restore backup…" })).toBeNull();
  });
});

describe("SiteBackupCard", () => {
  it("starts one backup at once and says when it is done", async () => {
    const calls = mockFetch({
      "POST /api/v1/sites/blog/backups/run": { status: 202, body: job },
      "GET /api/v1/backups/site-runs/0123456789abcdef": { body: { ...job, state: "done", items: [{ kind: "files", site: "blog", dataAdded: 1, files: 1, bytes: 1 }] } },
    });
    render(<SiteBackupCard site={blog} onClose={() => undefined} />);
    expect(screen.getByText("Backing up blog…")).toBeInTheDocument();
    expect(await screen.findByText("blog is backed up.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Backups" })).toHaveAttribute("href", "#/backups?site=blog");
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
  });

  it("starts one backup and follows it under StrictMode, which runs effects twice", async () => {
    const calls = mockFetch({
      "POST /api/v1/sites/blog/backups/run": { status: 202, body: job },
      "GET /api/v1/backups/site-runs/0123456789abcdef": { body: { ...job, state: "done", items: [] } },
    });
    render(
      <StrictMode>
        <SiteBackupCard site={blog} onClose={() => undefined} />
      </StrictMode>,
    );
    expect(await screen.findByText("blog is backed up.")).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
  });

  it("shows a failed backup without starting another", async () => {
    mockFetch({
      "POST /api/v1/sites/blog/backups/run": { status: 202, body: job },
      "GET /api/v1/backups/site-runs/0123456789abcdef": { body: { ...job, state: "failed", error: "the backup of the site failed" } },
    });
    render(<SiteBackupCard site={blog} onClose={() => undefined} />);
    expect(await screen.findByText("Backup failed: the backup of the site failed")).toBeInTheDocument();
  });

  it("tells a user to wait between two backups and closes", async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    mockFetch({
      "POST /api/v1/sites/blog/backups/run": { status: 429, body: { error: { code: "backup_too_soon", message: "this site was backed up on demand less than 30 minutes ago" } } },
    });
    render(<SiteBackupCard site={blog} onClose={onClose} />);
    expect(await screen.findByText("This site was backed up on demand less than 30 minutes ago. Try again later.")).toBeInTheDocument();
    expect(screen.queryByText("Backing up blog…")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Close" }));
    expect(onClose).toHaveBeenCalled();
  });
});
