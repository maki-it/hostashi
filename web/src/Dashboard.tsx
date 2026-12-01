// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatNumber } from "./format";
import { apiErrorText } from "./i18n";
import { bytes, getDashboard, rate, ranges, type Dashboard, type Range } from "./services";
import { Card, LineChart, Meter, Notice } from "./ui";

// pct writes a share with one decimal below 10: "4.5 %", in German "4,5 %".
const pct = (v: number) => {
  const digits = v >= 10 || v === 0 ? 0 : 1;
  return `${formatNumber(v, { minimumFractionDigits: digits, maximumFractionDigits: digits })} %`;
};

// load writes a load average with two decimals: "0.42", in German "0,42".
const load = (v: number) => formatNumber(v, { minimumFractionDigits: 2, maximumFractionDigits: 2 });

// ServerDashboard is the server's load over a chosen range (ADR-0052): CPU,
// load average, memory and network as lines in a two by two grid, and the
// disks as they are now below them. While a new range loads, the charts of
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
          </div>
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
          {last && last.cpuSteal >= 1 && <p className="ui-hint ui-flush">{t("overview.dashboard.steal", { value: pct(last.cpuSteal) })}</p>}
        </div>
      )}
    </Card>
  );
}
