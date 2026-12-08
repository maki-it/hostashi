// SPDX-License-Identifier: AGPL-3.0-or-later

import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { duration, PHPRequestsCard, requestsEvery } from "./PHPRequests";
import { mockFetch } from "./test-utils";
import type { PHPRequest, SitePHPRequests } from "./usage";

const MiB = 1024 ** 2;

const req = (path: string, mem: number, over: Partial<PHPRequest> = {}): PHPRequest => ({
  at: "2026-12-08T15:00:00Z",
  method: "GET",
  path,
  status: 200,
  durationMicros: 850_000,
  memoryBytes: mem * MiB,
  cpuPercent: 42,
  ...over,
});

const answer = (over: Partial<SitePHPRequests> = {}): SitePHPRequests => ({
  site: "shop",
  at: "2026-12-08T15:01:00Z",
  windowSeconds: 3600,
  count: 1240,
  medianBytes: 4 * MiB,
  maxBytes: 230 * MiB,
  top: [req("/shop/feed.xml", 12), req("/wp-admin/admin.php", 230, { method: "POST", status: 500, durationMicros: 2_500_000 }), req("", 40)],
  skipped: 0,
  truncated: false,
  memoryLimit: 256 * MiB,
  ...over,
});

describe("duration", () => {
  it("writes ms below a second, else s", () => {
    expect(duration(850_000)).toBe("850 ms");
    expect(duration(2_500_000)).toBe("2.5 s");
    expect(duration(300)).toBe("0 ms");
  });
});

describe("PHPRequestsCard", () => {
  it("sums up the hour and lists the heaviest requests first, marking those near the limit", async () => {
    mockFetch({ "GET /api/v1/sites/shop/php-requests?window=1h": { body: answer() } });
    render(<PHPRequestsCard site="shop" />);

    expect(await screen.findByText("1,240 PHP requests in the last hour, median 4.0 MiB, highest 230 MiB")).toBeInTheDocument();
    expect(screen.getByText("· memory limit 256 MiB")).toBeInTheDocument();

    const table = screen.getByRole("table", { name: "Memory per request" });
    const paths = within(table)
      .getAllByText(/^\/|not from the web server/)
      .map((e) => e.textContent);
    expect(paths).toEqual(["/wp-admin/admin.php", "not from the web server", "/shop/feed.xml"]);
    expect(within(table).getAllByText("near the limit")).toHaveLength(1);
    expect(within(table).getByRole("img", { name: "90 % of the memory limit 256 MiB" })).toBeInTheDocument();
    expect(within(table).getByText("Status 500")).toBeInTheDocument();
    expect(within(table).getByText("2.5 s")).toBeInTheDocument();
    expect(screen.getByText("Only the 3 requests with the most memory are listed.")).toBeInTheDocument();
    expect(screen.queryByText(/oldest of this window/)).toBeNull();
  });

  it("switches to 24 hours, reads again every minute and not while the tab is hidden", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const calls = mockFetch({
        "GET /api/v1/sites/shop/php-requests?window=1h": { body: answer() },
        "GET /api/v1/sites/shop/php-requests?window=24h": { body: answer({ windowSeconds: 86400, count: 1, top: [req("/x", 1)], truncated: true }) },
      });
      render(<PHPRequestsCard site="shop" />);
      await screen.findByText(/in the last hour/);

      await userEvent.setup({ advanceTimers: vi.advanceTimersByTime }).click(screen.getByRole("button", { name: "24h" }));
      expect(await screen.findByText("1 PHP request in the last 24 hours, median 4.0 MiB, highest 230 MiB")).toBeInTheDocument();
      expect(screen.getByText(/oldest of this window are missing/)).toBeInTheDocument();
      expect(calls).toHaveLength(2);

      await act(() => vi.advanceTimersByTimeAsync(requestsEvery));
      expect(calls).toHaveLength(3);
      expect(calls[2]?.path).toBe("/api/v1/sites/shop/php-requests?window=24h");

      const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true);
      await act(() => vi.advanceTimersByTimeAsync(requestsEvery * 3));
      expect(calls).toHaveLength(3);
      hidden.mockRestore();
    } finally {
      vi.useRealTimers();
    }
  });

  it("says when there was no request, and shows no limit without one", async () => {
    mockFetch({ "GET /api/v1/sites/shop/php-requests?window=1h": { body: answer({ count: 0, top: [], medianBytes: 0, maxBytes: 0, memoryLimit: 0 }) } });
    render(<PHPRequestsCard site="shop" />);

    expect(await screen.findByText("No PHP request in the last hour.")).toBeInTheDocument();
    expect(screen.queryByRole("table")).toBeNull();
    expect(screen.queryByText(/memory limit/)).toBeNull();
  });

  it("shows the error", async () => {
    mockFetch({ "GET /api/v1/sites/shop/php-requests?window=1h": { status: 503, body: { error: { code: "php_requests_unavailable", message: "the PHP requests could not be read, try again" } } } });
    render(<PHPRequestsCard site="shop" />);

    expect(await screen.findByText(/PHP requests could not be read/)).toBeInTheDocument();
  });
});
