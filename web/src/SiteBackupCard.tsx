// SPDX-License-Identifier: AGPL-3.0-or-later

import { useEffect, useRef, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { backupMessage, getSiteRun, poll, runSiteBackup, type SiteBackups, type SiteRun } from "./backups";
import { formatHash } from "./routes";
import { cardId, CloseButton } from "./SiteStatus";
import type { Site } from "./sites";
import { Card, Notice } from "./ui";

/**
 * canBackUp reports whether a site can be backed up now (ADR-0008 addendum
 * 1): backups are set up and the site is not left out of them (ADR-0084).
 */
export const canBackUp = (b: SiteBackups | null | undefined) => !!b?.state?.ready && !b.excluded;

/**
 * SiteBackupCard is the overview card the Actions menu opens with "Back up
 * now": it starts a backup of the site at once and follows it until it
 * ends. The panel refuses a second backup within 30 minutes for every role
 * but admin; that answer shows as the error.
 */
export function SiteBackupCard({ site, onClose }: { site: Site; onClose: () => void }) {
  const { t } = useTranslation();
  const [run, setRun] = useState<SiteRun | null>(null);
  const [error, setError] = useState("");
  // One backup per opening of the card, also when React runs the effect
  // twice; live stays apart from it so the second run still gets the answer.
  const started = useRef(false);
  const live = useRef(true);

  useEffect(() => {
    live.current = true;
    return () => {
      live.current = false;
    };
  }, []);

  useEffect(() => {
    if (started.current) return;
    started.current = true;
    void (async () => {
      try {
        const r = await runSiteBackup(site.name);
        if (live.current) setRun(r);
        const end = await poll(() => getSiteRun(r.id), (x) => x.state === "done" || x.state === "failed");
        if (live.current) setRun(end);
      } catch (err) {
        if (live.current) setError(backupMessage(err));
      }
    })();
  }, [site.name]);

  const busy = !error && (run === null || run.state === "queued" || run.state === "running");
  const href = formatHash({ page: "backups", query: new URLSearchParams({ site: site.name }) });
  return (
    <Card title={t("sites.backupNow.title", { site: site.name })} id={cardId(site.name, "backup")} actions={<CloseButton onClose={onClose} />}>
      <div className="ui-card-body ui-stack" aria-live="polite">
        {busy && <p className="ui-flush" aria-busy="true">{t("backups.siteRun.inProgress", { site: site.name })}</p>}
        {error && <Notice tone="err" title={error} />}
        {run?.state === "done" && <Notice tone="ok" title={t("sites.backupNow.done", { site: site.name })} />}
        {run?.state === "failed" && (
          <Notice tone="err" title={t("backups.siteRun.failed", { error: run.error || run.items.find((i) => i.error)?.error || t("backups.snapshots.unknownError") })} />
        )}
        <p className="ui-hint ui-flush">
          <Trans i18nKey="sites.backupNow.hint" components={{ a: <a href={href} /> }} />
        </p>
      </div>
    </Card>
  );
}
