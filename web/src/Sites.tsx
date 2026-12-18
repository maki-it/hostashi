// SPDX-License-Identifier: AGPL-3.0-or-later

import { listProfiles, type Profile } from "./profiles";
import { ArrowLeft, CheckSquare, LockSimple, LockSimpleOpen, Note, Plus, X } from "@phosphor-icons/react";
import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import i18n from "./i18n";
import { exclusionOf, getBackups, type BackupInfo } from "./backups";
import { getSitesSummary, type SiteSummary } from "./overview";
import { formatBytes, getSiteLimits, type Usage } from "./limits";
import { relativeTime } from "./ui/Time";
import { cronFailing, listCron } from "./cron";
import { formatHash, type SiteTab } from "./routes";
import { groupsForSite } from "./SiteNav";
import {
  compareVersions,
  createSite,
  domainsProblem,
  isWildcard,
  wildcardKind,
  httpsLabel,
  httpsTone,
  defaultPool,
  listPools,
  hasAccount,
  listSitesMarked,
  type SiteMarks,
  parseDomains,
  phpChoices,
  phpVersions,
  poolLabel,
  poolNote,
  proxyProblem,
  redirectProblem,
  siteMessage,
  siteNameProblem,
  siteStatus,
  siteTypeLabel,
  type PHPVersions,
  type Pool,
  type Site,
  type SiteProxy,
  type SiteRedirect,
  maxTitleLength,
  siteLabel,
} from "./sites";
import { suggestSiteName, suggestTitle } from "./siteSuggest";
import { newNodeApp, NodeFields, nodeProblem, useNodeStatus, type NodeValue } from "./SiteNode";
import { newPythonApp, PythonFields, pythonFieldsProblem, pythonRequest, usePythonStatus, type PythonFieldsValue } from "./SitePython";
import { newestPythonLine } from "./python";
import { newProgramApp, ProgramFields, programFieldsProblem, programRequest, type ProgramValue } from "./SiteApp";
import { newProxy, ProxyFields } from "./SiteProxy";
import { newestLine } from "./node";
import { newRedirect, RedirectFields } from "./SiteRedirect";
import { Badge, Button, Card, Field, Notice, PageHead, selectColumn, Table, useSelection, type Column, type Sort } from "./ui";
import { SiteBulk } from "./SiteBulk";

type QueryProps = {
  /** The address query: q (text filter), state, sort, dir, new. */
  query: URLSearchParams;
  /** Replaces the query in the address, without a new history entry for typing. */
  onQuery: (q: URLSearchParams) => void;
  /** The role of the logged-in account; users cannot create sites (ADR-0035). */
  role?: string;
};

// useSites loads the sites and the PHP versions, and looks again while a
// certificate is pending.
export function useSites() {
  const [sites, setSites] = useState<Site[] | null>(null);
  const [marks, setMarks] = useState<Record<string, SiteMarks>>({});
  const [php, setPhp] = useState<PHPVersions | null>(null);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const r = await listSitesMarked();
      setSites(r.sites);
      setMarks(r.marks);
      setError("");
    } catch (err) {
      setError(siteMessage(err));
    }
  }, []);

  // A certificate comes in the background: look again while one is pending.
  const pending = sites?.some((s) => s.state === "active" && s.tls.enabled && !s.tls.active && !s.tls.error) ?? false;
  useEffect(() => {
    if (!pending) return;
    const t = setInterval(() => void load(), 10000);
    return () => clearInterval(t);
  }, [pending, load]);

  useEffect(() => {
    void load();
    // The PHP versions come from the agent; without them a site can still
    // be created without PHP.
    phpVersions()
      .then(setPhp)
      .catch(() => setPhp({ installed: [], supported: [], legacy: [] }));
  }, [load]);

  return { sites, marks, php, error, load };
}

// Disk is the disk use of a site and its limit (0: none).
type Disk = { usage: Usage; limit: number };

// useDisks loads the disk use of the sites with files, a few at a time, so
// a long list does not ask the agent for every site at once.
// usePerSite loads one value per site after the list, four requests at a
// time. A site whose request fails stays out of the result.
function usePerSite<T>(names: string[], load: (name: string) => Promise<T | undefined>): Record<string, T> {
  const [out, setOut] = useState<Record<string, T>>({});
  const key = names.join(" ");
  useEffect(() => {
    let live = true;
    const queue = key ? key.split(" ") : [];
    const next = async (): Promise<void> => {
      const name = queue.shift();
      if (!name || !live) return;
      try {
        const v = await load(name);
        if (live && v !== undefined) setOut((o) => ({ ...o, [name]: v }));
      } catch {
        // The cell stays empty for this site.
      }
      return next();
    };
    void Promise.all([next(), next(), next(), next()]);
    return () => {
      live = false;
    };
    // load is a module-level function; the names decide what to fetch.
  }, [key]);
  return out;
}

const loadDisk = async (name: string): Promise<Disk | undefined> => {
  const l = await getSiteLimits(name);
  return l.usage ? { usage: l.usage, limit: l.limits.diskBytes } : undefined;
};

// loadCronFailing counts the active cron jobs of a site whose last run failed.
const loadCronFailing = async (name: string): Promise<number> => (await listCron(name)).jobs.filter((j) => !j.paused && cronFailing(j.status)).length;

const activeWith = (sites: Site[] | null, tab: SiteTab) =>
  (sites ?? []).filter((s) => s.state === "active" && groupsForSite(s).some((g) => g.tabs.some((t) => t.id === tab))).map((s) => s.name);

type BackupCell = { word: string; tone?: "err" | "warn"; at: number };
// BackupView says how the last backup went for a site: word "" when there
// is nothing to say.
type BackupView = (s: Site) => BackupCell;

// useBackupStatus loads the backup state: administrators read the server's
// last run, every other role the summary of its own sites, which carries
// no error text (ADR-0008 addendum 1). On failure the column stays hidden.
function useBackupStatus(admin: boolean): BackupView | null {
  const [view, setView] = useState<BackupView | null>(null);
  useEffect(() => {
    let live = true;
    if (admin) {
      getBackups().then(
        (b) => live && setView(() => (s: Site) => backupOf(b, s)),
        () => undefined,
      );
    } else {
      getSitesSummary().then(
        (sum) => {
          const by = new Map(sum.sites.map((x) => [x.site, x]));
          if (live) setView(() => (s: Site) => summaryBackup(by.get(s.name)));
        },
        () => undefined,
      );
    }
    return () => {
      live = false;
    };
  }, [admin]);
  return view;
}

// summaryBackup is backupOf for the summary of a site that is not the
// administrator's view: the site's own result in the last run.
function summaryBackup(x: SiteSummary | undefined): BackupCell {
  if (!x) return { word: "", at: 0 };
  if (x.backupExcluded) return { word: i18n.t("sites.list.backupExcluded"), at: 0 };
  if (!x.backup) return { word: "", at: 0 };
  if (!x.backup.ok) return { word: i18n.t("sites.list.backupFailed"), tone: "err", at: 0 };
  const at = new Date(x.backup.at).getTime();
  return { word: relativeTime(new Date(at)), at };
}

// backupOf says how the last backup run went for a site: "" when the site
// was not part of it.
function backupOf(info: BackupInfo, s: Site): BackupCell {
  const st = info.status;
  if (info.ready && exclusionOf(info, s.name)) return { word: i18n.t("sites.list.backupExcluded"), at: 0 };
  const item = st.items.find((i) => i.site === s.name && i.kind === "files");
  if (!info.ready || !item || !st.finished) return { word: "", at: 0 };
  if (item.error) return { word: i18n.t("sites.list.backupFailed"), tone: "err", at: 0 };
  const at = new Date(st.finished).getTime();
  return { word: relativeTime(new Date(at)), at, ...(info.overdue ? { tone: "warn" as const } : {}) };
}

const stateFilters = [
  { value: "", key: "all" },
  { value: "active", key: "active" },
  { value: "maintenance", key: "maintenance" },
  { value: "disabled", key: "disabled" },
  { value: "problem", key: "problem" },
  { value: "attention", key: "attention" },
  { value: "staging", key: "staging" },
] as const;

function matches(s: Site, q: string, state: string, m: SiteMarks | undefined, disk: Disk | undefined, failing: number, backups: BackupView | null): boolean {
  if (q && !s.name.includes(q) && !(s.title ?? "").toLowerCase().includes(q) && !s.domains.some((d) => d.includes(q))) return false;
  if (state === "attention")
    return siteIssues(s).length > 0 || (m?.openFindings ?? 0) > 0 || failing > 0 || (disk !== undefined && disk.usage.level !== "ok") || (backups !== null && backups(s).tone !== undefined);
  if (state === "staging") return m?.staging === true;
  if (state === "problem") return s.tls.enabled && !s.tls.active && Boolean(s.tls.error);
  if (state) return siteStatus(s).key === state;
  return true;
}

// siteIssues lists what needs a look on a site: maintenance and a
// certificate that is missing or failed. Errors sort first.
function siteIssues(s: Site): { word: string; tone: "ok" | "warn" | "err" | "off" }[] {
  const out: { word: string; tone: "ok" | "warn" | "err" | "off" }[] = [];
  const st = siteStatus(s);
  if (st.key === "maintenance") out.push({ word: st.word, tone: st.tone });
  if (s.tls.enabled && !s.tls.active) out.push({ word: httpsLabel(s.tls), tone: httpsTone(s.tls) });
  return out;
}

const rank = { err: 0, warn: 1, off: 2, ok: 3 } as const;

// statusRank sorts problems first: errors, warnings, then HTTP only.
function statusRank(s: Site): number {
  const r = Math.min(3, ...siteIssues(s).map((i) => rank[i.tone]));
  return r === 3 && !s.tls.enabled ? 2 : r;
}

// stateBadge marks a site that is not simply on: switched off, being
// created or being deleted. An active site gets no mark (Kim, 2026-11-25).
function stateBadge(s: Site) {
  const st = siteStatus(s);
  if (st.key === "active" || st.key === "maintenance") return null;
  return <Badge tone={st.tone}>{st.word}</Badge>;
}

type ListData = { marks: Record<string, SiteMarks>; disks: Record<string, Disk>; crons: Record<string, number>; backups: BackupView | null };

// siteColumns are the columns of the list. Disk and backup come in after
// the list; the backup column waits for the backup state.
// NoteMark shows that a site has notes (ADR-0099), with the start of each
// in the tooltip; the Overview tab of the site shows them in full.
function NoteMark({ notes }: { notes: NonNullable<SiteMarks["notes"]> }) {
  const t = i18n.t;
  const lines = (["internal", "agency"] as const).filter((k) => notes[k]).map((k) => `${t(k === "internal" ? "sites.notes.internal" : "sites.notes.agency")}: ${notes[k]}`);
  const tip = lines.join("\n");
  return (
    <span className="ui-note-mark" title={tip} aria-label={`${t("sites.notes.listTip")}: ${lines.join("; ")}`} role="img">
      <Note size={16} aria-hidden="true" />
    </span>
  );
}

function siteColumns({ marks, disks, crons, backups }: ListData): Column<Site>[] {
  const t = i18n.t;
  const cols: Column<Site>[] = [
    {
      key: "name",
      header: t("sites.list.columns.site"),
      sortValue: (s) => siteLabel(s).toLowerCase(),
      cell: (s) => {
        const m = marks[s.name];
        return (
          <div className={`ui-cell-main${s.disabled ? " ui-cell-off" : ""}`}>
            <span className="ui-row ui-row-tight">
              <a className="ui-row-link" href={formatHash({ page: "sites", site: { name: s.name } })}>
                {siteLabel(s)}
              </a>
              {stateBadge(s)}
              {m?.cloneOf && <Badge tone={m.staging ? "warn" : "off"}>{t(m.staging ? "sites.list.stagingOf" : "sites.list.copyOf", { source: m.cloneOf })}</Badge>}
              {m?.notes && <NoteMark notes={m.notes} />}
            </span>
            <span>
              {s.title && (
                <>
                  <span className="ui-mono" title={t("sites.list.systemName")}>
                    {s.name}
                  </span>
                  {" · "}
                </>
              )}
              {s.domains[0]}
            </span>
          </div>
        );
      },
    },
    { key: "type", header: t("sites.list.columns.type"), sortValue: (s) => siteTypeLabel(s), cell: (s) => siteTypeLabel(s) },
    {
      key: "disk",
      header: t("sites.list.columns.disk"),
      sortValue: (s) => disks[s.name]?.usage.bytes ?? -1,
      cell: (s) => {
        const d = disks[s.name];
        if (!d) return <span className="ui-hint">—</span>;
        const tone = d.usage.level === "critical" ? "err" : d.usage.level === "warning" ? "warn" : undefined;
        return (
          <span className="ui-cellbar" data-tone={tone}>
            {d.limit > 0 && (
              <span className="ui-cellbar-track" aria-hidden="true">
                <span style={{ width: `${Math.min(100, d.usage.bytesPercent)}%` }} />
              </span>
            )}
            <span>{d.limit > 0 ? t("sites.list.diskOf", { used: formatBytes(d.usage.bytes), limit: formatBytes(d.limit) }) : formatBytes(d.usage.bytes)}</span>
          </span>
        );
      },
    },
  ];
  if (backups) {
    cols.push({
      key: "backup",
      header: t("sites.list.columns.backup"),
      sortValue: (s) => backups(s).at,
      cell: (s) => {
        const b = backups(s);
        if (!b.word) return <span className="ui-hint">—</span>;
        return b.tone ? <Badge tone={b.tone}>{b.word}</Badge> : b.word;
      },
    });
  }
  cols.push({
    key: "status",
    header: t("sites.list.columns.status"),
    sortValue: (s) => statusRank(s) - ((marks[s.name]?.openFindings ?? 0) > 0 ? 10 : 0) - ((crons[s.name] ?? 0) > 0 ? 5 : 0),
    cell: (s) => {
      const finds = marks[s.name]?.openFindings ?? 0;
      const failing = crons[s.name] ?? 0;
      return (
        <span className="ui-row ui-row-tight">
          {s.tls.active ? (
            <span className="ui-https">
              <LockSimple size={16} aria-hidden />
              {t("sites.https.on")}
            </span>
          ) : (
            <span className="ui-https ui-https-off">
              <LockSimpleOpen size={16} aria-hidden />
              {t("sites.list.httpOnly")}
            </span>
          )}
          {finds > 0 && (
            <a href={formatHash({ page: "sites", site: { name: s.name, tab: "malware" } })}>
              <Badge tone="err">{t("sites.alerts.virusFinds", { count: finds })}</Badge>
            </a>
          )}
          {failing > 0 && (
            <a href={formatHash({ page: "sites", site: { name: s.name, tab: "cron" } })}>
              <Badge tone="warn">{t("sites.alerts.cronFails", { count: failing })}</Badge>
            </a>
          )}
          {siteIssues(s).map((i) => (
            <Badge key={i.word} tone={i.tone}>
              {i.word}
            </Badge>
          ))}
        </span>
      );
    },
  });
  return cols;
}

// Sites is the list of sites (ADR-0037): a table that can be sorted and
// filtered, with the choice kept in the address. "New site" opens the form
// as its own view (?new=1). Each site's settings are on its own page.
export function Sites({ query, onQuery, role = "user", maxSites = 0 }: QueryProps & { maxSites?: number }) {
  const { t } = useTranslation();
  const { sites, marks, php, error, load } = useSites();
  // The columns read their texts when they are built: build them again in another language.
  const lang = i18n.language;
  // An agency creates sites while it holds fewer than its maximum
  // (ADR-0088); its list holds exactly its own sites.
  const agency = role === "agency";
  const held = sites?.length ?? 0;
  const canCreate = role === "admin" || role === "manager" || (agency && sites !== null && held < maxSites);
  const disks = usePerSite(
    (sites ?? []).filter((s) => s.state === "active" && hasAccount(s)).map((s) => s.name),
    loadDisk,
  );
  const crons = usePerSite(activeWith(sites, "cron"), loadCronFailing);
  const backups = useBackupStatus(role === "admin");
  const columns = useMemo(() => siteColumns({ marks, disks, crons, backups }), [marks, disks, crons, backups, lang]);
  const sel = useSelection((sites ?? []).map((s) => s.name));
  // The select boxes show after "Select" or while a site is selected, so
  // the list keeps its full width otherwise (Kim, 2026-12-18).
  const [selecting, setSelecting] = useState(false);
  const set = (key: string, value: string) => {
    const next = new URLSearchParams(query);
    if (value) next.set(key, value);
    else next.delete(key);
    onQuery(next);
  };

  if (canCreate && query.get("new") === "1") {
    return (
      <>
        <PageHead title={t("sites.create.title")} description={t("sites.create.description")} />
        <CreateForm php={php} onChange={load} taken={(sites ?? []).map((s) => s.name)} parked={query.get("domain") ?? ""} parkedTls={query.get("tls") !== "0"} />
      </>
    );
  }

  // The form was asked for but may not be used: say why instead of
  // falling back to the list without a word (an agency at its maximum
  // follows "Make site" from a parked domain to here).
  if (!canCreate && sites !== null && query.get("new") === "1") {
    return (
      <>
        <PageHead
          title={t("sites.create.title")}
          actions={
            <a className="ui-btn" href={formatHash({ page: "sites" })}>
              <ArrowLeft size={16} aria-hidden="true" />
              {t("sites.create.allSites")}
            </a>
          }
        />
        {agency ? (
          <Notice tone="warn" title={t("sites.create.limitReached", { count: maxSites, held, max: maxSites })}>
            {t("sites.create.limitReachedText")}
          </Notice>
        ) : (
          <Notice tone="warn" title={t("sites.create.notAllowed")} />
        )}
      </>
    );
  }

  const q = (query.get("q") ?? "").trim().toLowerCase();
  const state = query.get("state") ?? "";
  const sortKey = query.get("sort");
  const sort: Sort | undefined = sortKey ? { key: sortKey, dir: query.get("dir") === "desc" ? "desc" : "asc" } : undefined;
  const shown = (sites ?? []).filter((s) => matches(s, q, state, marks[s.name], disks[s.name], crons[s.name] ?? 0, backups));
  const picked = (sites ?? []).filter((s) => sel.has(s.name));
  const selectMode = selecting || picked.length > 0;
  const withSelect = !selectMode ? columns : [selectColumn(sel, shown, (s) => s.name, { all: t("sites.bulk.selectAll"), one: (s) => t("sites.bulk.selectOne", { name: siteLabel(s) }) }), ...columns];

  return (
    <>
      <PageHead
        title={t("sites.list.title")}
        description={
          agency ? (
            <>
              {t("sites.list.description")} {t("sites.list.quota", { count: maxSites, held, max: maxSites })}
            </>
          ) : (
            t("sites.list.description")
          )
        }
        actions={
          canCreate && (
            <a className="ui-btn ui-btn-primary" href={formatHash({ page: "sites", query: new URLSearchParams({ new: "1" }) })}>
              <Plus size={16} aria-hidden="true" />
              {t("sites.list.new")}
            </a>
          )
        }
      />
      {error && <Notice tone="err" title={error} />}
      {sites && (
        <SiteBulk
          picked={picked}
          role={role}
          php={php}
          onClear={sel.clear}
          onFinished={() => void load()}
          onClose={(failed) => {
            if (failed.length > 0) sel.set(failed);
            else {
              sel.clear();
              setSelecting(false);
            }
          }}
        />
      )}
      {!sites ? (
        !error && <p aria-busy="true">{t("common.status.loading")}</p>
      ) : (
        <Card padded={false}>
          <div className="ui-filters">
            <input
              className="ui-input"
              type="search"
              aria-label={t("sites.list.filter")}
              placeholder={t("sites.list.filterPlaceholder")}
              value={query.get("q") ?? ""}
              onChange={(e) => set("q", e.target.value)}
            />
            <select className="ui-select" aria-label={t("sites.list.state")} value={state} onChange={(e) => set("state", e.target.value)}>
              {stateFilters.map((f) => (
                <option key={f.value} value={f.value}>
                  {t(`sites.list.filters.${f.key}`)}
                </option>
              ))}
            </select>
            {sites.length > 0 && (
              <button
                type="button"
                className="ui-btn ui-select-toggle"
                aria-pressed={selectMode}
                onClick={() => {
                  if (selectMode) sel.clear();
                  setSelecting(!selectMode);
                }}
              >
                {selectMode ? <X size={16} aria-hidden="true" /> : <CheckSquare size={16} aria-hidden="true" />}
                {selectMode ? t("sites.bulk.done") : t("sites.bulk.select")}
              </button>
            )}
          </div>
          <Table
            label={t("sites.list.title")}
            columns={withSelect}
            rows={shown}
            rowKey={(s) => s.name}
            sort={sort}
            onSort={(s) => {
              const next = new URLSearchParams(query);
              next.set("sort", s.key);
              next.set("dir", s.dir);
              onQuery(next);
            }}
            empty={sites.length === 0 ? t("sites.list.empty") : t("sites.list.noMatch")}
          />
        </Card>
      )}
    </>
  );
}

// SiteTypeChoice picks the type of a site (ADR-0054). Only the types that
// exist today are offered; the others come with their features.
export type ChosenType = "static" | "php" | "node" | "python" | "app" | "proxy" | "redirect";

/** webOnly: types without a Linux account (ADR-0054). */
const webOnly = (t: ChosenType) => t === "redirect" || t === "proxy";

export function SiteTypeChoice<T extends ChosenType>({
  value,
  onChange,
  name,
  disabled = false,
  withRedirect = false,
  except,
}: {
  value: T;
  onChange: (v: T) => void;
  name: string;
  disabled?: boolean;
  /** Offers Node.js, app, redirect and reverse proxy as well. */
  withRedirect?: boolean;
  /** Leaves out this type, for example the site's current one. */
  except?: ChosenType;
}) {
  const { t } = useTranslation();
  const order: ChosenType[] = ["php", "static", "node", "python", "app", "proxy", "redirect"];
  const all = order.map((v) => ({ value: v, label: t(`sites.type.${v}`), hint: t(`sites.choice.${v}`) }));
  const choices = all.filter((c) => c.value !== except && (withRedirect || !(webOnly(c.value) || c.value === "node" || c.value === "python" || c.value === "app"))) as { value: T; label: string; hint: string }[];
  return (
    <fieldset className="ui-fieldset ui-stack-tight">
      <legend>{t("sites.choice.legend")}</legend>
      {choices.map((c) => (
        <label key={c.value} className="ui-check ui-check-hint">
          <input type="radio" name={name} value={c.value} checked={value === c.value} disabled={disabled} onChange={() => onChange(c.value)} />
          <span>
            {c.label}
            <span className="ui-hint ui-flush">{c.hint}</span>
          </span>
        </label>
      ))}
    </fieldset>
  );
}

// PHPOptions lists the installed versions, newest first, legacy ones marked.
// A current version that is no longer installed stays selectable.
export function PHPOptions({ php, current = "", withoutNone = false }: { php: PHPVersions | null; current?: string; withoutNone?: boolean }) {
  const { t } = useTranslation();
  return (
    <>
      {!withoutNone && <option value="">{t("sites.phpOptions.none")}</option>}
      {phpChoices(php, current).map((v) => (
        <option key={v} value={v}>
          {[
            t("sites.phpOptions.version", { version: v }),
            php?.legacy.includes(v) && t("sites.phpOptions.legacy"),
            php && !php.installed.includes(v) && t("sites.phpOptions.notInstalled"),
          ]
            .filter(Boolean)
            .join(" ")}
        </option>
      ))}
    </>
  );
}

type CreateProps = {
  php: PHPVersions | null;
  onChange: () => Promise<void>;
  /** A parked domain the site is made from, with its HTTPS setting (ADR-0048). */
  parked?: string;
  parkedTls?: boolean;
  /** Names of the sites the user sees; a suggested name avoids them. */
  taken?: readonly string[];
};

function CreateForm({ php, onChange, parked = "", parkedTls = true, taken = [] }: CreateProps) {
  const { t } = useTranslation();
  // Name and display name follow the domains until the user types into
  // them; emptying a field lets it follow again.
  const [name, setNameText] = useState(() => suggestSiteName(parked, taken));
  const [title, setTitleValue] = useState(() => suggestTitle(parked));
  const [nameAuto, setNameAuto] = useState(true);
  const [titleAuto, setTitleAuto] = useState(true);
  const [domains, setDomainsValue] = useState(parked);
  const setName = (v: string) => {
    setNameText(v);
    setNameAuto(v === "");
  };
  const setTitleText = (v: string) => {
    setTitleValue(v);
    setTitleAuto(v === "");
  };
  const setDomainsText = (v: string) => {
    setDomainsValue(v);
    if (nameAuto) setNameText(suggestSiteName(v, taken));
    if (titleAuto) setTitleValue(suggestTitle(v));
  };
  const [version, setVersion] = useState<string | null>(null);
  const [kind, setKind] = useState<ChosenType>("php");
  const [redirect, setRedirectValue] = useState<SiteRedirect>(newRedirect());
  const [proxy, setProxyValue] = useState<SiteProxy>(newProxy());
  const nodeStatus = useNodeStatus();
  const [node, setNodeValue] = useState<NodeValue | null>(null);
  const nodeValue = node ?? newNodeApp(newestLine(nodeStatus));
  const [program, setProgramValue] = useState<ProgramValue>(newProgramApp());
  const pythonStatus = usePythonStatus();
  const [python, setPythonValue] = useState<PythonFieldsValue | null>(null);
  const pythonValue = python ?? newPythonApp(newestPythonLine(pythonStatus));
  const [tls, setTls] = useState(parked ? parkedTls : true);
  const [hsts, setHsts] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [pools, setPools] = useState<Pool[]>([]);
  const [pool, setPool] = useState("default");
  // Application profiles of PHP and static sites (ADR-0069), built-in and
  // own ones; without the list a site gets the default of its type.
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [profile, setProfile] = useState("php");

  useEffect(() => {
    listProfiles()
      .then((c) => setProfiles(c.profiles))
      .catch(() => setProfiles([]));
  }, []);

  // The pool choice shows only with a second pool (ADR-0016). Without the
  // list, the site goes to the default pool as before.
  useEffect(() => {
    listPools()
      .then((list) => {
        setPools(list);
        setPool(defaultPool(list));
      })
      .catch(() => setPools([]));
  }, []);
  const choosePool = pools.length > 1;
  const chosen = pools.find((p) => p.name === pool);

  // Default to the newest installed version that is not legacy.
  const newest = [...(php?.installed ?? [])].reverse().find((v) => !php?.legacy.includes(v)) ?? "";
  const phpValue = version ?? newest;
  const kindProfiles = profiles.filter((p) => p.type === kind);
  const defaultProfile = kind === "static" ? "static" : "php";
  const profileValue = kindProfiles.some((p) => p.name === profile) ? profile : defaultProfile;
  const chosenProfile = kindProfiles.find((p) => p.name === profileValue);
  const tooOld = kind === "php" && !!chosenProfile?.minPhp && !!phpValue && compareVersions(phpValue, chosenProfile.minPhp) < 0;

  const profileChoice = (
    <Field
      label={t("sites.create.application")}
      hint={chosenProfile?.webDir ? t("sites.create.applicationHintDir", { dir: chosenProfile.webDir, profile: chosenProfile.title }) : t("sites.create.applicationHint")}
    >
      <select className="ui-select" value={profileValue} onChange={(e) => setProfile(e.target.value)}>
        {kindProfiles.map((p) => (
          <option key={p.name} value={p.name}>
            {p.title}
          </option>
        ))}
      </select>
    </Field>
  );

  // A wildcard gets no certificate over HTTP-01 (ADR-0075).
  const wildcard = wildcardKind(kind) ? parseDomains(domains).find(isWildcard) : undefined;

  async function submit(e: FormEvent) {
    e.preventDefault();
    const list = parseDomains(domains);
    const problem =
      siteNameProblem(name) ||
      domainsProblem(list, wildcardKind(kind)) ||
      (kind === "redirect" ? redirectProblem(redirect.target, list) : "") ||
      (kind === "proxy" ? proxyProblem(proxy.target, list) : "") ||
      (kind === "node" ? nodeProblem(nodeValue) : "") ||
      (kind === "app" ? programFieldsProblem(program) : "") ||
      (kind === "python" ? pythonFieldsProblem(pythonValue) : "");
    if (problem) {
      setError(problem);
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (tooOld) {
        setError(t("sites.create.needsPhp", { profile: chosenProfile!.title, version: chosenProfile!.minPhp }));
        setBusy(false);
        return;
      }
      if (kind === "php" && !phpValue) {
        setError(t("sites.create.noPhp"));
        setBusy(false);
        return;
      }
      const s = await createSite({
        name,
        ...(title.trim() && { title: title.trim() }),
        ...(choosePool && !webOnly(kind) && { pool }),
        php: kind === "php" ? phpValue : "",
        domains: list,
        tls: tls && !wildcard,
        hsts: tls && !wildcard && hsts,
        ...((kind === "php" || kind === "static") && profileValue !== defaultProfile && { profile: profileValue }),
        ...(kind === "redirect" && { type: "redirect" as const, redirect }),
        ...(kind === "proxy" && { type: "proxy" as const, proxy: { ...proxy, insecure: proxy.target.startsWith("https://") && proxy.insecure } }),
        ...(kind === "node" && { type: "node" as const, node: nodeValue }),
        ...(kind === "app" && { type: "app" as const, app: programRequest(program) }),
        ...(kind === "python" && { type: "python" as const, python: pythonRequest(pythonValue) }),
      });
      await onChange();
      // Straight to the new site; its overview shows the certificate state.
      window.location.hash = formatHash({ page: "sites", site: { name: s.name } });
    } catch (err) {
      setError(siteMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card>
      <form className="ui-stack" onSubmit={(e) => void submit(e)} noValidate>
        {parked && <Notice tone="info" title={t("sites.create.parked", { domain: parked })} />}
        <Field label={t("sites.create.domains")} hint={wildcardKind(kind) ? t("sites.create.domainsHintWildcard") : t("sites.create.domainsHint")}>
          <textarea
            className="ui-input ui-textarea"
            value={domains}
            onChange={(e) => setDomainsText(e.target.value)}
            rows={3}
            required
            autoComplete="off"
            spellCheck={false}
          />
        </Field>
        <Field
          label={t("sites.create.name")}
          hint={webOnly(kind) ? t("sites.create.nameHintWeb") : t("sites.create.nameHint")}
        >
          <input className="ui-input" value={name} onChange={(e) => setName(e.target.value.trim())} required autoComplete="off" spellCheck={false} />
        </Field>
        <Field label={t("sites.create.displayName")} hint={t("sites.create.displayNameHint")}>
          <input className="ui-input" value={title} onChange={(e) => setTitleText(e.target.value)} maxLength={maxTitleLength} autoComplete="off" />
        </Field>
        {choosePool && !webOnly(kind) && (
          <Field label={t("sites.create.pool")} hint={t("sites.create.poolHint")}>
            <select className="ui-select" value={pool} onChange={(e) => setPool(e.target.value)}>
              {pools.map((p) => (
                <option key={p.name} value={p.name} disabled={!p.available}>
                  {poolLabel(p)}
                </option>
              ))}
            </select>
          </Field>
        )}
        {choosePool && !webOnly(kind) && poolNote(chosen) && <Notice tone="warn" title={poolNote(chosen)} />}
        <SiteTypeChoice value={kind} onChange={setKind} name="new-site-type" withRedirect />
        {kind === "php" && (
          <>
            <Field label={t("sites.create.phpVersion")}>
              <select className="ui-select" value={phpValue} onChange={(e) => setVersion(e.target.value)}>
                <PHPOptions php={php} withoutNone />
              </select>
            </Field>
            {php?.legacy.includes(phpValue) && (
              <p className="ui-hint ui-flush">{t("sites.create.legacy", { version: phpValue })}</p>
            )}
            <p className="ui-hint ui-flush">
              <Trans i18nKey="sites.create.onlyInstalled" components={{ a: <a href="#/php" /> }} />
            </p>
            {kindProfiles.length > 1 && profileChoice}
            {tooOld && <Notice tone="warn" title={t("sites.create.needsPhp", { profile: chosenProfile!.title, version: chosenProfile!.minPhp })} />}
          </>
        )}
        {kind === "static" && kindProfiles.length > 1 && profileChoice}
        {kind === "static" && (
          <p className="ui-hint ui-flush">{t("sites.create.staticHint")}</p>
        )}
        {kind === "node" && <NodeFields value={nodeValue} onChange={setNodeValue} status={nodeStatus} disabled={busy} admin />}
        {kind === "app" && <ProgramFields value={program} onChange={setProgramValue} disabled={busy} />}
        {kind === "python" && <PythonFields value={pythonValue} onChange={setPythonValue} status={pythonStatus} disabled={busy} admin />}
        {kind === "proxy" && <ProxyFields value={proxy} onChange={setProxyValue} disabled={busy} />}
        {kind === "redirect" && <RedirectFields value={redirect} onChange={setRedirectValue} disabled={busy} />}
        <label className="ui-check">
          <input type="checkbox" checked={tls && !wildcard} disabled={!!wildcard} onChange={(e) => setTls(e.target.checked)} />
          {t("sites.create.tls")}
        </label>
        {wildcard && <p className="ui-hint ui-flush">{t("sites.create.tlsWildcard", { domain: wildcard })}</p>}
        {tls && !wildcard && (
          <label className="ui-check">
            <input type="checkbox" checked={hsts} onChange={(e) => setHsts(e.target.checked)} />
            {t("sites.create.hsts")}
          </label>
        )}
        {tls && !wildcard && <p className="ui-hint ui-flush">{t("sites.create.tlsHint")}</p>}
        {error && <Notice tone="err" title={error} />}
        <div className="ui-row">
          <Button type="submit" variant="primary" disabled={busy}>
            {busy ? t("sites.create.creating") : t("sites.create.submit")}
          </Button>
          <a href={formatHash({ page: "sites" })}>{t("sites.create.back")}</a>
        </div>
      </form>
    </Card>
  );
}

