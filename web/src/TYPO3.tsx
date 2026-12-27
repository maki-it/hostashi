// SPDX-License-Identifier: AGPL-3.0-or-later

import { useCallback, useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { formatDate } from "./format";
import { siteMessage, type Site } from "./sites";
import { flushTYPO3Caches, getTYPO3, setTYPO3BackendLock, setTYPO3Scheduler, type TYPO3Release, type TYPO3Status, type TYPO3Task } from "./typo3";
import { AppliesAtOnce, Badge, Button, Card, Notice, RelTime, Switch } from "./ui";

// How often the page asks for the state of a running task.
const pollMs = 2000;

// The support dates of get.typo3.org are days in Germany.
const day = (iso: string) => formatDate(new Date(iso), { dateStyle: "medium", timeZone: "Europe/Berlin" });

// TYPO3Tab shows the version of a site's TYPO3 and runs its few commands:
// flush the caches, run the scheduler from a cron job, lock the backend
// (ADR-0102).
export function TYPO3Tab({ site }: { site: Site }) {
  const { t } = useTranslation();
  const [status, setStatus] = useState<TYPO3Status | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // The task this page started: only its success is worth a message.
  const [mine, setMine] = useState("");

  const load = useCallback(async () => {
    try {
      setStatus(await getTYPO3(site.name));
    } catch (err) {
      setError(siteMessage(err));
    }
  }, [site.name]);

  useEffect(() => {
    void load();
  }, [load]);

  const task = status?.task;
  const running = task?.state === "running";
  useEffect(() => {
    if (!running) return;
    const id = setInterval(() => void load(), pollMs);
    return () => clearInterval(id);
  }, [running, load]);

  async function act(run: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await run();
    } catch (err) {
      setError(siteMessage(err));
    } finally {
      setBusy(false);
    }
  }
  const start = (run: () => Promise<TYPO3Task>) =>
    void act(async () => {
      const next = await run();
      setMine(next.startedAt);
      setStatus((s) => (s ? { ...s, task: next } : s));
    });

  if (!status) {
    return <Card title={t("sites.nav.tabs.typo3")}>{error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("common.status.loading")}</p>}</Card>;
  }
  if (!status.installed) {
    return (
      <Card title={t("sites.nav.tabs.typo3")}>
        <Notice tone="info" title={t("sites.typo3.missing")}>
          {t("sites.typo3.missingText")}
        </Notice>
      </Card>
    );
  }

  const locked = busy || running;
  const { release, scheduler } = status;
  // The switch shows the wanted state while its task runs.
  const backendLocked = running && task.kind !== "cache-flush" ? task.kind === "backend-lock" : status.backendLocked;

  return (
    <>
      <Card title={t("sites.nav.tabs.typo3")}>
        <div className="ui-stack">
          <div className="ui-wp-head">
            <dl className="ui-facts ui-flush">
              <dt>{t("sites.typo3.version")}</dt>
              <dd>
                {status.version ? <code>{status.version}</code> : t("sites.typo3.versionUnknown")} {status.version && release && <UpdateBadge version={status.version} release={release} />}
              </dd>
              <dt>{t("sites.typo3.mode")}</dt>
              <dd>{t(status.mode === "classic" ? "sites.typo3.classic" : "sites.typo3.composer")}</dd>
              {release && (
                <>
                  <dt>{t("sites.typo3.support")}</dt>
                  <dd>
                    {t(release.ended ? "sites.typo3.freeEnded" : "sites.typo3.freeUntil", { date: day(release.freeUntil) })}
                    {release.paidUntil && <div className="ui-hint">{t("sites.typo3.paidUntil", { date: day(release.paidUntil) })}</div>}
                  </dd>
                  <dt>{t("sites.typo3.checked")}</dt>
                  <dd>
                    <RelTime iso={release.checkedAt} />
                  </dd>
                </>
              )}
            </dl>
            <div className="ui-row">
              <Button variant="primary" disabled={locked || site.disabled} onClick={() => start(() => flushTYPO3Caches(site.name))}>
                {t("sites.typo3.flush")}
              </Button>
            </div>
          </div>
          {release?.ended && (
            <Notice tone="warn" title={t("sites.typo3.endedTitle", { version: status.version?.split(".")[0] })}>
              {t("sites.typo3.endedText")}
            </Notice>
          )}
          {status.version && !release && <Notice tone="info" title={t("sites.typo3.noRelease")} />}
          {error && <Notice tone="err" title={error} />}
          {task && <TaskNotice task={task} mine={task.startedAt === mine} />}
          <p className="ui-hint">{t(status.mode === "classic" ? "sites.typo3.updateClassic" : "sites.typo3.updateComposer")}</p>
          <p className="ui-hint">{t("sites.typo3.flushHint")}</p>
        </div>
      </Card>
      <Card title={t("sites.typo3.scheduler.title")} actions={<AppliesAtOnce />}>
        <div className="ui-stack">
          <Switch
            checked={scheduler.enabled}
            disabled={busy || site.disabled || (!scheduler.enabled && (!scheduler.installed || scheduler.ownJobId !== undefined))}
            onChange={(on) => void act(async () => setStatus(await setTYPO3Scheduler(site.name, on)))}
            hint={t("sites.typo3.scheduler.hint")}
          >
            {t("sites.typo3.scheduler.switch")}
          </Switch>
          {!scheduler.installed && <Notice tone={scheduler.enabled ? "warn" : "info"} title={t("sites.typo3.scheduler.missing")} />}
          {scheduler.enabled && scheduler.paused && <Notice tone="warn" title={t("sites.typo3.scheduler.paused")} />}
          {scheduler.ownJobId !== undefined && (
            <Notice tone={scheduler.enabled ? "warn" : "info"} title={t(scheduler.enabled ? "sites.typo3.scheduler.twice" : "sites.typo3.scheduler.own")}>
              <Trans i18nKey="sites.typo3.scheduler.ownText" components={{ a: <a href={`#/sites/${encodeURIComponent(site.name)}/cron`} /> }} />
            </Notice>
          )}
        </div>
      </Card>
      <Card title={t("sites.typo3.lock.title")} actions={<AppliesAtOnce />}>
        <div className="ui-stack">
          <Switch checked={backendLocked} disabled={locked || site.disabled} onChange={(on) => start(() => setTYPO3BackendLock(site.name, on))} hint={t("sites.typo3.lock.hint")}>
            {t("sites.typo3.lock.switch")}
          </Switch>
          {status.backendLocked && !running && <Notice tone="warn" title={t("sites.typo3.lock.locked")} />}
        </div>
      </Card>
    </>
  );
}

function UpdateBadge({ version, release }: { version: string; release: TYPO3Release }) {
  const { t } = useTranslation();
  if (release.security) return <Badge tone="err">{t("sites.typo3.securityUpdate", { version: release.latest })}</Badge>;
  if (patch(release.latest) > patch(version)) return <Badge tone="warn">{t("sites.typo3.update", { version: release.latest })}</Badge>;
  // The newest free release of an ended line is not "up to date".
  return release.ended ? null : <Badge tone="ok">{t("sites.typo3.upToDate")}</Badge>;
}

// patch orders the releases of one major version.
const patch = (v: string) => v.split(".").reduce((n, p) => n * 1000 + Number(p), 0);

// TaskNotice shows a running task, a failed one, and the end of one that
// was started here.
function TaskNotice({ task, mine }: { task: TYPO3Task; mine: boolean }) {
  const { t } = useTranslation();
  if (task.state === "running") return <Notice tone="info" title={t(`sites.typo3.running.${task.kind}`)} />;
  if (task.state === "succeeded") return mine ? <Notice tone="ok" title={t(`sites.typo3.done.${task.kind}`)} /> : null;
  return (
    <Notice tone="err" title={t(`sites.typo3.failed.${task.kind}`)}>
      {task.error && <p className="ui-flush">{t(`sites.typo3.reasons.${task.error}`)}</p>}
      <p className="ui-hint ui-flush">
        <RelTime iso={task.startedAt} />
      </p>
      {task.log && (
        <details className="ui-job-log">
          <summary>{t("sites.typo3.log")}</summary>
          <pre className="ui-code" aria-label={t("sites.typo3.logLabel")}>
            {task.log}
          </pre>
        </details>
      )}
    </Notice>
  );
}
