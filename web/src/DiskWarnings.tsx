// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { getSiteDiskWarnings, percentProblem, setSiteDiskWarnings, type PercentText, type SiteDiskWarningsSetting } from "./diskWarnings";
import { serviceMessage } from "./services";
import { Badge, Button, Card, Field, Notice } from "./ui";

const text = (w: { warning: number; critical: number; mail: number }): PercentText => ({
  warning: String(w.warning),
  critical: String(w.critical),
  mail: String(w.mail),
});

// SiteDiskWarningsCard sets when the disk space, files and databases of
// sites warn in Health and CheckMK and when they are emailed, or turns
// those warnings off (ADR-0098). One value for the server, so it lives
// under System.
export function SiteDiskWarningsCard() {
  const { t } = useTranslation();
  const [cur, setCur] = useState<SiteDiskWarningsSetting | null>(null);
  const [on, setOn] = useState(true);
  const [p, setP] = useState<PercentText>({ warning: "", critical: "", mail: "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");

  function show(v: SiteDiskWarningsSetting) {
    setCur(v);
    setOn(v.enabled);
    setP(text(v));
  }

  useEffect(() => {
    getSiteDiskWarnings()
      .then(show)
      .catch((err: unknown) => setError(serviceMessage(err)));
  }, []);

  const problem = on ? percentProblem(p) : "";
  const changed = cur !== null && (on !== cur.enabled || p.warning !== String(cur.warning) || p.critical !== String(cur.critical) || p.mail !== String(cur.mail));
  const isDefault =
    cur !== null &&
    on === cur.defaults.enabled &&
    p.warning === String(cur.defaults.warning) &&
    p.critical === String(cur.defaults.critical) &&
    p.mail === String(cur.defaults.mail);

  async function save(e: FormEvent) {
    e.preventDefault();
    if (!cur || problem || !changed) return;
    setBusy(true);
    setError("");
    setDone("");
    try {
      // Turned off with numbers that do not fit, the stored ones stay.
      const keep = percentProblem(p) !== "";
      const v = await setSiteDiskWarnings(
        keep
          ? { enabled: on, warning: cur.warning, critical: cur.critical, mail: cur.mail }
          : { enabled: on, warning: Number(p.warning), critical: Number(p.critical), mail: Number(p.mail) },
      );
      show(v);
      setDone(v.enabled ? t("server.diskWarnings.done.on", { warning: v.warning, critical: v.critical, mail: v.mail }) : t("server.diskWarnings.done.off"));
    } catch (err) {
      setError(serviceMessage(err));
    } finally {
      setBusy(false);
    }
  }

  function reset() {
    if (!cur) return;
    setOn(cur.defaults.enabled);
    setP(text(cur.defaults));
    setDone("");
  }

  const field = (k: keyof PercentText, label: string, hint: string) => (
    <Field label={label} hint={hint}>
      <input
        className="ui-input ui-input-num"
        inputMode="numeric"
        value={p[k]}
        disabled={!on}
        onChange={(e) => setP({ ...p, [k]: e.target.value })}
        aria-invalid={problem !== "" || undefined}
      />
    </Field>
  );

  return (
    <Card
      title={t("server.diskWarnings.title")}
      actions={cur === null ? undefined : cur.enabled ? <Badge tone="ok">{t("server.diskWarnings.badge.on")}</Badge> : <Badge tone="off">{t("server.diskWarnings.badge.off")}</Badge>}
    >
      <form className="ui-stack" onSubmit={save} noValidate>
        <p className="ui-hint">{t("server.diskWarnings.intro")}</p>
        {cur === null && !error && <p aria-busy="true">{t("server.diskWarnings.loading")}</p>}
        {cur !== null && (
          <>
            <label className="ui-check">
              <input type="checkbox" checked={on} onChange={(e) => setOn(e.target.checked)} />
              {t("server.diskWarnings.enabled")}
            </label>
            {!on && <Notice tone="warn" title={t("server.diskWarnings.offNotice")} />}
            <div className="ui-row">
              {field("warning", t("server.diskWarnings.warning"), t("server.diskWarnings.warningHint"))}
              {field("critical", t("server.diskWarnings.critical"), t("server.diskWarnings.criticalHint"))}
              {field("mail", t("server.diskWarnings.mail"), t("server.diskWarnings.mailHint"))}
            </div>
            {problem && <p className="ui-error">{t(`server.diskWarnings.problem.${problem}`)}</p>}
            <p className="ui-hint">{t("server.diskWarnings.scope")}</p>
            <div className="ui-row">
              <Button type="submit" variant="primary" disabled={busy || !!problem || !changed}>
                {busy ? t("common.status.saving") : t("server.diskWarnings.save")}
              </Button>
              <Button disabled={busy || isDefault} onClick={reset}>
                {t("server.diskWarnings.reset")}
              </Button>
            </div>
          </>
        )}
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}
      </form>
    </Card>
  );
}
