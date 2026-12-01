// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { MoveCard, moveShown, MoveStatusCard } from "./Move";
import type { Move } from "./moves";
import type { Site } from "./sites";
import { mockFetch } from "./test-utils";

const site: Site = {
  name: "shop",
  pool: "default",
  state: "active",
  php: "8.4",
  phpPrograms: false,
  phpKeepRunning: false,
  disabled: false,
  disabledPage: "builtin-maintenance",
  maintenance: { enabled: false, page: "builtin-maintenance", allowIps: [] },
  domains: ["shop.example.com"],
  tls: { enabled: true, active: true, hsts: false, domains: [], notAfter: null },
  createdAt: "2026-11-19T08:00:00Z",
  updatedAt: "2026-11-19T08:00:00Z",
};

const move = (m: Partial<Move> = {}): Move => ({
  fromPool: "default",
  toPool: "vol2",
  phase: "copying",
  running: true,
  stopped: false,
  cancelRequested: false,
  startedAt: "2026-11-30T10:00:00Z",
  ...m,
});

const pools = {
  body: {
    pools: [
      { name: "default", path: "/home", sites: 3, available: true, quota: "enforced", default: true },
      { name: "vol2", path: "/srv/vol2", sites: 0, available: true, quota: "off", freeBytes: 50 * 2 ** 30, totalBytes: 100e9, default: false },
      { name: "gone", path: "/srv/gone", sites: 0, available: false, default: false },
    ],
  },
};

describe("MoveCard", () => {
  it("asks for the site's name and confirms a pool without quota", async () => {
    let tries = 0;
    const calls = mockFetch({
      "GET /api/v1/pools": pools,
      "POST /api/v1/sites/shop/move": () =>
        ++tries === 1
          ? { status: 409, body: { error: { code: "no_quota", message: "no quota" } } }
          : { status: 202, body: move() },
    });
    const onStarted = vi.fn();
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(<MoveCard site={site} onStarted={onStarted} onClose={onClose} />);

    // Only the other mounted pools are offered.
    const select = await screen.findByRole("combobox", { name: "Move to" });
    expect([...(select as HTMLSelectElement).options].map((o) => o.textContent)).toEqual(["vol2 (50 GiB free)"]);
    expect(screen.getByText("This pool has no disk quota: sites on it get no disk limit.")).toBeInTheDocument();

    const submit = screen.getByRole("button", { name: "Move to vol2" });
    expect(submit).toBeDisabled();
    expect(screen.getByText("shop", { selector: "code.ui-confirm-phrase" })).toBeInTheDocument();
    await user.type(screen.getByRole("textbox", { name: "Type shop to confirm" }), "shop");
    await user.click(submit);

    expect(await screen.findByText(/cannot enforce the site's disk limit/)).toBeInTheDocument();
    expect(submit).toBeDisabled();
    await user.click(screen.getByRole("checkbox", { name: /Move anyway/ }));
    await user.click(submit);

    expect(calls.filter((c) => c.method === "POST").map((c) => c.body)).toEqual([{ pool: "vol2" }, { pool: "vol2", allowNoQuota: true }]);
    expect(onStarted).toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });

  it("says when there is no other pool", async () => {
    mockFetch({ "GET /api/v1/pools": { body: { pools: [pools.body.pools[0]] } } });
    render(<MoveCard site={site} onStarted={() => undefined} onClose={() => undefined} />);
    expect(await screen.findByText("There is no other mounted pool to move the site to.")).toBeInTheDocument();
  });
});

describe("MoveStatusCard", () => {
  it("shows the steps and cancels before the switch", async () => {
    const calls = mockFetch({ "POST /api/v1/sites/shop/move/cancel": { status: 202, body: move({ cancelRequested: true }) } });
    const onChange = vi.fn();
    const user = userEvent.setup();
    render(<MoveStatusCard site={site} move={move({ pass: { final: false, dirs: 3, files: 1200, links: 0, bytes: 3 * 2 ** 30, skipped: 0 } })} admin onChange={onChange} />);

    const steps = screen.getByRole("list", { name: "Steps of the move" });
    expect(steps).toHaveTextContent("… Copy the files while the site runs");
    expect(screen.getByText("1,200 files, 3 GiB copied so far.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Cancel move" }));
    expect(calls).toContainEqual({ method: "POST", path: "/api/v1/sites/shop/move/cancel", body: undefined });
    expect(onChange).toHaveBeenCalled();
  });

  it("offers no cancel after the switch or to a manager, and says the site is down", () => {
    const { rerender } = render(<MoveStatusCard site={site} move={move({ phase: "starting" })} admin onChange={() => undefined} />);
    expect(screen.queryByRole("button", { name: "Cancel move" })).toBeNull();

    rerender(<MoveStatusCard site={site} move={move({ phase: "syncing", stopped: true })} admin={false} onChange={() => undefined} />);
    expect(screen.queryByRole("button", { name: "Cancel move" })).toBeNull();
    expect(screen.getByText(/The site is offline and shows its maintenance page/)).toBeInTheDocument();
  });

  it("shows the end of a move", () => {
    const ended = { running: false, finishedAt: "2026-11-30T10:10:00Z" };
    const { rerender } = render(<MoveStatusCard site={site} move={move({ ...ended, phase: "done", oldCopy: "shop-20261130T101000Z" })} admin onChange={() => undefined} />);
    expect(screen.getByText("The site now runs on vol2.")).toBeInTheDocument();
    expect(screen.getByText("shop-20261130T101000Z")).toBeInTheDocument();

    rerender(<MoveStatusCard site={site} move={move({ ...ended, phase: "failed", error: "no space left" })} admin onChange={() => undefined} />);
    expect(screen.getByText("The move failed. The site runs on default as before.")).toBeInTheDocument();
    expect(screen.getByText("no space left")).toBeInTheDocument();
  });

  it("is shown while a move runs and for 7 days after", () => {
    const now = new Date("2026-12-05T10:00:00Z").getTime();
    expect(moveShown(move(), now)).toBe(true);
    expect(moveShown(move({ running: false, phase: "done", finishedAt: "2026-11-30T10:00:00Z" }), now)).toBe(true);
    expect(moveShown(move({ running: false, phase: "done", finishedAt: "2026-11-20T10:00:00Z" }), now)).toBe(false);
    expect(moveShown(null, now)).toBe(false);
  });
});
