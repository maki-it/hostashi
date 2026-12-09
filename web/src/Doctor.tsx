// SPDX-License-Identifier: AGPL-3.0-or-later

import { ArrowClockwise, CaretDown, CaretRight } from "@phosphor-icons/react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { checkTitle, doctorMessage, runDoctor, type DoctorCheck, type DoctorReport, type DoctorStatus } from "./doctor";
import { compare } from "./format";
import i18n from "./i18n";
import { formatHash, type Page } from "./routes";
import { Badge, Button, Card, Notice, PageHead, RelTime, sortRows, Table, type Column, type NoticeTone, type Sort, type Tone } from "./ui";

const tones: Record<DoctorStatus, Tone> = { ok: "ok", warn: "warn", fail: "err" };
const noticeTones: Record<DoctorStatus, NoticeTone> = { ok: "ok", warn: "warn", fail: "err" };
const rank: Record<DoctorStatus, number> = { fail: 0, warn: 1, ok: 2 };
// Server checks whose setting lives on another page link there.
const settingsPage: Partial<Record<string, { page: Page; label: () => string; query?: Record<string, string> }>> = {
  "panel.tls": { page: "system", label: () => i18n.t("shell.nav.pages.system"), query: { tab: "panel" } },
  "service.fail2ban.jails": { page: "firewall", label: () => i18n.t("shell.nav.pages.firewall"), query: { tab: "blocked" } },
};
// Sites shown at once; more come with a button, so a server with
// thousands of sites does not render them all.
export const SITE_PAGE = 100;

type QueryProps = {
  /** The address query: q (site), show (all sites), sort, dir. */
  query?: URLSearchParams;
  /** Replaces the query in the address without a new history entry. */
  onQuery?: (q: URLSearchParams) => void;
};

/** The checks of one site, worst first, and its worst status. */
export type SiteChecks = { site: string; status: DoctorStatus; checks: DoctorCheck[]; problems: number };

const byStatus = (a: DoctorCheck, b: DoctorCheck) => rank[a.status] - rank[b.status] || compare(checkTitle(a.id), checkTitle(b.id));

/** groupSites puts the site checks together per site. */
export function groupSites(checks: readonly DoctorCheck[]): SiteChecks[] {
  const bySite = new Map<string, DoctorCheck[]>();
  for (const c of checks) {
    if (!c.site) continue;
    const list = bySite.get(c.site) ?? [];
    list.push(c);
    bySite.set(c.site, list);
  }
  return [...bySite].map(([site, list]) => {
    const sorted = [...list].sort(byStatus);
    return { site, checks: sorted, status: sorted[0]?.status ?? "ok", problems: sorted.filter((c) => c.status !== "ok").length };
  });
}

function overall(r: DoctorReport): string {
  if (r.status === "ok") return i18n.t("server.doctor.allFine");
  const parts = [];
  if (r.counts.fail) parts.push(i18n.t("server.doctor.failed", { count: r.counts.fail }));
  if (r.counts.warn) parts.push(i18n.t("server.doctor.warnings", { count: r.counts.warn }));
  return parts.join(", ") + ".";
}

function SettingsLink({ id }: { id: string }) {
  const to = settingsPage[id];
  if (!to) return null;
  return (
    <a className="ui-nowrap" href={formatHash({ page: to.page, query: new URLSearchParams(to.query) })}>
      {to.label()}
    </a>
  );
}

function CheckCell({ c, link = false }: { c: DoctorCheck; link?: boolean }) {
  return (
    <div className="ui-stack-tight">
      <strong>{checkTitle(c.id)}</strong>
      <span>{c.summary}</span>
      {c.hint && <p className="ui-hint ui-flush">{c.hint}</p>}
      {link && <SettingsLink id={c.id} />}
    </div>
  );
}

const statusBadge = (s: DoctorStatus) => <Badge tone={tones[s]}>{i18n.t(`server.doctor.status.${s}`)}</Badge>;

// Doctor shows the checks of hostashi doctor: the server's checks first,
// then one row per site, problems first. Checks without a finding are
// folded away, so the page stays short with many sites. Nothing here
// changes the server.
export function Doctor({ query = new URLSearchParams(), onQuery = () => undefined }: QueryProps) {
  const { t, i18n: lang } = useTranslation();
  const [report, setReport] = useState<DoctorReport | null>(null);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [serverOk, setServerOk] = useState(false);
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const [limit, setLimit] = useState(SITE_PAGE);

  const load = useCallback(async () => {
    setBusy(true);
    try {
      setReport(await runDoctor());
      setError("");
    } catch (err) {
      setError(doctorMessage(err));
    } finally {
      setBusy(false);
    }
    // The server writes the texts in the language; a switch loads them again.
  }, [lang.language]);

  useEffect(() => {
    void load();
  }, [load]);

  const sites = useMemo(() => (report ? groupSites(report.checks) : []), [report]);

  const set = (changes: Record<string, string>) => {
    const next = new URLSearchParams(query);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    setLimit(SITE_PAGE);
    onQuery(next);
  };
  const toggle = (site: string) =>
    setOpen((o) => {
      const next = new Set(o);
      if (next.has(site)) next.delete(site);
      else next.add(site);
      return next;
    });

  const again = (
    <Button icon={<ArrowClockwise size={16} aria-hidden="true" />} disabled={busy} onClick={() => void load()}>
      {busy ? t("server.doctor.checking") : t("server.doctor.again")}
    </Button>
  );
  const head = <PageHead title={t("server.doctor.title")} description={t("server.doctor.description")} actions={report ? again : undefined} />;

  if (!report) {
    return (
      <>
        {head}
        {error ? (
          <Notice tone="err" title={error}>
            <Button onClick={() => void load()}>{t("common.actions.tryAgain")}</Button>
          </Notice>
        ) : (
          <p aria-busy="true">{t("server.doctor.running")}</p>
        )}
      </>
    );
  }

  // Server checks: problems always, the others on request.
  const server = report.checks.filter((c) => !c.site).sort(byStatus);
  const serverProblems = server.filter((c) => c.status !== "ok").length;
  const serverOkCount = server.length - serverProblems;
  const serverShown = serverOk ? server : server.filter((c) => c.status !== "ok");
  const serverColumns: Column<DoctorCheck>[] = [
    { key: "check", header: t("server.doctor.columns.check"), main: true, cell: (c) => <CheckCell c={c} link /> },
    { key: "status", header: t("server.doctor.columns.status"), cell: (c) => statusBadge(c.status) },
  ];

  // Sites: those with a problem, or all; a search looks through all.
  const q = (query.get("q") ?? "").trim().toLowerCase();
  const all = query.get("show") === "all";
  const siteProblems = sites.filter((s) => s.status !== "ok").length;
  const sitesOk = sites.length - siteProblems;
  const matching = sites.filter((s) => (q ? s.site.toLowerCase().includes(q) : all || s.status !== "ok"));
  const sortKey = query.get("sort");
  const sort: Sort = sortKey ? { key: sortKey, dir: query.get("dir") === "desc" ? "desc" : "asc" } : { key: "status", dir: "asc" };
  const siteColumns: Column<SiteChecks>[] = [
    {
      key: "site",
      header: t("server.doctor.columns.site"),
      sortValue: (s) => s.site,
      main: true,
      cell: (s) => (
        <a className="ui-nowrap" href={formatHash({ page: "sites", site: { name: s.site, tab: "overview" } })}>
          <strong>{s.site}</strong>
        </a>
      ),
    },
    {
      key: "findings",
      header: t("server.doctor.columns.findings"),
      // On a phone the findings need the whole width, without a label.
      main: true,
      cell: (s) =>
        s.problems === 0 ? (
          <span className="ui-hint">{t("server.doctor.siteOk", { count: s.checks.length })}</span>
        ) : (
          <div className="ui-doctor-findings">
            {s.checks
              .filter((c) => c.status !== "ok")
              .map((c) => (
                <CheckCell key={c.id + c.summary} c={c} />
              ))}
          </div>
        ),
    },
    {
      key: "status",
      header: t("server.doctor.columns.status"),
      // Worst first, then the site with more problems.
      sortValue: (s) => rank[s.status] * 1000 - s.problems,
      cell: (s) => statusBadge(s.status),
    },
    {
      key: "more",
      header: t("server.doctor.allChecks"),
      srHeader: true,
      cell: (s) => {
        const isOpen = open.has(s.site);
        const Icon = isOpen ? CaretDown : CaretRight;
        return (
          <Button small aria-expanded={isOpen} icon={<Icon size={14} aria-hidden="true" />} onClick={() => toggle(s.site)}>
            {t("server.doctor.checksCount", { count: s.checks.length })}
          </Button>
        );
      },
    },
  ];
  // Sorted before the cut, so the first page holds the rows the table shows first anyway.
  const visible = sortRows([...matching].sort((a, b) => compare(a.site, b.site)), siteColumns, sort).slice(0, limit);

  return (
    <>
      {head}
      <Notice tone={noticeTones[report.status]} title={overall(report)}>
        <Trans i18nKey="server.doctor.checked" components={{ time: <RelTime iso={report.checkedAt} /> }} />
      </Notice>
      {error && <Notice tone="err" title={error} />}
      <Card
        title={t("server.doctor.server")}
        padded={false}
        actions={
          serverOkCount > 0 && (
            <Button small aria-expanded={serverOk} onClick={() => setServerOk(!serverOk)}>
              {serverOk ? t("server.doctor.hideOk") : t("server.doctor.showOk", { count: serverOkCount })}
            </Button>
          )
        }
      >
        {serverShown.length > 0 ? (
          <Table label={t("server.doctor.serverTable")} columns={serverColumns} rows={serverShown} rowKey={(c) => c.id + "/" + c.summary} />
        ) : (
          <p className="ui-card-body ui-flush">{t("server.doctor.serverOk", { count: server.length })}</p>
        )}
      </Card>
      {sites.length > 0 && (
        <Card title={t("server.doctor.sites")} padded={false}>
          <div className="ui-filters">
            <input
              className="ui-input"
              type="search"
              aria-label={t("server.doctor.filter")}
              placeholder={t("server.doctor.filterPlaceholder")}
              value={query.get("q") ?? ""}
              onChange={(e) => set({ q: e.target.value })}
            />
            <select className="ui-select" aria-label={t("server.doctor.show")} value={all ? "all" : ""} disabled={q !== ""} onChange={(e) => set({ show: e.target.value })}>
              <option value="">{t("server.doctor.problemSites", { count: siteProblems })}</option>
              <option value="all">{t("server.doctor.allSites", { count: sites.length })}</option>
            </select>
          </div>
          <Table
            label={t("server.doctor.sitesTable")}
            columns={siteColumns}
            rows={visible}
            rowKey={(s) => s.site}
            sort={sort}
            onSort={(s) => set({ sort: s.key, dir: s.dir })}
            empty={q ? t("server.doctor.noMatch") : t("server.doctor.noProblems")}
            after={(s) =>
              open.has(s.site) ? (
                <ul className="ui-doctor-checks">
                  {s.checks.map((c) => (
                    <li key={c.id + c.summary}>
                      {statusBadge(c.status)}
                      <CheckCell c={c} />
                    </li>
                  ))}
                </ul>
              ) : null
            }
          />
          {matching.length > limit && (
            <div className="ui-card-foot">
              <span>{t("server.doctor.shown", { shown: limit, count: matching.length })}</span>
              <Button small onClick={() => setLimit(limit + SITE_PAGE)}>
                {t("server.doctor.more", { count: Math.min(SITE_PAGE, matching.length - limit) })}
              </Button>
            </div>
          )}
          {!q && !all && sitesOk > 0 && (
            <div className="ui-card-foot">
              <span>{t("server.doctor.sitesOk", { count: sitesOk })}</span>
              <Button small onClick={() => set({ show: "all" })}>
                {t("server.doctor.showAllSites")}
              </Button>
            </div>
          )}
        </Card>
      )}
    </>
  );
}
