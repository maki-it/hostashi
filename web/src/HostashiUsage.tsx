// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { bytes, getSelfUsage, ranges, selfParts, serviceMessage, type Range, type SelfPart, type SelfPartName, type SelfUsage } from "./services";
import { Card, LineChart, Notice, Table, type Column } from "./ui";
import { cores, ofCores, percent } from "./usage";

// A row of the table: one part, or the total of all of them.
type Row = { key: SelfPartName | "total"; cpu: number; mem: number; units: number };

/**
 * HostashiUsage shows how much CPU and memory Hostashi's own processes use
 * (ADR-0052 addendum 4): the panel, the agent, the database tool and the
 * background jobs such as backups and virus scans. The sites are not part
 * of it. A table gives the parts now, two charts the total over a range.
 * CPU is in percent of the whole server, like the dashboard.
 */
export function HostashiUsage() {
  const { t } = useTranslation();
  const [range, setRange] = useState<Range>("1h");
  const [data, setData] = useState<SelfUsage | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let live = true;
    const load = () =>
      getSelfUsage(range).then(
        (d) => {
          if (!live) return;
          setData(d);
          setError("");
        },
        (err: unknown) => live && setError(serviceMessage(err)),
      );
    void load();
    // The newest point of 1h comes every 15 s; the stored tiers every 5 min.
    const timer = window.setInterval(() => void load(), range === "1h" ? 15000 : 300000);
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [range]);

  const picker = (
    <div className="ui-range" role="group" aria-label={t("server.system.hostashi.range")}>
      {ranges.map((r) => (
        <button key={r} type="button" aria-pressed={r === range} onClick={() => setRange(r)}>
          {t(`overview.dashboard.range.${r}`)}
        </button>
      ))}
    </div>
  );

  const shown = data?.range ?? range;
  const busy = data !== null && data.range !== range;
  const points = data?.points ?? [];
  const cpus = data?.cpus ?? 1;
  const times = points.map((p) => p.at);
  const days = shown === "7d" || shown === "30d";
  const sum = (parts: SelfPart[], f: (p: SelfPart) => number) => parts.reduce((s, p) => s + f(p), 0);
  // Peaks of the parts add up to at most the peak of their sum.
  const cpu = points.map((p) => ofCores(sum(p.parts, (x) => x.cpu), cpus));
  const cpuMax = points.map((p) => ofCores(sum(p.parts, (x) => x.cpuMax), cpus));
  const mem = points.map((p) => sum(p.parts, (x) => x.mem));
  const memMax = points.map((p) => sum(p.parts, (x) => x.memMax));

  const last = points[points.length - 1]?.parts ?? [];
  const rows: Row[] = selfParts.flatMap((name) => {
    const p = last.find((x) => x.part === name);
    return p ? [{ key: name, cpu: p.cpu, mem: p.mem, units: p.units }] : [];
  });
  if (rows.length > 0) rows.push({ key: "total", cpu: sum(last, (x) => x.cpu), mem: sum(last, (x) => x.mem), units: 0 });

  const name = (r: Row) => {
    if (r.key === "total") return <strong>{t("server.system.hostashi.parts.total")}</strong>;
    if (r.key === "jobs") return t("server.system.hostashi.jobsRunning", { count: r.units, name: t("server.system.hostashi.parts.jobs") });
    return t(`server.system.hostashi.parts.${r.key}`);
  };
  const strong = (r: Row, text: string) => (r.key === "total" ? <strong>{text}</strong> : text);
  const columns: Column<Row>[] = [
    { key: "part", header: t("server.system.hostashi.part"), main: true, cell: name },
    {
      key: "cpu",
      header: t("server.system.hostashi.cpuNow"),
      cell: (r) => strong(r, t("server.system.hostashi.cpuValue", { pct: percent(ofCores(r.cpu, cpus)), cores: cores(r.cpu) })),
    },
    { key: "mem", header: t("server.system.hostashi.memNow"), cell: (r) => strong(r, bytes(r.mem)) },
  ];

  return (
    <Card title={t(`server.system.hostashi.title.${shown}`)} actions={picker}>
      <p className="ui-hint ui-flush">{t("server.system.hostashi.intro", { count: cpus })}</p>
      {error && <Notice tone="err" title={error} />}
      {!data && !error ? (
        <p aria-busy="true">{t("common.status.loading")}</p>
      ) : (
        <div className={busy ? "ui-stack ui-charts-busy" : "ui-stack"} aria-busy={busy}>
          <Table
            label={t("server.system.hostashi.tableLabel")}
            columns={columns}
            rows={rows}
            rowKey={(r) => r.key}
            empty={<p className="ui-hint ui-flush">{t("server.system.hostashi.noData")}</p>}
          />
          <div className="ui-charts ui-charts-2">
            <section className="ui-stack-tight" aria-label={t("server.system.hostashi.cpu")}>
              <h3 className="ui-chart-title">{t("server.system.hostashi.cpu")}</h3>
              <LineChart
                title={t("server.system.hostashi.cpuChart")}
                times={times}
                days={days}
                format={percent}
                series={[{ label: t("server.system.hostashi.parts.total"), values: cpu, peaks: cpuMax }]}
              />
            </section>
            <section className="ui-stack-tight" aria-label={t("server.system.hostashi.memory")}>
              <h3 className="ui-chart-title">{t("server.system.hostashi.memory")}</h3>
              <LineChart
                title={t("server.system.hostashi.memoryChart")}
                times={times}
                days={days}
                format={bytes}
                series={[{ label: t("server.system.hostashi.parts.total"), values: mem, peaks: memMax }]}
              />
            </section>
          </div>
        </div>
      )}
    </Card>
  );
}
