// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { ApiError } from "./api";
import type { Site } from "./sites";
import { AppliesAtOnce, Badge, Card, Notice, Switch } from "./ui";
import { setWordPressCron, wordPressMessage, type WordPressCron } from "./wordpress";

// How often, and how many times, the card reads the state again after a
// change: a task changes wp-config.php, then the panel's cron job follows.
const pollMs = 3000;
const maxPolls = 40;

// WordPressCronCard switches WordPress's scheduled events from WP-Cron,
// which runs on page views, to a cron job of the panel (ADR-0080 part 3).
export function WordPressCronCard({ site, cron, reload }: { site: Site; cron: WordPressCron; reload: () => Promise<void> }) {
  const { t } = useTranslation();
  const [want, setWant] = useState<boolean | null>(null);
  const [polls, setPolls] = useState(0);
  const [error, setError] = useState("");

  // Wait until the state shows the change.
  const waiting = want !== null && (cron.enabled !== want || Boolean(cron.jobId) !== want);
  useEffect(() => {
    if (!waiting) {
      if (want !== null) setWant(null);
      return;
    }
    if (polls >= maxPolls) {
      setWant(null);
      setError(t("sites.wordpress.cron.slow"));
      return;
    }
    const id = setTimeout(() => {
      setPolls((n) => n + 1);
      void reload();
    }, pollMs);
    return () => clearTimeout(id);
  }, [waiting, want, polls, reload, t]);

  async function toggle(on: boolean) {
    setError("");
    try {
      await setWordPressCron(site.name, on);
      setPolls(0);
      setWant(on);
    } catch (err) {
      setError(err instanceof ApiError && err.code === "wordpress_busy" ? t("sites.wordpress.overview.errors.wordpress_busy") : wordPressMessage(err));
    }
  }

  const on = want ?? cron.enabled;

  return (
    <Card title={t("sites.wordpress.cron.title")} actions={<AppliesAtOnce />}>
      <div className="ui-stack">
        <p className="ui-row">
          {waiting ? (
            <Badge tone="off">{t("sites.wordpress.cron.changing")}</Badge>
          ) : cron.enabled && cron.paused ? (
            <Badge tone="warn">{t("sites.wordpress.cron.paused")}</Badge>
          ) : cron.enabled ? (
            <Badge tone="ok">{t("sites.wordpress.cron.on")}</Badge>
          ) : (
            <Badge tone="off">{t("sites.wordpress.cron.off")}</Badge>
          )}
        </p>
        <Switch checked={on} disabled={waiting || site.disabled} onChange={(v) => void toggle(v)} hint={t("sites.wordpress.cron.hint")}>
          {t("sites.wordpress.cron.switch")}
        </Switch>
        {cron.enabled && cron.paused && !waiting && <Notice tone="warn" title={t("sites.wordpress.cron.pausedText")} />}
        {error && <Notice tone="err" title={error} />}
      </div>
    </Card>
  );
}
