// SPDX-License-Identifier: AGPL-3.0-or-later

// The server-wide site disk warnings (ADR-0098): when the disk space,
// files and databases of a site warn and are emailed, or not at all.
import { request } from "./api";

export type SiteDiskWarnings = { enabled: boolean; warning: number; critical: number; mail: number };
export type SiteDiskWarningsSetting = SiteDiskWarnings & { defaults: SiteDiskWarnings };

export const getSiteDiskWarnings = () => request<SiteDiskWarningsSetting>("GET", "/settings/site-disk-warnings");
export const setSiteDiskWarnings = (w: SiteDiskWarnings) => request<SiteDiskWarningsSetting>("PUT", "/settings/site-disk-warnings", w);

/** The three percents as typed. */
export type PercentText = { warning: string; critical: string; mail: string };

/** percentProblem names what is wrong with the typed percents, "" for nothing. */
export function percentProblem(p: PercentText): "range" | "order" | "" {
  const num = (v: string) => (/^\d{1,3}$/.test(v.trim()) ? Number(v.trim()) : NaN);
  const [warning, critical, mail] = [num(p.warning), num(p.critical), num(p.mail)];
  if ([warning, critical, mail].some((n) => !(n >= 1 && n <= 100))) return "range";
  if (warning > critical) return "order";
  return "";
}
