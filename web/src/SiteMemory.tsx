// SPDX-License-Identifier: AGPL-3.0-or-later

import { ArrowClockwise } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { bytes, serviceMessage } from "./services";
import { Button, Card, Notice, RelTime, Table, type Column, type Sort } from "./ui";
import { getSiteMemory, type MemoryParts, type MemoryProcess, type MemoryUnit, type SiteMemory } from "./usage";

const parts = ["processes", "shared", "cache", "kernel"] as const satisfies readonly (keyof MemoryParts)[];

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
export function SiteMemoryCard({ site }: { site: string }) {
  const { t } = useTranslation();
  const [data, setData] = useState<SiteMemory | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const [unitSort, setUnitSort] = useState<Sort>({ key: "inUse", dir: "desc" });
  const [procSort, setProcSort] = useState<Sort>({ key: "private", dir: "desc" });

  useEffect(() => {
    let live = true;
    setBusy(true);
    getSiteMemory(site).then(
      (m) => {
        if (!live) return;
        setData(m);
        setError("");
        setBusy(false);
      },
      (err: unknown) => {
        if (!live) return;
        setError(serviceMessage(err));
        setBusy(false);
      },
    );
    return () => {
      live = false;
    };
  }, [site, reload]);

  const kindLabel = (k: MemoryUnit["kind"]) => t(`usage.mem.kinds.${k}`);
  const summary = data ? parts.map((p) => `${t(`usage.mem.parts.${p}`)} ${bytes(data[p])}`).join(", ") : "";

  const unitColumns: Column<MemoryUnit>[] = [
    {
      key: "unit",
      header: t("usage.mem.service"),
      main: true,
      cell: (u) => (
        <span className="ui-stack-tight">
          <span>{kindLabel(u.kind)}</span>
          <code className="ui-hint">{u.unit}</code>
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
    <Card
      title={t("usage.mem.title")}
      actions={
        <Button small icon={<ArrowClockwise size={16} aria-hidden="true" />} disabled={busy} onClick={() => setReload((n) => n + 1)}>
          {t("usage.mem.refresh")}
        </Button>
      }
    >
      {error && <Notice tone="err" title={error} />}
      {!data ? (
        !error && <p aria-busy="true">{t("usage.loading")}</p>
      ) : (
        <div className={busy ? "ui-stack ui-charts-busy" : "ui-stack"} aria-busy={busy}>
          <div className="ui-stack-tight">
            <p className="ui-mem-total ui-flush">
              <strong>{bytes(data.inUse)}</strong> {t("usage.mem.inUseNow")}
              {data.limit > 0 && <span className="ui-hint"> {t("usage.memoryOf", { limit: bytes(data.limit) })}</span>}
              <span className="ui-hint">
                {" "}
                · <RelTime iso={data.at} />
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
                  <span className="ui-hint"> · {t(`usage.mem.explain.${p}`)}</span>
                </span>
              </li>
            ))}
          </ul>
          {data.reclaimable > 0 && <p className="ui-hint ui-flush">{t("usage.mem.reclaimable", { size: bytes(data.reclaimable) })}</p>}

          <h3 className="ui-chart-title">{t("usage.mem.byService")}</h3>
          <Table label={t("usage.mem.byService")} columns={unitColumns} rows={data.units} rowKey={(u) => u.unit} sort={unitSort} onSort={setUnitSort} empty={t("usage.mem.noServices")} />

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
