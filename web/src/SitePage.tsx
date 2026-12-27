// SPDX-License-Identifier: AGPL-3.0-or-later

import { ArrowSquareOut, MapPinPlus } from "@phosphor-icons/react";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import { CertErrorNotice } from "./CertError";
import { formatDate } from "./format";
import { backupMessage, listDeleted, markRemoval, siteSnapshots } from "./backups";
import { CertificateCard } from "./Certificate";
import { canClone, CloneBadge, CloneCard, CloneStatusCard, useClone } from "./Clone";
import { canMove, MoveBadge, MoveCard, moveShown, MoveStatusCard, useMove } from "./Move";
import type { Move } from "./moves";
import type { Clone } from "./clones";
import { siteCertBase } from "./certs";
import { CronSettings } from "./Cron";
import { SiteBackupCard } from "./SiteBackupCard";
import { SiteNotes } from "./SiteNotes";
import { noteKinds, type NoteKind } from "./notes";
import { cardId, CloseButton, QuickActions, SiteActions, siteUrl, StatusTiles, type OverviewCard } from "./SiteStatus";
import { cronFailing, listCron } from "./cron";
import { getSiteScan } from "./scan";
import { FileManager } from "./Files";
import { GitSettings } from "./Git";
import { LimitSettings } from "./Limits";
import { SiteMalware } from "./Malware";
import { SiteLogs } from "./Logs";
import { ObjectCacheSettings } from "./ObjectCache";
import { allowIpsProblem, choiceName, clientIp, defaultPageId, listPages, pageMessage, parseAllowIps, setMaintenance, type StatusPage } from "./pages";
import { formatHash, type SiteTab } from "./routes";
import { PHPOptions, useSites } from "./Sites";
import {
  deleteAndPark,
  deleteSite,
  hasAccount,
  isWildcard,
  httpsLabel,
  httpsTone,
  setDisabled,
  setHSTS,
  setPHP,
  setPHPMode,
  getPHPMode,
  setPHPPrograms,
  setTLS,
  siteMessage,
  siteStatus,
  runtimeWord,
  siteType,
  siteTypeLabel,
  maxTitleLength,
  setTitle,
  siteLabel,
  type PHPMode,
  type PHPModeView,
  type PHPVersions,
  type Site,
} from "./sites";
import { PageCacheSettings } from "./PageCache";
import i18n from "./i18n";
import { PHPSettingsCard } from "./PHPSettings";
import { SiteMailCard } from "./SiteMail";
import { Services } from "./Services";
import { programCommand, startCommand } from "./node";
import { pythonCommand } from "./python";
import { SiteWebSettings } from "./SiteWeb";
import { TYPO3Tab } from "./TYPO3";
import { getTYPO3 } from "./typo3";
import { WordPressCard } from "./WordPress";
import { getWordPress } from "./wordpress";
import { RemoveAccountCard } from "./SiteType";
import { SnippetSettings } from "./Snippets";
import { SiteAccess } from "./SiteAccess";
import { RealIPCard } from "./RealIP";
import { SecurityHeadersCard } from "./SecurityHeaders";
import { HardeningCard } from "./Hardening";
import { SSHSettings } from "./SSH";
import { PermissionsResetCard } from "./PermissionsReset";
import { AppliesAtOnce, Badge, Button, Card, Field, IconButton, Notice, Switch } from "./ui";
import { groupsForSite, SiteNav, type SiteGroup } from "./SiteNav";
import { useUnsaved } from "./Unsaved";
import { SiteMemoryCard } from "./SiteMemory";
import { PHPRequestsCard } from "./PHPRequests";
import { SiteUsageCard } from "./Usage";
import { WWWCard } from "./WWW";
import { DomainsCard, PendingDomainsNotice, WildcardDNSWarning } from "./Domains";

type Props = {
  name: string;
  tab: SiteTab;
  /** Opens another tab: a new entry in the browser history. */
  onTab: (tab: SiteTab) => void;
  /** The role of the logged-in account; hides what it cannot change. */
  role?: string;
  /** The folder of the Files tab (?path=), "" for the home. */
  path?: string;
  /** Opens another folder in the Files tab: a new history entry. */
  onPath?: (path: string) => void;
};

/**
 * SiteAlerts shows, beside the site's name, what needs a look: open virus
 * finds and cron jobs whose last run failed. Each badge opens its tab.
 */
function SiteAlerts({ site, groups, tab }: { site: string; groups: SiteGroup[]; tab: SiteTab }) {
  const { t } = useTranslation();
  const [finds, setFinds] = useState(0);
  const [failing, setFailing] = useState(0);
  const has = (id: SiteTab) => groups.some((g) => g.tabs.some((t) => t.id === id));
  const malware = has("malware");
  const cron = has("cron");

  useEffect(() => {
    let live = true;
    if (malware) {
      getSiteScan(site)
        .then((s) => live && setFinds(s.findings.filter((f) => f.state === "open").length))
        .catch(() => undefined);
    }
    if (cron) {
      listCron(site)
        .then((l) => live && setFailing(l.jobs.filter((j) => !j.paused && cronFailing(j.status)).length))
        .catch(() => undefined);
    }
    return () => {
      live = false;
    };
  }, [site, tab, malware, cron]);

  return (
    <>
      {finds > 0 && (
        <a href={formatHash({ page: "sites", site: { name: site, tab: "malware" } })}>
          <Badge tone="err">{t("sites.alerts.virusFinds", { count: finds })}</Badge>
        </a>
      )}
      {failing > 0 && (
        <a href={formatHash({ page: "sites", site: { name: site, tab: "cron" } })}>
          <Badge tone="warn">{t("sites.alerts.cronFails", { count: failing })}</Badge>
        </a>
      )}
    </>
  );
}

// useWordPressTab tells whether a site gets the WordPress tab: an active
// PHP site whose web root holds WordPress or nothing yet, so the quick
// install stays in reach while a Laravel site does not get the tab. Once
// shown, it stays for the page, so it does not vanish during an install.
// null while the panel is still asking.
function useWordPressTab(site: Site | undefined): boolean | null {
  return useAppTab(site, hasWordPress);
}

const hasWordPress = (name: string) => getWordPress(name).then((st) => st.installed === true || st.empty === true || st.state !== "none");
const hasTYPO3 = (name: string) => getTYPO3(name).then((st) => st.installed);

// useAppTab asks for a site whether the app of a tab is there.
function useAppTab(site: Site | undefined, has: (name: string) => Promise<boolean>): boolean | null {
  const [shown, setShown] = useState<{ name: string; on: boolean } | null>(null);
  const name = site?.name ?? "";
  const check = site !== undefined && site.state === "active" && site.php !== "" && hasAccount(site);
  useEffect(() => {
    if (!check) return;
    let live = true;
    has(name)
      .then((on) => {
        if (live) setShown((s) => (s?.name === name && s.on ? s : { name, on }));
      })
      .catch(() => {
        if (live) setShown((s) => (s?.name === name ? s : { name, on: false }));
      });
    return () => {
      live = false;
    };
  }, [check, name, has]);
  if (!check) return false;
  return shown?.name === name ? shown.on : null;
}

// SitePage shows one site with its settings in tabs (#/sites/<name>/<tab>).
export function SitePage({ name, tab, onTab, role = "user", path = "", onPath = () => undefined }: Props) {
  const { t } = useTranslation();
  const { sites, php, error, load } = useSites();
  const site = sites?.find((s) => s.name === name);
  const { clone, reload: reloadClone } = useClone(name);
  const { move, reload: reloadMove } = useMove(name, () => void load());
  // card is the overview card the Actions menu opened (C1 of the UX review).
  const [card, setCard] = useState<OverviewCard | null>(null);
  useEffect(() => setCard(null), [name]);
  const wordpress = useWordPressTab(site);
  const typo3 = useAppTab(site, hasTYPO3);

  if (!sites) return error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("common.status.loading")}</p>;
  if (!site) {
    return (
      <Notice tone="err" title={t("sites.page.missing", { name })}>
        <a href={formatHash({ page: "sites" })}>{t("sites.page.back")}</a>
      </Notice>
    );
  }

  const status = siteStatus(site);
  const ready = site.state === "active";
  const staff = role === "admin" || role === "manager";
  // An agency does a manager's work on its own sites (ADR-0088): domains,
  // HTTPS, type, Git, malware, cache sizes, copying, disabling, deleting.
  // Limits, PHP programs and the PHP mode stay with staff.
  const siteStaff = staff || role === "agency";
  // A link straight to the WordPress or TYPO3 tab waits for the check instead of
  // showing the overview first.
  const groups = groupsForSite(site, wordpress ?? tab === "wordpress", role === "admin", typo3 ?? tab === "typo3");
  const active: SiteTab = ready && groups.some((g) => g.tabs.some((t) => t.id === tab)) ? tab : "overview";

  const panel = (
    <>
      {active === "overview" && (
        <Overview
          site={site}
          groups={groups}
          onChange={load}
          staff={siteStaff}
          canPark={siteStaff}
          admin={role === "admin"}
          notes={noteKinds(role)}
          clone={clone ?? null}
          onCloneChange={reloadClone}
          move={move ?? null}
          onMoveChange={reloadMove}
          card={card}
          onCard={setCard}
        />
      )}
      {active === "domains" && (
        <ReadOnly when={!siteStaff}>
          <DomainsTab site={site} onChange={load} />
        </ReadOnly>
      )}
      {active === "https" && <HTTPSTab site={site} onChange={load} staff={siteStaff} admin={role === "admin"} />}
      {active === "headers" && <SecurityHeadersCard site={site} />}
      {active === "hardening" && <HardeningCard site={site} />}
      {active === "realip" && <RealIPCard site={site} admin={role === "admin"} />}
      {active === "access" && <SiteAccess site={site} />}
      {active === "web" && <SiteWebSettings site={site} php={php} onChange={load} admin={role === "admin"} staff={siteStaff} />}
      {active === "files" && <FileManager site={site} path={path} onPath={onPath} />}
      {active === "files" && site.state === "active" && <PermissionsResetCard site={site} />}
      {active === "logs" && <SiteLogs site={site} admin={role === "admin"} />}
      {active === "php" && (
        <>
          <PHPTab site={site} php={php} onChange={load} staff={staff} />
          {site.php && <PHPSettingsCard site={site} />}
        </>
      )}
      {active === "mail" && site.php && <SiteMailCard site={site} admin={role === "admin"} />}
      {active === "cache" && (
        <>
          <PageCacheSettings site={site} canSize={siteStaff} />
          <ObjectCacheSettings site={site} canSize={siteStaff} />
        </>
      )}
      {active === "wordpress" && <WordPressCard site={site} />}
      {active === "typo3" && <TYPO3Tab site={site} />}
      {active === "git" && <GitSettings site={site} canEdit={siteStaff} />}
      {active === "malware" && <SiteMalware site={site} canManage={siteStaff} admin={role === "admin"} />}
      {active === "cron" && <CronSettings site={site} />}
      {active === "ssh" && <SSHSettings site={site} />}
      {active === "limits" && (
        <ReadOnly when={!staff}>
          <LimitSettings site={site} />
        </ReadOnly>
      )}
      {active === "usage" && (
        <>
          <SiteUsageCard site={site.name} />
          <SiteMemoryCard site={site.name} />
          {site.php && <PHPRequestsCard site={site.name} />}
        </>
      )}
      {active === "services" && <Services site={site.name} />}
      {active === "nginx" && (
        <ReadOnly when={role !== "admin"} adminOnly>
          <SnippetSettings site={site} />
        </ReadOnly>
      )}
    </>
  );

  return (
    <>
      <div className="ui-page-head">
        <div>
          <h1>{siteLabel(site)}</h1>
          <p className="ui-row">
            {site.title && (
              <span title={t("sites.page.systemNameTip")}>
                <Trans i18nKey="sites.page.systemName" values={{ name: site.name }} components={{ code: <code /> }} />
              </span>
            )}
            {site.domains[0] && (
              <a className="ui-mono ui-ext" href={siteUrl(site)} target="_blank" rel="noopener noreferrer" title={t("sites.page.openTip")}>
                {site.domains[0]}
                <ArrowSquareOut size={14} aria-hidden="true" />
              </a>
            )}
            <Badge tone={status.tone}>{status.word}</Badge>
            <Badge tone={httpsTone(site.tls)}>{httpsLabel(site.tls)}</Badge>
            <Badge tone="off">{siteTypeLabel(site)}</Badge>
            <CloneBadge clone={clone} />
            <MoveBadge move={move} />
            {ready && <SiteAlerts site={site.name} groups={groups} tab={active} />}
          </p>
        </div>
        {ready && (
          <div className="ui-page-actions">
            <SiteActions site={site} groups={groups} staff={siteStaff} admin={role === "admin"} moving={move?.running === true} onTab={onTab} onCard={setCard} />
          </div>
        )}
      </div>
      {error && <Notice tone="err" title={error} />}
      {site.tls.enabled && !site.tls.active && site.tls.error && (
        <CertErrorNotice error={site.tls.error} domain={site.tls.domains[0] ?? ""} />
      )}
      {ready ? (
        <SitePanel site={site.name} groups={groups} active={active} onTab={onTab}>
          {panel}
        </SitePanel>
      ) : (
        <div className="ui-stack">{panel}</div>
      )}
    </>
  );
}

// SitePanel is the tab navigation with the unsaved-changes guard around it.
function SitePanel({ site, groups, active, onTab, children }: { site: string; groups: SiteGroup[]; active: SiteTab; onTab: (t: SiteTab) => void; children: ReactNode }) {
  const u = useUnsaved(site + "/" + active);
  return (
    <SiteNav site={site} groups={groups} active={active} onTab={(t) => u.guard(() => onTab(t))}>
      <div className="ui-stack" {...u.watch}>
        {children}
      </div>
      {u.bar}
    </SiteNav>
  );
}

// useAction runs one change at a time and keeps its result for the card.
function useAction(onChange: () => Promise<void>) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");

  async function act(f: () => Promise<string>) {
    setBusy(true);
    setError("");
    setDone("");
    try {
      const msg = await f();
      await onChange();
      setDone(msg);
    } catch (err) {
      setError(siteMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const result: ReactNode = (
    <>
      {error && <Notice tone="err" title={error} />}
      {done && <Notice tone="ok" title={done} />}
    </>
  );
  return { busy, act, setError, setDone, result };
}

type TabProps = { site: Site; onChange: () => Promise<void> };

function Overview({
  site,
  groups,
  onChange,
  staff,
  canPark,
  admin,
  notes,
  clone,
  onCloneChange,
  move,
  onMoveChange,
  card,
  onCard,
}: TabProps & {
  groups: SiteGroup[];
  staff: boolean;
  /** Parking domains on delete: admins, managers and agencies, whose parked domains are their own (ADR-0088 addendum 1). */
  canPark: boolean;
  admin: boolean;
  /** The notes the role reads and writes (ADR-0099). */
  notes: NoteKind[];
  clone: Clone | null;
  onCloneChange: () => void;
  move: Move | null;
  onMoveChange: () => void;
  card: OverviewCard | null;
  onCard: (c: OverviewCard | null) => void;
}) {
  const { t } = useTranslation();
  const [primary, ...aliases] = site.domains;
  const close = () => onCard(null);
  return (
    <>
      {card === "rename" && site.state !== "deleting" && <RenameCard site={site} onChange={onChange} onClose={close} />}
      {card === "backup" && hasAccount(site) && <SiteBackupCard site={site} onClose={close} />}
      {card === "clone" && staff && canClone(site) && clone?.state !== "copying" && <CloneCard site={site} onClose={close} />}
      {card === "move" && admin && canMove(site) && !move?.running && <MoveCard site={site} onStarted={onMoveChange} onClose={close} />}
      {moveShown(move) && <MoveStatusCard site={site} move={move} admin={admin} onChange={onMoveChange} />}
      {site.state === "active" && (
        <>
          <StatusTiles site={site} groups={groups} admin={admin} />
          <QuickActions site={site} groups={groups} />
        </>
      )}
      <div className="ui-two">
        <Card title={t("sites.details.title")}>
          <dl className="ui-facts" aria-label={t("sites.details.label", { site: site.name })}>
            <dt>{t("sites.details.systemName")}</dt>
            <dd>
              <code>{site.name}</code>
              {hasAccount(site) ? t("sites.details.accountNote") : ""}
            </dd>
            {site.title && (
              <>
                <dt>{t("sites.details.displayName")}</dt>
                <dd>{site.title}</dd>
              </>
            )}
            <dt>{t("sites.details.state")}</dt>
            <dd>
              {site.state === "deleting"
                ? t("sites.state.deleting")
                : site.state !== "active"
                  ? t("sites.state.creating")
                  : site.disabled
                    ? t(runtimeWord(site) === "PHP" ? "sites.details.disabledPhp" : runtimeWord(site) === "app" ? "sites.details.disabledApp" : "sites.details.disabled")
                    : site.maintenance.enabled
                      ? site.maintenance.allowIps.length > 0
                        ? t("sites.details.maintenanceExcept", { ips: site.maintenance.allowIps.join(", ") })
                        : t("sites.details.maintenance")
                      : t("sites.state.active")}
            </dd>
            <dt>{t("sites.details.primaryDomain")}</dt>
            <dd className="ui-mono">{primary}</dd>
            {aliases.length > 0 && (
              <>
                <dt>{t("sites.details.otherDomains")}</dt>
                <dd className="ui-mono">{aliases.join(", ")}</dd>
              </>
            )}
            {site.node && (
              <>
                <dt>{t("sites.details.nodeApp")}</dt>
                <dd>
                  {site.node.startKind ? <span className="ui-mono">{startCommand(site.node)}</span> : t("sites.details.noStart")}
                  {t("sites.details.onNode", { version: site.node.version })}
                  {site.node.stopped ? t("sites.details.stopped") : ""}
                </dd>
              </>
            )}
            {site.python && (
              <>
                <dt>{t("sites.details.pythonApp")}</dt>
                <dd>
                  {site.python.startKind ? <span className="ui-mono">{pythonCommand(site.python)}</span> : t("sites.details.noStart")}
                  {t("sites.details.onPython", { version: site.python.version })}
                  {site.python.stopped ? t("sites.details.stopped") : ""}
                </dd>
              </>
            )}
            {site.app && (
              <>
                <dt>{t("sites.details.app")}</dt>
                <dd>
                  {site.app.program ? <span className="ui-mono">{programCommand(site.app)}</span> : t("sites.details.noProgram")}
                  {site.app.stopped ? t("sites.details.stopped") : ""}
                </dd>
              </>
            )}
            {site.proxy ? (
              <>
                <dt>{t("sites.details.proxy")}</dt>
                <dd>
                  <span className="ui-mono">{site.proxy.target}</span>
                  {site.proxy.insecure ? t("sites.details.insecure") : ""}
                </dd>
              </>
            ) : site.redirect ? (
              <>
                <dt>{t("sites.details.redirect")}</dt>
                <dd>
                  <span className="ui-mono">{site.redirect.target}</span>
                  {t(site.redirect.keepPath ? "sites.details.redirectKeepsPath" : "sites.details.redirectStatus", { status: site.redirect.status })}
                </dd>
              </>
            ) : (
              <>
                <dt>{t("sites.details.php")}</dt>
                <dd>{site.php ? t(site.disabled ? "sites.details.phpStopped" : "sites.details.phpVersion", { version: site.php }) : t("sites.details.noPhp")}</dd>
              </>
            )}
            <dt>{t("sites.details.https")}</dt>
            <dd>
              {httpsLabel(site.tls)}
              {site.tls.active && site.tls.hsts ? t("sites.details.hsts") : ""}
              {site.tls.active && site.tls.notAfter ? t("sites.details.validUntil", { date: formatDate(new Date(site.tls.notAfter)) }) : ""}
            </dd>
            {hasAccount(site) && (
              <>
                <dt>{t("sites.details.pool")}</dt>
                <dd className="ui-mono">{site.pool}</dd>
              </>
            )}
          </dl>
        </Card>
        {site.state === "active" && (
          <Card title={t("sites.details.maintenanceCard")} actions={<AppliesAtOnce />}>
            <MaintenanceSettings site={site} onChange={onChange} />
          </Card>
        )}
      </div>
      {site.state !== "deleting" && <SiteNotes site={site} kinds={notes} />}
      {clone && <CloneStatusCard site={site} clone={clone} staff={staff} onRefresh={onCloneChange} />}
      {/* Disabling and deleting are for administrators, managers (ADR-0035) and agencies (ADR-0088). */}
      {site.state === "active" && staff && (
        <section className="ui-danger-zone" aria-labelledby={`danger-${site.name}`}>
          <h2 id={`danger-${site.name}`}>{t("sites.details.danger")}</h2>
          <Availability site={site} onChange={onChange} />
          {hasAccount(site) && ["redirect", "proxy"].includes(siteType(site)) && <RemoveAccountCard site={site} onChange={onChange} />}
          <DeleteSite site={site} canPark={canPark} admin={admin} />
        </section>
      )}
      {site.state === "deleting" && staff && (
        <section className="ui-danger-zone" aria-labelledby={`danger-${site.name}`}>
          <h2 id={`danger-${site.name}`}>{t("sites.details.danger")}</h2>
          <FinishDelete site={site} />
        </section>
      )}
    </>
  );
}

// RenameCard sets the display name (ADR-0072). The system name stays, and
// the card says so with the name in code style.
function RenameCard({ site, onChange, onClose }: TabProps & { onClose: () => void }) {
  const { t } = useTranslation();
  const [title, setTitleText] = useState(site.title ?? "");
  const { busy, act, result } = useAction(onChange);
  const current = site.title ?? "";
  const next = title.trim();

  useEffect(() => setTitleText(site.title ?? ""), [site.title]);

  function save(e: FormEvent, value: string) {
    e.preventDefault();
    void act(async () => {
      await setTitle(site.name, value);
      return value ? t("sites.rename.shownAs", { title: value }) : t("sites.rename.removed");
    });
  }

  return (
    <Card title={t("sites.rename.title")} id={cardId(site.name, "rename")} actions={<CloseButton onClose={onClose} />}>
      <form className="ui-stack" onSubmit={(e) => save(e, next)} noValidate>
        <Field
          label={t("sites.rename.label")}
          hint={<Trans i18nKey={hasAccount(site) ? "sites.rename.hintAccount" : "sites.rename.hint"} values={{ max: maxTitleLength, name: site.name }} components={{ code: <code /> }} />}
        >
          <input className="ui-input" value={title} onChange={(e) => setTitleText(e.target.value)} maxLength={maxTitleLength} placeholder={site.name} autoComplete="off" />
        </Field>
        {result}
        <div className="ui-row">
          <Button type="submit" variant="primary" disabled={busy || next === current}>
            {t("sites.rename.save")}
          </Button>
          {current && (
            <Button type="button" variant="secondary" disabled={busy} onClick={(e) => save(e, "")}>
              {t("sites.rename.remove")}
            </Button>
          )}
        </div>
      </form>
    </Card>
  );
}

// useMaintenancePages lists the maintenance pages to choose from; the current
// choice stays in the list even when the list could not be loaded.
//
// preselect is true while nothing shows the page yet (maintenance off, site
// not disabled): a site that still names the built-in page then gets the
// default page chosen in advance (ADR-0027 addendum 3) once the list is in.
function useMaintenancePages(current: string, setCurrent: (id: string) => void, preselect: boolean): { id: string; name: string }[] {
  const [pages, setPages] = useState<StatusPage[] | null>(null);

  useEffect(() => {
    listPages()
      .then((all) => setPages(all.filter((p) => p.kind === "maintenance")))
      .catch(() => setPages([]));
  }, []);

  const def = pages ? defaultPageId(pages, "maintenance") : "";
  useEffect(() => {
    if (preselect && def !== "" && current === "builtin-maintenance") setCurrent(def);
    // Only when the list arrives or the state flips, not on every choice.
  }, [def, preselect]);

  const choices: { id: string; name: string }[] = (pages ?? []).map((p) => ({ id: p.id, name: choiceName(p) }));
  if (!choices.some((p) => p.id === current)) {
    choices.unshift({ id: current, name: current === "builtin-maintenance" ? i18n.t("sites.availability.builtin") : current });
  }
  return choices;
}

function PageSelect({ label, value, choices, onChange }: { label: string; value: string; choices: { id: string; name: string }[]; onChange: (v: string) => void }) {
  return (
    <Field label={label}>
      <select className="ui-select" value={value} onChange={(e) => onChange(e.target.value)}>
        {choices.map((p) => (
          <option key={p.id} value={p.id}>
            {p.name}
          </option>
        ))}
      </select>
    </Field>
  );
}

function Availability({ site, onChange }: TabProps) {
  const { t } = useTranslation();
  const { busy, act, result } = useAction(onChange);
  const [confirm, setConfirm] = useState(false);
  const [page, setPage] = useState(site.disabledPage);
  const choices = useMaintenancePages(page, setPage, !site.disabled);

  const toggle = (on: boolean) =>
    act(async () => {
      await setDisabled(site.name, on, page);
      setConfirm(false);
      return t(on ? "sites.availability.disabledDone" : "sites.availability.enabledDone", { site: site.name });
    });

  const changePage = () =>
    act(async () => {
      await setDisabled(site.name, true, page);
      return t("sites.availability.pageChanged");
    });

  return (
    <Card title={t("sites.availability.title")}>
      <div className="ui-stack">
        {site.disabled ? (
          <>
            <p className="ui-hint">{t("sites.availability.disabledText")}</p>
            <PageSelect label={t("sites.availability.page")} value={page} choices={choices} onChange={setPage} />
            <div className="ui-row">
              <Button disabled={busy || page === site.disabledPage} onClick={() => void changePage()}>
                {t("sites.availability.changePage")}
              </Button>
              <Button disabled={busy} onClick={() => void toggle(false)}>
                {t("sites.availability.enable", { site: site.name })}
              </Button>
            </div>
          </>
        ) : confirm ? (
          <>
            <p>{t("sites.availability.confirmText")}</p>
            <PageSelect label={t("sites.availability.page")} value={page} choices={choices} onChange={setPage} />
            <div className="ui-row">
              <Button variant="danger" disabled={busy} onClick={() => void toggle(true)}>
                {t("sites.availability.disable", { site: site.name })}
              </Button>
              <Button disabled={busy} onClick={() => setConfirm(false)}>
                {t("common.actions.cancel")}
              </Button>
            </div>
          </>
        ) : (
          <>
            <p className="ui-hint">
              {t(runtimeWord(site) === "PHP" ? "sites.availability.hintPhp" : runtimeWord(site) === "app" ? "sites.availability.hintApp" : "sites.availability.hint")}
            </p>
            <div className="ui-row">
              <Button variant="danger" disabled={busy} onClick={() => setConfirm(true)}>
                {t("sites.availability.disableSite")}
              </Button>
            </div>
          </>
        )}
        {result}
      </div>
    </Card>
  );
}

function DeleteSite({ site, canPark, admin }: { site: Site; canPark: boolean; admin: boolean }) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<"" | "delete" | "park">("");
  // The snapshots that carry the site's name (ADR-0074). Deleting them
  // with the site is for administrators only and off at first; the next
  // backup run removes them, and until then the Backups page keeps them.
  const [snapshots, setSnapshots] = useState(0);
  const [dropBackups, setDropBackups] = useState(false);
  const [backupsError, setBackupsError] = useState("");
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // Delete and park (ADR-0048): every domain is checked at first.
  const [chosen, setChosen] = useState<string[]>(site.domains);
  const [pages, setPages] = useState<StatusPage[]>([]);
  const [page, setPage] = useState("");
  const [tls, setTls] = useState(site.tls.enabled);

  useEffect(() => {
    if (mode !== "park") return;
    listPages()
      .then((all) => {
        const parking = all.filter((p) => p.kind === "parking");
        setPages(parking);
        setPage((cur) => cur || defaultPageId(parking, "parking"));
      })
      .catch(() => setPages([]));
  }, [mode]);

  const withBackups = admin && hasAccount(site);
  useEffect(() => {
    if (mode === "" || !withBackups) return;
    let live = true;
    // Once the site is gone, its name covers the snapshots of an earlier
    // site of that name too, so both count.
    void Promise.all([siteSnapshots(site.name).catch(() => []), listDeleted().catch(() => [])]).then(([own, gone]) => {
      if (live) setSnapshots(own.length + (gone.find((g) => g.name === site.name)?.snapshots ?? 0));
    });
    return () => {
      live = false;
    };
  }, [mode, withBackups, site.name]);

  async function drop(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    let deleted = false;
    try {
      if (mode === "park") {
        await deleteAndPark(site.name, { domains: chosen, page, tls, confirm: typed });
      } else {
        await deleteSite(site.name);
      }
      deleted = true;
      if (dropBackups && snapshots > 0) await markRemoval(site.name, typed);
      window.location.hash = formatHash({ page: mode === "park" ? "parked" : "sites" });
    } catch (err) {
      if (deleted) {
        // The site is gone; only marking its backups failed.
        setBackupsError(backupMessage(err));
      } else {
        setError(siteMessage(err));
        setBusy(false);
      }
    }
  }

  function cancel() {
    setMode("");
    setTyped("");
    setError("");
    setChosen(site.domains);
    setDropBackups(false);
  }

  const toggle = (d: string, on: boolean) => setChosen((c) => (on ? site.domains.filter((x) => x === d || c.includes(x)) : c.filter((x) => x !== d)));

  if (backupsError) {
    return (
      <Card title={t("sites.delete.title")}>
        <Notice tone="err" title={t("sites.delete.backupsFailed")}>
          <p>{backupsError}</p>
          <p>
            <Trans i18nKey="sites.delete.backupsFailedText" components={{ a: <a href={formatHash({ page: "backups" })} /> }} />
          </p>
        </Notice>
      </Card>
    );
  }

  return (
    <Card title={t("sites.delete.title")}>
      {mode === "" ? (
        <div className="ui-stack">
          <p className="ui-hint">
            {t(hasAccount(site) ? "sites.delete.hintAccount" : site.proxy ? "sites.delete.hintProxy" : "sites.delete.hintRedirect")}
          </p>
          {canPark && <p className="ui-hint ui-flush">{t("sites.delete.parkHint")}</p>}
          <div className="ui-row">
            <Button variant="danger" onClick={() => setMode("delete")}>
              {t("sites.delete.delete")}
            </Button>
            {canPark && (
              <Button variant="danger" onClick={() => setMode("park")}>
                {t("sites.delete.deleteAndPark")}
              </Button>
            )}
          </div>
        </div>
      ) : (
        <form className="ui-stack" onSubmit={(e) => void drop(e)}>
          {mode === "park" && (
            <>
              <fieldset className="ui-fieldset ui-stack-tight">
                <legend>{t("sites.delete.domainsToPark")}</legend>
                {site.domains.map((d) => (
                  <label key={d} className="ui-check">
                    <input type="checkbox" checked={chosen.includes(d)} onChange={(e) => toggle(d, e.target.checked)} />
                    {d}
                  </label>
                ))}
                <p className="ui-hint ui-flush">{t("sites.delete.leftOut")}</p>
              </fieldset>
              <div className="ui-narrow">
                <Field label={t("sites.delete.parkingPage")}>
                  <select className="ui-select" value={page} onChange={(e) => setPage(e.target.value)}>
                    {pages.length === 0 && <option value="">{t("sites.delete.builtinParking")}</option>}
                    {pages.map((p) => (
                      <option key={p.id} value={p.id}>
                        {choiceName(p)}
                      </option>
                    ))}
                  </select>
                </Field>
              </div>
              <label className="ui-check">
                <input type="checkbox" checked={tls} onChange={(e) => setTls(e.target.checked)} />
                {t("sites.delete.tls")}
              </label>
            </>
          )}
          {withBackups && snapshots > 0 && (
            <div className="ui-stack-tight">
              <label className="ui-check">
                <input type="checkbox" checked={dropBackups} onChange={(e) => setDropBackups(e.target.checked)} />
                {t("sites.delete.backups", { count: snapshots })}
              </label>
              {!dropBackups && <p className="ui-hint ui-flush">{t("sites.delete.backupsHint")}</p>}
              {dropBackups && (
                <Notice tone="warn" title={t("sites.delete.backupsWarn")}>
                  <p>
                    <Trans i18nKey="sites.delete.backupsWarnText" components={{ b: <strong /> }} />
                  </p>
                </Notice>
              )}
            </div>
          )}
          <div className="ui-narrow">
            <Field
              label={<Trans i18nKey="sites.confirm.type" values={{ name: site.name }} components={{ code: <code className="ui-confirm-phrase" /> }} />}
              hint={t(dropBackups && snapshots > 0 ? "sites.delete.confirmHintBackups" : "sites.delete.confirmHint")}
            >
              <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
            </Field>
          </div>
          <div className="ui-row">
            <Button type="submit" variant="danger" disabled={busy || typed !== site.name || (mode === "park" && chosen.length === 0)}>
              {t(mode === "park" ? "sites.delete.submitPark" : "sites.delete.submit", { site: site.name })}
            </Button>
            <Button disabled={busy} onClick={cancel}>
              {t("common.actions.cancel")}
            </Button>
          </div>
          {error && <Notice tone="err" title={error} />}
        </form>
      )}
    </Card>
  );
}

// FinishDelete repeats a delete that stopped halfway: the site is in state
// deleting, already out of the web server, and a delete finishes the job.
// The name was typed when the delete started, so one click is enough.
function FinishDelete({ site }: { site: Site }) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function again() {
    setBusy(true);
    setError("");
    try {
      await deleteSite(site.name);
      window.location.hash = formatHash({ page: "sites" });
    } catch (err) {
      setError(siteMessage(err));
      setBusy(false);
    }
  }

  return (
    <Card title={t("sites.delete.title")}>
      <div className="ui-stack">
        <Notice tone="warn" title={t("sites.delete.unfinished")}>
          <p>{t("sites.delete.unfinishedText")}</p>
        </Notice>
        <div className="ui-row">
          <Button variant="danger" disabled={busy} onClick={() => void again()}>
            {t("sites.delete.again", { site: site.name })}
          </Button>
        </div>
        {error && <Notice tone="err" title={error} />}
      </div>
    </Card>
  );
}

function DomainsTab({ site, onChange }: TabProps) {
  return (
    <>
      <PendingDomainsNotice site={site} onChange={onChange} />
      <DomainsCard site={site} onChange={onChange} />
      {siteType(site) !== "redirect" && <WWWCard site={site} onChange={onChange} onDomains={() => undefined} />}
    </>
  );
}

function HTTPSTab({ site, onChange, staff, admin }: TabProps & { staff: boolean; admin: boolean }) {
  const { t } = useTranslation();
  const h = useAction(onChange);
  // Turning HTTPS off and HSTS on are asked again: the first serves the
  // site over plain HTTP, the second sticks in browsers for a long time.
  const [ask, setAsk] = useState<"tls-off" | "hsts-on" | null>(null);

  const toggleTLS = (on: boolean) =>
    h.act(async () => {
      const s = await setTLS(site.name, on);
      if (!on) return t("sites.httpsTab.off");
      return s.tls.active ? t("sites.httpsTab.on") : t("sites.httpsTab.onWaiting");
    });

  const toggleHSTS = (on: boolean) =>
    h.act(async () => {
      await setHSTS(site.name, on);
      return on ? t("sites.httpsTab.hstsOn") : t("sites.httpsTab.hstsOff");
    });

  // Let's Encrypt checks a wildcard only over DNS (ADR-0075).
  const wildcardHTTP = site.tls.source !== "custom" && site.tls.challenge !== "dns" ? site.domains.find(isWildcard) : undefined;

  return (
    <>
      <Card title={t("sites.httpsTab.title")} actions={<AppliesAtOnce />}>
        <div className="ui-stack">
          <Switch
            checked={site.tls.enabled}
            disabled={h.busy || ask !== null || !staff}
            hint={staff ? t("sites.httpsTab.tlsHint") : t("sites.httpsTab.tlsHintReadOnly")}
            onChange={(on) => (on ? void toggleTLS(true) : setAsk("tls-off"))}
          >
            {site.tls.source === "custom" ? t("sites.httpsTab.own") : t("sites.httpsTab.letsEncrypt")}
          </Switch>
          <Switch
            checked={site.tls.hsts}
            disabled={h.busy || ask !== null}
            hint={t("sites.httpsTab.hstsHint")}
            onChange={(on) => (on ? setAsk("hsts-on") : void toggleHSTS(false))}
          >
            {t("sites.httpsTab.hsts")}
          </Switch>
          {ask === "tls-off" && (
            <Notice tone="warn" title={t("sites.httpsTab.askOff")}>
              <p className="ui-flush">{t("sites.httpsTab.askOffText")}</p>
              <div className="ui-row">
                <Button variant="danger" disabled={h.busy} onClick={() => void toggleTLS(false).finally(() => setAsk(null))}>
                  {t("sites.httpsTab.turnOff")}
                </Button>
                <Button disabled={h.busy} onClick={() => setAsk(null)}>
                  {t("common.actions.cancel")}
                </Button>
              </div>
            </Notice>
          )}
          {ask === "hsts-on" && (
            <Notice tone="warn" title={t("sites.httpsTab.askHsts")}>
              <p className="ui-flush">{t("sites.httpsTab.askHstsText")}</p>
              <div className="ui-row">
                <Button variant="primary" disabled={h.busy} onClick={() => void toggleHSTS(true).finally(() => setAsk(null))}>
                  {t("sites.httpsTab.turnHstsOn")}
                </Button>
                <Button disabled={h.busy} onClick={() => setAsk(null)}>
                  {t("common.actions.cancel")}
                </Button>
              </div>
            </Notice>
          )}
          {wildcardHTTP && <Notice tone="info" title={t("sites.httpsTab.wildcardDNS", { domain: wildcardHTTP })} />}
          <WildcardDNSWarning site={site} />
          {site.tls.hsts && !site.tls.active && <p className="ui-hint">{t("sites.httpsTab.hstsOnlyHttps")}</p>}
          {h.result}
        </div>
      </Card>
      <ReadOnly when={!staff}>
        <CertificateCard base={siteCertBase(site.name)} name={site.name} tls={site.tls} challenge={{ editable: admin }} onChange={onChange} />
      </ReadOnly>
    </>
  );
}

// ReadOnly shows settings a role may see but not change: a note on top and
// every control below it switched off. The server refuses the change anyway.
function ReadOnly({ when, adminOnly = false, children }: { when: boolean; adminOnly?: boolean; children: ReactNode }) {
  const { t } = useTranslation();
  if (!when) return <>{children}</>;
  return (
    <>
      <Notice tone="info" title={t(adminOnly ? "sites.page.readOnlyAdmin" : "sites.page.readOnlyStaff")} />
      <fieldset className="ui-fieldset ui-stack" disabled aria-label={t("sites.page.readOnly")}>
        {children}
      </fieldset>
    </>
  );
}

function PHPTab({ site, php, onChange, staff }: TabProps & { php: PHPVersions | null; staff: boolean }) {
  const { t } = useTranslation();
  const [version, setVersion] = useState(site.php);
  const v = useAction(onChange);
  const p = useAction(onChange);

  function savePHP(e: FormEvent) {
    e.preventDefault();
    void v.act(async () => {
      await setPHP(site.name, version);
      return version ? t("sites.phpTab.runsOn", { version }) : t("sites.phpTab.off");
    });
  }


  const togglePrograms = (on: boolean) =>
    p.act(async () => {
      await setPHPPrograms(site.name, on);
      return on ? t("sites.phpTab.programsOn") : t("sites.phpTab.programsOff");
    });

  return (
    <>
      <Card title={t("sites.phpTab.title")}>
        <form className="ui-stack" onSubmit={savePHP} noValidate>
          <Field label={t("sites.phpTab.label", { site: site.name })}>
            <select className="ui-select" value={version} onChange={(e) => setVersion(e.target.value)}>
              <PHPOptions php={php} current={site.php} withoutNone />
            </select>
          </Field>
          {php?.legacy.includes(version) && version !== site.php && (
            <p className="ui-hint">{t("sites.create.legacy", { version })}</p>
          )}
          <p className="ui-hint">
            <Trans
              i18nKey="sites.phpTab.onlyInstalled"
              components={{ php: <a href={formatHash({ page: "php" })} />, web: <a href={formatHash({ page: "sites", site: { name: site.name, tab: "web" } })} /> }}
            />
          </p>
          {v.result}
          <div className="ui-row">
            <Button type="submit" variant="primary" disabled={v.busy || version === site.php}>
              {t("sites.phpTab.save")}
            </Button>
          </div>
        </form>
      </Card>
      {site.php && (
        <Card title={t("sites.phpTab.programs")} actions={<AppliesAtOnce />}>
          <div className="ui-stack">
            <Switch
              checked={site.phpPrograms}
              disabled={p.busy || !staff}
              onChange={(on) => void togglePrograms(on)}
              hint={(staff ? "" : t("sites.phpTab.programsReadOnly") + " ") + t("sites.phpTab.programsHint")}
            >
              {t("sites.phpTab.programsSwitch")}
            </Switch>
            {p.result}
          </div>
        </Card>
      )}
      {site.php && (
        <PHPModeCard site={site} onChange={onChange} staff={staff} />
      )}
    </>
  );
}

// PHPModeCard chooses how the site's PHP runs (ADR-0085). The first
// choice follows the server and names what the server does now.
function PHPModeCard({ site, onChange, staff }: TabProps & { staff: boolean }) {
  const { t } = useTranslation();
  const [view, setView] = useState<PHPModeView | null>(null);
  const k = useAction(onChange);
  const { setError } = k;

  useEffect(() => {
    getPHPMode(site.name)
      .then(setView)
      .catch((err: unknown) => setError(siteMessage(err)));
  }, [site.name, site.phpMode, setError]);

  const changeMode = (mode: PHPMode) =>
    k.act(async () => {
      await setPHPMode(site.name, mode);
      return t(`sites.phpTab.modeSaved.${mode || "server"}`);
    });

  const server = view ? t(view.serverOnDemand ? "sites.phpTab.modes.serverOnDemand" : "sites.phpTab.modes.serverAlways") : t("sites.phpTab.modes.server");
  return (
    <Card title={t("sites.phpTab.mode")} actions={<AppliesAtOnce />}>
      <div className="ui-stack">
        <Field label={t("sites.phpTab.modeLabel")} hint={(staff ? "" : t("sites.phpTab.programsReadOnly") + " ") + t("sites.phpTab.modeHint")}>
          <select className="ui-select" value={site.phpMode} disabled={k.busy || !staff} onChange={(e) => void changeMode(e.target.value as PHPMode)}>
            <option value="">{server}</option>
            <option value="on_demand">{t("sites.phpTab.modes.on_demand")}</option>
            <option value="always">{t("sites.phpTab.modes.always")}</option>
          </select>
        </Field>
        {k.result}
      </div>
    </Card>
  );
}

// MaintenanceSettings switches the maintenance page of a site: addresses
// outside the list get the page with 503, the listed ones see the site.
function MaintenanceSettings({ site, onChange }: { site: Site; onChange: () => Promise<void> }) {
  const { t } = useTranslation();
  const m = site.maintenance;
  const [page, setPage] = useState(m.page);
  const choices = useMaintenancePages(page, setPage, !m.enabled);
  const [allow, setAllow] = useState(m.allowIps.join("\n"));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");
  const [editing, setEditing] = useState(false);

  async function save(enabled: boolean, e?: FormEvent) {
    e?.preventDefault();
    const list = parseAllowIps(allow);
    const problem = allowIpsProblem(list);
    if (problem) {
      setError(problem);
      setDone("");
      return;
    }
    setBusy(true);
    setError("");
    setDone("");
    try {
      const s = await setMaintenance(site.name, { enabled, page, allowIps: list });
      setAllow(s.maintenance.allowIps.join("\n"));
      await onChange();
      setDone(
        !enabled
          ? t("sites.maintenance.off")
          : s.maintenance.allowIps.length > 0
            ? t("sites.maintenance.onListed")
            : t("sites.maintenance.on"),
      );
    } catch (err) {
      setError(pageMessage(err));
    } finally {
      setBusy(false);
    }
  }

  async function addMine() {
    setError("");
    try {
      const ip = await clientIp();
      if (!ip) {
        setError(t("sites.maintenance.noIp"));
        return;
      }
      const list = parseAllowIps(allow);
      if (!list.includes(ip)) setAllow([...list, ip].join("\n"));
    } catch (err) {
      setError(pageMessage(err));
    }
  }

  const rt = runtimeWord(site);
  const keeps = rt === "PHP" ? t("sites.maintenance.keepsPhp") : rt === "app" ? t("sites.maintenance.keepsApp") : "";

  // While off, the summary names the page that switching on would show.
  const shown = m.enabled ? m.page : page;
  const pageName = choices.find((c) => c.id === shown)?.name ?? shown;
  const allowed = m.allowIps.length === 0 ? t("sites.maintenance.none") : m.allowIps.length <= 2 ? m.allowIps.join(", ") : t("sites.maintenance.addresses", { count: m.allowIps.length });

  return (
    <div className="ui-stack">
      <Switch checked={m.enabled} disabled={busy} onChange={(on) => void save(on)} hint={(m.enabled ? t("sites.maintenance.hintOn") : t("sites.maintenance.hintOff")) + keeps}>
        {t("sites.maintenance.switch")}
      </Switch>
      {site.disabled && <Notice tone="warn" title={t("sites.maintenance.disabledWins")} />}
      {!editing ? (
        <p className="ui-hint ui-flush">
          {t("sites.maintenance.summary", { page: pageName, allowed })}{" "}
          <button type="button" className="ui-link-btn" onClick={() => setEditing(true)}>
            {t("sites.maintenance.change")}
          </button>
        </p>
      ) : (
        <form className="ui-stack" onSubmit={(e) => void save(m.enabled, e)} noValidate>
          <fieldset className="ui-fieldset ui-stack">
            <legend className="ui-sr-only">{t("sites.maintenance.legend", { site: site.name })}</legend>
            <PageSelect label={t("sites.maintenance.page")} value={page} choices={choices} onChange={setPage} />
            <Field
              label={t("sites.maintenance.allowed")}
              hint={t("sites.maintenance.allowedHint")}
              actions={
                <IconButton label={t("sites.maintenance.addMine")} icon={<MapPinPlus size={18} aria-hidden="true" />} disabled={busy} onClick={() => void addMine()} />
              }
            >
              <textarea className="ui-input ui-textarea" value={allow} onChange={(e) => setAllow(e.target.value)} rows={3} autoComplete="off" spellCheck={false} />
            </Field>
            <div className="ui-row">
              <Button variant="primary" type="submit" disabled={busy}>
                {t("sites.maintenance.save")}
              </Button>
              <Button disabled={busy} onClick={() => setEditing(false)}>
                {t("sites.maintenance.close")}
              </Button>
            </div>
          </fieldset>
        </form>
      )}
      {error && <Notice tone="err" title={error} />}
      {done && <Notice tone="ok" title={done} />}
    </div>
  );
}
