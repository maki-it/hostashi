// SPDX-License-Identifier: AGPL-3.0-or-later

// Moving a site's files to another storage pool (ADR-0082), and the old
// homes a move keeps on the old pool for seven days.

import { ApiError, request } from "./api";

export type MovePhase =
  | "copying"
  | "stopping"
  | "syncing"
  | "switching"
  | "starting"
  | "retiring"
  | "aborting"
  | "reverting"
  | "resuming"
  | "done"
  | "failed"
  | "canceled";

export type MovePass = {
  /** The final pass, which runs on the stopped site. */
  final: boolean;
  dirs: number;
  files: number;
  links: number;
  bytes: number;
  skipped: number;
};

export type Move = {
  fromPool: string;
  toPool: string;
  phase: MovePhase;
  running: boolean;
  /** The site is down for the move and shows its maintenance page. */
  stopped: boolean;
  cancelRequested: boolean;
  error?: string;
  /** Name of the old home below the old pool's .hostashi-moved. */
  oldCopy?: string;
  pass?: MovePass;
  startedAt: string;
  finishedAt?: string;
};

export type MovedHome = {
  pool: string;
  name: string;
  site: string;
  movedAt: string;
  /** When the panel deletes it. */
  expiresAt: string;
};

const path = (site: string) => "/sites/" + encodeURIComponent(site) + "/move";

/** getMove returns null for a site that was never moved. */
export async function getMove(site: string): Promise<Move | null> {
  try {
    return await request<Move>("GET", path(site));
  } catch (err) {
    if (err instanceof ApiError && err.code === "no_move") return null;
    throw err;
  }
}

export const moveSite = (site: string, pool: string, allowNoQuota = false) =>
  request<Move>("POST", path(site), { pool, ...(allowNoQuota && { allowNoQuota }) });

export const cancelMove = (site: string) => request<Move>("POST", path(site) + "/cancel");

export const listMovedHomes = async () => (await request<{ homes: MovedHome[] }>("GET", "/pools/moved")).homes;

export const deleteMovedHome = (pool: string, name: string) =>
  request<void>("DELETE", "/pools/" + encodeURIComponent(pool) + "/moved/" + encodeURIComponent(name));

/** A finished move stays on the site page as long as its old copy is kept. */
export const moveShownFor = 7 * 24 * 60 * 60 * 1000;
