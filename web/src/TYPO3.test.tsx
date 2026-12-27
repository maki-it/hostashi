// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import type { Site } from "./sites";
import { mockFetch } from "./test-utils";
import { TYPO3Tab } from "./TYPO3";
import type { TYPO3Status } from "./typo3";

const site = { name: "shop", disabled: false } as Site;
const path = "/api/v1/sites/shop/typo3";
const ok: TYPO3Status = {
  installed: true,
  mode: "composer",
  version: "13.4.42",
  scheduler: { installed: true, enabled: false },
  backendLocked: false,
  release: { latest: "13.4.42", security: false, ended: false, freeUntil: "2027-12-31T00:00:00+01:00", paidUntil: "2030-12-31T00:00:00+01:00", checkedAt: "2026-12-26T20:00:00Z" },
};
const show = (st: TYPO3Status, more: Parameters<typeof mockFetch>[0] = {}) => {
  const calls = mockFetch({ ["GET " + path]: { body: st }, ...more });
  render(<TYPO3Tab site={site} />);
  return calls;
};

describe("TYPO3Tab", () => {
  it("shows a current version with the end of its support", async () => {
    show(ok);
    expect(await screen.findByText("Up to date")).toBeInTheDocument();
    expect(screen.getByText(/Free until .*31.* 2027|Free until .*Dec.*31.*2027/)).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it.each([
    [{ version: "13.4.9" }, "13.4.42 available"],
    [{ version: "13.4.9", release: { ...ok.release!, security: true } }, "Security update 13.4.42"],
  ])("names a newer release", async (change, text) => {
    show({ ...ok, ...change });
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.queryByText("Up to date")).toBeNull();
  });

  it("does not call the last free release of an ended line up to date", async () => {
    show({ ...ok, version: "12.4.45", release: { ...ok.release!, latest: "12.4.45", ended: true } });
    expect(await screen.findByText("TYPO3 12 gets no more free updates.")).toBeInTheDocument();
    expect(screen.queryByText("Up to date")).toBeNull();
  });

  it("works without the release service and without a version", async () => {
    const { release: _, ...rest } = ok;
    show(rest);
    expect(await screen.findByText(/could not be read from get.typo3.org/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Flush caches" })).toBeEnabled();
  });

  it("flushes the caches and shows the end", async () => {
    const user = userEvent.setup();
    const task = { kind: "cache-flush", state: "running", startedAt: "2026-12-26T21:00:00Z" } as const;
    const routes = { ["GET " + path]: { body: ok as TYPO3Status }, ["POST " + path + "/cache/flush"]: { status: 202, body: task } };
    mockFetch(routes);
    render(<TYPO3Tab site={site} />);
    await user.click(await screen.findByRole("button", { name: "Flush caches" }));
    expect(await screen.findByText("Flushing the caches …")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Lock the backend" })).toBeDisabled();
    routes["GET " + path] = { body: { ...ok, task: { ...task, state: "succeeded" } } };
    expect(await screen.findByText("The caches are empty.", {}, { timeout: 4000 })).toBeInTheDocument();
  });

  it("shows why a task failed, with its output", async () => {
    show({ ...ok, task: { kind: "backend-lock", state: "failed", error: "timeout", startedAt: "2026-12-26T21:00:00Z", log: "<b>boom</b>" } });
    expect(await screen.findByText("The backend could not be locked.")).toBeInTheDocument();
    expect(screen.getByText("The task took too long and was stopped.")).toBeInTheDocument();
    expect(screen.getByText("<b>boom</b>")).toBeInTheDocument();
  });

  it("switches the scheduler on", async () => {
    const user = userEvent.setup();
    const calls = show(ok, { ["PUT " + path + "/scheduler"]: { body: { ...ok, scheduler: { installed: true, enabled: true, jobId: 4 } } } });
    const sw = await screen.findByRole("switch", { name: "Run the scheduler every 5 minutes" });
    await user.click(sw);
    await waitFor(() => expect(sw).toBeChecked());
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ enabled: true });
  });

  it.each([
    [{ installed: false, enabled: false }, "TYPO3's “scheduler” extension is not installed."],
    [{ installed: true, enabled: false, ownJobId: 3 }, "One of your own cron jobs runs the scheduler already."],
  ])("does not offer the scheduler: %j", async (scheduler, text) => {
    show({ ...ok, scheduler });
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Run the scheduler every 5 minutes" })).toBeDisabled();
  });

  it("locks the backend and reports a refusal", async () => {
    const user = userEvent.setup();
    const calls = show(ok, { ["PUT " + path + "/backend-lock"]: { status: 409, body: { error: { code: "typo3_busy", message: "x" } } } });
    await user.click(await screen.findByRole("switch", { name: "Lock the backend" }));
    expect(await screen.findByText(/Another TYPO3 task of this site is running/)).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ locked: true });
    expect(screen.getByRole("switch", { name: "Lock the backend" })).not.toBeChecked();
  });

  it("says when there is no TYPO3", async () => {
    show({ installed: false, scheduler: { installed: false, enabled: false }, backendLocked: false });
    expect(await screen.findByText("No TYPO3 found.")).toBeInTheDocument();
  });
});
