// SPDX-License-Identifier: AGPL-3.0-or-later

import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { InstanceMigration } from "./InstanceMigration";
import type { Grant, ImportStatus, InstanceSource, Manifest } from "./instance";
import { sideOf } from "./instance";
import { mockFetch } from "./test-utils";

const base = "/api/v1/migrations/instance";
const noGrant: Grant = { active: false, frozen: false };
const empty: ImportStatus = { problems: [] };
const noSource: InstanceSource = { ready: false };
const source: InstanceSource = { host: "203.0.113.7", port: 22, code: "hostashi-migrate-abc", hostKey: "SHA256:xyz", ready: true };
const manifest: Manifest = {
  version: "1.30.0",
  createdAt: "2026-12-06T14:00:00Z",
  pools: ["default"],
  php: ["8.4"],
  sites: [
    { name: "shop", type: "php", pool: "default", home: "/home/shop" },
    { name: "blog", type: "php", pool: "default", home: "/home/blog" },
  ],
};

function routes(grant: Grant, status: ImportStatus, src: InstanceSource, extra: Parameters<typeof mockFetch>[0] = {}) {
  return mockFetch({
    [`GET ${base}/grant`]: { body: grant },
    [`GET ${base}/import`]: { body: status },
    [`GET ${base}/source`]: { body: src },
    ...extra,
  });
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("sideOf", () => {
  it("tells the sides apart", () => {
    expect(sideOf(noGrant, empty, noSource)).toBe("none");
    expect(sideOf({ active: true, frozen: true }, empty, noSource)).toBe("old");
    expect(sideOf({ active: false, frozen: true, finished: true }, empty, noSource)).toBe("old");
    expect(sideOf(noGrant, empty, source)).toBe("new");
    expect(sideOf(noGrant, { state: "copied", problems: [] }, noSource)).toBe("new");
  });
});

describe("InstanceMigration", () => {
  it("picks a side and freezes on allow", async () => {
    const calls = routes(noGrant, empty, noSource, {
      [`PUT ${base}/grant`]: { body: { active: true, frozen: true, from: "198.51.100.4", expires: "2026-12-13T14:00:00Z", hostKey: "ssh-ed25519 AAAA root@old" } },
    });
    render(<InstanceMigration />);

    expect(await screen.findByText("This is the new server")).toBeInTheDocument();
    expect(screen.queryByText("This is the old server")).not.toBeInTheDocument();

    const user = userEvent.setup();
    await user.click(screen.getByRole("radio", { name: "The old server" }));
    expect(screen.getByRole("radio", { name: "The old server" })).toHaveAttribute("aria-checked", "true");
    expect(screen.queryByText("This is the new server")).not.toBeInTheDocument();
    expect(screen.getByText("This panel freezes")).toBeInTheDocument();

    await user.type(screen.getByLabelText("Migration code of the new server"), "  hostashi-migrate-abc ");
    await user.type(screen.getByLabelText("Address of the new server"), "198.51.100.4");
    await user.click(screen.getByRole("button", { name: "Allow and freeze" }));

    expect(await screen.findByText("Frozen")).toBeInTheDocument();
    expect(screen.getByText("ssh-ed25519 AAAA root@old")).toBeInTheDocument();
    expect(screen.queryByText("This is the new server")).not.toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ code: "hostashi-migrate-abc", from: "198.51.100.4", days: 7 });
  });

  it("finishes the old server only after the phrase", async () => {
    const calls = routes({ active: true, frozen: true, from: "198.51.100.4", hostKey: "ssh-ed25519 AAAA" }, empty, noSource, {
      [`POST ${base}/finish`]: { body: { active: false, frozen: true, finished: true } },
    });
    render(<InstanceMigration />);

    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: "Finish…" }));
    const submit = screen.getByRole("button", { name: "Finish migration" });
    expect(submit).toBeDisabled();
    await user.type(screen.getByRole("textbox"), "finish migration");
    await user.click(submit);

    expect(await screen.findByText("Finished")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Cancel migration" })).not.toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
  });

  it("names what does not fit before the apply", async () => {
    routes(
      noGrant,
      {
        state: "importing",
        job: { state: "done", created: "2026-12-06T14:00:00Z", sealed: 3, certs: 1 },
        manifest,
        problems: [{ code: "php_missing", detail: "8.2" }],
      },
      source,
    );
    render(<InstanceMigration />);

    expect(await screen.findByText("PHP 8.2 is not installed here.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Apply panel state" })).not.toBeInTheDocument();
  });

  it("starts the final sync of the picked sites and closes once all are synced", async () => {
    const copied: ImportStatus = { state: "copied", problems: [], manifest, final: { total: 2, synced: { shop: "2026-12-06T15:00:00Z" }, pending: [] } };
    const calls = routes(noGrant, copied, source, {
      [`POST ${base}/import/final`]: { body: { ...copied, final: { total: 2, synced: { shop: "2026-12-06T15:00:00Z", blog: "2026-12-06T15:10:00Z" }, pending: [] } } },
      [`POST ${base}/import/close`]: { body: { state: "closed", problems: [], warnings: ["cron jobs: agent busy"] } },
    });
    render(<InstanceMigration />);

    const user = userEvent.setup();
    expect(await screen.findByText("1 of 2 synced")).toBeInTheDocument();
    expect(screen.getByText("Every site needs its final sync first.")).toBeInTheDocument();

    await user.click(screen.getByLabelText("Pick blog"));
    await user.click(screen.getByRole("button", { name: "Sync 1 site" }));
    await waitFor(() => expect(screen.getByText("2 of 2 synced")).toBeInTheDocument());
    expect(calls.find((c) => c.path === `${base}/import/final`)?.body).toEqual({ sites: ["blog"] });

    const close = screen.getByRole("button", { name: "Close migration" });
    expect(close).toBeDisabled();
    await user.type(screen.getByLabelText(/to confirm/), "203.0.113.7");
    await user.click(close);

    expect(await screen.findByText("Migration closed")).toBeInTheDocument();
    expect(screen.getByText("cron jobs: agent busy")).toBeInTheDocument();
  });

  it("shows a refused request", async () => {
    routes(noGrant, empty, noSource, {
      [`PUT ${base}/source`]: { status: 409, body: { error: { code: "instance_finished", message: "finished" } } },
    });
    render(<InstanceMigration />);

    const user = userEvent.setup();
    await user.type(await screen.findByLabelText("Address of the old server"), "203.0.113.7");
    await user.click(screen.getByRole("button", { name: "Make migration code" }));

    expect(await screen.findByText("This server finished its migration: the new server took over.")).toBeInTheDocument();
  });
});
