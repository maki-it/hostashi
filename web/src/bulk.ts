// SPDX-License-Identifier: AGPL-3.0-or-later

// Bulk actions in lists (ADR-0100): the panel calls the route of one item
// for every selected item, a few at a time, and keeps a result per item.
// Each request is checked and logged like a single one; the server only
// learns that they belong together from the X-Hostashi-Bulk mark.

import { withBulk } from "./api";

/** The state of one item of a bulk run. */
export type BulkState = "waiting" | "running" | "done" | "skipped" | "failed";

/** One item of a bulk run and how it went. message is the reason a skipped
 *  item was left out or the error of a failed one. */
export type BulkResult = { key: string; label: string; state: BulkState; message?: string };

/** An item to run: skip is the reason it is left out, if it is. */
export type BulkItem<T> = { key: string; label: string; row: T; skip?: string };

/** BulkSkip, thrown by the run of an item, marks the item skipped with its message instead of failed: for example a site whose page cache is off. */
export class BulkSkip extends Error {
  constructor(message: string) {
    super(message);
    this.name = "BulkSkip";
  }
}

/** Requests at the same time, unless the action says otherwise (ADR-0100 point 3). */
export const bulkConcurrency = 4;

/** newBulkId returns 16 random bytes in base64url without padding: 22 characters. */
export function newBulkId(): string {
  const b = crypto.getRandomValues(new Uint8Array(16));
  let s = "";
  for (const x of b) s += String.fromCharCode(x);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** The counts of a run by state. */
export function bulkCounts(results: readonly BulkResult[]): Record<BulkState, number> {
  const c: Record<BulkState, number> = { waiting: 0, running: 0, done: 0, skipped: 0, failed: 0 };
  for (const r of results) c[r.state]++;
  return c;
}

/**
 * runBulk runs run for every item that is not skipped, at most concurrency
 * at a time, in the order given. onChange gets the whole list after every
 * change. A run that throws marks its item failed with errorText of the
 * error, or skipped for a BulkSkip; the others go on. stopped is asked before each item starts: once
 * it says yes, the items still waiting stay waiting.
 */
export async function runBulk<T>(
  items: readonly BulkItem<T>[],
  run: (row: T) => Promise<unknown>,
  opts: {
    id: string;
    concurrency?: number;
    errorText: (err: unknown) => string;
    onChange: (results: BulkResult[]) => void;
    stopped?: () => boolean;
  },
): Promise<BulkResult[]> {
  const results: BulkResult[] = items.map((it) =>
    it.skip !== undefined ? { key: it.key, label: it.label, state: "skipped", message: it.skip } : { key: it.key, label: it.label, state: "waiting" },
  );
  const set = (i: number, r: Partial<BulkResult>) => {
    results[i] = { ...results[i]!, ...r };
    opts.onChange([...results]);
  };
  opts.onChange([...results]);

  const queue = items.map((_, i) => i).filter((i) => results[i]!.state === "waiting");
  const worker = async () => {
    for (;;) {
      if (opts.stopped?.()) return;
      const i = queue.shift();
      if (i === undefined) return;
      set(i, { state: "running" });
      try {
        await withBulk(opts.id, () => run(items[i]!.row));
        set(i, { state: "done" });
      } catch (err) {
        if (err instanceof BulkSkip) set(i, { state: "skipped", message: err.message });
        else set(i, { state: "failed", message: opts.errorText(err) });
      }
    }
  };
  const n = Math.max(1, Math.min(opts.concurrency ?? bulkConcurrency, queue.length));
  await Promise.all(Array.from({ length: n }, worker));
  return results;
}
