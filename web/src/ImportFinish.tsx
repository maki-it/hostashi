// SPDX-License-Identifier: AGPL-3.0-or-later

// The last step of a CloudPanel import of one site: remove what the
// import left in the site's home.

import { useCallback, useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { formatBytes, formatCount } from "./format";
import { listLeftovers, migrationMessage, removeLeftovers, type Leftover } from "./cloudpanel";
import { Button, Field, Notice } from "./ui";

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
      // Imported files that were not made the web root may still be
      // waiting for it: they are offered, but not chosen.
      setChosen(new Set(l.filter((i) => i.kind !== "import").map((i) => i.path)));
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
