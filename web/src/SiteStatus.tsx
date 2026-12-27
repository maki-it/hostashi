// SPDX-License-Identifier: AGPL-3.0-or-later

import {
  ArrowSquareOut,
  Bug,
  CaretDown,
  ClockCounterClockwise,
  CloudArrowUp,
  CopySimple,
  Database,
  DotsThree,
  FileText,
  FolderSimple,
  GitBranch,
  Gear,
  Globe,
  HardDrives,
  Key,
  LockSimple,
  PencilSimple,
  Terminal,
  Timer,
  X,
} from "@phosphor-icons/react";
import { useEffect, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { certErrorSummary } from "./CertError";
import { formatCount, formatDate } from "./format";
import { everyText, exclusionOf, getBackups, siteBackups, siteSnapshots, type BackupInfo, type SiteBackups } from "./backups";
import { canClone } from "./Clone";
import { canBackUp } from "./SiteBackupCard";
import { canMove } from "./Move";
import { cronFailing, lastRun, listCron, type CronList } from "./cron";
import { listSiteDatabases, type Database as DB } from "./databases";
import { getGit, listDeploys, type Deploy, type GitSetting } from "./git";
import { formatBytes, getSiteLimits, type SiteLimits } from "./limits";
import { formatHash, type SiteTab } from "./routes";
import { getSiteScan, type SiteScan } from "./scan";
import type { SiteGroup } from "./SiteNav";
import { hasAccount, siteType, type Site } from "./sites";
import { Card, IconButton, Menu, type MenuItem } from "./ui";
import { relativeTime } from "./ui/Time";

type Tone = "warn" | "err" | undefined;

/** siteUrl is the address a browser opens for the site. */
export const siteUrl = (site: Site) => (site.tls.active ? "https://" : "http://") + (site.domains[0] ?? "");

const hasTab = (groups: SiteGroup[], id: SiteTab) => groups.some((g) => g.tabs.some((t) => t.id === id));
const tabHref = (site: string, tab: SiteTab) => formatHash({ page: "sites", site: { name: site, tab } });
// dbHref lists the databases of a site; each opens in the database tool.
const dbHref = (site: string) => formatHash({ page: "databases", query: new URLSearchParams({ site }) });
// newDbHref opens the form for a new database of the site.
const newDbHref = (site: string) => formatHash({ page: "databases", query: new URLSearchParams({ new: "1", site }) });
const ago = (iso: string) => relativeTime(new Date(iso)) || "—";

function Tile({ icon, head, value, sub, tone, bar, href }: { icon: ReactNode; head: string; value: ReactNode; sub?: ReactNode; tone?: Tone; bar?: number | undefined; href: string }) {
  return (
    <li>
      <a className="ui-tile" href={href} data-tone={tone}>
        <span className="ui-tile-head">
          {icon}
          {head}
        </span>
        <span className="ui-tile-value">{value}</span>
        {bar !== undefined && (
          <span className="ui-tile-bar" aria-hidden="true">
            <span style={{ width: `${Math.min(100, Math.max(0, bar))}%` }} />
          </span>
        )}
        {sub && <span className="ui-tile-sub">{sub}</span>}
      </a>
    </li>
  );
}

// The data of the tiles. Each part stays null until it loaded; a part the
// account may not read, or that failed, leaves its tile out.
// snapshot is the time of the newest file snapshot of the site, read only
// when the last run left the site out: null when there is none.
type Data = { limits: SiteLimits | null; dbs: DB[] | null; backups: BackupInfo | null; own?: SiteBackups; snapshot?: string | null; scan: SiteScan | null; cron: CronList | null; git: GitSetting | null; deploy: Deploy | null };

// inLastRun reports whether the last backup run included the files of a site.
const inLastRun = (b: BackupInfo, site: string) => b.status.items.some((i) => i.site === site && i.kind === "files");

// newest is the time of the newest file snapshot, null when there is none.
const newest = (ss: { time: string; kind: string }[]) => ss.filter((x) => x.kind === "files").reduce<string | null>((m, x) => (m && m > x.time ? m : x.time), null);

function useStatus(site: Site, groups: SiteGroup[], admin: boolean): Data {
  const [d, setD] = useState<Data>({ limits: null, dbs: null, backups: null, scan: null, cron: null, git: null, deploy: null });
  const account = hasAccount(site);
  const malware = hasTab(groups, "malware");
  const cron = hasTab(groups, "cron");
  const git = hasTab(groups, "git");

  useEffect(() => {
    let live = true;
    const put = (p: Partial<Data>) => live && setD((o) => ({ ...o, ...p }));
    if (account) getSiteLimits(site.name).then((limits) => put({ limits }), () => undefined);
    if (account) listSiteDatabases(site.name).then((dbs) => put({ dbs }), () => undefined);
    if (admin && account) {
      getBackups().then(
        (backups) => {
          // A site the last run left out, such as one created since, has
          // its own time: the newest snapshot that holds it, if any.
          if (backups.ready && !backups.status.running && !inLastRun(backups, site.name)) {
            siteSnapshots(site.name).then(
              (ss) => put({ backups, snapshot: newest(ss) }),
              () => put({ backups, snapshot: null }),
            );
            return;
          }
          put({ backups });
        },
        () => undefined,
      );
    }
    // Every other role reads its own site's state, without error texts
    // (ADR-0008 addendum 1).
    if (!admin && account) siteBackups(site.name).then((own) => put({ own }), () => undefined);
    if (malware) getSiteScan(site.name).then((scan) => put({ scan }), () => undefined);
    if (cron) listCron(site.name).then((c) => put({ cron: c }), () => undefined);
    if (git) {
      getGit(site.name).then(
        (g) => {
          put({ git: g });
          if (g.configured) listDeploys(site.name).then((ds) => put({ deploy: ds[0] ?? null }), () => undefined);
        },
        () => undefined,
      );
    }
    return () => {
      live = false;
    };
  }, [site.name, account, admin, malware, cron, git]);
  return d;
}

/**
 * StatusTiles shows the state of a site at a glance: HTTPS, disk, databases, backup,
 * virus scan, cron and Git deploy. A tile that needs a look is marked, and
 * each opens its tab.
 */
export function StatusTiles({ site, groups, admin }: { site: Site; groups: SiteGroup[]; admin: boolean }) {
  const { t } = useTranslation();
  const d = useStatus(site, groups, admin);
  const tiles: ReactNode[] = [];
  const n = site.name;

  const tls = site.tls;
  tiles.push(
    <Tile
      key="https"
      href={tabHref(n, "https")}
      icon={<LockSimple size={14} aria-hidden="true" />}
      head={t("sites.tiles.https")}
      tone={tls.enabled && !tls.active ? (tls.error ? "err" : "warn") : undefined}
      value={
        tls.active
          ? tls.notAfter
            ? t("sites.tiles.validUntil", { date: formatDate(new Date(tls.notAfter)) })
            : t("sites.tiles.on")
          : tls.enabled
            ? tls.error
              ? t("sites.tiles.certFailed")
              : t("sites.tiles.issuing")
            : t("sites.tiles.off")
      }
      sub={tls.active ? (tls.hsts ? t("sites.tiles.withHsts") : t("sites.tiles.withoutHsts")) : tls.error ? certErrorSummary(t, tls.error) : tls.enabled ? "" : t("sites.tiles.plainHttp")}
    />,
  );

  const u = d.limits?.usage;
  if (d.limits && u) {
    const max = d.limits.limits.diskBytes;
    tiles.push(
      <Tile
        key="disk"
        href={tabHref(n, "limits")}
        icon={<HardDrives size={14} aria-hidden="true" />}
        head={t("sites.tiles.disk")}
        tone={u.level === "critical" ? "err" : u.level === "warning" ? "warn" : undefined}
        value={max > 0 ? t("sites.tiles.diskOf", { used: formatBytes(u.bytes), limit: formatBytes(max) }) : t("sites.tiles.diskUsed", { used: formatBytes(u.bytes) })}
        bar={max > 0 ? u.bytesPercent : undefined}
        sub={t("sites.tiles.inodes", { count: u.inodes, n: formatCount(u.inodes) })}
      />,
    );
  }

  // A static site rarely needs a database: no tile until it has one.
  if (d.dbs && (d.dbs.length > 0 || siteType(site) !== "static")) {
    const dbs = d.dbs;
    // Sizes are known for local databases only (ADR-0057); the panel caches
    // them for a few minutes.
    const sized = dbs.filter((x) => x.sizeBytes !== undefined);
    const bytes = sized.reduce((sum, x) => sum + (x.sizeBytes ?? 0), 0);
    const du = d.limits?.databaseUsage;
    const warnAt = d.limits?.limits.databaseBytes ?? 0;
    const shown = dbs.slice(0, 3).map((x) => x.name);
    const names = dbs.length > shown.length ? t("sites.tiles.dbNamesMore", { names: shown.join(", "), count: dbs.length - shown.length }) : shown.join(", ");
    const size = sized.length === 0 ? "" : warnAt > 0 ? t("sites.tiles.diskOf", { used: formatBytes(bytes), limit: formatBytes(warnAt) }) : formatBytes(bytes);
    tiles.push(
      <Tile
        key="databases"
        href={dbs.length === 0 ? newDbHref(n) : dbHref(n)}
        icon={<Database size={14} aria-hidden="true" />}
        head={t("sites.tiles.databases")}
        tone={du?.level === "critical" ? "err" : du?.level === "warning" ? "warn" : undefined}
        value={dbs.length === 0 ? t("sites.tiles.noDatabases") : t("sites.tiles.dbCount", { count: dbs.length })}
        bar={dbs.length > 0 && warnAt > 0 && du ? du.percent : undefined}
        sub={dbs.length === 0 ? t("sites.tiles.createDatabase") : size ? `${size} · ${names}` : names}
      />,
    );
  }

  const excluded = exclusionOf(d.backups, n);
  // Both tiles open the backups page with this site's snapshots selected.
  const backupsHref = formatHash({ page: "backups", query: new URLSearchParams({ site: n }) });
  if (d.backups?.ready && excluded) {
    // Left out on purpose (ADR-0084): no warning, but never "backed up".
    tiles.push(
      <Tile
        key="backup"
        href={backupsHref}
        icon={<ClockCounterClockwise size={14} aria-hidden="true" />}
        head={t("sites.tiles.backup")}
        value={t("sites.tiles.excluded")}
        sub={t("sites.tiles.excludedSub")}
      />,
    );
  } else if (d.backups) {
    const b = d.backups;
    const st = b.status;
    const item = st.items.find((i) => i.site === n && i.kind === "files");
    const failed = !!item?.error || (!st.ok && !st.running && !!st.finished);
    // The time of this site's backup: the last run when it included the
    // site, else the newest snapshot that holds it. Never the run alone.
    const at = item ? st.finished : (d.snapshot ?? undefined);
    tiles.push(
      <Tile
        key="backup"
        href={backupsHref}
        icon={<ClockCounterClockwise size={14} aria-hidden="true" />}
        head={t("sites.tiles.backup")}
        tone={!b.ready ? "warn" : failed ? "err" : b.overdue ? "warn" : undefined}
        value={!b.ready ? t("sites.tiles.notSetUp") : st.running ? t("sites.tiles.running") : at ? ago(at) : t("sites.tiles.noBackup")}
        sub={
          !b.ready
            ? t("sites.tiles.setUp")
            : failed
              ? item?.error || st.error || t("sites.tiles.lastFailed")
              : b.overdue
                ? t("sites.tiles.overdue")
                : item
                  ? t("sites.tiles.included")
                  : st.running
                    ? ""
                    : at
                      ? t("sites.tiles.notInLastRun")
                      : t("sites.tiles.nextRun", { every: everyText(b.settings.intervalHours) })
        }
      />,
    );
  }

  if (d.own?.state) {
    tiles.push(<OwnBackupTile key="backup" own={d.own} href={backupsHref} />);
  }

  if (d.scan) {
    const open = d.scan.findings.filter((f) => f.state === "open");
    const last = d.scan.runs.find((r) => r.state === "succeeded" || r.state === "failed");
    tiles.push(
      <Tile
        key="malware"
        href={tabHref(n, "malware")}
        icon={<Bug size={14} aria-hidden="true" />}
        head={t("sites.tiles.malware")}
        tone={open.length > 0 ? "err" : undefined}
        value={open.length > 0 ? t("sites.tiles.flagged", { count: open.length }) : d.scan.engine !== "on" && !d.scan.wordpress ? t("sites.tiles.scannerOff") : t("sites.tiles.noFinds")}
        sub={open.length > 0 ? open[0]!.path : last ? t("sites.tiles.lastScan", { when: ago(last.finishedAt || last.createdAt) }) : t("sites.tiles.noScan")}
      />,
    );
  }

  if (d.cron) {
    const jobs = d.cron.jobs.filter((j) => !j.paused);
    const bad = jobs.find((j) => cronFailing(j.status));
    const failing = jobs.filter((j) => cronFailing(j.status)).length;
    tiles.push(
      <Tile
        key="cron"
        href={tabHref(n, "cron")}
        icon={<Timer size={14} aria-hidden="true" />}
        head={t("sites.tiles.cron")}
        tone={bad ? "warn" : undefined}
        value={bad ? t("sites.tiles.jobsFailed", { count: failing }) : d.cron.jobs.length === 0 ? t("sites.tiles.noJobs") : t("sites.tiles.jobs", { count: jobs.length })}
        sub={bad ? `${bad.command}: ${lastRun(bad.status)}` : d.cron.jobs.length > jobs.length ? t("sites.tiles.paused", { count: d.cron.jobs.length - jobs.length }) : ""}
      />,
    );
  }

  if (d.git?.configured) {
    const dep = d.deploy;
    tiles.push(
      <Tile
        key="git"
        href={tabHref(n, "git")}
        icon={<GitBranch size={14} aria-hidden="true" />}
        head={t("sites.tiles.git")}
        tone={dep?.state === "failed" ? "err" : undefined}
        value={dep?.commit ? `${d.git.branch} @ ${dep.commit.slice(0, 7)}` : d.git.branch}
        sub={
          !dep
            ? t("sites.tiles.notDeployed")
            : dep.state === "failed"
              ? t("sites.tiles.deployFailed")
              : dep.state === "succeeded"
                ? t("sites.tiles.deployed", { when: ago(dep.finishedAt || dep.createdAt) })
                : t("sites.tiles.deploying")
        }
      />,
    );
  }

  return (
    <Card title={t("sites.tiles.title")} actions={<span className="ui-hint">{t("sites.tiles.hint")}</span>}>
      <ul className="ui-tiles" aria-label={t("sites.tiles.label", { site: n })}>
        {tiles}
      </ul>
    </Card>
  );
}

/** QuickActions opens the tabs people use most. */
export function QuickActions({ site, groups }: { site: Site; groups: SiteGroup[] }) {
  const { t } = useTranslation();
  const n = site.name;
  const link = (tab: SiteTab, icon: ReactNode, label: string) =>
    hasTab(groups, tab) && (
      <a className="ui-btn ui-btn-secondary" href={tabHref(n, tab)}>
        {icon}
        {label}
      </a>
    );
  return (
    <Card title={t("sites.quick.title")}>
      <div className="ui-row">
        {site.domains[0] && (
          <a className="ui-btn ui-btn-secondary" href={siteUrl(site)} target="_blank" rel="noopener noreferrer">
            <ArrowSquareOut size={16} aria-hidden="true" />
            {t("sites.quick.open")}
          </a>
        )}
        {link("files", <FolderSimple size={16} aria-hidden="true" />, t("sites.quick.files"))}
        {link("logs", <FileText size={16} aria-hidden="true" />, t("sites.quick.logs"))}
        {hasAccount(site) && (
          <a className="ui-btn ui-btn-secondary" href={dbHref(n)}>
            <Database size={16} aria-hidden="true" />
            {t("sites.quick.databases")}
          </a>
        )}
        {link("ssh", <Terminal size={16} aria-hidden="true" />, t("sites.quick.ssh"))}
      </div>
    </Card>
  );
}

/** CloseButton hides an overview card the Actions menu opened. */
export function CloseButton({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  return <IconButton data-close="" label={t("sites.actions.close")} icon={<X size={16} aria-hidden="true" />} onClick={onClose} />;
}

/** The overview cards that only show when the Actions menu opens them. */
export type OverviewCard = "rename" | "clone" | "move" | "backup";

/** The ids of the overview cards the Actions menu scrolls to. */
export const cardId = (site: string, card: OverviewCard) => `site-${card}-${site}`;

/**
 * SiteActions is the Actions menu of the site header: rarer steps. Rename,
 * copy and move open their card at the top of the overview, and so does a
 * backup, which starts at once; the others go to their tab.
 */
export function SiteActions({
  site,
  groups,
  staff,
  admin,
  moving = false,
  onTab,
  onCard,
}: {
  site: Site;
  groups: SiteGroup[];
  staff: boolean;
  admin: boolean;
  /** A move of the site runs; it offers no second one. */
  moving?: boolean;
  onTab: (t: SiteTab) => void;
  onCard: (c: OverviewCard) => void;
}) {
  const { t } = useTranslation();
  const account = hasAccount(site);
  // The backup state decides "Back up now": everyone with the site may
  // back it up once backups are set up and the site is not left out of
  // them (ADR-0008 addendum 1, ADR-0084).
  const [backups, setBackups] = useState<SiteBackups | null>(null);
  useEffect(() => {
    setBackups(null);
    if (!account) return;
    let live = true;
    siteBackups(site.name).then(
      (b) => live && setBackups(b),
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, [site.name, account]);
  // open shows a card on the overview and brings it into view.
  const open = (card: OverviewCard) => () => {
    onCard(card);
    onTab("overview");
    requestAnimationFrame(() =>
      requestAnimationFrame(() => {
        const el = document.getElementById(cardId(site.name, card));
        el?.scrollIntoView?.({ behavior: "smooth", block: "start" });
        el?.querySelector<HTMLElement>("input, button:not([data-close])")?.focus({ preventScroll: true });
      }),
    );
  };

  const items: MenuItem[] = [];
  if (site.state !== "deleting") items.push({ label: t("sites.actions.rename"), icon: <PencilSimple size={16} aria-hidden="true" />, onSelect: open("rename") });
  if (account && canBackUp(backups)) items.push({ label: t("sites.actions.backup"), icon: <CloudArrowUp size={16} aria-hidden="true" />, onSelect: open("backup") });
  // Restoring happens on the backups page, with this site's backups listed (ADR-0008 addendum 2).
  if (account && backups?.state?.ready && backups.snapshots.length > 0) {
    items.push({ label: t("sites.actions.restore"), icon: <ClockCounterClockwise size={16} aria-hidden="true" />, href: formatHash({ page: "backups", query: new URLSearchParams({ site: site.name }) }) });
  }
  if (staff && canClone(site)) items.push({ label: t("sites.actions.copy"), icon: <CopySimple size={16} aria-hidden="true" />, onSelect: open("clone") });
  if (admin && canMove(site) && !moving) items.push({ label: t("sites.actions.move"), icon: <HardDrives size={16} aria-hidden="true" />, onSelect: open("move") });
  if (staff && hasTab(groups, "domains")) items.push({ label: t("sites.actions.domains"), icon: <Globe size={16} aria-hidden="true" />, onSelect: () => onTab("domains") });
  if (hasAccount(site)) items.push({ label: t("sites.actions.databases"), icon: <Database size={16} aria-hidden="true" />, href: dbHref(site.name) });
  if (hasTab(groups, "services")) items.push({ label: site.php ? t("sites.actions.restartPhp") : t("sites.actions.services"), icon: <Gear size={16} aria-hidden="true" />, onSelect: () => onTab("services") });
  if (hasTab(groups, "files") && hasAccount(site)) items.push({ label: t("sites.actions.permissions"), icon: <Key size={16} aria-hidden="true" />, onSelect: () => onTab("files") });
  return (
    <Menu
      label={t("sites.actions.label", { site: site.name })}
      items={items}
      button={
        <>
          <DotsThree size={16} aria-hidden="true" />
          {t("sites.actions.button")}
          <CaretDown size={14} aria-hidden="true" />
        </>
      }
    />
  );
}

// OwnBackupTile is the backup tile for every role but admin: the site's
// result in the last run, else its newest snapshot, and never an error
// text, which can name the backup target (ADR-0008 addendum 1).
function OwnBackupTile({ own, href }: { own: SiteBackups; href: string }) {
  const { t } = useTranslation();
  const st = own.state!;
  const icon = <ClockCounterClockwise size={14} aria-hidden="true" />;
  if (st.ready && own.excluded) {
    return <Tile href={href} icon={icon} head={t("sites.tiles.backup")} value={t("sites.tiles.excluded")} sub={t("sites.tiles.excludedSub")} />;
  }
  const last = st.lastRun;
  const failed = last !== undefined && !last.ok;
  const at = last?.at ?? newest(own.snapshots) ?? undefined;
  return (
    <Tile
      href={href}
      icon={icon}
      head={t("sites.tiles.backup")}
      tone={!st.ready ? "warn" : failed ? "err" : st.overdue ? "warn" : undefined}
      value={!st.ready ? t("sites.tiles.notSetUp") : st.running ? t("sites.tiles.running") : at ? ago(at) : t("sites.tiles.noBackup")}
      sub={
        !st.ready
          ? t("sites.tiles.notSetUpOwn")
          : failed
            ? t("sites.tiles.lastFailedOwn")
            : st.overdue
              ? t("sites.tiles.overdue")
              : last
                ? t("sites.tiles.included")
                : st.running
                  ? ""
                  : at
                    ? t("sites.tiles.notInLastRun")
                    : t("sites.tiles.nextRun", { every: everyText(st.intervalHours) })
      }
    />
  );
}
