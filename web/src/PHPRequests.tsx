// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { formatNumber } from "./format";
import { bytes, serviceMessage } from "./services";
import { Badge, Card, Notice, RelTime, Table, type Column, type Sort } from "./ui";
import { getSitePHPRequests, phpRequestWindows, type PHPRequest, type PHPRequestWindow, type SitePHPRequests } from "./usage";

/** requestsEvery is how often the card reads the requests again, in ms. */
export const requestsEvery = 60_000;

/** nearLimit is the share of memory_limit from which a request is marked. */
export const nearLimit = 0.8;

/** duration writes microseconds as ms below a second, else as s. */
export function duration(micros: number): string {
  const ms = micros / 1000;
  if (ms < 1000) return `${formatNumber(Math.round(ms))} ms`;
  return `${formatNumber(ms / 1000, { maximumFractionDigits: 1 })} s`;
}

// PHPRequestsCard lists the PHP requests of a site that needed the most
// memory in the last hour or day (ADR-0096), from the pool's request log.
export function PHPRequestsCard({ site }: { site: string }) {
  const { t } = useTranslation();
  const [window_, setWindow] = useState<PHPRequestWindow>("1h");
  const [data, setData] = useState<{ window: PHPRequestWindow; value: SitePHPRequests } | null>(null);
  const [error, setError] = useState("");
  const [sort, setSort] = useState<Sort>({ key: "memory", dir: "desc" });

  useEffect(() => {
    let live = true;
    const load = () => {
      if (document.hidden) return;
      getSitePHPRequests(site, window_).then(
        (value) => {
          if (!live) return;
          setData({ window: window_, value });
          setError("");
        },
        (err: unknown) => live && setError(serviceMessage(err)),
      );
    };
    load();
    const timer = globalThis.setInterval(load, requestsEvery);
    return () => {
      live = false;
      globalThis.clearInterval(timer);
    };
  }, [site, window_]);

  const shown = data?.value;
  const limit = shown?.memoryLimit ?? 0;
  const hour = (data?.window ?? window_) === "1h";

  const columns: Column<PHPRequest>[] = [
    {
      key: "path",
      header: t("usage.req.request"),
      main: true,
      cell: (r) => (
        <span className="ui-stack-tight">
          <span className="ui-req-path">
            <code>{r.method}</code> {r.path ? <code>{r.path}</code> : <span className="ui-hint">{t("usage.req.noPath")}</span>}
          </span>
          <span className="ui-hint">{t("usage.req.status", { status: r.status })}</span>
        </span>
      ),
      sortValue: (r) => r.path,
    },
    {
      key: "memory",
      header: t("usage.req.memory"),
      cell: (r) => {
        const share = limit > 0 ? r.memoryBytes / limit : 0;
        const near = share >= nearLimit;
        return (
          <div className="ui-usage-cell">
            <span>
              <strong>{bytes(r.memoryBytes)}</strong>
              {near && (
                <>
                  {" "}
                  <Badge tone="warn">{t("usage.req.nearLimit")}</Badge>
                </>
              )}
            </span>
            {limit > 0 && (
              <span
                className={near ? "ui-usage-bar ui-usage-bar-warn" : "ui-usage-bar"}
                role="img"
                aria-label={t("usage.req.ofLimit", { percent: formatNumber(Math.round(share * 100)), limit: bytes(limit) })}
              >
                <span style={{ width: `${Math.min(100, share * 100).toFixed(2)}%` }} />
              </span>
            )}
          </div>
        );
      },
      sortValue: (r) => r.memoryBytes,
    },
    { key: "duration", header: t("usage.req.duration"), cell: (r) => duration(r.durationMicros), sortValue: (r) => r.durationMicros },
    { key: "cpu", header: t("usage.req.cpu"), cell: (r) => `${formatNumber(r.cpuPercent, { maximumFractionDigits: 0 })} %`, sortValue: (r) => r.cpuPercent },
    { key: "at", header: t("usage.req.at"), cell: (r) => <RelTime iso={r.at} />, sortValue: (r) => r.at },
  ];

  const picker = (
    <div className="ui-range" role="group" aria-label={t("usage.req.windowLabel")}>
      {phpRequestWindows.map((w) => (
        <button key={w} type="button" aria-pressed={w === window_} onClick={() => setWindow(w)}>
          {w}
        </button>
      ))}
    </div>
  );

  return (
    <Card title={t("usage.req.title")} actions={picker}>
      {error && <Notice tone="err" title={error} />}
      {!shown ? (
        !error && <p aria-busy="true">{t("usage.loading")}</p>
      ) : (
        <div className="ui-stack">
          {shown.count === 0 ? (
            <p className="ui-flush">{t(hour ? "usage.req.none1h" : "usage.req.none24h")}</p>
          ) : (
            <p className="ui-mem-total ui-flush">
              {t(hour ? "usage.req.summary1h" : "usage.req.summary24h", {
                count: shown.count,
                countText: formatNumber(shown.count),
                median: bytes(shown.medianBytes),
                max: bytes(shown.maxBytes),
              })}
              {limit > 0 && <span className="ui-hint"> {t("usage.req.limit", { limit: bytes(limit) })}</span>}
            </p>
          )}
          <p className="ui-hint ui-flush">{t("usage.req.hint")}</p>
          {shown.count > 0 && (
            <Table label={t("usage.req.title")} columns={columns} rows={shown.top} rowKey={(r) => `${r.at} ${r.method} ${r.path} ${r.memoryBytes} ${r.durationMicros}`} sort={sort} onSort={setSort} empty={t("usage.req.none1h")} />
          )}
          {shown.count > shown.top.length && <p className="ui-hint ui-flush">{t("usage.req.topOnly", { count: shown.top.length })}</p>}
          {shown.truncated && <p className="ui-hint ui-flush">{t("usage.req.truncated")}</p>}
        </div>
      )}
    </Card>
  );
}
