// SPDX-License-Identifier: AGPL-3.0-or-later

import { act, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { memoryEvery, SiteMemoryCard } from "./SiteMemory";
import { mockFetch } from "./test-utils";
import type { MemoryProcess, MemoryUnit, SiteMemory } from "./usage";

const MiB = 1024 ** 2;

const proc = (pid: number, role: MemoryProcess["role"], priv: number): MemoryProcess => ({
  pid,
  kind: "php",
  role,
  name: "php-fpm8.4",
  private: priv * MiB,
  pss: priv * 2 * MiB,
  rss: priv * 3 * MiB,
  swap: 0,
  startedAt: "2026-12-03T17:59:00Z",
});

const memory = (over: Partial<SiteMemory> = {}): SiteMemory => ({
  site: "shop",
  at: "2026-12-03T18:00:00Z",
  inUse: 200 * MiB,
  processes: 120 * MiB,
  opcache: 40 * MiB,
  shared: 10 * MiB,
  cache: 20 * MiB,
  kernel: 10 * MiB,
  reclaimable: 80 * MiB,
  limit: 1024 * MiB,
  units: [
    { kind: "php", unit: "hostashi-php-8.4@shop.service", inUse: 190 * MiB, processes: 115 * MiB, opcache: 40 * MiB, shared: 10 * MiB, cache: 16 * MiB, kernel: 9 * MiB, opcacheMax: 128 * MiB },
    { kind: "sessions", unit: "user-1003.slice", inUse: 10 * MiB, processes: 5 * MiB, opcache: 0, shared: 0, cache: 4 * MiB, kernel: 1 * MiB },
  ],
  processList: [proc(11, "worker", 8), proc(10, "master", 5), proc(12, "worker", 60)],
  truncated: false,
  ...over,
});

describe("SiteMemoryCard", () => {
  it("splits the memory into parts, services and processes, the largest private first", async () => {
    mockFetch({ "GET /api/v1/sites/shop/memory": { body: memory() } });
    render(<SiteMemoryCard site="shop" />);

    expect(await screen.findByText("200 MiB")).toBeInTheDocument();
    expect(screen.getByText("of 1.0 GiB limit")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "Processes 120 MiB, OPcache 40 MiB, Shared 10 MiB, File cache 20 MiB, Kernel 10 MiB" })).toBeInTheDocument();
    expect(screen.getByText(/Not counted: 80 MiB of older file cache/)).toBeInTheDocument();

    const services = screen.getByRole("table", { name: "By service" });
    expect(within(services).getByText("hostashi-php-8.4@shop.service")).toBeInTheDocument();
    expect(within(services).getByText("SSH and SFTP")).toBeInTheDocument();
    expect(within(services).getByText("OPcache 40 MiB of 128 MiB")).toBeInTheDocument();
    expect(screen.getByText("of at most 128 MiB")).toBeInTheDocument();
    expect(screen.queryByText(/ended processes left behind/)).toBeNull();
    expect(screen.queryByText(/counted for another service/)).toBeNull();

    const procs = screen.getByRole("table", { name: "By process" });
    const pids = within(procs)
      .getAllByText(/PID \d+/)
      .map((e) => e.textContent?.match(/PID (\d+)/)?.[1]);
    expect(pids).toEqual(["12", "11", "10"]);
    expect(within(procs).getByText("PHP-FPM · master")).toBeInTheDocument();
    expect(screen.queryByText(/largest process/)).toBeNull();
  });

  it("reads again every 5 s, not while the tab is hidden, and says when the list is cut", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let n = 0;
      const calls = mockFetch({
        "GET /api/v1/sites/shop/memory": () => ({ body: memory(n++ === 0 ? {} : { inUse: 300 * MiB, truncated: true }) }),
      });
      render(<SiteMemoryCard site="shop" />);

      expect(await screen.findByText("200 MiB")).toBeInTheDocument();
      expect(screen.getByText(/updates every 5 s/)).toBeInTheDocument();
      await act(() => vi.advanceTimersByTimeAsync(memoryEvery));
      expect(await screen.findByText("300 MiB")).toBeInTheDocument();
      expect(screen.getByText("Only the 3 largest processes are listed.")).toBeInTheDocument();
      expect(calls).toHaveLength(2);

      const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
      await act(() => vi.advanceTimersByTimeAsync(memoryEvery * 3));
      expect(calls).toHaveLength(2);
      hidden.mockRestore();
    } finally {
      vi.useRealTimers();
    }
  });

  it("shows an error and no limit when there is none", async () => {
    mockFetch({ "GET /api/v1/sites/shop/memory": { status: 503, body: { error: { code: "memory_unavailable", message: "the memory could not be read, try again" } } } });
    render(<SiteMemoryCard site="shop" />);

    expect(await screen.findByText(/memory could not be read/)).toBeInTheDocument();
  });

  it("says when nothing runs", async () => {
    mockFetch({ "GET /api/v1/sites/shop/memory": { body: memory({ inUse: 0, processes: 0, opcache: 0, shared: 0, cache: 0, kernel: 0, reclaimable: 0, limit: 0, units: [], processList: [] }) } });
    render(<SiteMemoryCard site="shop" />);

    expect(await screen.findByText("Nothing of this site runs right now.")).toBeInTheDocument();
    expect(screen.getByText("No processes right now.")).toBeInTheDocument();
    expect(screen.queryByText(/limit/)).toBeNull();
    expect(screen.queryByText(/Not counted/)).toBeNull();
  });

  it("explains memory that ended processes left in the slice", async () => {
    const ended = { kind: "ended" as const, unit: "hostashi-site-shop.slice", inUse: 166 * MiB, processes: 0, opcache: 0, shared: 2 * MiB, cache: 164 * MiB, kernel: 0 };
    mockFetch({ "GET /api/v1/sites/shop/memory": { body: memory({ units: [...memory().units, ended] }) } });
    render(<SiteMemoryCard site="shop" />);

    const services = await screen.findByRole("table", { name: "By service" });
    expect(within(services).getByText("Left by ended processes")).toBeInTheDocument();
    expect(screen.getByText(/ended processes left behind/)).toBeInTheDocument();
  });

  it("says when part of the OPcache is counted elsewhere, and shows no maximum without one", async () => {
    const php: MemoryUnit = { kind: "php", unit: "hostashi-php-8.4@shop.service", inUse: 190 * MiB, processes: 115 * MiB, opcache: 40 * MiB, shared: 10 * MiB, cache: 16 * MiB, kernel: 9 * MiB, opcacheCapped: true };
    mockFetch({ "GET /api/v1/sites/shop/memory": { body: memory({ units: [php] }) } });
    render(<SiteMemoryCard site="shop" />);

    expect(await screen.findByText(/counted for another service/)).toBeInTheDocument();
    expect(screen.queryByText(/at most/)).toBeNull();
    expect(screen.queryByText(/OPcache 40 MiB of/)).toBeNull();
  });
});
