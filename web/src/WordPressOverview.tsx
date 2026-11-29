// SPDX-License-Identifier: AGPL-3.0-or-later

import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { ApiError } from "./api";
import { Badge, Button, Card, Notice, RelTime, Table, type Column } from "./ui";
import {
  getWordPressOverview,
  refreshWordPressOverview,
  wordPressMessage,
  type WordPressOverviewStatus,
  type WPItem,
} from "./wordpress";

// How often the card asks for the state of a running read.
const pollMs = 3000;

// WordPressOverviewCard shows the WordPress version, plugins and themes
// of a site and the updates WordPress offers (ADR-0080). It reads them
// again by itself when the last read is older than six hours.
export function WordPressOverviewCard({ site }: { site: string }) {
  const { t } = useTranslation();
  const [status, setStatus] = useState<WordPressOverviewStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const autoTried = useRef(false);

  const load = useCallback(async () => {
    try {
      setStatus(await getWordPressOverview(site));
      setError("");
    } catch (err) {
      setError(wordPressMessage(err));
    }
  }, [site]);

  const refresh = useCallback(
    async (auto: boolean) => {
      setBusy(true);
      try {
        const task = await refreshWordPressOverview(site);
        setStatus((s) => (s ? { ...s, task } : s));
        setError("");
      } catch (err) {
        // A reader without the right to refresh, or a run already going
        // on, is no error when the card refreshed by itself.
        if (!auto) setError(err instanceof ApiError && err.code === "wordpress_busy" ? t("sites.wordpress.overview.errors.wordpress_busy") : wordPressMessage(err));
      } finally {
        setBusy(false);
      }
    },
    [site, t],
  );

  useEffect(() => {
    void load();
  }, [load]);

  const running = status?.task.state === "running";
  useEffect(() => {
    if (!status || running || !status.stale || autoTried.current) return;
    autoTried.current = true;
    void refresh(true);
  }, [status, running, refresh]);

  useEffect(() => {
    if (!running) return;
    const id = setInterval(() => void load(), pollMs);
    return () => clearInterval(id);
  }, [running, load]);

  const title = t("sites.wordpress.overview.title");
  if (!status) {
    return (
      <Card title={title}>
        {error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("common.status.loading")}</p>}
      </Card>
    );
  }

  const o = status.overview;
  const task = status.task;
  const failed = task.kind === "inspect" && task.state === "failed";

  return (
    <Card title={title}>
      <div className="ui-stack">
        <div className="ui-wp-head">
          {o && (
            <dl className="ui-facts ui-flush">
              <dt>{t("sites.wordpress.overview.version")}</dt>
              <dd>
                <code>{o.version}</code>{" "}
                {o.coreUpdate ? (
                  <Badge tone="warn">{t("sites.wordpress.overview.coreUpdate", { version: o.coreUpdate })}</Badge>
                ) : (
                  <Badge tone="ok">{t("sites.wordpress.overview.upToDate")}</Badge>
                )}
              </dd>
              <dt>{t("sites.wordpress.overview.checked")}</dt>
              <dd>
                {status.checked ? <RelTime iso={status.checked} /> : t("sites.wordpress.overview.never")} ·{" "}
                {status.updates > 0 ? t("sites.wordpress.overview.updates", { count: status.updates }) : t("sites.wordpress.overview.noUpdates")}
              </dd>
            </dl>
          )}
          {!o && !running && <p className="ui-flush">{t("sites.wordpress.overview.never")}</p>}
          <Button onClick={() => void refresh(false)} disabled={busy || running}>
            {t("sites.wordpress.overview.check")}
          </Button>
        </div>
        {running && <Notice tone="info" title={t("sites.wordpress.overview.checking")} />}
        {error && <Notice tone="err" title={error} />}
        {failed && (
          <Notice tone="err" title={task.error ? t("sites.wordpress.overview.failed", { error: task.error }) : t("sites.wordpress.overview.failedPlain")}>
            {task.log && (
              <details className="ui-job-log">
                <summary>{t("sites.wordpress.overview.log")}</summary>
                <pre className="ui-code" aria-label={t("sites.wordpress.overview.logLabel")}>
                  {task.log}
                </pre>
              </details>
            )}
          </Notice>
        )}
        {o && (
          <>
            <ItemTable label={t("sites.wordpress.overview.plugins")} rows={o.plugins} empty={t("sites.wordpress.overview.noPlugins")} />
            <ItemTable label={t("sites.wordpress.overview.themes")} rows={o.themes} empty={t("sites.wordpress.overview.noThemes")} />
            {(o.skipped ?? 0) > 0 && <p className="ui-hint">{t("sites.wordpress.overview.skipped", { count: o.skipped })}</p>}
          </>
        )}
        <p className="ui-hint">{t("sites.wordpress.overview.hint")}</p>
      </div>
    </Card>
  );
}

const activeStatuses = ["active", "active-network", "must-use", "dropin", "parent"];

// ItemTable lists plugins or themes, those with an update first.
function ItemTable({ label, rows, empty }: { label: string; rows: WPItem[]; empty: string }) {
  const { t } = useTranslation();
  const sorted = [...rows].sort((a, b) => Number(!!b.update) - Number(!!a.update));
  const columns: Column<WPItem>[] = [
    {
      key: "name",
      header: t("sites.wordpress.overview.name"),
      main: true,
      cell: (p) => (
        <span className="ui-cell-main">
          <strong>{p.title || p.name}</strong>
          <span>{p.name}</span>
        </span>
      ),
    },
    {
      key: "status",
      header: t("sites.wordpress.overview.status"),
      cell: (p) => (
        <Badge tone={activeStatuses.includes(p.status) ? "ok" : "off"}>{t(`sites.wordpress.overview.statuses.${p.status}`, { defaultValue: p.status })}</Badge>
      ),
    },
    { key: "version", header: t("sites.wordpress.overview.installedVersion"), cell: (p) => (p.version ? <code>{p.version}</code> : "—") },
    {
      key: "update",
      header: t("sites.wordpress.overview.update"),
      cell: (p) => (
        <span className="ui-row">
          {p.update ? <Badge tone="warn">{p.update}</Badge> : <span className="ui-hint" aria-label={t("sites.wordpress.overview.none")}>—</span>}
          {p.autoUpdate && <span className="ui-hint">{t("sites.wordpress.overview.autoUpdate")}</span>}
        </span>
      ),
    },
  ];
  return (
    <section className="ui-stack">
      <h3 className="ui-flush">
        {label} <span className="ui-hint">({rows.length})</span>
      </h3>
      <Table label={label} columns={columns} rows={sorted} rowKey={(p) => p.name} empty={empty} />
    </section>
  );
}
