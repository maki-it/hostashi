// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it, vi } from "vitest";
import { request, withBulk } from "./api";
import { BulkSkip, bulkCounts, newBulkId, runBulk, type BulkItem, type BulkResult } from "./bulk";

const items = (n: number, skip: Record<number, string> = {}): BulkItem<number>[] =>
  Array.from({ length: n }, (_, i) => ({ key: "k" + i, label: "item " + i, row: i, ...(skip[i] !== undefined && { skip: skip[i] }) }));

const opts = (onChange = (_: BulkResult[]) => undefined) => ({ id: newBulkId(), errorText: (e: unknown) => (e instanceof Error ? e.message : "?"), onChange });

describe("newBulkId", () => {
  it("is 22 characters of base64url and new every time", () => {
    const a = newBulkId();
    expect(a).toMatch(/^[A-Za-z0-9_-]{22}$/);
    expect(newBulkId()).not.toBe(a);
  });
});

describe("withBulk", () => {
  it("marks the requests begun inside it and no others", async () => {
    const fn = vi.fn(async () => new Response("{}"));
    vi.stubGlobal("fetch", fn);
    await withBulk("AAAAAAAAAAAAAAAAAAAAAA", () => request("POST", "/x"));
    await request("POST", "/y");
    const headers = fn.mock.calls.map((c) => ((c as unknown as [string, RequestInit])[1].headers as Record<string, string>)["X-Hostashi-Bulk"]);
    expect(headers).toEqual(["AAAAAAAAAAAAAAAAAAAAAA", undefined]);
  });
});

describe("runBulk", () => {
  it("runs at most four at a time and reports each item", async () => {
    let now = 0;
    let most = 0;
    const done: number[] = [];
    const results = await runBulk(
      items(9),
      async (i) => {
        now++;
        most = Math.max(most, now);
        await new Promise((r) => setTimeout(r, 5));
        now--;
        done.push(i);
      },
      opts(),
    );
    expect(most).toBe(4);
    expect(done.sort()).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8]);
    expect(bulkCounts(results)).toMatchObject({ done: 9, failed: 0, waiting: 0 });
  });

  it("runs one after another when asked", async () => {
    const order: string[] = [];
    await runBulk(
      items(3),
      async (i) => {
        order.push("start " + i);
        await new Promise((r) => setTimeout(r, 2));
        order.push("end " + i);
      },
      { ...opts(), concurrency: 1 },
    );
    expect(order).toEqual(["start 0", "end 0", "start 1", "end 1", "start 2", "end 2"]);
  });

  it("skips items with a reason and keeps going after a failure", async () => {
    const run = vi.fn(async (i: number) => {
      if (i === 2) throw new Error("page cache is off");
    });
    const results = await runBulk(items(4, { 1: "not a PHP site" }), run, opts());
    expect(run).toHaveBeenCalledTimes(3);
    expect(results.map((r) => [r.key, r.state, r.message])).toEqual([
      ["k0", "done", undefined],
      ["k1", "skipped", "not a PHP site"],
      ["k2", "failed", "page cache is off"],
      ["k3", "done", undefined],
    ]);
  });

  it("marks an item skipped when its run says so", async () => {
    const results = await runBulk(
      items(1),
      async () => {
        throw new BulkSkip("page cache is off");
      },
      opts(),
    );
    expect(results[0]).toMatchObject({ state: "skipped", message: "page cache is off" });
  });

  it("leaves the waiting items once stopped", async () => {
    let stop = false;
    const results = await runBulk(
      items(5),
      async (i) => {
        if (i === 1) stop = true;
      },
      { ...opts(), concurrency: 1, stopped: () => stop },
    );
    expect(bulkCounts(results)).toMatchObject({ done: 2, waiting: 3 });
  });

  it("reports every change", async () => {
    const seen: string[] = [];
    await runBulk(items(1), async () => undefined, opts((r) => void seen.push(r[0]!.state)));
    expect(seen).toEqual(["waiting", "running", "done"]);
  });
});
