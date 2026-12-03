// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatNumber } from "./format";
import { apiErrorText } from "./i18n";
import { bytes, getDashboard, rate, ranges, type Dashboard, type HostDiskPoint, type Range } from "./services";
import { Card, LineChart, Meter, Notice } from "./ui";

// pct writes a share with one decimal below 10: "4.5 %", in German "4,5 %".
const pct = (v: number) => {
  const digits = v >= 10 || v === 0 ? 0 : 1;
  return `${formatNumber(v, { minimumFractionDigits: digits, maximumFractionDigits: digits })} %`;
};

// bytesPerSecond formats disk I/O: bytes, not bits as for the network, the
// same as a site's disk I/O.
const bytesPerSecond = (v: number) => `${bytes(v)}/s`;

// load writes a load average with two decimals: "0.42", in German "0,42".
const load = (v: number) => formatNumber(v, { minimumFractionDigits: 2, maximumFractionDigits: 2 });

// ServerDashboard is the server's load over a chosen range (ADR-0052): CPU,
// load average, memory, network and disk I/O as lines in a grid of two
// columns, and the disks as they are now next to the disk I/O. While a new range loads, the charts of
// the previous one stay in place, dimmed, so the card keeps its height.
export function ServerDashboard() {
  const { t } = useTranslation();
  const [range, setRange] = useState<Range>("1h");
  const [data, setData] = useState<Dashboard | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let live = true;
    const load = () =>
      getDashboard(range).then(
        (d) => {
          if (!live) return;
          setData(d);
          setError("");
        },
        (err: unknown) => live && setError(apiErrorText(err)),
      );
    void load();
    // The newest point of 1h comes every 15 s; the stored tiers every 5 min.
    const t = window.setInterval(() => void load(), range === "1h" ? 15000 : 300000);
    return () => {
      live = false;
      window.clearInterval(t);
    };
  }, [range]);

  const picker = (
    <div className="ui-range" role="group" aria-label={t("overview.dashboard.timeRange")}>
      {ranges.map((r) => (
        <button key={r} type="button" aria-pressed={r === range} onClick={() => setRange(r)}>
          {t(`overview.dashboard.range.${r}`)}
        </button>
      ))}
    </div>
  );

  // The shown range is the one of the data, not of the pressed button: the
  // title, the axis and the lines change together once the new data is in.
  const shown = data?.range ?? range;
  const busy = data !== null && data.range !== range;
  const points = data?.points ?? [];
  const times = points.map((p) => p.at);
  const days = shown === "7d" || shown === "30d";
  const last = points[points.length - 1];

  // Interfaces are summed: the server has one or two, and one line per
  // direction stays readable.
  const rx = points.map((p) => p.net.reduce((s, n) => s + n.rx, 0));
  const tx = points.map((p) => p.net.reduce((s, n) => s + n.tx, 0));
  // Peaks of the interfaces add up to at most the peak of their sum; with
  // one interface, as on most servers, they are the same.
  const rxMax = points.map((p) => p.net.reduce((s, n) => s + n.rxMax, 0));
  const txMax = points.map((p) => p.net.reduce((s, n) => s + n.txMax, 0));
  const memTotal = last?.memTotal ?? 0;
  // Disk I/O is summed over the disks with counters (ADR-0052 addendum 2):
  // root and each storage pool on its own device, so nothing counts twice.
  // btrfs and ZFS have no counters; with only those the chart says so.
  const sumIO = (f: (d: HostDiskPoint) => number) =>
    points.map((p) => p.disks.reduce((s, d) => s + (d.io ? f(d) : 0), 0));
  const hasIO = points.some((p) => p.disks.some((d) => d.io));
  const busiest = last?.disks.filter((d) => d.io).reduce((m, d) => Math.max(m, d.busy), 0);

  return (
    <Card title={t(`overview.dashboard.title.${shown}`)} actions={picker}>
      {error && <Notice tone="err" title={error} />}
      {!data && !error ? (
        <p aria-busy="true">{t("common.status.loading")}</p>
      ) : (
        <div className={busy ? "ui-stack ui-charts-busy" : "ui-stack"} aria-busy={busy}>
          <div className="ui-charts ui-charts-2">
            <section className="ui-stack-tight" aria-label={t("overview.dashboard.cpu")}>
              <h3 className="ui-chart-title">{t("overview.dashboard.cpu")}</h3>
              <LineChart
                title={t("overview.dashboard.cpuChart")}
                times={times}
                days={days}
                max={100}
                format={pct}
                series={[
                  { label: t("overview.dashboard.busy"), values: points.map((p) => p.cpuBusy), peaks: points.map((p) => p.cpuBusyMax) },
                  { label: t("overview.dashboard.iowait"), values: points.map((p) => p.cpuIowait), peaks: points.map((p) => p.cpuIowaitMax) },
                ]}
              />
            </section>
            <section className="ui-stack-tight" aria-label={t("overview.dashboard.loadTitle")}>
              <h3 className="ui-chart-title">
                {t("overview.dashboard.loadTitle")}
                {last && <span className="ui-hint"> {t("overview.dashboard.loadNow", { value: load(last.load1) })}</span>}
              </h3>
              <LineChart
                title={t("overview.dashboard.loadChart")}
                times={times}
                days={days}
                format={load}
                series={[{ label: t("overview.dashboard.load1"), values: points.map((p) => p.load1), peaks: points.map((p) => p.load1Max) }]}
              />
            </section>
            <section className="ui-stack-tight" aria-label={t("overview.dashboard.memory")}>
              <h3 className="ui-chart-title">
                {t("overview.dashboard.memory")}
                {memTotal > 0 && <span className="ui-hint"> {t("overview.dashboard.memoryOf", { total: bytes(memTotal) })}</span>}
              </h3>
              <LineChart
                title={t("overview.dashboard.memoryChart")}
                times={times}
                days={days}
                {...(memTotal > 0 ? { max: memTotal } : {})}
                format={bytes}
                series={[{ label: t("overview.dashboard.inUse"), values: points.map((p) => p.memUsed), peaks: points.map((p) => p.memUsedMax) }]}
              />
            </section>
            <section className="ui-stack-tight" aria-label={t("overview.dashboard.network")}>
              <h3 className="ui-chart-title">{t("overview.dashboard.network")}</h3>
              <LineChart
                title={t("overview.dashboard.networkChart")}
                times={times}
                days={days}
                format={rate}
                series={[
                  { label: t("overview.dashboard.in"), values: rx, peaks: rxMax },
                  { label: t("overview.dashboard.out"), values: tx, peaks: txMax },
                ]}
              />
            </section>
            <section className="ui-stack-tight" aria-label={t("overview.dashboard.diskIO")}>
              <h3 className="ui-chart-title">
                {t("overview.dashboard.diskIO")}
                {hasIO && busiest !== undefined && <span className="ui-hint"> {t("overview.dashboard.diskBusyNow", { value: pct(busiest) })}</span>}
              </h3>
              {hasIO || points.length === 0 ? (
                <LineChart
                  title={t("overview.dashboard.diskIOChart")}
                  times={times}
                  days={days}
                  format={bytesPerSecond}
                  series={[
                    { label: t("overview.dashboard.read"), values: sumIO((d) => d.read), peaks: sumIO((d) => d.readMax) },
                    { label: t("overview.dashboard.write"), values: sumIO((d) => d.write), peaks: sumIO((d) => d.writeMax) },
                  ]}
                />
              ) : (
                <p className="ui-hint ui-flush">{t("overview.dashboard.noDiskIO")}</p>
              )}
            </section>
            <section className="ui-stack-tight" aria-label={t("overview.dashboard.disks")}>
              <h3 className="ui-chart-title">{t("overview.dashboard.disks")}</h3>
              {last && last.disks.length > 0 ? (
                <div className="ui-meters">
                  {last.disks.map((d) => (
                    <Meter key={d.name} label={d.name} value={d.used} max={d.total} detail={t("overview.dashboard.usedOf", { used: bytes(d.used), total: bytes(d.total) })} />
                  ))}
                  {last.swapTotal > 0 && (
                    <Meter label={t("overview.dashboard.swap")} value={last.swapUsed} max={last.swapTotal} detail={t("overview.dashboard.usedOf", { used: bytes(last.swapUsed), total: bytes(last.swapTotal) })} />
                  )}
                </div>
              ) : (
                <p className="ui-hint ui-flush">{t("overview.dashboard.noData")}</p>
              )}
            </section>
          </div>
          {last && last.cpuSteal >= 1 && <p className="ui-hint ui-flush">{t("overview.dashboard.steal", { value: pct(last.cpuSteal) })}</p>}
        </div>
      )}
    </Card>
  );
}
