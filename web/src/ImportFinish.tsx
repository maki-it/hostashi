// SPDX-License-Identifier: AGPL-3.0-or-later

// The last steps of a CloudPanel import of one site: point an imported
// WordPress at its databases on this server, then remove what the import
// left in the site's home.

import { useCallback, useEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { listDatabases, type Database } from "./databases";
import { formatBytes, formatCount } from "./format";
import { listImports, listLeftovers, migrationMessage, removeLeftovers, type Leftover } from "./cloudpanel";
import { getWordPress, setWordPressDatabase, wordPressMessage, type WordPressDatabase, type WordPressStatus } from "./wordpress";
import { Button, Field, Notice } from "./ui";

// leftoversEvent tells a shown Leftovers list of a site that a step of the
// import added to the site's home, so it lists again; the WordPress form
// looks for wp-config.php again on it.
const leftoversEvent = "hostashi:leftovers-changed";

// leftoversChanged is called after a step that leaves something in the
// site's home: activating the imported files keeps the old web root,
// writing wp-config.php keeps the old file.
export function leftoversChanged(site: string) {
  window.dispatchEvent(new CustomEvent<string>(leftoversEvent, { detail: site }));
}

// How often the form looks for wp-config.php while the web root has none.
export const noConfigPollMs = 10_000;

// The file the form changes, relative to the site's home.
const configPath = "htdocs/wp-config.php";

// suggest picks the database here for the one wp-config.php names: the
// import's mapping of it, the database itself if the site has it, else
// the site's first database; and that database's first user.
export function suggest(current: string, maps: { from: string; to: string }[], dbs: Database[]): { database: string; user: string } {
  const names = dbs.map((d) => d.name);
  const mapped = maps.find((m) => m.from === current)?.to;
  const database = [mapped, current].find((n) => n !== undefined && names.includes(n)) ?? names[0] ?? "";
  return { database, user: dbs.find((d) => d.name === database)?.users[0] ?? "" };
}

// WPConfigForm writes a database of the site, its user, localhost and a
// new password of that user into the imported wp-config.php. The old file
// is kept outside the web root; the password is set on the user and never
// shown.
export function WPConfigForm({ site }: { site: string }) {
  const [wp, setWP] = useState<WordPressStatus | null>(null);
  const [dbs, setDBs] = useState<Database[]>([]);
  const [database, setDatabase] = useState("");
  const [user, setUser] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [started, setStarted] = useState<WordPressDatabase | null>(null);
  const { t } = useTranslation();

  const load = useCallback(async () => {
    try {
      const [st, all, imports] = await Promise.all([getWordPress(site), listDatabases(), listImports(site).catch(() => [])]);
      const mine = all.filter((d) => d.site === site);
      const s = suggest(st.database ?? "", imports[0]?.databases ?? [], mine);
      setWP(st);
      setDBs(mine);
      setDatabase(s.database);
      setUser(s.user);
      setError("");
    } catch (err) {
      setError(wordPressMessage(err));
    }
  }, [site]);

  useEffect(() => {
    void load();
  }, [load]);

  // Without wp-config.php in the web root, read again once the imported
  // files become the web root on this page, and now and then for a swap
  // made elsewhere (another tab, the command line).
  const missing = wp !== null && !wp.config;
  useEffect(() => {
    if (!missing) return;
    const on = (e: Event) => {
      if ((e as CustomEvent<string>).detail === site) void load();
    };
    window.addEventListener(leftoversEvent, on);
    const id = setInterval(() => void load(), noConfigPollMs);
    return () => {
      window.removeEventListener(leftoversEvent, on);
      clearInterval(id);
    };
  }, [missing, load, site]);

  // While the run goes, read the state again.
  const running = started !== null && wp?.state === "running";
  useEffect(() => {
    if (!running) return;
    const id = setInterval(() => {
      getWordPress(site)
        .then(setWP)
        .catch(() => undefined);
    }, 2000);
    return () => clearInterval(id);
  }, [running, site]);

  // The old wp-config.php is kept as a leftover once the run is through.
  const finished = started !== null && wp?.state === "succeeded";
  useEffect(() => {
    if (finished) leftoversChanged(site);
  }, [finished, site]);

  function chooseDatabase(name: string) {
    setDatabase(name);
    setUser(dbs.find((d) => d.name === name)?.users[0] ?? "");
  }

  async function submit() {
    setBusy(true);
    setError("");
    try {
      const r = await setWordPressDatabase(site, database, user);
      setStarted(r);
      setWP((cur) => (cur ? { ...cur, state: r.state } : cur));
    } catch (err) {
      setError(wordPressMessage(err));
    } finally {
      setBusy(false);
    }
  }

  if (!wp) return error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("migrate.wpconfig.loading")}</p>;
  if (!wp.config) return <Notice tone="info" title={t("migrate.wpconfig.notFound", { path: "htdocs" })} />;

  const users = dbs.find((d) => d.name === database)?.users ?? [];
  const failed = started !== null && wp.state === "failed";

  return (
    <div className="ui-stack">
      <p className="ui-flush">
        <Trans i18nKey="migrate.wpconfig.intro" values={{ path: configPath }} components={{ code: <code /> }} />
      </p>
      <dl className="ui-facts" aria-label={t("migrate.wpconfig.now")}>
        <dt>{t("migrate.wpconfig.nowDatabase")}</dt>
        <dd className="ui-mono">{wp.database || "–"}</dd>
        <dt>{t("migrate.wpconfig.nowUser")}</dt>
        <dd className="ui-mono">{wp.dbUser || "–"}</dd>
        <dt>{t("migrate.wpconfig.nowHost")}</dt>
        <dd className="ui-mono">{wp.dbHost || "–"}</dd>
      </dl>
      {dbs.length === 0 ? (
        <Notice tone="warn" title={t("migrate.wpconfig.noDatabase", { site })} />
      ) : (
        <>
          <div className="ui-form-grid">
            <Field label={t("migrate.wpconfig.database")}>
              <select className="ui-select ui-mono" value={database} onChange={(e) => chooseDatabase(e.target.value)} disabled={running}>
                {dbs.map((d) => (
                  <option key={d.name} value={d.name}>
                    {d.name}
                  </option>
                ))}
              </select>
            </Field>
            <Field label={t("migrate.wpconfig.user")}>
              <select className="ui-select ui-mono" value={user} onChange={(e) => setUser(e.target.value)} disabled={running || users.length === 0}>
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
      {running && <p aria-busy="true">{t("migrate.wpconfig.running")}</p>}
      {finished && started && (
        <Notice tone="ok" title={t("migrate.wpconfig.done", { database: started.database, user: started.user })}>
          <Trans i18nKey="migrate.wpconfig.backup" values={{ backup: started.backup }} components={{ code: <code /> }} />
        </Notice>
      )}
      {failed && (
        <Notice tone="err" title={wp.error || t("migrate.wpconfig.failed")}>
          {wp.log && <pre className="ui-code">{wp.log}</pre>}
        </Notice>
      )}
      {error && <Notice tone="err" title={error} />}
      {dbs.length > 0 && (
        <div className="ui-row">
          <Button variant="primary" disabled={busy || running || !database || !user} onClick={() => void submit()}>
            {busy ? t("migrate.wpconfig.writing") : finished ? t("migrate.wpconfig.again") : t("migrate.wpconfig.submit")}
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
  const seen = useRef<Set<string>>(new Set());
  const { t } = useTranslation();

  // load lists the leftovers again. Choices made for listed entries stay;
  // a new entry is chosen unless it holds imported files that were not
  // made the web root: those may still be waiting for it.
  const load = useCallback(async () => {
    try {
      const l = await listLeftovers(site);
      const before = seen.current;
      seen.current = new Set(l.map((i) => i.path));
      setItems(l);
      setChosen((cur) => new Set(l.filter((i) => (before.has(i.path) ? cur.has(i.path) : i.kind !== "import")).map((i) => i.path)));
      setError("");
      return true;
    } catch (err) {
      setError(migrationMessage(err));
      return false;
    }
  }, [site]);

  useEffect(() => {
    void load();
  }, [load]);

  // Steps on this page that leave something in the home say so.
  useEffect(() => {
    const on = (e: Event) => {
      if ((e as CustomEvent<string>).detail === site) void load();
    };
    window.addEventListener(leftoversEvent, on);
    return () => window.removeEventListener(leftoversEvent, on);
  }, [load, site]);

  // The list may be older than the last step, in another tab too: it is
  // read again before the removal is confirmed, so all of it is shown.
  async function openConfirm() {
    setBusy(true);
    const ok = await load();
    setBusy(false);
    if (ok) setConfirm(true);
  }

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
                  <input type="checkbox" aria-label={i.path} aria-describedby={`leftover-${i.path.replace(/[^a-z0-9]/gi, "-")}`} checked={chosen.has(i.path)} onChange={(e) => toggle(i.path, e.target.checked)} disabled={confirm} />
                  <span className="ui-stack-tight">
                    <code className="ui-break">{i.path}</code>
                    <span className="ui-hint" id={`leftover-${i.path.replace(/[^a-z0-9]/gi, "-")}`}>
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
              <Button variant="danger" disabled={busy || chosen.size === 0} onClick={() => void openConfirm()}>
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
