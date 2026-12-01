// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { getPHPOnDemand, phpMessage, setPHPOnDemand } from "./php";
import { AppliesAtOnce, Card, Notice, Switch } from "./ui";

// PHPOnDemandCard is the server's switch for PHP started on demand
// (ADR-0085): each site's PHP starts on its first request and stops after
// 15 minutes without requests. Off by default.
export function PHPOnDemandCard() {
  const { t } = useTranslation();
  const [on, setOn] = useState<boolean | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState("");

  useEffect(() => {
    getPHPOnDemand()
      .then((s) => setOn(s.onDemand))
      .catch((err: unknown) => setError(phpMessage(err)));
  }, []);

  const toggle = async (next: boolean) => {
    setBusy(true);
    setError("");
    setDone("");
    try {
      const s = await setPHPOnDemand(next);
      setOn(s.onDemand);
      setDone(t(s.onDemand ? "server.runtimes.php.onDemand.on" : "server.runtimes.php.onDemand.off"));
    } catch (err) {
      setError(phpMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card title={t("server.runtimes.php.onDemand.title")} actions={<AppliesAtOnce />}>
      <div className="ui-stack">
        {on !== null && (
          <Switch checked={on} disabled={busy} onChange={(next) => void toggle(next)} hint={t("server.runtimes.php.onDemand.hint")}>
            {t("server.runtimes.php.onDemand.switch")}
          </Switch>
        )}
        {busy && (
          <p className="ui-hint" aria-busy="true">
            {t("server.runtimes.php.onDemand.busy")}
          </p>
        )}
        {error && <Notice tone="err" title={error} />}
        {done && <Notice tone="ok" title={done} />}
      </div>
    </Card>
  );
}
