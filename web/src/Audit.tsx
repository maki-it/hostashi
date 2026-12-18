// SPDX-License-Identifier: AGPL-3.0-or-later

import { CaretDown, CaretUp, Check, Copy, DownloadSimple, Key, Sparkle, Stack, X } from "@phosphor-icons/react";
import type { TFunction } from "i18next";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  actionGroups,
  actionGroupLabel,
  actionLabel,
  auditActions,
  auditDays,
  auditMessage,
  dayOf,
  detailRows,
  diffRows,
  exportUrl,
  failed,
  listAudit,
  localDay,
  machine,
  origin,
  shortIp,
  type AuditEntry,
  type AuditFilter,
} from "./audit";
import { formatDate } from "./format";
import { Badge, Button, Card, Notice, PageHead, copyText, exactTime, relativeTime } from "./ui";

type QueryProps = {
  /** The address query: action, actor, target, from, to. */
  query?: URLSearchParams;
  /** Replaces the query in the address without a new history entry. */
  onQuery?: (q: URLSearchParams) => void;
};

const pageSize = 50;
// Typing in a filter waits this long before the log is read again.
const typingDelay = 300;


/** CopyIp copies a full address; the address itself filters the log. */
function CopyIp({ ip }: { ip: string }) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 2000);
    return () => clearTimeout(timer);
  }, [copied]);
  return (
    <button type="button" className="ui-audit-copy" data-tip={copied ? t("audit.ip.copied") : t("audit.ip.copyShort")} aria-label={t("audit.ip.copy", { ip })} onClick={() => void copyText(ip).then(setCopied)}>
      {copied ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
      {copied && <span className="ui-sr-only" role="status">{t("audit.ip.copied")}</span>}
    </button>
  );
}

/**
 * FilterBy shows a value of a row; a click narrows the log to it, as if it
 * had been typed into the filter above.
 */
function FilterBy({ label, title, onPick, mono = false }: { label: string; title: string; onPick: () => void; mono?: boolean }) {
  return (
    <button type="button" className={mono ? "ui-audit-filter ui-mono" : "ui-audit-filter"} data-tip={title} aria-label={title} onClick={onPick}>
      {label}
    </button>
  );
}

// dayTitle names a day of the log: today, yesterday or the date with its weekday.
function dayTitle(day: string, t: TFunction, now = new Date()): string {
  const d = localDay(day);
  if (!d) return day;
  if (day === dayOf(now.toISOString())) return t("audit.days.today");
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (day === dayOf(yesterday.toISOString())) return t("audit.days.yesterday");
  return formatDate(d, { weekday: "long", day: "numeric", month: "long", year: d.getFullYear() === now.getFullYear() ? undefined : "numeric" });
}

const clock = (iso: string, seconds = false) =>
  formatDate(new Date(iso), { hour: "2-digit", minute: "2-digit", ...(seconds && { second: "2-digit" }) });

// Audit shows the append-only audit log, newest first, with filters in the
// address and a download of the filtered log. Nothing here changes the
// server; the download itself is written to the log.
export function Audit({ query = new URLSearchParams(), onQuery = () => undefined }: QueryProps) {
  const filter: AuditFilter = {
    action: query.get("action") ?? "",
    actor: query.get("actor") ?? "",
    target: query.get("target") ?? "",
    ip: query.get("ip") ?? "",
    via: query.get("via") ?? "",
    bulk: query.get("bulk") ?? "",
    from: query.get("from") ?? "",
    to: query.get("to") ?? "",
  };
  const key = JSON.stringify(filter);
  const { t } = useTranslation();
  // Runs of equal entries the admin opened, by the id of their newest entry.
  const [open, setOpen] = useState<ReadonlySet<number>>(new Set());

  const [entries, setEntries] = useState<AuditEntry[] | null>(null);
  const [next, setNext] = useState<string | null>(null);
  const [actions, setActions] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    auditActions().then(setActions, () => setActions([]));
  }, []);

  useEffect(() => {
    let live = true;
    const f = JSON.parse(key) as AuditFilter;
    setBusy(true);
    const t = window.setTimeout(() => {
      listAudit(f, undefined, pageSize).then(
        (p) => {
          if (!live) return;
          setEntries(p.entries);
          setNext(p.next);
          setError("");
          setBusy(false);
        },
        (err: unknown) => {
          if (!live) return;
          setError(auditMessage(err));
          setBusy(false);
        },
      );
    }, typingDelay);
    return () => {
      live = false;
      window.clearTimeout(t);
    };
  }, [key]);

  const more = async () => {
    if (!next) return;
    setBusy(true);
    try {
      const p = await listAudit(filter, next, pageSize);
      setEntries((old) => [...(old ?? []), ...p.entries]);
      setNext(p.next);
      setError("");
    } catch (err) {
      setError(auditMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const set = (changes: Partial<Record<keyof AuditFilter, string>>) => {
    const q = new URLSearchParams(query);
    for (const [k, v] of Object.entries(changes)) {
      if (v) q.set(k, v);
      else q.delete(k);
    }
    onQuery(q);
  };

  const filtered = Object.values(filter).some((v) => v);
  const badRange = filter.from && filter.to && filter.from > filter.to;
  const pick = (changes: Partial<Record<keyof AuditFilter, string>>) => () => set(changes);
  const toggle = (id: number) =>
    setOpen((old) => {
      const next = new Set(old);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  const headers = [t("audit.columns.time"), t("audit.columns.event"), t("audit.columns.who"), t("audit.columns.details")];

  // row draws one entry, or the newest of a run of equal ones with their count.
  // An opened run shows each entry to the second, indented under the first.
  const row = (e: AuditEntry, run: AuditEntry[] | null, member: "" | "first" | "rest" = "") => {
    const oldest = run?.at(-1);
    const at = new Date(e.at);
    const via = origin(e.detail);
    const changes = diffRows(e.diff);
    const pairs = detailRows(e);
    const bad = failed(e);
    return (
      <tr key={e.id} data-failed={bad ? "" : undefined} data-run={member || undefined}>
        <td className="ui-audit-time">
          <time dateTime={e.at} className="ui-time" tabIndex={0} data-tip={`${exactTime(at)} · ${relativeTime(at)}`} aria-label={exactTime(at)}>
            {member ? clock(e.at, true) : oldest && run && run.length > 1 && clock(oldest.at) !== clock(e.at) ? `${clock(oldest.at)}–${clock(e.at)}` : clock(e.at)}
          </time>
        </td>
        <td data-label={headers[1]}>
          <div className="ui-audit-event">
            <span className="ui-audit-name">{actionLabel(e.action)}</span>
            {bad && <Badge tone="err">{t("audit.failed")}</Badge>}
            {run && run.length > 1 && (
              <button type="button" className="ui-audit-count" aria-expanded={false} onClick={() => toggle(e.id)}>
                {t("audit.run.count", { count: run.length })}
                <CaretDown size={12} aria-hidden="true" />
              </button>
            )}
            {typeof e.detail.bulk === "string" && e.detail.bulk && (
              <button type="button" className="ui-audit-via ui-audit-bulk" aria-label={t("audit.filterBy.bulk")} data-tip={t("audit.filterBy.bulk")} onClick={() => set({ bulk: String(e.detail.bulk) })}>
                <Stack size={12} aria-hidden="true" />
                {t("audit.bulk.chip")}
              </button>
            )}
            {open.has(e.id) && (
              <button type="button" className="ui-audit-count" aria-expanded={true} onClick={() => toggle(e.id)}>
                {t("audit.run.fold")}
                <CaretUp size={12} aria-hidden="true" />
              </button>
            )}
          </div>
          <div className="ui-audit-sub">
            {e.target && <FilterBy label={e.target} title={t("audit.filterBy.target", { value: e.target })} onPick={pick({ target: e.target })} />}
            <FilterBy label={e.action} mono title={t("audit.filterBy.action", { value: e.action })} onPick={pick({ action: e.action })} />
          </div>
        </td>
        <td data-label={headers[2]}>
          <div className="ui-audit-who">
            {e.actor ? (
              <span>
                <FilterBy label={e.actor} title={t("audit.filterBy.actor", { value: e.actor })} onPick={pick({ actor: e.actor })} />
                {e.userId === null && <span className="ui-hint"> {t("audit.deleted")}</span>}
              </span>
            ) : (
              <span className="ui-hint">{t(`audit.machine.${machine(e)}`)}</span>
            )}
            {via && (
              <span className="ui-audit-via" data-kind={via.kind}>
                {via.kind === "mcp" ? <Sparkle size={12} aria-hidden="true" /> : <Key size={12} aria-hidden="true" />}
                {via.kind === "mcp" ? t("audit.via.mcp", { token: via.token || "—" }) : t("audit.via.token", { token: via.token || "—" })}
              </span>
            )}
            {e.ip && (
              <span className="ui-audit-ip">
                <FilterBy label={shortIp(e.ip)} mono title={t("audit.filterBy.ip", { value: e.ip })} onPick={pick({ ip: e.ip })} />
                <CopyIp ip={e.ip} />
              </span>
            )}
          </div>
        </td>
        <td data-label={headers[3]} className="ui-audit-details">
          {changes.length === 0 && pairs.length === 0 && !(via?.kind === "mcp" && via.tool) ? (
            <span className="ui-hint">—</span>
          ) : (
            <div className="ui-stack-tight">
              {changes.length > 0 && (
                <dl className="ui-audit-detail ui-audit-diff" aria-label={t("audit.changes")}>
                  {changes.map((c) => (
                    <div key={c.field}>
                      <dt>{c.field}</dt>
                      <dd className="ui-mono ui-break">
                        <del>{c.old || t("audit.noValue")}</del>
                        <span aria-hidden="true"> → </span>
                        <span className="ui-sr-only"> {t("audit.changedTo")} </span>
                        <ins>{c.new || t("audit.noValue")}</ins>
                      </dd>
                    </div>
                  ))}
                </dl>
              )}
              {(pairs.length > 0 || (via?.kind === "mcp" && via.tool)) && (
                <dl className="ui-audit-detail">
                  {via?.kind === "mcp" && via.tool && (
                    <div>
                      <dt>{t("audit.tool")}</dt>
                      <dd className="ui-mono ui-break">{via.tool}</dd>
                    </div>
                  )}
                  {pairs.map(([k, v]) => (
                    <div key={k}>
                      <dt>{k}</dt>
                      <dd className="ui-mono ui-break">{v}</dd>
                    </div>
                  ))}
                </dl>
              )}
            </div>
          )}
        </td>
      </tr>
    );
  };

  const days = entries ? auditDays(entries) : [];

  return (
    <>
      <PageHead
        title={t("audit.title")}
        description={t("audit.description")}
        actions={
          <>
            {(["csv", "json"] as const).map((format) => (
              <a key={format} className="ui-btn" href={exportUrl(format, filter)} download>
                <DownloadSimple size={16} aria-hidden="true" />
                {format.toUpperCase()}
              </a>
            ))}
          </>
        }
      />
      {error && <Notice tone="err" title={error} />}
      {badRange && <Notice tone="warn" title={t("audit.badRange")} />}
      {filter.bulk && (
        <Notice tone="info" title={t("audit.bulk.title")}>
          <div className="ui-row">
            <span>{t("audit.bulk.text")}</span>
            <Button small onClick={() => set({ bulk: "" })}>
              {t("audit.bulk.all")}
            </Button>
          </div>
        </Notice>
      )}
      <Card padded={false}>
        <div className="ui-filters">
          <select className="ui-select" aria-label={t("audit.columns.action")} value={filter.action} onChange={(e) => set({ action: e.target.value })}>
            <option value="">{t("audit.filters.allActions")}</option>
            {actionGroups(actions).map((g) => (
              <optgroup key={g.prefix} label={actionGroupLabel(g.prefix)}>
                {g.actions.length > 1 && <option value={g.prefix}>{t("audit.filters.allOfGroup", { group: actionGroupLabel(g.prefix) })}</option>}
                {g.actions.map((a) => (
                  <option key={a} value={a}>
                    {actionLabel(a)}
                  </option>
                ))}
              </optgroup>
            ))}
          </select>
          <input
            className="ui-input"
            type="search"
            aria-label={t("audit.filters.account")}
            placeholder={t("audit.filters.accountPlaceholder")}
            maxLength={64}
            value={filter.actor}
            onChange={(e) => set({ actor: e.target.value })}
          />
          <input
            className="ui-input"
            type="search"
            aria-label={t("audit.filters.target")}
            placeholder={t("audit.filters.targetPlaceholder")}
            maxLength={200}
            value={filter.target}
            onChange={(e) => set({ target: e.target.value })}
          />
          <input
            className="ui-input ui-audit-ip-filter"
            type="search"
            aria-label={t("audit.filters.ip")}
            placeholder={t("audit.filters.ip")}
            maxLength={45}
            value={filter.ip}
            onChange={(e) => set({ ip: e.target.value })}
          />
          <select className="ui-select" aria-label={t("audit.filters.via")} value={filter.via} onChange={(e) => set({ via: e.target.value })}>
            <option value="">{t("audit.filters.viaAll")}</option>
            <option value="token">{t("audit.filters.viaToken")}</option>
            <option value="mcp">{t("audit.filters.viaMCP")}</option>
          </select>
          <div className="ui-audit-dates">
            <label className="ui-audit-date">
              {t("audit.filters.from")}
              <input className="ui-input" type="date" value={filter.from} onChange={(e) => set({ from: e.target.value })} />
            </label>
            <label className="ui-audit-date">
              {t("audit.filters.to")}
              <input className="ui-input" type="date" value={filter.to} onChange={(e) => set({ to: e.target.value })} />
            </label>
          </div>
          {filtered && (
            <Button small icon={<X size={14} aria-hidden="true" />} onClick={() => onQuery(new URLSearchParams())}>
              {t("audit.filters.reset")}
            </Button>
          )}
        </div>
        {entries === null ? (
          !error && <p className="ui-empty" aria-busy="true">{t("audit.loading")}</p>
        ) : (
          <div className="ui-table-box">
            <table className="ui-table ui-audit-table" aria-label={t("audit.title")}>
              <thead>
                <tr>
                  {headers.map((h) => (
                    <th key={h} scope="col">
                      {h}
                    </th>
                  ))}
                </tr>
              </thead>
              {days.length === 0 ? (
                <tbody>
                  <tr>
                    <td className="ui-empty" colSpan={headers.length}>
                      {filtered ? t("audit.emptyFiltered") : t("audit.empty")}
                    </td>
                  </tr>
                </tbody>
              ) : (
                days.map((d) => (
                  <tbody key={d.day}>
                    <tr className="ui-audit-day">
                      <th scope="colgroup" colSpan={headers.length}>
                        {dayTitle(d.day, t)}
                      </th>
                    </tr>
                    {d.runs.flatMap(({ entries: run }) => {
                      const first = run[0] as AuditEntry;
                      if (run.length === 1) return [row(first, null)];
                      if (!open.has(first.id)) return [row(first, run)];
                      return run.map((e, i) => row(e, i === 0 ? [e] : null, i === 0 ? "first" : "rest"));
                    })}
                  </tbody>
                ))
              )}
            </table>
          </div>
        )}
      </Card>
      {next && (
        <div className="ui-row">
          <Button disabled={busy} onClick={() => void more()}>
            {busy ? t("common.status.loading") : t("audit.more")}
          </Button>
        </div>
      )}
    </>
  );
}
