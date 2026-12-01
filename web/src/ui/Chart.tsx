// SPDX-License-Identifier: AGPL-3.0-or-later

import { useId, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { formatDateTime } from "../format";

export type Series = {
  label: string;
  /** One value per time; null where there is no point (a gap). */
  values: readonly (number | null)[];
};

type LineChartProps = {
  /** Accessible name, also the card's title in most places. */
  title: string;
  /** ISO times, one per value. */
  times: readonly string[];
  /** At most two series; colours --series-1 and --series-2 in this order. */
  series: readonly Series[];
  /** Formats a value for the axis and the tooltip. */
  format: (v: number) => string;
  /** Upper end of the axis; the largest value (at least 1) by default. */
  max?: number;
  /** Shows dates instead of times of day on the axis and in the tooltip. */
  days?: boolean;
};

const W = 600;
const H = 160;

function timeLabel(iso: string, days: boolean): string {
  const d = new Date(iso);
  return days
    ? formatDateTime(d, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
    : formatDateTime(d, { hour: "2-digit", minute: "2-digit" });
}

// segments splits a series into runs of points without a gap, as [x, y]
// in the coordinates of the SVG; a null value breaks the line.
function segments(values: readonly (number | null)[], max: number): [number, number][][] {
  const n = values.length;
  const out: [number, number][][] = [];
  let run: [number, number][] | null = null;
  values.forEach((v, i) => {
    if (v === null) {
      run = null;
      return;
    }
    if (!run) {
      run = [];
      out.push(run);
    }
    const x = n === 1 ? W / 2 : (i / (n - 1)) * W;
    run.push([x, H - (Math.min(v, max) / max) * H]);
  });
  return out;
}

const xy = ([x, y]: [number, number]) => `${x.toFixed(1)},${y.toFixed(1)}`;

// path draws one series as line segments.
function path(runs: [number, number][][]): string {
  return runs.map((r) => r.map((p, i) => (i === 0 ? "M" : "L") + xy(p)).join("")).join("");
}

// area closes each segment down to the axis, so a short spike shows as a
// filled shape and not only as a hairline.
function area(runs: [number, number][][]): string {
  return runs.map((r) => `M${r[0]![0].toFixed(1)},${H}` + r.map((p) => "L" + xy(p)).join("") + `L${r[r.length - 1]![0].toFixed(1)},${H}Z`).join("");
}

// highest is the largest value of all series at point i, or null.
function highest(series: readonly Series[], i: number): number | null {
  let top: number | null = null;
  for (const s of series) {
    const v = s.values[i];
    if (v !== null && v !== undefined && (top === null || v > top)) top = v;
  }
  return top;
}

/** SNAP is how close, in pixels, the pointer has to be to a spike to show it. */
export const SNAP = 8;

/**
 * snap picks the point the tooltip shows for the pointer at point i: the
 * highest point within radius points of i when it stands out from the
 * point under the pointer by more than a tenth of the axis, else i. A
 * spike of one 15 s sample is one or two pixels wide; without this the
 * pointer almost always lands next to it.
 */
export function snap(series: readonly Series[], i: number, radius: number, top: number): number {
  const here = highest(series, i) ?? 0;
  let best = i;
  let bestV = here;
  const n = Math.max(0, ...series.map((s) => s.values.length));
  for (let j = Math.max(0, i - radius); j <= Math.min(n - 1, i + radius); j++) {
    const v = highest(series, j);
    if (v === null) continue;
    if (v > bestV || (v === bestV && Math.abs(j - i) < Math.abs(best - i))) {
      best = j;
      bestV = v;
    }
  }
  return bestV - here > top / 10 ? best : i;
}

/** peak is the highest point of all series: its index and series, or null when every value is zero or missing. */
export function peak(series: readonly Series[]): { index: number; series: number; value: number } | null {
  let out: { index: number; series: number; value: number } | null = null;
  series.forEach((s, si) =>
    s.values.forEach((v, i) => {
      if (v !== null && v > 0 && (out === null || v > out.value)) out = { index: i, series: si, value: v };
    }),
  );
  return out;
}

/**
 * LineChart draws one or two series over time (ADR-0052): a thin line per
 * series on one axis that starts at zero with a light area below it, a
 * legend for two series, the highest point of the range above the plot, and
 * a crosshair with a tooltip on hover or touch that snaps to a spike close
 * to the pointer. A table with the same
 * numbers is available below it for screen readers and copying.
 */
export function LineChart({ title, times, series, format, max, days = false }: LineChartProps) {
  const { t } = useTranslation();
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  const [hover, setHover] = useState<number | null>(null);
  const top = max ?? Math.max(1, ...series.flatMap((s) => s.values.filter((v): v is number => v !== null)));
  const n = times.length;

  const move = (e: PointerEvent<HTMLDivElement>) => {
    const r = box.current?.getBoundingClientRect();
    if (!r || n === 0) return;
    const i = Math.min(n - 1, Math.max(0, Math.round(((e.clientX - r.left) / r.width) * (n - 1))));
    const radius = r.width > 0 ? Math.floor((SNAP / r.width) * (n - 1)) : 0;
    setHover(snap(series, i, radius, top));
  };

  if (n === 0) {
    // As tall as a chart, so the card does not jump when a range is empty.
    return (
      <figure className="ui-chart" aria-labelledby={id}>
        <figcaption id={id} className="ui-sr-only">
          {title}
        </figcaption>
        <div className="ui-chart-legend" aria-hidden="true" />
        <div className="ui-chart-empty">
          <p className="ui-hint ui-flush">{t("ui.chart.empty")}</p>
        </div>
      </figure>
    );
  }

  const x = hover === null ? 0 : n === 1 ? 50 : (hover / (n - 1)) * 100;
  const runs = series.map((s) => segments(s.values, top));
  const high = peak(series);
  // With two series a key in the series' colour says which one peaked; its
  // label would make the row wrap next to the legend.
  const peakNote = high !== null && (
    <p className="ui-chart-peak">
      {series.length > 1 && <span className={`ui-chart-key ui-series-${high.series + 1}`} role="img" aria-label={series[high.series]!.label} />}
      {t("ui.chart.peak", { value: format(high.value), time: timeLabel(times[high.index]!, days) })}
    </p>
  );

  return (
    <figure className="ui-chart" aria-labelledby={id}>
      <figcaption id={id} className="ui-sr-only">
        {title}
      </figcaption>
      {series.length < 2 ? (
        // An empty row keeps the plot in line with charts that have a legend.
        <div className="ui-chart-legend">{peakNote}</div>
      ) : (
        <div className="ui-chart-legend">
          <ul>
            {series.map((s, i) => (
              <li key={s.label}>
                <span className={`ui-chart-key ui-series-${i + 1}`} aria-hidden="true" />
                {s.label}
              </li>
            ))}
          </ul>
          {peakNote}
        </div>
      )}
      <div className="ui-chart-plot">
        <div className="ui-chart-axis" aria-hidden="true">
          <span>{format(top)}</span>
          <span>{format(top / 2)}</span>
          <span>{format(0)}</span>
        </div>
        <div ref={box} className="ui-chart-area" onPointerMove={move} onPointerDown={move} onPointerLeave={() => setHover(null)}>
          <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true" focusable="false">
            <line className="ui-chart-grid" x1="0" x2={W} y1={H / 2} y2={H / 2} />
            <line className="ui-chart-base" x1="0" x2={W} y1={H} y2={H} />
            {series.map((s, i) => (
              <path key={`a-${s.label}`} className={`ui-chart-fill ui-series-${i + 1}`} d={area(runs[i]!)} />
            ))}
            {series.map((s, i) => (
              <path key={s.label} className={`ui-chart-line ui-series-${i + 1}`} d={path(runs[i]!)} />
            ))}
          </svg>
          {hover !== null && (
            <>
              <div className="ui-chart-cross" style={{ left: `${x}%` }} />
              {series.map((s, i) => {
                const v = s.values[hover];
                if (v === null || v === undefined) return null;
                return <div key={s.label} className={`ui-chart-dot ui-series-${i + 1}`} style={{ left: `${x}%`, top: `${100 - (Math.min(v, top) / top) * 100}%` }} />;
              })}
              <div className={x > 60 ? "ui-chart-tip ui-chart-tip-left" : "ui-chart-tip"} style={{ left: `${x}%` }} role="status">
                <strong>{timeLabel(times[hover]!, days)}</strong>
                {series.map((s, i) => (
                  <span key={s.label}>
                    <span className={`ui-chart-key ui-series-${i + 1}`} aria-hidden="true" />
                    {s.label}: {s.values[hover] === null ? t("ui.chart.noData") : format(s.values[hover]!)}
                  </span>
                ))}
              </div>
            </>
          )}
        </div>
      </div>
      <div className="ui-chart-times" aria-hidden="true">
        <span>{timeLabel(times[0]!, days)}</span>
        <span>{timeLabel(times[n - 1]!, days)}</span>
      </div>
      <details className="ui-chart-table">
        <summary>{t("ui.chart.showTable")}</summary>
        <table>
          <thead>
            <tr>
              <th scope="col">{t("ui.chart.time")}</th>
              {series.map((s) => (
                <th key={s.label} scope="col">
                  {s.label}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {times.map((t, i) => (
              <tr key={t}>
                <td>{timeLabel(t, days)}</td>
                {series.map((s) => (
                  <td key={s.label}>{s.values[i] === null ? "–" : format(s.values[i]!)}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </figure>
  );
}

type ProgressProps = { label: string; value: number; max: number; detail: string };

/**
 * Progress is a bar of work done so far, such as the files a scan has
 * read. Unlike Meter it never turns warn or err: a full bar is good news.
 * With max 0 the total is not known yet and the bar stays empty.
 */
export function Progress({ label, value, max, detail }: ProgressProps) {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0;
  return (
    <div className="ui-meter">
      <div className="ui-meter-head">
        <strong>{label}</strong>
        <span>{detail}</span>
      </div>
      <div
        className="ui-meter-track"
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={max > 0 ? Math.round(pct) : undefined}
        aria-valuetext={detail}
      >
        <div className="ui-meter-fill" style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}

type MeterProps = {
  label: string;
  value: number;
  max: number;
  detail: string;
  /** Shown after the label, such as a badge; the label alone names the meter. */
  tag?: ReactNode;
  /** The accessible name when it should say more than the label. */
  name?: string;
};

/** Meter is one horizontal bar of a share, such as the disk use of one file system. */
export function Meter({ label, value, max, detail, tag, name }: MeterProps) {
  const pct = max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0;
  const tone = pct >= 90 ? " ui-meter-err" : pct >= 80 ? " ui-meter-warn" : "";
  return (
    <div className="ui-meter">
      <div className="ui-meter-head">
        <strong className="ui-meter-label">
          {label}
          {tag}
        </strong>
        <span>{detail}</span>
      </div>
      <div className={"ui-meter-track" + tone} role="meter" aria-label={name ?? label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(pct)} aria-valuetext={detail}>
        <div className="ui-meter-fill" style={{ width: `${pct}%` }} />
      </div>
    </div>
  );
}
