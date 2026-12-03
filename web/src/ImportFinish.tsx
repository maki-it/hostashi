// SPDX-License-Identifier: AGPL-3.0-or-later

// The last steps of a CloudPanel import of one site: point an imported
// WordPress at its databases on this server, then remove what the import
// left in the site's home.

import { useCallback, useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { listDatabases, type Database } from "./databases";
import { formatBytes, formatCount } from "./format";
import {
  getWPConfig,
  listLeftovers,
  migrationMessage,
  removeLeftovers,
  setWPConfig,
  type Leftover,
  type WPConfig,
  type WPConfigResult,
} from "./cloudpanel";
import { Button, Field, Notice, RelTime } from "./ui";

// WPConfigForm writes the database name, user, host and a new password of
// that user into the imported wp-config.php. The old file is kept outside
// the web root; the password is set on the user and never shown.
export function WPConfigForm({ site }: { site: string }) {
  const [cfg, setCfg] = useState<WPConfig | null>(null);
  const [dbs, setDBs] = useState<Database[]>([]);
  const [database, setDatabase] = useState("");
  const [user, setUser] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState<WPConfigResult | null>(null);
  const { t } = useTranslation();

  const load = useCallback(async () => {
    try {
      const [c, all] = await Promise.all([getWPConfig(site), listDatabases()]);
      const mine = all.filter((d) => d.site === site);
      setCfg(c);
      setDBs(mine);
      const db = c.suggested?.database ?? mine[0]?.name ?? "";
      setDatabase(db);
      setUser(c.suggested?.user ?? mine.find((d) => d.name === db)?.users[0] ?? "");
      setError("");
    } catch (err) {
      setError(migrationMessage(err));
    }
  }, [site]);

  useEffect(() => {
    void load();
  }, [load]);

  function chooseDatabase(name: string) {
    setDatabase(name);
    setUser(dbs.find((d) => d.name === name)?.users[0] ?? "");
  }

  async function submit() {
    setBusy(true);
    setError("");
    try {
      setDone(await setWPConfig(site, database, user));
      await load();
    } catch (err) {
      setError(migrationMessage(err));
    } finally {
      setBusy(false);
    }
  }

  if (!cfg) return error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("migrate.wpconfig.loading")}</p>;
  if (!cfg.found) return <Notice tone="info" title={t("migrate.wpconfig.notFound", { path: cfg.path })} />;

  const users = dbs.find((d) => d.name === database)?.users ?? [];
  const same = cfg.current?.database === database && cfg.current?.user === user && cfg.current?.host === "localhost";

  return (
    <div className="ui-stack">
      <p className="ui-flush">
        <Trans i18nKey="migrate.wpconfig.intro" values={{ path: cfg.path }} components={{ code: <code /> }} />
      </p>
      <dl className="ui-facts" aria-label={t("migrate.wpconfig.now")}>
        <dt>{t("migrate.wpconfig.nowDatabase")}</dt>
        <dd className="ui-mono">{cfg.current?.database || "–"}</dd>
        <dt>{t("migrate.wpconfig.nowUser")}</dt>
        <dd className="ui-mono">{cfg.current?.user || "–"}</dd>
        <dt>{t("migrate.wpconfig.nowHost")}</dt>
        <dd className="ui-mono">{cfg.current?.host || "–"}</dd>
        {cfg.updated && (
          <>
            <dt>{t("migrate.wpconfig.updated")}</dt>
            <dd>
              <RelTime iso={cfg.updated} />
            </dd>
          </>
        )}
      </dl>
      {dbs.length === 0 ? (
        <Notice tone="warn" title={t("migrate.wpconfig.noDatabase", { site })} />
      ) : (
        <>
          <div className="ui-form-grid">
            <Field label={t("migrate.wpconfig.database")}>
              <select className="ui-select ui-mono" value={database} onChange={(e) => chooseDatabase(e.target.value)}>
                {dbs.map((d) => (
                  <option key={d.name} value={d.name}>
                    {d.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label={t("migrate.wpconfig.user")}>
              <select className="ui-select ui-mono" value={user} onChange={(e) => setUser(e.target.value)} disabled={users.length === 0}>
                {users.map((u) => (
                  <option key={u} value={u}>
                    {u}
                  </option>
                ))}
              </select>
            </Field>
          </div>
          <p className="ui-hint ui-flush">
            <Trans i18nKey="migrate.wpconfig.passwordHint" values={{ user: user || "–" }} components={{ code: <code /> }} />
          </p>
        </>
      )}
      {done && (
        <Notice tone="ok" title={t("migrate.wpconfig.done", { database: done.database, user: done.user })}>
          <Trans i18nKey="migrate.wpconfig.backup" values={{ backup: done.backup }} components={{ code: <code /> }} />
        </Notice>
      )}
      {error && <Notice tone="err" title={error} />}
      {dbs.length > 0 && (
        <div className="ui-row">
          <Button variant="primary" disabled={busy || !database || !user} onClick={() => void submit()}>
            {busy ? t("migrate.wpconfig.writing") : same ? t("migrate.wpconfig.again") : t("migrate.wpconfig.submit")}
          </Button>
        </div>
      )}
    </div>
  );
}

const kindKey = { import: "kindImport", dumps: "kindDumps", webroot: "kindWebroot", wpconfig: "kindWPConfig" } as const;

// Leftovers lists what the import left in the site's home and removes the
// chosen ones after the site's name is typed. Only paths the import
// created are listed; the web root and the site's own files never are.
export function Leftovers({ site }: { site: string }) {
  const [items, setItems] = useState<Leftover[] | null>(null);
  const [chosen, setChosen] = useState<Set<string>>(new Set());
  const [confirm, setConfirm] = useState(false);
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [removed, setRemoved] = useState(0);
  const { t } = useTranslation();

  const load = useCallback(async () => {
    try {
      const l = await listLeftovers(site);
      setItems(l);
      setChosen(new Set(l.map((i) => i.path)));
      setError("");
    } catch (err) {
      setError(migrationMessage(err));
    }
  }, [site]);

  useEffect(() => {
    void load();
  }, [load]);

  function toggle(path: string, on: boolean) {
    setChosen((c) => {
      const n = new Set(c);
      if (on) n.add(path);
      else n.delete(path);
      return n;
    });
  }

  async function remove() {
    setBusy(true);
    setError("");
    try {
      const r = await removeLeftovers(site, [...chosen], typed);
      setRemoved(r.length);
      setConfirm(false);
      setTyped("");
      await load();
    } catch (err) {
      setError(migrationMessage(err));
    } finally {
      setBusy(false);
    }
  }

  if (!items) return error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("migrate.leftovers.loading")}</p>;

  const total = items.filter((i) => chosen.has(i.path)).reduce((s, i) => s + i.bytes, 0);

  return (
    <div className="ui-stack">
      {removed > 0 && <Notice tone="ok" title={t("migrate.leftovers.removed", { count: removed })} />}
      {items.length === 0 ? (
        removed === 0 && <p className="ui-hint ui-flush">{t("migrate.leftovers.none")}</p>
      ) : (
        <>
          <p className="ui-flush">{t("migrate.leftovers.intro")}</p>
          <ul className="ui-plain-list mig-leftovers" aria-label={t("migrate.leftovers.list", { site })}>
            {items.map((i) => (
              <li key={i.path}>
                <label className="ui-check">
                  <input type="checkbox" checked={chosen.has(i.path)} onChange={(e) => toggle(i.path, e.target.checked)} disabled={confirm} />
                  <span className="ui-stack-tight">
                    <code className="ui-break">{i.path}</code>
                    <span className="ui-hint">
                      {t(`migrate.leftovers.${kindKey[i.kind]}`)}
                      {" · "}
                      {t("migrate.leftovers.size", { count: i.files, files: formatCount(i.files), size: formatBytes(i.bytes) })}
                    </span>
                  </span>
                </label>
              </li>
            ))}
          </ul>
          {confirm ? (
            <div className="ui-stack-tight" role="alertdialog" aria-label={t("migrate.leftovers.confirmLabel", { site })}>
              <Notice tone="warn" title={t("migrate.leftovers.warn", { count: chosen.size, size: formatBytes(total) })} />
              <div className="ui-narrow">
                <Field label={<Trans i18nKey="sites.confirm.type" values={{ name: site }} components={{ code: <code className="ui-confirm-phrase" /> }} />}>
                  <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
                </Field>
              </div>
              <div className="ui-row">
                <Button variant="destroy" disabled={busy || typed !== site} onClick={() => void remove()}>
                  {busy ? t("migrate.leftovers.removing") : t("migrate.leftovers.confirm", { count: chosen.size })}
                </Button>
                <Button disabled={busy} onClick={() => setConfirm(false)}>
                  {t("common.actions.cancel")}
                </Button>
              </div>
            </div>
          ) : (
            <div className="ui-row">
              <Button variant="danger" disabled={chosen.size === 0} onClick={() => setConfirm(true)}>
                {t("migrate.leftovers.button", { size: formatBytes(total) })}
              </Button>
            </div>
          )}
        </>
      )}
      {error && <Notice tone="err" title={error} />}
    </div>
  );
}
