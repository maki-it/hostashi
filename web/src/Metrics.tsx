// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { docsUrl } from "./i18n";
import { getMetricsSetting, metricsUrl, setMetricsSetting } from "./metrics";
import { formatHash } from "./routes";
import { serviceMessage } from "./services";
import { Badge, Card, CopyValue, Notice, Switch } from "./ui";

// MetricsCard switches the Prometheus endpoint on and off (ADR-0022). It
// lives under System, as it is one value for the panel.
export function MetricsCard({ origin = window.location.origin }: { origin?: string }) {
  const { t } = useTranslation();
  const [on, setOn] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");

  useEffect(() => {
    getMetricsSetting()
      .then((s) => setOn(s.enabled))
      .catch((err: unknown) => setError(serviceMessage(err)));
  }, []);

  async function toggle(next: boolean) {
    setBusy(true);
    setError("");
    setDone("");
    try {
      const s = await setMetricsSetting(next);
      setOn(s.enabled);
      setDone(s.enabled ? t("metrics.done.on") : t("metrics.done.off"));
    } catch (err) {
      setError(serviceMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const url = metricsUrl(origin);

  return (
    <Card
      title={t("metrics.title")}
      actions={on === null ? undefined : on ? <Badge tone="ok">{t("metrics.badge.on")}</Badge> : <Badge tone="off">{t("metrics.badge.off")}</Badge>}
    >
      <div className="ui-stack">
        <p className="ui-hint">{t("metrics.intro")}</p>
        {on === null && !error && <p aria-busy="true">{t("metrics.loading")}</p>}
        {on !== null && (
          <Switch checked={on} disabled={busy} hint={on ? t("metrics.hintOn") : t("metrics.hintOff")} onChange={(v) => void toggle(v)}>
            {t("metrics.switch")}
          </Switch>
        )}
        {on && (
          <dl className="ui-facts">
            <dt>{t("metrics.url")}</dt>
            <dd>
              <CopyValue value={url} label={t("metrics.copyUrl")} icon />
            </dd>
            <dt>{t("metrics.access")}</dt>
            <dd>
              <Trans i18nKey="metrics.accessText" components={{ code: <code />, a: <a href={formatHash({ page: "account" })} /> }} />
            </dd>
          </dl>
        )}
        <p className="ui-hint">
          <Trans
            i18nKey="metrics.more"
            components={{ code: <code />, a: <a href={docsUrl("Metrics/")} target="_blank" rel="noopener noreferrer" /> }}
          />
        </p>
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}
      </div>
    </Card>
  );
}
