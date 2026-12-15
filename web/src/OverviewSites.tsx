// SPDX-License-Identifier: AGPL-3.0-or-later

import { ArrowRight } from "@phosphor-icons/react";
import { useTranslation } from "react-i18next";
import { daysLeft } from "./certs";
import { formatCount } from "./format";
import type { DiskWarnings, SiteSummary, SitesSummary } from "./overview";
import { formatHash } from "./routes";
import { bytes } from "./services";
import { httpsLabel, httpsTone, siteLabel, siteStatus, type Site } from "./sites";
import { Badge, Card, RelTime, Table, type Column, type Tone } from "./ui";

/** The site disk warnings of a panel that does not send its own (ADR-0098). */
export const defaultDiskWarnings: DiskWarnings = { enabled: true, warning: 80, critical: 95 };

/** diskTone is how a site's disk use of pct percent shows, null when it does not stand out. */
export function diskTone(pct: number | null, w: DiskWarnings = defaultDiskWarnings): "warn" | "err" | null {
  if (pct === null || !w.enabled) return null;
  if (pct >= w.critical) return "err";
  if (pct >= w.warning) return "warn";
  return null;
}

/** How many sites the card lists; the rest are on the Sites page. */
const shownSites = 8;

/** diskPercent is how full the site's disk limit is, null without a limit or a measurement. */
export function diskPercent(s: SiteSummary | undefined): number | null {
  if (!s || !s.diskLimitBytes || s.diskUsedBytes === undefined) return null;
  return (s.diskUsedBytes / s.diskLimitBytes) * 100;
}

type Row = { site: Site; sum: SiteSummary | undefined; warn?: DiskWarnings };

const rank: Record<Tone, number> = { err: 0, warn: 1, off: 2, ok: 3 };

/** rowTone is the worst state of a row: what the card sorts first. */
function rowTone(r: Row): Tone {
  const tones: Tone[] = [];
  const st = siteStatus(r.site);
  if (st.tone === "warn") tones.push("warn");
  if (r.site.tls.enabled && !r.site.tls.active) tones.push(httpsTone(r.site.tls));
  const left = r.site.tls.certSource === "custom" ? daysLeft(r.site.tls.notAfter) : null;
  if (left !== null && left < 30) tones.push(left < 7 ? "err" : "warn");
  if (r.sum?.backup && !r.sum.backup.ok) tones.push("err");
  if (r.sum?.deploy?.state === "failed") tones.push("warn");
  const disk = diskTone(diskPercent(r.sum), r.warn);
  if (disk) tones.push(disk);
  return tones.reduce<Tone>((a, b) => (rank[b] < rank[a] ? b : a), "ok");
}

/** orderRows puts problems first, then the busiest sites. */
function orderRows(rows: Row[]): Row[] {
  return [...rows].sort((a, b) => rank[rowTone(a)] - rank[rowTone(b)] || (b.sum?.requests ?? 0) - (a.sum?.requests ?? 0) || a.site.name.localeCompare(b.site.name));
}

// SitesCard lists the account's sites with what matters at a glance: state,
// certificate, disk, traffic, last backup and last deploy.
export function SitesCard({ sites, summary }: { sites: Site[]; summary: SitesSummary | undefined }) {
  const { t } = useTranslation();
  const by = new Map((summary?.sites ?? []).map((s) => [s.site, s]));
  const warn = summary?.diskWarnings ?? defaultDiskWarnings;
  const rows = orderRows(sites.filter((s) => s.state !== "deleting").map((site) => ({ site, sum: by.get(site.name), warn })));
  const shown = rows.slice(0, shownSites);
  const deploys = rows.some((r) => r.sum?.deploy);

  const columns: Column<Row>[] = [
    {
      key: "site",
      header: t("overview.sites.site"),
      main: true,
      cell: (r) => (
        <div className="ui-stack-tight">
          <a href={formatHash({ page: "sites", site: { name: r.site.name } })}>
            <strong>{siteLabel(r.site)}</strong>
          </a>
          {r.site.domains[0] && <span className="ui-hint">{r.site.domains[0]}</span>}
        </div>
      ),
    },
    { key: "state", header: t("overview.sites.state"), cell: (r) => <StateCell site={r.site} /> },
    { key: "disk", header: t("overview.sites.disk"), cell: (r) => <DiskCell sum={r.sum} warn={warn} /> },
    {
      key: "traffic",
      header: t("overview.sites.requests"),
      cell: (r) =>
        r.sum ? (
          <div className="ui-stack-tight">
            <span>{formatCount(r.sum.requests)}</span>
            <span className="ui-hint">{bytes(r.sum.outBytes)}</span>
          </div>
        ) : (
          "—"
        ),
    },
    { key: "backup", header: t("overview.sites.backup"), cell: (r) => <BackupCell sum={r.sum} /> },
  ];
  if (deploys) columns.push({ key: "deploy", header: t("overview.sites.deploy"), cell: (r) => <DeployCell site={r.site.name} sum={r.sum} /> });

  return (
    <Card
      title={t("overview.sites.title")}
      padded={false}
      actions={
        <a className="ui-stat-link" href={formatHash({ page: "sites" })}>
          {rows.length > shown.length ? t("overview.sites.allCount", { count: rows.length }) : t("overview.stats.allSites")}
          <ArrowRight size={14} aria-hidden="true" />
        </a>
      }
    >
      <Table label={t("overview.sites.title")} columns={columns} rows={shown} rowKey={(r) => r.site.name} empty={t("overview.sites.empty")} />
    </Card>
  );
}

function StateCell({ site }: { site: Site }) {
  const { t } = useTranslation();
  const st = siteStatus(site);
  const left = site.tls.certSource === "custom" ? daysLeft(site.tls.notAfter) : null;
  return (
    <div className="ui-row ui-row-tight">
      <Badge tone={st.tone}>{st.word}</Badge>
      {site.tls.enabled && !site.tls.active && <Badge tone={httpsTone(site.tls)}>{httpsLabel(site.tls)}</Badge>}
      {left !== null && left < 30 && <Badge tone={left < 7 ? "err" : "warn"}>{left < 0 ? t("overview.sites.certExpired") : t("overview.sites.certDays", { count: left })}</Badge>}
    </div>
  );
}

function DiskCell({ sum, warn }: { sum: SiteSummary | undefined; warn: DiskWarnings }) {
  const { t } = useTranslation();
  if (!sum || sum.diskUsedBytes === undefined) return <span className="ui-hint">{t("overview.sites.notMeasured")}</span>;
  const pct = diskPercent(sum);
  const tone = diskTone(pct, warn);
  return (
    <div className="ui-stack-tight">
      <span>{sum.diskLimitBytes ? t("overview.sites.diskOf", { used: bytes(sum.diskUsedBytes), limit: bytes(sum.diskLimitBytes) }) : bytes(sum.diskUsedBytes)}</span>
      {pct !== null &&
        (tone ? (
          <Badge tone={tone}>{t("overview.sites.diskFull", { percent: Math.round(pct) })}</Badge>
        ) : (
          <span className="ui-hint">{t("overview.sites.diskPercent", { percent: Math.round(pct) })}</span>
        ))}
    </div>
  );
}

function BackupCell({ sum }: { sum: SiteSummary | undefined }) {
  const { t } = useTranslation();
  if (sum?.backupExcluded) return <Badge tone="off">{t("overview.sites.excluded")}</Badge>;
  if (!sum?.backup) return <span className="ui-hint">{t("overview.stats.noBackup")}</span>;
  return (
    <div className="ui-stack-tight">
      {sum.backup.ok ? <RelTime iso={sum.backup.at} /> : <Badge tone="err">{t("overview.stats.failed")}</Badge>}
      {!sum.backup.ok && (
        <span className="ui-hint">
          <RelTime iso={sum.backup.at} />
        </span>
      )}
    </div>
  );
}

function DeployCell({ site, sum }: { site: string; sum: SiteSummary | undefined }) {
  const { t } = useTranslation();
  const d = sum?.deploy;
  if (!d) return "—";
  // A failed deploy leaves the last release live: a warning, not an error.
  const tone: Tone = d.state === "succeeded" ? "ok" : "warn";
  return (
    <div className="ui-stack-tight">
      <a href={formatHash({ page: "sites", site: { name: site, tab: "git" } })}>
        <Badge tone={tone}>{t(`overview.sites.deployState.${d.state === "succeeded" || d.state === "failed" ? d.state : "running"}`, { number: d.number })}</Badge>
      </a>
      <span className="ui-hint">
        <RelTime iso={d.at} />
      </span>
    </div>
  );
}
