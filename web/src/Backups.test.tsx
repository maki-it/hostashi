// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import { Backups } from "./Backups";
import type { BackupInfo } from "./backups";
import { setLanguage } from "./i18n";
import { mockFetch } from "./test-utils";

const status = { running: false, ok: false, items: [], maintenanceOk: true };
const defaults = { version: 1, retention: { hourly: 0, daily: 7, weekly: 4, monthly: 6, yearly: 0 }, intervalHours: 24, windowStart: 1, windowEnd: 5, readParts: 12, deletedSiteDays: 0 };
const target = { user: "u123456", host: "u123456.your-storagebox.de", port: 23, path: "hostashi" };
const pub = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGtest hostashi-backup@web3";

const fresh: BackupInfo = { settings: defaults, publicKey: "", hostKey: "", ready: false, status };
const withTarget: BackupInfo = { ...fresh, settings: { ...defaults, target }, publicKey: pub };
const ready: BackupInfo = {
  ...withTarget,
  hostKey: "SHA256:abc",
  ready: true,
  status: { ...status, ok: true, started: "2026-11-19T01:12:00Z", finished: "2026-11-19T01:20:00Z" },
};

// Harness keeps the address query in state, as the app does.
function Harness({ initial = "", role = "admin" }: { initial?: string; role?: string }) {
  const [query, setQuery] = useState(new URLSearchParams(initial));
  return <Backups query={query} onQuery={setQuery} role={role} />;
}

const snapFiles = "a".repeat(64);
const snapDB = "b".repeat(64);

describe("Backups", () => {
  it("sets a Storage Box target and shows the key", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/backups": { body: fresh },
      "PUT /api/v1/backups/settings": { body: withTarget },
    });
    render(<Harness />);
    expect(await screen.findByText(/Not set up yet/)).toBeInTheDocument();
    await user.type(screen.getByLabelText("User"), "u123456");
    await user.type(screen.getByLabelText("Host"), "U123456.your-storagebox.de ");
    const port = screen.getByLabelText("Port");
    await user.clear(port);
    await user.type(port, "23");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByLabelText("Public key")).toHaveTextContent(pub);
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ ...defaults, target });
    expect(screen.getByRole("heading", { name: "Host key" })).toBeInTheDocument();
  });

  it("sets a plain SFTP server on port 22 by default", async () => {
    const user = userEvent.setup();
    const nas = { user: "backup_web3", host: "192.0.2.10", port: 22, path: "/srv/backups/web3" };
    const calls = mockFetch({
      "GET /api/v1/backups": { body: fresh },
      "PUT /api/v1/backups/settings": { body: { ...fresh, settings: { ...defaults, target: nas }, publicKey: pub } },
    });
    render(<Harness />);
    expect(await screen.findByText(/Not set up yet/)).toBeInTheDocument();
    expect(screen.getByLabelText("Port")).toHaveValue("22");
    await user.type(screen.getByLabelText("User"), "backup_web3");
    await user.type(screen.getByLabelText("Host"), "192.0.2.10");
    const dir = screen.getByLabelText("Directory");
    await user.clear(dir);
    await user.type(dir, "/srv/backups/web3");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByLabelText("Public key")).toHaveTextContent(pub);
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ ...defaults, target: nas });
    expect(screen.queryByText(/Hetzner.s console/)).not.toBeInTheDocument();
  });

  it("runs backups every hour and keeps hourly and yearly snapshots", async () => {
    const user = userEvent.setup();
    const nas = { user: "backup", host: "192.0.2.10", port: 22, path: "hostashi" };
    const hourly = { ...defaults, target: nas, intervalHours: 1, retention: { ...defaults.retention, hourly: 48, yearly: 3 } };
    const calls = mockFetch({
      "GET /api/v1/backups": { body: fresh },
      "PUT /api/v1/backups/settings": { body: { ...fresh, settings: hourly, publicKey: pub } },
    });
    render(<Harness />);
    expect(await screen.findByLabelText("Start from (hour)")).toBeInTheDocument();
    await user.type(screen.getByLabelText("User"), "backup");
    await user.type(screen.getByLabelText("Host"), "192.0.2.10");
    await user.selectOptions(screen.getByLabelText("Run backups"), "Every hour");
    expect(screen.queryByLabelText("Start from (hour)")).not.toBeInTheDocument();
    expect(screen.getByText(/skips that one/)).toBeInTheDocument();
    const h = screen.getByLabelText("Hourly");
    await user.clear(h);
    await user.type(h, "48");
    const y = screen.getByLabelText("Yearly");
    await user.clear(y);
    await user.type(y, "3");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByLabelText("Public key")).toHaveTextContent(pub);
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual(hourly);
    expect(screen.getByLabelText("Run backups")).toHaveValue("1");
  });

  it("shows an older server's settings as daily without hourly or yearly snapshots", async () => {
    const old = { version: 1, retention: { daily: 7, weekly: 4, monthly: 6 }, windowStart: 1, windowEnd: 5, readParts: 12 };
    mockFetch({ "GET /api/v1/backups": { body: { ...fresh, settings: old } } });
    render(<Harness />);
    expect(await screen.findByLabelText("Run backups")).toHaveValue("24");
    expect(screen.getByLabelText("Hourly")).toHaveValue("0");
    expect(screen.getByLabelText("Yearly")).toHaveValue("0");
    expect(screen.getByLabelText("Deleted sites (days)")).toHaveValue("0");
  });

  it("removes the backups of deleted sites after the days set", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/backups": { body: withTarget },
      "PUT /api/v1/backups/settings": { body: { ...withTarget, settings: { ...defaults, target, deletedSiteDays: 90 } } },
    });
    render(<Harness />);
    const days = await screen.findByLabelText("Deleted sites (days)");
    await user.clear(days);
    await user.type(days, "90");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("Saved.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ ...defaults, target, deletedSiteDays: 90 });
  });

  it("lists what the last run removed of deleted sites", async () => {
    mockFetch({
      "GET /api/v1/backups": {
        body: { ...ready, status: { ...ready.status, removed: [{ site: "old", snapshots: 3, expired: true }], removeError: "repository locked" } },
      },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/backups/deleted": { body: { sites: [] } },
    });
    render(<Harness />);
    expect(await screen.findByText(/Removed 3 snapshots of the deleted site/)).toHaveTextContent("old (expired).");
    expect(screen.getByText(/Removing backups of deleted sites failed: repository locked/)).toBeInTheDocument();
  });

  it("shows an overdue backup with the interval", async () => {
    mockFetch({
      "GET /api/v1/backups": { body: { ...ready, overdue: true, settings: { ...ready.settings, intervalHours: 6 } } },
      "GET /api/v1/sites": { body: { sites: [] } },
    });
    render(<Harness />);
    expect(await screen.findByText(/No backup has finished in the last 8 hours, although backups run every 6 hours/)).toBeInTheDocument();
    expect(screen.getByText("Overdue")).toBeInTheDocument();
  });

  it("warns when a Storage Box is set on another port than 23", async () => {
    const user = userEvent.setup();
    mockFetch({ "GET /api/v1/backups": { body: fresh } });
    render(<Harness />);
    await user.type(await screen.findByLabelText("Host"), "u123456.your-storagebox.de");
    expect(screen.getByText("Hetzner Storage Boxes serve SFTP on port 23.")).toBeInTheDocument();
    const port = screen.getByLabelText("Port");
    await user.clear(port);
    await user.type(port, "23");
    expect(screen.queryByText("Hetzner Storage Boxes serve SFTP on port 23.")).not.toBeInTheDocument();
  });

  it("shows the fingerprint and trusts the key only on confirmation", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/backups": { body: withTarget },
      "POST /api/v1/backups/hostkey/scan": { body: { key: "ssh-ed25519 AAAAhost", fingerprint: "SHA256:abc" } },
      "PUT /api/v1/backups/hostkey": { body: ready },
      "GET /api/v1/sites": { body: { sites: [] } },
    });
    render(<Harness />);
    await user.click(await screen.findByRole("button", { name: "Fetch the host key" }));
    expect(await screen.findByText(/Compare it with the fingerprint of the server/)).toHaveTextContent("SHA256:abc");
    expect(calls.filter((c) => c.method === "PUT")).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "Trust this key" }));
    expect(await screen.findByText("Trusted:")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ key: "ssh-ed25519 AAAAhost" });
    expect(await screen.findByText("No sites yet.")).toBeInTheDocument();
  });

  it("explains an unreachable target", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/backups": { body: withTarget },
      "POST /api/v1/backups/hostkey/scan": { status: 502, body: { error: { code: "unreachable", message: "x" } } },
    });
    render(<Harness />);
    await user.click(await screen.findByRole("button", { name: "Fetch the host key" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("did not answer over SSH");
  });

  it("starts a backup", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/backups": { body: ready },
      "POST /api/v1/backups/run": { status: 202 },
      "GET /api/v1/sites": { body: { sites: [] } },
    });
    render(<Harness />);
    expect(await screen.findByText("The last backup succeeded.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back up now" }));
    expect(await screen.findByText(/Backup started/)).toBeInTheDocument();
    expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/backups/run")).toBe(true);
  });

  it("restores files and imports a dump into a new database", async () => {
    const user = userEvent.setup();
    const restore = { site: "blog", files: 3, bytes: 10, state: "done" };
    const calls = mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }] } },
      "GET /api/v1/sites/blog/backups": {
        body: {
          snapshots: [
            { id: snapFiles, time: "2026-11-19T01:12:00Z", kind: "files" },
            { id: snapDB, time: "2026-11-19T01:13:00Z", kind: "db", database: "blog_wp" },
          ],
        },
      },
      ["POST /api/v1/sites/blog/backups/" + snapFiles + "/restore"]: {
        status: 202,
        body: { ...restore, id: "1111111111111111", snapshot: snapFiles, kind: "files", dir: "restore-1", state: "queued" },
      },
      "GET /api/v1/backups/restores/1111111111111111": { body: { ...restore, id: "1111111111111111", kind: "files", dir: "restore-1" } },
      ["POST /api/v1/sites/blog/backups/" + snapDB + "/restore"]: {
        status: 202,
        body: { ...restore, id: "2222222222222222", kind: "db", database: "blog_wp", dir: "restore-2", state: "queued" },
      },
      "GET /api/v1/backups/restores/2222222222222222": { body: { ...restore, id: "2222222222222222", kind: "db", database: "blog_wp", dir: "restore-2" } },
      "POST /api/v1/sites/blog/databases": { status: 201, body: { name: "blog_wp_restored" } },
      "POST /api/v1/backups/restores/2222222222222222/import": { status: 202, body: { id: "3333333333333333", state: "running" } },
      "GET /api/v1/backups/imports/3333333333333333": { body: { id: "3333333333333333", state: "done" } },
    });
    render(<Harness />);
    const table = await screen.findByRole("table", { name: "Backups of blog" });
    // Newest first: the database dump of 01:13, then the files of 01:12.
    const rows = within(table).getAllByRole("row").slice(1);
    expect(within(rows[0]!).getByRole("cell", { name: "Database blog_wp" })).toBeInTheDocument();
    await user.click(within(rows[1]!).getByRole("button", { name: /^Restore files of / }));
    await user.click(await screen.findByRole("button", { name: "Restore as a copy" }));
    expect(await screen.findByText(/Restored 3 files into/)).toHaveTextContent("restore-1");
    await user.click(within(rows[0]!).getByRole("button", { name: /^Restore database blog_wp of / }));
    await user.click(await screen.findByRole("button", { name: "Restore as a copy" }));
    await user.click(await screen.findByRole("button", { name: "Create and import" }));
    expect(await screen.findByText(/The dump is in the new database/)).toHaveTextContent("blog_wp_restored");
    expect(calls.find((c) => c.path === "/api/v1/sites/blog/databases")?.body).toEqual({ name: "blog_wp_restored" });
    expect(calls.find((c) => c.path.endsWith("/import"))?.body).toEqual({ database: "blog_wp_restored" });
  });

  describe("a backup of files and databases (ADR-0008 addendum 2)", () => {
    const snapDB2 = "d".repeat(64);
    const snapExt = "e".repeat(64);
    const parts = [
      { snapshot: snapFiles, kind: "files", dir: "restore-1", files: 3, bytes: 10, safetySnapshot: "1".repeat(64) },
      { snapshot: snapDB, kind: "db", database: "blog_wp", dir: "restore-1-db", dumpFile: "blog_wp.sql", files: 1, bytes: 5, safetySnapshot: "2".repeat(64) },
      { snapshot: snapDB2, kind: "db", database: "blog_log", dir: "restore-1-db", dumpFile: "blog_log.sql", files: 1, bytes: 5, safetySnapshot: "3".repeat(64) },
    ];
    const restore = { id: "1111111111111111", site: "blog", snapshot: snapFiles, kind: "files", dir: "restore-1", files: 5, bytes: 20, state: "done", parts };
    const routes = {
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }] } },
      "GET /api/v1/sites/blog/backups": {
        body: {
          snapshots: [
            { id: snapExt, time: "2026-11-19T01:15:00Z", kind: "db", database: "blog_ext", backup: snapFiles, copyOnly: true, bytes: 1024 },
            { id: snapDB2, time: "2026-11-19T01:14:00Z", kind: "db", database: "blog_log", backup: snapFiles, bytes: 1024 },
            { id: snapDB, time: "2026-11-19T01:13:00Z", kind: "db", database: "blog_wp", backup: snapFiles, bytes: 1024 },
            { id: snapFiles, time: "2026-11-19T01:12:00Z", kind: "files", backup: snapFiles, bytes: 1024 },
          ],
        },
      },
      ["POST /api/v1/sites/blog/backups/" + snapFiles + "/restore"]: { status: 202, body: { ...restore, state: "queued" } },
      "GET /api/v1/backups/restores/1111111111111111": { body: { ...restore, replace: true } },
      "POST /api/v1/backups/restores/1111111111111111/import": { status: 202, body: { id: "3333333333333333", state: "running" } },
      "GET /api/v1/backups/imports/3333333333333333": { body: { id: "3333333333333333", state: "done" } },
    };

    it("shows one row per backup and replaces files and databases together", async () => {
      const user = userEvent.setup();
      const calls = mockFetch(routes);
      render(<Harness />);
      const table = await screen.findByRole("table", { name: "Backups of blog" });
      expect(within(table).getAllByRole("row")).toHaveLength(2);
      expect(within(table).getByText("Files + databases blog_ext, blog_log, blog_wp")).toBeInTheDocument();
      expect(within(table).getByText(/^4(\.0)? (KiB|kB)$/)).toBeInTheDocument();
      await user.click(within(table).getByRole("button", { name: /^Restore the backup of / }));
      for (const name of ["Files", "Database blog_wp", "Database blog_log", "Database blog_ext"]) {
        expect(screen.getByRole("checkbox", { name: new RegExp("^" + name) })).toBeChecked();
      }
      await user.click(screen.getByRole("radio", { name: /Replace the live site/ }));
      // The database on another server is left out of a restore in place.
      expect(screen.getByRole("checkbox", { name: /^Database blog_ext/ })).not.toBeChecked();
      expect(screen.getByRole("checkbox", { name: /^Database blog_ext/ })).toBeDisabled();
      expect(screen.getByText("This replaces:")).toBeInTheDocument();
      await user.type(screen.getByRole("textbox", { name: /to confirm/ }), "blog");
      await user.click(screen.getByRole("button", { name: "Replace now" }));
      expect(await screen.findByText(/blog is replaced by the backup of/)).toBeInTheDocument();
      expect(calls.find((c) => c.method === "POST" && c.path.endsWith("/restore"))?.body).toEqual({ replace: true, include: [snapDB2, snapDB] });
      expect(calls.filter((c) => c.path.endsWith("/import")).map((c) => c.body)).toEqual([
        { database: "blog_wp", dump: "blog_wp", replace: true },
        { database: "blog_log", dump: "blog_log", replace: true },
      ]);
    });

    it("shows the steps and offers to undo the restore with its safety backups", async () => {
      const user = userEvent.setup();
      const safe = [parts[0]!.safetySnapshot, parts[1]!.safetySnapshot, parts[2]!.safetySnapshot];
      const list = routes["GET /api/v1/sites/blog/backups"].body.snapshots;
      let polls = 0;
      mockFetch({
        ...routes,
        "GET /api/v1/sites/blog/backups": {
          body: {
            snapshots: [
              { id: safe[2], time: "2026-11-20T10:02:00Z", kind: "db", database: "blog_log", reason: "pre-restore", backup: safe[0] },
              { id: safe[1], time: "2026-11-20T10:01:00Z", kind: "db", database: "blog_wp", reason: "pre-restore", backup: safe[0] },
              { id: safe[0], time: "2026-11-20T10:00:00Z", kind: "files", reason: "pre-restore", backup: safe[0] },
              ...list,
            ],
          },
        },
        // The first poll finds the safety backups taken, the files not yet in place.
        "GET /api/v1/backups/restores/1111111111111111": () => {
          polls++;
          if (polls === 1) {
            return { body: { ...restore, replace: true, state: "running", parts: parts.map((p) => ({ ...p, restored: p.kind === "db" })) } };
          }
          return { body: { ...restore, replace: true, parts: parts.map((p) => ({ ...p, restored: true })) } };
        },
      });
      render(<Harness />);
      const table = await screen.findByRole("table", { name: "Backups of blog" });
      await user.click(within(table).getAllByRole("button", { name: /^Restore the backup of / })[1]!);
      await user.click(screen.getByRole("radio", { name: /Replace the live site/ }));
      // One warning: what is replaced, and the safety backups before it.
      expect(screen.getByText("This replaces:").closest(".ui-notice")).toHaveTextContent(/backs up the current state of each part/);
      await user.type(screen.getByRole("textbox", { name: /to confirm/ }), "blog");
      await user.click(screen.getByRole("button", { name: "Replace now" }));
      const steps = await screen.findByRole("list", { name: "Progress of the restore" });
      expect(within(steps).getByText("Back up the current state").closest("li")).toHaveClass("ui-step-done");
      expect(within(steps).getByText("Replace the files").closest("li")).toHaveClass("ui-step-running");
      expect(await screen.findByText(/blog is replaced by the backup of/, {}, { timeout: 5000 })).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Undo restore" }));
      // The safety backup's dialog, set to replace the live site.
      expect(screen.getByRole("radio", { name: /Replace the live site/ })).toBeChecked();
      expect(screen.getByRole("heading", { name: /^Restore the backup of / })).toBeInTheDocument();
      expect(screen.getByRole("checkbox", { name: /^Database blog_log/ })).toBeChecked();
    }, 15000);

    it("restores only the picked parts as a copy", async () => {
      const user = userEvent.setup();
      const calls = mockFetch({
        ...routes,
        "GET /api/v1/backups/restores/1111111111111111": { body: { ...restore, parts: [parts[0], parts[1]] } },
      });
      render(<Harness />);
      await user.click(await screen.findByRole("button", { name: /^Restore the backup of / }));
      await user.click(screen.getByRole("checkbox", { name: /^Database blog_log/ }));
      await user.click(screen.getByRole("checkbox", { name: /^Database blog_ext/ }));
      await user.click(screen.getByRole("button", { name: "Restore as a copy" }));
      expect(await screen.findByText(/The database dumps are in/)).toHaveTextContent("restore-1-db");
      expect(screen.getByRole("heading", { name: "Dump of blog_wp" })).toBeInTheDocument();
      expect(calls.find((c) => c.method === "POST" && c.path.endsWith("/restore"))?.body).toEqual({ include: [snapDB] });
    });
  });

  describe("a restore in place", () => {
    const safety = "c".repeat(64);
    const done = { site: "blog", files: 3, bytes: 10, state: "done", replace: true, safetySnapshot: safety };
    const routes = {
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }] } },
      "GET /api/v1/sites/blog/backups": {
        body: {
          snapshots: [
            { id: safety, time: "2026-11-20T10:00:00Z", kind: "files", reason: "pre-restore" },
            { id: snapFiles, time: "2026-11-19T01:12:00Z", kind: "files" },
            { id: snapDB, time: "2026-11-19T01:13:00Z", kind: "db", database: "blog_wp" },
          ],
        },
      },
      ["POST /api/v1/sites/blog/backups/" + snapFiles + "/restore"]: {
        status: 202,
        body: { ...done, id: "1111111111111111", snapshot: snapFiles, kind: "files", dir: "restore-1", state: "queued" },
      },
      "GET /api/v1/backups/restores/1111111111111111": { body: { ...done, id: "1111111111111111", kind: "files", dir: "restore-1" } },
      ["POST /api/v1/sites/blog/backups/" + snapDB + "/restore"]: {
        status: 202,
        body: { ...done, id: "2222222222222222", kind: "db", database: "blog_wp", dir: "restore-2", state: "queued" },
      },
      "GET /api/v1/backups/restores/2222222222222222": { body: { ...done, id: "2222222222222222", kind: "db", database: "blog_wp", dir: "restore-2" } },
      "POST /api/v1/backups/restores/2222222222222222/import": { status: 202, body: { id: "3333333333333333", state: "running" } },
      "GET /api/v1/backups/imports/3333333333333333": { body: { id: "3333333333333333", state: "done" } },
    };

    it("replaces the files after the site's name is typed", async () => {
      const user = userEvent.setup();
      const calls = mockFetch(routes);
      render(<Harness />);
      const table = await screen.findByRole("table", { name: "Backups of blog" });
      // The safety snapshot of an earlier restore is marked.
      expect(within(table).getByText("Safety backup")).toBeInTheDocument();
      await user.click(within(table).getAllByRole("button", { name: /^Restore files of / })[1]!);
      await user.click(screen.getByRole("radio", { name: /Replace the live site/ }));
      expect(screen.getByText(/backs up the current state/)).toBeInTheDocument();
      // The name to type stands out and can be copied.
      expect(screen.getByText("blog", { selector: "code.ui-confirm-phrase" })).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Copy blog" })).toBeInTheDocument();
      const go = screen.getByRole("button", { name: "Replace now" });
      expect(go).toBeDisabled();
      await user.type(screen.getByRole("textbox", { name: /to confirm/ }), "blog");
      await user.click(go);
      expect(await screen.findByText(/The files of blog are replaced/)).toBeInTheDocument();
      expect(screen.getByText("cccccccc", { selector: "code" })).toBeInTheDocument();
      expect(screen.getByText(/Reset file permissions/)).toBeInTheDocument();
      expect(calls.find((c) => c.method === "POST" && c.path.endsWith("/restore"))?.body).toEqual({ replace: true });
      expect(calls.some((c) => c.path.endsWith("/import"))).toBe(false);
    });

    it("loads a dump over the live database", async () => {
      const user = userEvent.setup();
      const calls = mockFetch(routes);
      render(<Harness />);
      await user.click(await screen.findByRole("button", { name: /^Restore database blog_wp of / }));
      await user.click(screen.getByRole("radio", { name: /Replace the live site/ }));
      expect(screen.getByText(/Replaces the content of the database/)).toHaveTextContent("blog_wp");
      await user.type(screen.getByRole("textbox", { name: /to confirm/ }), "blog");
      await user.click(screen.getByRole("button", { name: "Replace now" }));
      expect(await screen.findByText(/The database blog_wp is replaced/)).toBeInTheDocument();
      expect(calls.find((c) => c.path.endsWith("/import"))?.body).toEqual({ database: "blog_wp", replace: true });
      // No new database is created.
      expect(calls.some((c) => c.method === "POST" && c.path === "/api/v1/sites/blog/databases")).toBe(false);
    });

    it("says that an external database is restored as a copy only", async () => {
      const user = userEvent.setup();
      mockFetch({
        ...routes,
        ["POST /api/v1/sites/blog/backups/" + snapDB + "/restore"]: {
          status: 409,
          body: { error: { code: "external_database", message: "a database on an external server is restored as a copy only" } },
        },
      });
      render(<Harness />);
      await user.click(await screen.findByRole("button", { name: /^Restore database blog_wp of / }));
      await user.click(screen.getByRole("radio", { name: /Replace the live site/ }));
      await user.type(screen.getByRole("textbox", { name: /to confirm/ }), "blog");
      await user.click(screen.getByRole("button", { name: "Replace now" }));
      expect(await screen.findByText("A database on an external server can only be restored as a copy.")).toBeInTheDocument();
    });
  });

  describe("a PostgreSQL dump", () => {
    const local = { name: "localhost", local: true, default: true, engine: "MariaDB", state: "ok", databases: 1, tlsMode: "socket", tlsActive: false };
    const pg1 = { ...local, name: "pg1", local: false, default: false, engine: "PostgreSQL", host: "pg.example.net", port: 5432 };
    const pgRoutes = (servers: unknown[]) => {
      const restore = { site: "blog", files: 1, bytes: 10, state: "done", id: "2222222222222222", kind: "db", database: "shop_pg", dir: "restore-2" };
      return {
        "GET /api/v1/backups": { body: ready },
        "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }] } },
        "GET /api/v1/sites/blog/backups": { body: { snapshots: [{ id: snapDB, time: "2026-11-19T01:13:00Z", kind: "db", database: "shop_pg" }] } },
        ["POST /api/v1/sites/blog/backups/" + snapDB + "/restore"]: { status: 202, body: { ...restore, state: "queued" } },
        "GET /api/v1/backups/restores/2222222222222222": { body: { ...restore, dumpFile: "shop_pg.dump" } },
        "GET /api/v1/db-servers": { body: { servers } },
        "POST /api/v1/sites/blog/databases": { status: 201, body: { name: "shop_pg_restored" } },
        "POST /api/v1/backups/restores/2222222222222222/import": { status: 202, body: { id: "3333333333333333", state: "running" } },
        "GET /api/v1/backups/imports/3333333333333333": { body: { id: "3333333333333333", state: "done" } },
      };
    };

    it("goes into a new database on a PostgreSQL server", async () => {
      const user = userEvent.setup();
      const calls = mockFetch(pgRoutes([local, pg1]));
      render(<Harness />);
      await user.click(await screen.findByRole("button", { name: /^Restore database shop_pg of / }));
      await user.click(await screen.findByRole("button", { name: "Restore as a copy" }));
      await user.click(await screen.findByRole("button", { name: "Create and import" }));
      expect(await screen.findByText(/The dump is in the new database/)).toBeInTheDocument();
      // Only one PostgreSQL server: no choice to make.
      expect(screen.queryByLabelText("On the server")).not.toBeInTheDocument();
      expect(calls.find((c) => c.path === "/api/v1/sites/blog/databases")?.body).toEqual({ name: "shop_pg_restored", server: "pg1" });
    });

    it("asks for a PostgreSQL server when there is none", async () => {
      const user = userEvent.setup();
      mockFetch(pgRoutes([local]));
      render(<Harness />);
      await user.click(await screen.findByRole("button", { name: /^Restore database shop_pg of / }));
      await user.click(await screen.findByRole("button", { name: "Restore as a copy" }));
      expect(await screen.findByText(/Add a PostgreSQL server under Databases/)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Create and import" })).not.toBeInTheDocument();
    });
  });

  it("shows a failed backup with its badge and relative times", async () => {
    const failed: BackupInfo = { ...ready, status: { ...ready.status, ok: false, error: "target full", items: [{ kind: "files", site: "blog", error: "no space left", dataAdded: 0, files: 0, bytes: 0 }] } };
    mockFetch({ "GET /api/v1/backups": { body: failed }, "GET /api/v1/sites": { body: { sites: [] } } });
    render(<Harness />);
    const status = await screen.findByRole("region", { name: "Status" });
    expect(within(status).getByText("Failed")).toBeInTheDocument();
    expect(within(status).getByText("The last backup failed: target full")).toBeInTheDocument();
    expect(within(status).getByText(/no space left/)).toBeInTheDocument();
    expect(within(status).getAllByText((_, el) => el?.tagName === "TIME")[0]).toHaveAttribute("datetime", "2026-11-19T01:12:00Z");
  });

  it("splits a set-up page into status and configuration tabs kept in the address", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }] } },
      "GET /api/v1/sites/blog/backups": { body: { snapshots: [] } },
    });
    let last = new URLSearchParams();
    function Spy() {
      const [query, setQuery] = useState(new URLSearchParams("site=blog"));
      return (
        <Backups
          query={query}
          onQuery={(q) => {
            last = q;
            setQuery(q);
          }}
        />
      );
    }
    render(<Spy />);
    expect(await screen.findByRole("tab", { name: "Status and backups", selected: true })).toBeInTheDocument();
    expect(await screen.findByRole("table", { name: "Backups of blog" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Target and schedule" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("tab", { name: "Configuration" }));
    expect(screen.getByRole("heading", { name: "Target and schedule" })).toBeVisible();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(last.toString()).toBe("site=blog&tab=config");
    await user.click(screen.getByRole("tab", { name: "Status and backups" }));
    expect(last.toString()).toBe("site=blog");
  });

  it("shows the size of each snapshot, and unknown for snapshots without one", async () => {
    mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }] } },
      "GET /api/v1/sites/blog/backups": {
        body: {
          snapshots: [
            { id: snapFiles, time: "2026-11-19T01:12:00Z", kind: "files", bytes: 1610612736, files: 3412 },
            { id: snapDB, time: "2026-11-19T01:13:00Z", kind: "db", database: "blog_wp", bytes: 5242880, files: 1 },
            { id: "c".repeat(64), time: "2026-11-18T01:13:00Z", kind: "db", database: "blog_wp" },
          ],
        },
      },
    });
    render(<Harness />);
    const table = await screen.findByRole("table", { name: "Backups of blog" });
    expect(within(table).getByRole("columnheader", { name: /Size/ })).toBeInTheDocument();
    const rows = within(table).getAllByRole("row").slice(1);
    expect(within(rows[0]!).getByRole("cell", { name: "5 MiB" })).toBeInTheDocument();
    expect(within(rows[1]!).getByLabelText("1.5 GiB, 3,412 files")).toHaveAttribute("data-tip", "3,412 files");
    expect(within(rows[2]!).getByRole("cell", { name: "unknown" })).toBeInTheDocument();
  });

  it("lists the snapshots of the site in the address", async () => {
    const calls = mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }, { name: "shop", state: "active" }] } },
      "GET /api/v1/sites/shop/backups": { body: { snapshots: [] } },
    });
    render(<Harness initial="site=shop" />);
    expect(await screen.findByText("No backups of this site yet.")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Site" })).toHaveValue("s:shop");
    expect(calls.some((c) => c.path === "/api/v1/sites/blog/backups")).toBe(false);
  });

  it("keeps one back-up-now row when switching between sites", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }, { name: "shop", state: "active" }, { name: "wiki", state: "active" }] } },
      "GET /api/v1/sites/blog/backups": { body: { snapshots: [] } },
      "GET /api/v1/sites/shop/backups": { body: { snapshots: [] } },
      "GET /api/v1/sites/wiki/backups": { body: { snapshots: [] } },
    });
    render(<Harness initial="site=blog" />);
    expect(await screen.findByText("No backups of this site yet.")).toBeInTheDocument();
    const picker = screen.getByRole("combobox", { name: "Site" });
    for (const name of ["shop", "wiki", "blog"]) {
      await user.selectOptions(picker, "s:" + name);
      expect(await screen.findByText(name, { selector: "p code" })).toBeInTheDocument();
      expect(screen.getAllByText(/in addition to the scheduled backups/)).toHaveLength(1);
      expect(screen.getAllByRole("button", { name: "Disable backups…" })).toHaveLength(1);
    }
  });

  it("excludes a site from backups only after asking, and backs it up again", async () => {
    const user = userEvent.setup();
    let excluded: { site: string; since: string }[] = [];
    const calls = mockFetch({
      "GET /api/v1/backups": () => ({ body: { ...ready, excluded } }),
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }, { name: "shop", state: "active" }] } },
      "GET /api/v1/sites/shop/backups": { body: { snapshots: [] } },
      "PUT /api/v1/sites/shop/backups/exclusion": () => {
        excluded = [{ site: "shop", since: "2026-12-01T11:00:00Z" }];
        return { body: { excluded } };
      },
      "DELETE /api/v1/sites/shop/backups/exclusion": () => {
        excluded = [];
        return { body: { excluded } };
      },
    });
    render(<Harness initial="site=shop" />);
    await user.click(await screen.findByRole("button", { name: "Disable backups…" }));
    expect(screen.getByText("shop", { selector: "code.ui-confirm-phrase" })).toBeInTheDocument();
    expect(screen.getByText(/neither its files nor its databases/)).toBeInTheDocument();
    expect(calls.some((c) => c.method === "PUT")).toBe(false);

    await user.click(screen.getByRole("button", { name: "Disable backups of shop" }));
    expect(await screen.findByText("Backups of this site are disabled")).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "shop (backups disabled)" })).toBeInTheDocument();
    expect(screen.getByText("Backups disabled (1 site):")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Enable backups" }));
    expect(await screen.findByRole("button", { name: "Disable backups…" })).toBeInTheDocument();
    expect(calls.some((c) => c.method === "DELETE" && c.path === "/api/v1/sites/shop/backups/exclusion")).toBe(true);
  });

  it("shows an agency the snapshots of its sites and lets it disable their backups (ADR-0088)", async () => {
    const user = userEvent.setup();
    let excluded: { site: string; since: string } | undefined;
    const calls = mockFetch({
      "GET /api/v1/sites": { body: { sites: [{ name: "shop", state: "active" }] } },
      "GET /api/v1/sites/shop/backups": () => ({ body: { snapshots: [], ...(excluded ? { excluded } : {}) } }),
      "PUT /api/v1/sites/shop/backups/exclusion": () => {
        excluded = { site: "shop", since: "2026-12-01T11:00:00Z" };
        return { body: { excluded: [excluded] } };
      },
    });
    render(<Harness initial="site=shop" role="agency" />);
    expect(await screen.findByText("No backups of this site yet.")).toBeInTheDocument();
    // No server state, target or deleted sites for an agency.
    expect(screen.queryByRole("tab", { name: "Configuration" })).not.toBeInTheDocument();
    expect(calls.some((c) => c.path === "/api/v1/backups" || c.path === "/api/v1/backups/deleted")).toBe(false);

    await user.click(screen.getByRole("button", { name: "Disable backups…" }));
    await user.click(screen.getByRole("button", { name: "Disable backups of shop" }));
    expect(await screen.findByText("Backups of this site are disabled")).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "shop (backups disabled)" })).toBeInTheDocument();
  });

  it("shows a user the snapshots and a disabled site, without the switch", async () => {
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [{ name: "shop", state: "active" }] } },
      "GET /api/v1/sites/shop/backups": { body: { snapshots: [], excluded: { site: "shop", since: "2026-12-01T11:00:00Z" } } },
    });
    render(<Harness initial="site=shop" role="user" />);
    expect(await screen.findByText("Backups of this site are disabled")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Enable backups" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Disable backups…" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Back up now" })).not.toBeInTheDocument();
  });

  it("lets a user back up their site now and shows the new snapshot (ADR-0008 addendum 1)", async () => {
    const user = userEvent.setup();
    let snapshots: { id: string; time: string; kind: string }[] = [];
    const job = { id: "0123456789abcdef", site: "shop", state: "queued", created: "2026-12-04T16:00:00Z", items: [] };
    const calls = mockFetch({
      "GET /api/v1/sites": { body: { sites: [{ name: "shop", state: "active" }] } },
      "GET /api/v1/sites/shop/backups": () => ({ body: { snapshots } }),
      "POST /api/v1/sites/shop/backups/run": () => {
        snapshots = [{ id: snapFiles, time: "2026-12-04T16:00:30Z", kind: "files" }];
        return { status: 202, body: job };
      },
      "GET /api/v1/backups/site-runs/0123456789abcdef": { body: { ...job, state: "done", items: [{ kind: "files", site: "shop", dataAdded: 1, files: 1, bytes: 1 }] } },
    });
    render(<Harness initial="site=shop" role="user" />);
    expect(await screen.findByText("No backups of this site yet.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Back up now" }));
    expect(await screen.findByText("shop is backed up. The new snapshots are in the list.")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /^Restore files of/ })).toBeInTheDocument();
    expect(calls.some((c) => c.path === "/api/v1/backups/run")).toBe(false);
  });

  it("tells a user to wait between two backups of a site, in German", async () => {
    setLanguage("de");
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/sites": { body: { sites: [{ name: "shop", state: "active" }] } },
      "GET /api/v1/sites/shop/backups": { body: { snapshots: [] } },
      "POST /api/v1/sites/shop/backups/run": { status: 429, body: { error: { code: "backup_too_soon", message: "this site was backed up on demand less than 30 minutes ago" } } },
    });
    render(<Harness initial="site=shop" role="user" />);
    await user.click(await screen.findByRole("button", { name: "Jetzt sichern" }));
    expect(await screen.findByText("Diese Site wurde vor weniger als 30 Minuten manuell gesichert. Versuch es später noch einmal.")).toBeInTheDocument();
    setLanguage("en");
  });

  it("cancels excluding a site", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "shop", state: "active" }] } },
      "GET /api/v1/sites/shop/backups": { body: { snapshots: [] } },
    });
    render(<Harness initial="site=shop" />);
    await user.click(await screen.findByRole("button", { name: "Disable backups…" }));
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByRole("button", { name: "Disable backups…" })).toBeInTheDocument();
    expect(calls.some((c) => c.method === "PUT")).toBe(false);
  });

  it("restores a snapshot of a deleted site into the site picked", async () => {
    const user = userEvent.setup();
    const restore = { site: "shop", source: "old", files: 1, bytes: 10, state: "done" };
    const calls = mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "blog", state: "active" }, { name: "shop", state: "active" }] } },
      "GET /api/v1/sites/blog/backups": { body: { snapshots: [] } },
      "GET /api/v1/backups/deleted": {
        body: {
          sites: [
            { name: "blog", earlier: true, snapshots: 1, oldest: "2025-01-02T01:00:00Z", newest: "2025-01-02T01:00:00Z" },
            { name: "old", earlier: false, snapshots: 1, oldest: "2026-11-01T01:00:00Z", newest: "2026-11-01T01:00:00Z" },
          ],
        },
      },
      "GET /api/v1/backups/deleted/old": { body: { snapshots: [{ id: snapDB, time: "2026-11-01T01:00:00Z", kind: "db", database: "old_wp" }] } },
      "GET /api/v1/backups/deleted/blog": { body: { snapshots: [{ id: snapFiles, time: "2025-01-02T01:00:00Z", kind: "files" }] } },
      ["POST /api/v1/backups/deleted/old/" + snapDB + "/restore"]: {
        status: 202,
        body: { ...restore, id: "4444444444444444", snapshot: snapDB, kind: "db", database: "old_wp", dir: "restore-4", state: "queued" },
      },
      "GET /api/v1/backups/restores/4444444444444444": { body: { ...restore, id: "4444444444444444", kind: "db", database: "old_wp", dir: "restore-4" } },
      "POST /api/v1/sites/shop/databases": { status: 201, body: { name: "old_wp_restored" } },
      "POST /api/v1/backups/restores/4444444444444444/import": { status: 202, body: { id: "5555555555555555", state: "running" } },
      "GET /api/v1/backups/imports/5555555555555555": { body: { id: "5555555555555555", state: "done" } },
    });
    render(<Harness />);
    const select = await screen.findByRole("combobox", { name: "Site" });
    expect(await within(select).findByRole("option", { name: "old (deleted)" })).toBeInTheDocument();

    // An earlier site of a reused name goes back only into the current one.
    await user.selectOptions(select, "blog (earlier site)");
    expect(await screen.findByRole("table", { name: "Backups of blog" })).toBeInTheDocument();
    expect(screen.getByText(/from an earlier site named/)).toBeInTheDocument();
    expect(screen.getByLabelText("Restore into")).toBeDisabled();
    expect(screen.getByLabelText("Restore into")).toHaveValue("blog");

    await user.selectOptions(select, "old (deleted)");
    expect(await screen.findByText(/was deleted; its snapshots stay/)).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText("Restore into"), "shop");
    await user.click(await screen.findByRole("button", { name: /^Restore database old_wp of / }));
    expect(await screen.findByText(/Restored 1 file into/)).toHaveTextContent("restore-4 of the site shop.");
    expect(calls.find((c) => c.path.endsWith("/backups/deleted/old/" + snapDB + "/restore"))?.body).toEqual({ target: "shop" });
    await user.click(await screen.findByRole("button", { name: "Create and import" }));
    expect(await screen.findByText(/The dump is in the new database/)).toHaveTextContent("old_wp_restored");
    expect(calls.find((c) => c.path === "/api/v1/sites/shop/databases")?.body).toEqual({ name: "old_wp_restored" });
  });

  it("deletes the backups of a deleted site with the next run, after the name is typed", async () => {
    const user = userEvent.setup();
    let marked: string | null = null;
    const old = () => ({ name: "old", earlier: false, snapshots: 2, oldest: "2026-11-01T01:00:00Z", newest: "2026-11-02T01:00:00Z", markedAt: marked });
    const calls = mockFetch({
      "GET /api/v1/backups": { body: ready },
      "GET /api/v1/sites": { body: { sites: [{ name: "shop", state: "active" }] } },
      "GET /api/v1/backups/deleted": () => ({ body: { sites: [old()] } }),
      "GET /api/v1/backups/deleted/old": { body: { snapshots: [{ id: snapFiles, time: "2026-11-02T01:00:00Z", kind: "files" }] } },
      "PUT /api/v1/backups/deleted/old/removal": () => {
        marked = "2026-11-26T09:00:00Z";
        return { body: { marks: [] } };
      },
      "DELETE /api/v1/backups/deleted/old/removal": () => {
        marked = null;
        return { body: { marks: [] } };
      },
    });
    render(<Harness initial="deleted=old" />);
    const input = await screen.findByLabelText(/to confirm/);
    expect(screen.getByText("old", { selector: "code.ui-confirm-phrase" })).toBeInTheDocument();
    const del = screen.getByRole("button", { name: "Delete backups of old" });
    expect(del).toBeDisabled();
    await user.type(input, "old");
    await user.click(del);
    expect(await screen.findByText("Marked for deletion")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT" && c.path.endsWith("/removal"))?.body).toEqual({ confirm: "old" });

    await user.click(screen.getByRole("button", { name: "Keep backups" }));
    expect(await screen.findByRole("button", { name: "Delete backups of old" })).toBeInTheDocument();
    expect(calls.some((c) => c.method === "DELETE" && c.path.endsWith("/removal"))).toBe(true);
  });

  it("speaks German: status, deletion with the name to type and API errors", async () => {
    setLanguage("de");
    mockFetch({
      "GET /api/v1/backups": { body: { ...ready, overdue: true, settings: { ...ready.settings, intervalHours: 6 } } },
      "GET /api/v1/sites": { body: { sites: [{ name: "shop", state: "active" }] } },
      "GET /api/v1/backups/deleted": { body: { sites: [{ name: "old", earlier: false, snapshots: 2, oldest: "2026-11-01T01:00:00Z", newest: "2026-11-02T01:00:00Z", markedAt: null }] } },
      "GET /api/v1/backups/deleted/old": { body: { snapshots: [{ id: snapDB, time: "2026-11-02T01:00:00Z", kind: "db", database: "old_wp" }] } },
      "POST /api/v1/backups/run": { status: 409, body: { error: { code: "running", message: "backup: a run is in progress" } } },
    });
    const user = userEvent.setup();
    render(<Harness initial="deleted=old" />);
    expect(await screen.findByText(/In den letzten 8 Stunden ist kein Backup fertig geworden, obwohl Backups alle 6 Stunden laufen/)).toBeInTheDocument();
    expect(screen.getByText("Überfällig")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Konfiguration" })).toBeInTheDocument();
    expect(await screen.findByRole("option", { name: "old (gelöscht)" })).toBeInTheDocument();
    expect(await screen.findByRole("cell", { name: "Datenbank old_wp" })).toBeInTheDocument();
    expect(screen.getByLabelText(/Zum Bestätigen old eintippen/)).toBeInTheDocument();
    expect(screen.getByText("old", { selector: "code.ui-confirm-phrase" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Backups von old löschen" })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: "Jetzt sichern" }));
    expect(await screen.findByText("Ein Backup-Lauf ist im Gange.")).toBeInTheDocument();
  });

  it("sets an S3 target from a preset, tests it before saving and keeps the secret write-only", async () => {
    const user = userEvent.setup();
    const s3 = { endpoint: "fsn1.your-objectstorage.com", bucket: "maki-backups", prefix: "hostashi", region: "fsn1", accessKeyId: "AKIAEXAMPLE01", secretAccessKey: "s3cr3t-value" };
    const target = { kind: "s3", user: "", host: "", port: 0, path: "", s3 };
    const saved: BackupInfo = {
      ...fresh,
      settings: { ...defaults, target: { ...target, kind: "s3", s3: { ...s3, secretAccessKey: "" } } },
      s3SecretSet: true,
      ready: true,
    };
    const calls = mockFetch({
      "GET /api/v1/backups": { body: fresh },
      "POST /api/v1/backups/test": { status: 202, body: { running: true } },
      "GET /api/v1/backups/test": { body: { running: false, result: "empty", repository: "s3:https://fsn1.your-objectstorage.com/maki-backups/hostashi" } },
      "PUT /api/v1/backups/settings": { body: saved },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/backups/deleted": { body: { sites: [] } },
    });
    render(<Harness />);
    expect(await screen.findByText(/Not set up yet/)).toBeInTheDocument();
    await user.click(screen.getByLabelText("S3-compatible object storage"));
    expect(screen.getByLabelText("Provider")).toHaveValue("hetzner");
    expect(screen.getByLabelText("Endpoint")).toHaveValue("fsn1.your-objectstorage.com");
    await user.type(screen.getByLabelText("Bucket"), "maki-backups");
    await user.type(screen.getByLabelText("Access key ID"), "AKIAEXAMPLE01");
    await user.type(screen.getByLabelText("Secret access key"), "s3cr3t-value");
    await user.click(screen.getByRole("button", { name: "Test connection" }));
    expect(await screen.findByText(/the first backup run creates the repository/)).toBeInTheDocument();
    expect(calls.find((c) => c.method === "POST" && c.path === "/api/v1/backups/test")?.body).toEqual({ target });
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("tab", { name: "Configuration" })).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ ...defaults, target });
    // S3 has neither an SSH key to add nor a host key.
    expect(screen.queryByLabelText("Public key")).not.toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Host key" })).not.toBeInTheDocument();
  });

  it("asks to type the new bucket before it moves to another repository", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/backups": { body: ready },
      "PUT /api/v1/backups/settings": { body: ready },
      "GET /api/v1/sites": { body: { sites: [] } },
      "GET /api/v1/backups/deleted": { body: { sites: [] } },
    });
    render(<Harness initial="tab=config" />);
    await user.click(await screen.findByLabelText("S3-compatible object storage"));
    await user.selectOptions(screen.getByLabelText("Provider"), "aws");
    expect(screen.getByLabelText("Region")).toHaveValue("eu-central-1");
    await user.type(screen.getByLabelText("Bucket"), "web3-backups");
    await user.type(screen.getByLabelText("Access key ID"), "AKIAEXAMPLE02");
    await user.type(screen.getByLabelText("Secret access key"), "other-secret");
    expect(screen.getByText("This starts a new, empty repository")).toBeInTheDocument();
    const save = screen.getByRole("button", { name: "Save" });
    expect(save).toBeDisabled();
    const confirm = screen.getByLabelText(/Type the new bucket/);
    expect(within(confirm.closest(".ui-field")!).getByText("web3-backups")).toHaveClass("ui-confirm-phrase");
    await user.type(confirm, "web3-backups");
    expect(save).toBeEnabled();
    await user.click(save);
    expect((calls.find((c) => c.method === "PUT")?.body as { target: { s3: { bucket: string } } }).target.s3.bucket).toBe("web3-backups");
  });

  it("tests a saved SFTP target only once its host key is trusted", async () => {
    mockFetch({ "GET /api/v1/backups": { body: withTarget } });
    render(<Harness />);
    expect(await screen.findByRole("button", { name: "Test connection" })).toBeDisabled();
    expect(screen.getByText("Trust the host key first.")).toBeInTheDocument();
  });
});
