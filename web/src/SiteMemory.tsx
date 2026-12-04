// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { bytes, serviceMessage } from "./services";
import { Card, Notice, RelTime, Table, type Column, type Sort } from "./ui";
import { getSiteMemory, type MemoryParts, type MemoryProcess, type MemoryUnit, type SiteMemory } from "./usage";

const parts = ["processes", "opcache", "shared", "cache", "kernel"] as const satisfies readonly (keyof MemoryParts)[];

// MemoryBar is one bar split into the parts, widths relative to whole.
function MemoryBar({ value, whole, label }: { value: MemoryParts; whole: number; label: string }) {
  return (
    <div className="ui-mem-bar" role="img" aria-label={label}>
      {parts.map((p) => {
        const pct = whole > 0 ? (value[p] / whole) * 100 : 0;
        return pct > 0 ? <span key={p} className={`ui-mem-${p}`} style={{ width: `${pct.toFixed(2)}%` }} /> : null;
      })}
    </div>
  );
}

// SiteMemoryCard shows what a site's memory is made of right now: the
// parts, the services and the processes (PHP-FPM workers and others).
/** memoryEvery is how often the card reads the memory again, in ms. */
export const memoryEvery = 5000;

export function SiteMemoryCard({ site }: { site: string }) {
  const { t } = useTranslation();
  const [data, setData] = useState<SiteMemory | null>(null);
  const [error, setError] = useState("");
  const [unitSort, setUnitSort] = useState<Sort>({ key: "inUse", dir: "desc" });
  const [procSort, setProcSort] = useState<Sort>({ key: "private", dir: "desc" });

  // Reads again every few seconds, so PHP workers that only live while
  // requests come in show up; a hidden browser tab skips the reads.
  useEffect(() => {
    let live = true;
    const load = () => {
      if (document.hidden) return;
      getSiteMemory(site).then(
        (m) => {
          if (!live) return;
          setData(m);
          setError("");
        },
        (err: unknown) => live && setError(serviceMessage(err)),
      );
    };
    load();
    const timer = window.setInterval(load, memoryEvery);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [site]);

  const kindLabel = (k: MemoryUnit["kind"]) => t(`usage.mem.kinds.${k}`);
  const summary = data ? parts.map((p) => `${t(`usage.mem.parts.${p}`)} ${bytes(data[p])}`).join(", ") : "";
  // The OPcache maximum of the site: the sum over its PHP units (one,
  // unless a version change left the old pool running for a moment).
  const opcacheMax = data ? data.units.reduce((n, u) => n + (u.opcacheMax ?? 0), 0) : 0;

  const unitColumns: Column<MemoryUnit>[] = [
    {
      key: "unit",
      header: t("usage.mem.service"),
      main: true,
      cell: (u) => (
        <span className="ui-stack-tight">
          <span>{kindLabel(u.kind)}</span>
          <code className="ui-hint">{u.unit}</code>
          {(u.opcacheMax ?? 0) > 0 && <span className="ui-hint">{t("usage.mem.opcacheOf", { used: bytes(u.opcache), max: bytes(u.opcacheMax ?? 0) })}</span>}
        </span>
      ),
      sortValue: (u) => u.unit,
    },
    {
      key: "inUse",
      header: t("usage.mem.inUse"),
      cell: (u) => (
        <div className="ui-usage-cell">
          <span>{bytes(u.inUse)}</span>
          <MemoryBar value={u} whole={data?.inUse ?? 0} label={parts.map((p) => `${t(`usage.mem.parts.${p}`)} ${bytes(u[p])}`).join(", ")} />
        </div>
      ),
      sortValue: (u) => u.inUse,
    },
    ...parts.map((p) => ({
      key: p,
      header: t(`usage.mem.parts.${p}`),
      cell: (u: MemoryUnit) => bytes(u[p]),
      sortValue: (u: MemoryUnit) => u[p],
    })),
  ];

  const procColumns: Column<MemoryProcess>[] = [
    {
      key: "name",
      header: t("usage.mem.process"),
      main: true,
      cell: (p) => (
        <span className="ui-stack-tight">
          <span>
            {kindLabel(p.kind)} · {t(`usage.mem.roles.${p.role}`)}
          </span>
          <span className="ui-hint">
            <code>{p.name}</code> · {t("usage.mem.pid", { pid: p.pid })}
          </span>
        </span>
      ),
      sortValue: (p) => p.pid,
    },
    { key: "private", header: t("usage.mem.private"), cell: (p) => <strong>{bytes(p.private)}</strong>, sortValue: (p) => p.private },
    { key: "pss", header: t("usage.mem.pss"), cell: (p) => bytes(p.pss), sortValue: (p) => p.pss },
    { key: "rss", header: t("usage.mem.rss"), cell: (p) => bytes(p.rss), sortValue: (p) => p.rss },
    { key: "swap", header: t("usage.mem.swap"), cell: (p) => (p.swap > 0 ? bytes(p.swap) : "—"), sortValue: (p) => p.swap },
    { key: "started", header: t("usage.mem.started"), cell: (p) => <RelTime iso={p.startedAt} />, sortValue: (p) => p.startedAt },
  ];

  return (
    <Card title={t("usage.mem.title")}>
      {error && <Notice tone="err" title={error} />}
      {!data ? (
        !error && <p aria-busy="true">{t("usage.loading")}</p>
      ) : (
        <div className="ui-stack">
          <div className="ui-stack-tight">
            <p className="ui-mem-total ui-flush">
              <strong>{bytes(data.inUse)}</strong> {t("usage.mem.inUseNow")}
              {data.limit > 0 && <span className="ui-hint"> {t("usage.memoryOf", { limit: bytes(data.limit) })}</span>}
              <span className="ui-hint">
                {" "}
                · {t("usage.mem.live")}
              </span>
            </p>
            <MemoryBar value={data} whole={data.limit > 0 ? Math.max(data.limit, data.inUse) : data.inUse} label={summary} />
          </div>
          <ul className="ui-mem-legend">
            {parts.map((p) => (
              <li key={p}>
                <span className={`ui-mem-key ui-mem-${p}`} aria-hidden="true" />
                <span>
                  <strong>{t(`usage.mem.parts.${p}`)}</strong> {bytes(data[p])}
                  {p === "opcache" && opcacheMax > 0 && <span className="ui-hint"> {t("usage.mem.opcacheMax", { max: bytes(opcacheMax) })}</span>}
                  <span className="ui-hint"> · {t(`usage.mem.explain.${p}`)}</span>
                </span>
              </li>
            ))}
          </ul>
          {data.reclaimable > 0 && <p className="ui-hint ui-flush">{t("usage.mem.reclaimable", { size: bytes(data.reclaimable) })}</p>}

          <h3 className="ui-chart-title">{t("usage.mem.byService")}</h3>
          <Table label={t("usage.mem.byService")} columns={unitColumns} rows={data.units} rowKey={(u) => u.unit} sort={unitSort} onSort={setUnitSort} empty={t("usage.mem.noServices")} />
          {data.units.some((u) => u.kind === "ended" && u.inUse > 0) && <p className="ui-hint ui-flush">{t("usage.mem.endedHint")}</p>}
          {data.units.some((u) => u.opcacheCapped) && <p className="ui-hint ui-flush">{t("usage.mem.opcacheCapped")}</p>}

          <h3 className="ui-chart-title">{t("usage.mem.byProcess")}</h3>
          <p className="ui-hint ui-flush">{t("usage.mem.processHint")}</p>
          <Table
            label={t("usage.mem.byProcess")}
            columns={procColumns}
            rows={data.processList}
            rowKey={(p) => String(p.pid)}
            sort={procSort}
            onSort={setProcSort}
            empty={t("usage.mem.noProcesses")}
          />
          {data.truncated && <p className="ui-hint ui-flush">{t("usage.mem.truncated", { count: data.processList.length })}</p>}
        </div>
      )}
    </Card>
  );
}
