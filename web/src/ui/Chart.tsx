// SPDX-License-Identifier: AGPL-3.0-or-later

import { useId, useRef, useState, type PointerEvent, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { formatDateTime } from "../format";

export type Series = {
  label: string;
  /** One value per time; null where there is no point (a gap). */
  values: readonly (number | null)[];
  /**
   * The highest value within each point's step, such as the highest 15 s
   * value of a 5 min average (ADR-0052 addendum 1). Drawn as a band from
   * the line up to it; without it each value is its own peak.
   */
  peaks?: readonly (number | null)[];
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
  /** Upper end of the axis; the largest peak (at least 1) by default. */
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

/** peakAt is a series' peak at point i: its peak, else its value, or null in a gap. */
export function peakAt(s: Series, i: number): number | null {
  const v = s.values[i];
  if (v === null || v === undefined) return null;
  const p = s.peaks?.[i];
  return p === null || p === undefined ? v : Math.max(p, v);
}

type Pt = [number, number];

const px = (i: number, n: number) => (n === 1 ? W / 2 : (i / (n - 1)) * W);
const py = (v: number, max: number) => H - (Math.min(v, max) / max) * H;
const xy = ([x, y]: Pt) => `${x.toFixed(1)},${y.toFixed(1)}`;

// runsOf splits a series into runs of points without a gap; at(i) is the
// value to draw, null for a gap.
function runsOf(n: number, at: (i: number) => number | null, max: number): Pt[][] {
  const out: Pt[][] = [];
  let run: Pt[] | null = null;
  for (let i = 0; i < n; i++) {
    const v = at(i);
    if (v === null) {
      run = null;
      continue;
    }
    if (!run) {
      run = [];
      out.push(run);
    }
    run.push([px(i, n), py(v, max)]);
  }
  return out;
}

// path draws runs as line segments.
function path(runs: Pt[][]): string {
  return runs.map((r) => r.map((p, i) => (i === 0 ? "M" : "L") + xy(p)).join("")).join("");
}

// area closes each run down to the axis: a faint shape below the line.
function area(runs: Pt[][]): string {
  return runs.map((r) => `M${r[0]![0].toFixed(1)},${H}` + r.map((p) => "L" + xy(p)).join("") + `L${r[r.length - 1]![0].toFixed(1)},${H}Z`).join("");
}

// band is the shape between the line (bottom) and the peaks (top) of each
// run: where the band is tall, the average hides a short spike.
function band(low: Pt[][], high: Pt[][]): string {
  return high.map((r, k) => "M" + r.map(xy).join("L") + "L" + [...low[k]!].reverse().map(xy).join("L") + "Z").join("");
}

// highest is the largest peak of all series at point i, or null.
function highest(series: readonly Series[], i: number): number | null {
  let top: number | null = null;
  for (const s of series) {
    const v = peakAt(s, i);
    if (v !== null && (top === null || v > top)) top = v;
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

export type Summary = { avg: number; peak: number; index: number };

/**
 * summary is a series over the whole range: the average of its values and
 * its highest peak with the point it belongs to; null without any value
 * above zero.
 */
export function summary(s: Series): Summary | null {
  let sum = 0;
  let count = 0;
  let out: Summary | null = null;
  s.values.forEach((v, i) => {
    if (v === null) return;
    sum += v;
    count++;
    const p = peakAt(s, i)!;
    if (out === null || p > out.peak) out = { avg: 0, peak: p, index: i };
  });
  // A series that stays at zero has nothing to tell.
  if (out === null || (out as Summary).peak === 0) return null;
  return { ...(out as Summary), avg: sum / count };
}

/**
 * LineChart draws one or two series over time (ADR-0052): a line per series
 * on one axis that starts at zero, with a faint area below it and, where
 * the points are averages, a band up to the highest value of each point.
 * Each series has a row with its key, its average over the range and its
 * peak. A crosshair with a tooltip follows the pointer and snaps to a spike
 * close to it. A table with the same numbers is available below it for
 * screen readers and copying.
 */
export function LineChart({ title, times, series, format, max, days = false }: LineChartProps) {
  const { t } = useTranslation();
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  const [hover, setHover] = useState<number | null>(null);
  const n = times.length;
  const top =
    max ??
    Math.max(
      1,
      ...series.flatMap((s) => s.values.map((_, i) => peakAt(s, i)).filter((v): v is number => v !== null)),
    );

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
  const lines = series.map((s) => runsOf(n, (i) => s.values[i] ?? null, top));
  const tops = series.map((s) => runsOf(n, (i) => peakAt(s, i), top));
  // A point shows its peak next to its value when the two differ visibly.
  const showPeak = (v: number, p: number) => format(p) !== format(v);

  return (
    <figure className="ui-chart" aria-labelledby={id}>
      <figcaption id={id} className="ui-sr-only">
        {title}
      </figcaption>
      <ul className="ui-chart-legend">
        {series.map((s, i) => {
          const sum = summary(s);
          return (
            <li key={s.label}>
              <span className={`ui-chart-key ui-series-${i + 1}`} aria-hidden="true" />
              <span className="ui-chart-label">{s.label}</span>
              {sum && (
                <span className="ui-chart-stats">
                  {t("ui.chart.summary", { avg: format(sum.avg), peak: format(sum.peak), time: timeLabel(times[sum.index]!, days) })}
                </span>
              )}
            </li>
          );
        })}
      </ul>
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
              <path key={`a-${s.label}`} className={`ui-chart-fill ui-series-${i + 1}`} d={area(lines[i]!)} />
            ))}
            {series.map((s, i) =>
              s.peaks ? <path key={`b-${s.label}`} className={`ui-chart-band ui-series-${i + 1}`} d={band(lines[i]!, tops[i]!)} /> : null,
            )}
            {series.map((s, i) => (
              <path key={s.label} className={`ui-chart-line ui-series-${i + 1}`} d={path(lines[i]!)} />
            ))}
          </svg>
          {hover !== null && (
            <>
              <div className="ui-chart-cross" style={{ left: `${x}%` }} />
              {series.map((s, i) => {
                const p = peakAt(s, hover);
                if (p === null) return null;
                return <div key={s.label} className={`ui-chart-dot ui-series-${i + 1}`} style={{ left: `${x}%`, top: `${100 - (Math.min(p, top) / top) * 100}%` }} />;
              })}
              <div className={x > 60 ? "ui-chart-tip ui-chart-tip-left" : "ui-chart-tip"} style={{ left: `${x}%` }} role="status">
                <strong>{timeLabel(times[hover]!, days)}</strong>
                {series.map((s, i) => {
                  const v = s.values[hover] ?? null;
                  const p = peakAt(s, hover);
                  return (
                    <span key={s.label}>
                      <span className={`ui-chart-key ui-series-${i + 1}`} aria-hidden="true" />
                      {s.label}:{" "}
                      {v === null
                        ? t("ui.chart.noData")
                        : p !== null && showPeak(v, p)
                          ? t("ui.chart.avgPeak", { avg: format(v), peak: format(p) })
                          : format(v)}
                    </span>
                  );
                })}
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
            {times.map((tm, i) => (
              <tr key={tm}>
                <td>{timeLabel(tm, days)}</td>
                {series.map((s) => {
                  const v = s.values[i] ?? null;
                  const p = peakAt(s, i);
                  return (
                    <td key={s.label}>
                      {v === null ? "–" : p !== null && showPeak(v, p) ? t("ui.chart.avgPeak", { avg: format(v), peak: format(p) }) : format(v)}
                    </td>
                  );
                })}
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
