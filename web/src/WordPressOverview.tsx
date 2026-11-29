// SPDX-License-Identifier: AGPL-3.0-or-later

import { useCallback, useEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { ApiError } from "./api";
import { formatBytes } from "./format";
import { Badge, Button, Card, Field, Notice, RelTime, Table, type Column } from "./ui";
import {
  getWordPressOverview,
  listWordPressDumps,
  refreshWordPressOverview,
  restoreWordPressDump,
  setWordPressAutoUpdates,
  updateWordPress,
  wordPressMessage,
  type WordPressOverviewStatus,
  type WordPressTask,
  type WordPressUpdate,
  type WPDump,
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

  // start begins a task of the site: a read, an update or a restore.
  const start = useCallback(
    async (run: () => Promise<WordPressTask>, auto = false): Promise<boolean> => {
      setBusy(true);
      try {
        const task = await run();
        setStatus((s) => (s ? { ...s, task } : s));
        setError("");
        return true;
      } catch (err) {
        // A reader without the right to refresh, or a run already going
        // on, is no error when the card refreshed by itself.
        if (!auto)
          setError(err instanceof ApiError && err.code === "wordpress_busy" ? t("sites.wordpress.overview.errors.wordpress_busy") : wordPressMessage(err));
        return false;
      } finally {
        setBusy(false);
      }
    },
    [t],
  );
  const refresh = useCallback((auto: boolean) => start(() => refreshWordPressOverview(site), auto), [site, start]);
  const update = (u: WordPressUpdate) => void start(() => updateWordPress(site, u));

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
    return <Card title={title}>{error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("common.status.loading")}</p>}</Card>;
  }

  const o = status.overview;
  const task = status.task;
  const failed = task.kind === "inspect" && task.state === "failed";
  const locked = busy || running;
  const pluginUpdates = o?.plugins.some((p) => p.update) ?? false;
  const themeUpdates = o?.themes.some((p) => p.update) ?? false;
  const all: WordPressUpdate = {};
  if (o?.coreUpdate) all.core = true;
  if (pluginUpdates) all.plugins = ["all"];
  if (themeUpdates) all.themes = ["all"];

  return (
    <>
      <Card title={title}>
        <div className="ui-stack">
          <div className="ui-wp-head">
            {o && (
              <dl className="ui-facts ui-flush">
                <dt>{t("sites.wordpress.overview.version")}</dt>
                <dd>
                  <code>{o.version}</code>{" "}
                  {o.coreUpdate ? (
                    <>
                      <Badge tone="warn">
                        {t("sites.wordpress.overview.coreUpdate", {
                          version: o.coreUpdate,
                        })}
                      </Badge>{" "}
                      <Button small disabled={locked} onClick={() => update({ core: true })}>
                        {t("sites.wordpress.updates.core", {
                          version: o.coreUpdate,
                        })}
                      </Button>
                    </>
                  ) : (
                    <Badge tone="ok">{t("sites.wordpress.overview.upToDate")}</Badge>
                  )}
                </dd>
                <dt>{t("sites.wordpress.overview.checked")}</dt>
                <dd>
                  {status.checked ? <RelTime iso={status.checked} /> : t("sites.wordpress.overview.never")} ·{" "}
                  {status.updates > 0
                    ? t("sites.wordpress.overview.updates", {
                        count: status.updates,
                      })
                    : t("sites.wordpress.overview.noUpdates")}
                </dd>
              </dl>
            )}
            {!o && !running && <p className="ui-flush">{t("sites.wordpress.overview.never")}</p>}
            <div className="ui-row">
              {status.updates > 0 && (
                <Button variant="primary" onClick={() => update(all)} disabled={locked}>
                  {t("sites.wordpress.updates.all", { count: status.updates })}
                </Button>
              )}
              <Button onClick={() => void refresh(false)} disabled={locked}>
                {t("sites.wordpress.overview.check")}
              </Button>
            </div>
          </div>
          {running && (
            <Notice
              tone="info"
              title={t(
                task.kind === "update"
                  ? "sites.wordpress.updates.running"
                  : task.kind === "restore"
                    ? "sites.wordpress.dumps.running"
                    : task.kind === "auto-updates"
                      ? "sites.wordpress.select.autoRunning"
                      : "sites.wordpress.overview.checking",
              )}
            />
          )}
          {error && <Notice tone="err" title={error} />}
          {!running && task.kind === "update" && <UpdateResult task={task} />}
          {!running && task.kind === "restore" && <RestoreResult task={task} />}
          {!running && task.kind === "auto-updates" && task.state === "failed" && (
            <Notice
              tone="err"
              title={
                task.error
                  ? t("sites.wordpress.select.autoFailed", {
                      error: task.error,
                    })
                  : t("sites.wordpress.select.autoFailedPlain")
              }
            >
              <TaskLog log={task.log} />
            </Notice>
          )}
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
              <ItemTable
                label={t("sites.wordpress.overview.plugins")}
                rows={o.plugins}
                empty={t("sites.wordpress.overview.noPlugins")}
                locked={locked}
                onUpdate={(names) => start(() => updateWordPress(site, { plugins: names }))}
                onAutoUpdates={(names, enable) => start(() => setWordPressAutoUpdates(site, { plugins: names, enable }))}
              />
              <ItemTable
                label={t("sites.wordpress.overview.themes")}
                rows={o.themes}
                empty={t("sites.wordpress.overview.noThemes")}
                locked={locked}
                onUpdate={(names) => start(() => updateWordPress(site, { themes: names }))}
                onAutoUpdates={(names, enable) => start(() => setWordPressAutoUpdates(site, { themes: names, enable }))}
              />
              {(o.skipped ?? 0) > 0 && <p className="ui-hint">{t("sites.wordpress.overview.skipped", { count: o.skipped })}</p>}
            </>
          )}
          <p className="ui-hint">{t("sites.wordpress.overview.hint")}</p>
          <p className="ui-hint">{t("sites.wordpress.updates.hint")}</p>
        </div>
      </Card>
      <DumpsCard site={site} running={running} locked={locked} onRestore={(dump, confirm) => start(() => restoreWordPressDump(site, dump, confirm))} />
    </>
  );
}

// TaskLog shows the output of WP-CLI, folded.
function TaskLog({ log }: { log?: string | undefined }) {
  const { t } = useTranslation();
  if (!log) return null;
  return (
    <details className="ui-job-log">
      <summary>{t("sites.wordpress.overview.log")}</summary>
      <pre className="ui-code" aria-label={t("sites.wordpress.overview.logLabel")}>
        {log}
      </pre>
    </details>
  );
}

// UpdateResult tells what the last update did, item by item.
function UpdateResult({ task }: { task: WordPressTask }) {
  const { t } = useTranslation();
  const items = task.update?.items ?? [];
  const failed = items.filter((i) => i.error);
  if (task.state === "failed" && items.length === 0) {
    return (
      <Notice tone="err" title={task.error ? t("sites.wordpress.updates.failed", { error: task.error }) : t("sites.wordpress.updates.failedPlain")}>
        <TaskLog log={task.log} />
      </Notice>
    );
  }
  const title =
    failed.length > 0
      ? t("sites.wordpress.updates.someFailed", {
          failed: failed.length,
          count: items.length,
        })
      : items.length > 0
        ? t("sites.wordpress.updates.done", { count: items.length })
        : t("sites.wordpress.updates.nothing");
  return (
    <Notice tone={failed.length > 0 ? "warn" : "ok"} title={title}>
      {items.length > 0 && (
        <ul className="ui-flush">
          {items.map((i) => (
            <li key={i.kind + ":" + i.name}>
              <strong>{i.kind === "core" ? t("sites.wordpress.updates.coreName") : i.name}</strong>{" "}
              {i.error ? (
                <span>{t("sites.wordpress.updates.itemFailed", { error: i.error })}</span>
              ) : (
                <span>
                  <code>{i.oldVersion ?? "?"}</code> → <code>{i.newVersion ?? "?"}</code>
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
      {task.update?.dump && <p className="ui-hint">{t("sites.wordpress.updates.dumpWritten")}</p>}
      <TaskLog log={task.log} />
    </Notice>
  );
}

function RestoreResult({ task }: { task: WordPressTask }) {
  const { t } = useTranslation();
  if (task.state === "succeeded") return <Notice tone="ok" title={t("sites.wordpress.dumps.restored")} />;
  if (task.state !== "failed") return null;
  return (
    <Notice tone="err" title={task.error ? t("sites.wordpress.dumps.failed", { error: task.error }) : t("sites.wordpress.dumps.failedPlain")}>
      <TaskLog log={task.log} />
    </Notice>
  );
}

// DumpsCard lists the dumps updates wrote and restores one of them after
// the site's name was typed.
function DumpsCard({
  site,
  running,
  locked,
  onRestore,
}: {
  site: string;
  running: boolean;
  locked: boolean;
  onRestore: (dump: string, confirm: string) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const [dumps, setDumps] = useState<WPDump[] | null>(null);
  const [error, setError] = useState("");
  const [picked, setPicked] = useState<WPDump | null>(null);
  const [typed, setTyped] = useState("");

  // Read again whenever a task ends: an update wrote a new dump.
  useEffect(() => {
    if (running) return;
    listWordPressDumps(site)
      .then((d) => {
        setDumps(d);
        setError("");
      })
      .catch((err: unknown) => setError(wordPressMessage(err)));
  }, [site, running]);

  const columns: Column<WPDump>[] = [
    {
      key: "time",
      header: t("sites.wordpress.dumps.time"),
      main: true,
      cell: (d) => <RelTime iso={d.time} />,
    },
    {
      key: "size",
      header: t("sites.wordpress.dumps.size"),
      cell: (d) => formatBytes(d.size),
    },
    {
      key: "name",
      header: t("sites.wordpress.dumps.file"),
      cell: (d) => <code>{d.name}</code>,
    },
    {
      key: "actions",
      header: t("sites.wordpress.dumps.actions"),
      srHeader: true,
      cell: (d) => (
        <Button
          small
          disabled={locked}
          onClick={() => {
            setPicked(d);
            setTyped("");
          }}
        >
          {t("sites.wordpress.dumps.restore")}
        </Button>
      ),
    },
  ];

  return (
    <Card title={t("sites.wordpress.dumps.title")}>
      <div className="ui-stack">
        {error && <Notice tone="err" title={error} />}
        {dumps && (
          <Table label={t("sites.wordpress.dumps.title")} columns={columns} rows={dumps} rowKey={(d) => d.name} empty={t("sites.wordpress.dumps.empty")} />
        )}
        {picked && (
          <form
            className="ui-stack"
            data-unsaved="ignore"
            onSubmit={(e) => {
              e.preventDefault();
              void onRestore(picked.name, typed).then((ok) => ok && setPicked(null));
            }}
          >
            <Notice tone="warn" title={t("sites.wordpress.dumps.warnTitle")}>
              <p className="ui-flush">
                <Trans i18nKey="sites.wordpress.dumps.warn" components={{ time: <RelTime iso={picked.time} /> }} />
              </p>
            </Notice>
            <div className="ui-narrow">
              <Field
                label={
                  <Trans
                    i18nKey="sites.wordpress.dumps.confirm"
                    values={{ name: site }}
                    components={{
                      phrase: <code className="ui-confirm-phrase" />,
                    }}
                  />
                }
              >
                <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
              </Field>
            </div>
            <div className="ui-row">
              <Button variant="destroy" type="submit" disabled={locked || typed !== site}>
                {t("sites.wordpress.dumps.submit")}
              </Button>
              <Button onClick={() => setPicked(null)}>{t("common.actions.cancel")}</Button>
            </div>
          </form>
        )}
        <p className="ui-hint">{t("sites.wordpress.dumps.hint", { count: 3 })}</p>
      </div>
    </Card>
  );
}

const activeStatuses = ["active", "active-network", "must-use", "dropin", "parent"];

// ItemTable lists plugins or themes, those with an update first. The
// boxes select rows for an update or for turning WordPress's own
// auto-updates on or off.
function ItemTable({
  label,
  rows,
  empty,
  locked,
  onUpdate,
  onAutoUpdates,
}: {
  label: string;
  rows: WPItem[];
  empty: string;
  locked: boolean;
  onUpdate: (names: string[]) => Promise<boolean>;
  onAutoUpdates: (names: string[], enable: boolean) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const sorted = [...rows].sort((a, b) => Number(!!b.update) - Number(!!a.update));
  // Only rows that still exist count, after the overview was read again.
  const picked = rows.filter((p) => selected.has(p.name));
  const allSelected = rows.length > 0 && picked.length === rows.length;
  const toUpdate = picked.filter((p) => p.update).map((p) => p.name);
  const toggle = (name: string) =>
    setSelected((s) => {
      const n = new Set(s);
      if (!n.delete(name)) n.add(name);
      return n;
    });
  const act = (run: Promise<boolean>) => void run.then((ok) => ok && setSelected(new Set()));

  const columns: Column<WPItem>[] = [
    {
      key: "select",
      header: t("sites.wordpress.select.column"),
      srHeader: true,
      headerCell: (
        <label className="ui-check-cell">
          <input
            type="checkbox"
            className="ui-check"
            aria-label={t("sites.wordpress.select.all", { what: label })}
            checked={allSelected}
            disabled={rows.length === 0}
            onChange={() => setSelected(allSelected ? new Set() : new Set(rows.map((p) => p.name)))}
          />
        </label>
      ),
      cell: (p) => (
        <label className="ui-check-cell">
          <input
            type="checkbox"
            className="ui-check"
            aria-label={t("sites.wordpress.select.one", {
              name: p.title || p.name,
            })}
            checked={selected.has(p.name)}
            onChange={() => toggle(p.name)}
          />
        </label>
      ),
    },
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
        <Badge tone={activeStatuses.includes(p.status) ? "ok" : "off"}>
          {t(`sites.wordpress.overview.statuses.${p.status}`, {
            defaultValue: p.status,
          })}
        </Badge>
      ),
    },
    {
      key: "version",
      header: t("sites.wordpress.overview.installedVersion"),
      cell: (p) => (p.version ? <code>{p.version}</code> : "—"),
    },
    {
      key: "update",
      header: t("sites.wordpress.overview.update"),
      cell: (p) =>
        p.update ? (
          <Badge tone="warn">{p.update}</Badge>
        ) : (
          <span className="ui-hint" aria-label={t("sites.wordpress.overview.none")}>
            —
          </span>
        ),
    },
    {
      key: "auto",
      header: t("sites.wordpress.overview.autoUpdates"),
      cell: (p) =>
        p.autoUpdate ? <Badge tone="ok">{t("sites.wordpress.overview.on")}</Badge> : <span className="ui-hint">{t("sites.wordpress.overview.off")}</span>,
    },
  ];
  return (
    <section className="ui-stack">
      <h3 className="ui-flush">
        {label} <span className="ui-hint">({rows.length})</span>
      </h3>
      {picked.length > 0 && (
        <div className="ui-wp-selection" role="region" aria-label={t("sites.wordpress.select.bar", { what: label })}>
          <strong>{t("sites.wordpress.select.count", { count: picked.length })}</strong>
          <Button small variant="primary" disabled={locked || toUpdate.length === 0} onClick={() => act(onUpdate(toUpdate))}>
            {t("sites.wordpress.select.update", { count: toUpdate.length })}
          </Button>
          <Button
            small
            disabled={locked || picked.every((p) => p.autoUpdate)}
            onClick={() =>
              act(
                onAutoUpdates(
                  picked.filter((p) => !p.autoUpdate).map((p) => p.name),
                  true,
                ),
              )
            }
          >
            {t("sites.wordpress.select.autoOn")}
          </Button>
          <Button
            small
            disabled={locked || picked.every((p) => !p.autoUpdate)}
            onClick={() =>
              act(
                onAutoUpdates(
                  picked.filter((p) => p.autoUpdate).map((p) => p.name),
                  false,
                ),
              )
            }
          >
            {t("sites.wordpress.select.autoOff")}
          </Button>
          <Button small onClick={() => setSelected(new Set())}>
            {t("sites.wordpress.select.clear")}
          </Button>
        </div>
      )}
      <Table label={label} columns={columns} rows={sorted} rowKey={(p) => p.name} empty={empty} />
    </section>
  );
}
