// SPDX-License-Identifier: AGPL-3.0-or-later

import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import { cardId, CloseButton } from "./SiteStatus";
import { formatBytes, formatCount, formatDateTime } from "./format";
import { ApiError } from "./api";
import { cancelMove, getMove, moveShownFor, moveSite, type Move } from "./moves";
import { hasAccount, listPools, poolNote, siteMessage, siteType, type Pool, type Site } from "./sites";
import { Badge, Button, Card, Field, Notice } from "./ui";

/** canMove: sites with a home can move to another pool (ADR-0082). */
export const canMove = (site: Site) => site.state === "active" && hasAccount(site) && !["redirect", "proxy"].includes(siteType(site));

/**
 * useMove loads the site's last move and polls while it runs. onEnded runs
 * when a move this page saw running ended, so the page can show the new
 * pool. null: never moved; undefined: not loaded yet.
 */
export function useMove(site: string, onEnded: () => void): { move: Move | null | undefined; reload: () => void } {
  const [move, setMove] = useState<Move | null | undefined>(undefined);
  const load = useCallback(() => {
    getMove(site)
      .then(setMove)
      .catch(() => setMove(null));
  }, [site]);

  useEffect(() => {
    setMove(undefined);
    load();
  }, [load]);

  const running = move?.running === true;
  useEffect(() => {
    if (!running) return;
    const t = setInterval(load, 3000);
    return () => clearInterval(t);
  }, [running, load]);

  // The site list knows the new pool once the move ended.
  const wasRunning = useRef(false);
  useEffect(() => {
    if (wasRunning.current && !running) onEnded();
    wasRunning.current = running;
  }, [running, onEnded]);

  return { move, reload: load };
}

/** MoveBadge marks a running move in the page head. */
export function MoveBadge({ move }: { move: Move | null | undefined }) {
  const { t } = useTranslation();
  if (!move?.running) return null;
  return <Badge tone="warn">{t("sites.move.badge", { pool: move.toPool })}</Badge>;
}

// MoveCard starts a move of the site's files to another pool. It stops
// the site for the final pass, so it asks for the site's name.
export function MoveCard({ site, onStarted, onClose }: { site: Site; onStarted: () => void; onClose: () => void }) {
  const { t } = useTranslation();
  const [pools, setPools] = useState<Pool[] | null>(null);
  const [pool, setPool] = useState("");
  const [typed, setTyped] = useState("");
  const [noQuota, setNoQuota] = useState(false);
  const [allowNoQuota, setAllowNoQuota] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    listPools()
      .then((ps) => {
        const others = ps.filter((p) => p.name !== site.pool && p.available);
        setPools(others);
        setPool((cur) => cur || (others[0]?.name ?? ""));
      })
      .catch((err: unknown) => {
        setPools([]);
        setError(siteMessage(err));
      });
  }, [site.pool]);

  const target = pools?.find((p) => p.name === pool);
  const note = target ? poolNote(target) : "";

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await moveSite(site.name, pool, allowNoQuota);
      onStarted();
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.code === "no_quota") setNoQuota(true);
      setError(siteMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={t("sites.move.title")} id={cardId(site.name, "move")} actions={<CloseButton onClose={onClose} />}>
      <div className="ui-stack">
        <p className="ui-flush">
          <Trans i18nKey="sites.move.intro" values={{ pool: site.pool }} components={{ code: <code /> }} />
        </p>
        <ol className="ui-flush">
          <li>{t("sites.move.howCopy")}</li>
          <li>{t("sites.move.howFinal")}</li>
          <li>{t("sites.move.howKeep")}</li>
        </ol>
        {pools === null ? (
          <p aria-busy="true">{t("sites.move.loadingPools")}</p>
        ) : pools.length === 0 ? (
          !error && <Notice tone="info" title={t("sites.move.noOtherPool")} />
        ) : (
          <form className="ui-stack" onSubmit={(e) => void submit(e)} noValidate data-unsaved="ignore">
            <div className="ui-narrow ui-stack">
              <Field label={t("sites.move.target")}>
                <select
                  className="ui-select"
                  value={pool}
                  onChange={(e) => {
                    setPool(e.target.value);
                    setNoQuota(false);
                    setAllowNoQuota(false);
                  }}
                >
                  {pools.map((p) => (
                    <option key={p.name} value={p.name}>
                      {p.freeBytes !== undefined ? t("sites.move.poolFree", { pool: p.name, free: formatBytes(p.freeBytes) }) : p.name}
                    </option>
                  ))}
                </select>
              </Field>
            </div>
            {note && <Notice tone="warn" title={note} />}
            {noQuota && (
              <label className="ui-check ui-check-hint">
                <input type="checkbox" checked={allowNoQuota} onChange={(e) => setAllowNoQuota(e.target.checked)} />
                <span>
                  {t("sites.move.allowNoQuota")}
                  <span className="ui-hint ui-flush">{t("sites.move.allowNoQuotaHint", { pool })}</span>
                </span>
              </label>
            )}
            <div className="ui-narrow">
              <Field
                label={<Trans i18nKey="sites.confirm.type" values={{ name: site.name }} components={{ code: <code className="ui-confirm-phrase" /> }} />}
                hint={t("sites.move.confirmHint")}
              >
                <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
              </Field>
            </div>
            {error && <Notice tone="err" title={error} />}
            <div className="ui-row">
              <Button type="submit" variant="primary" disabled={busy || typed !== site.name || !pool || (noQuota && !allowNoQuota)}>
                {busy ? t("sites.move.starting") : t("sites.move.submit", { pool })}
              </Button>
              <Button disabled={busy} onClick={onClose}>
                {t("common.actions.cancel")}
              </Button>
            </div>
          </form>
        )}
      </div>
    </Card>
  );
}

// The steps of a move as the card lists them, and the phases of each.
const moveSteps = [
  { key: "stepCopy", phases: ["copying"] },
  { key: "stepFinal", phases: ["stopping", "syncing"] },
  { key: "stepSwitch", phases: ["switching"] },
  { key: "stepStart", phases: ["starting", "retiring"] },
] as const;

const stepOf = (m: Move) => (m.phase === "done" ? moveSteps.length : moveSteps.findIndex((s) => (s.phases as readonly string[]).includes(m.phase)));

/** moveShown: a running move, or one that ended while its old copy is kept. */
export const moveShown = (m: Move | null | undefined, now = Date.now()): m is Move =>
  !!m && (m.running || (!!m.finishedAt && now - new Date(m.finishedAt).getTime() < moveShownFor));

// MoveStatusCard shows how far a move is, lets an admin cancel it before
// the switch, and says how the last one ended.
export function MoveStatusCard({ site, move, admin, onChange }: { site: Site; move: Move; admin: boolean; onChange: () => void }) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const step = stepOf(move);
  const undoing = ["aborting", "reverting", "resuming"].includes(move.phase);
  const cancelable = admin && move.running && !move.cancelRequested && step >= 0 && step < 2;
  const values = { from: move.fromPool, to: move.toPool, date: formatDateTime(new Date(move.startedAt)) };

  async function cancel() {
    setBusy(true);
    setError("");
    try {
      await cancelMove(site.name);
      onChange();
    } catch (err) {
      setError(siteMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={t("sites.move.statusTitle")} actions={move.running && <Badge tone="warn">{t("sites.move.running")}</Badge>}>
      <div className="ui-stack" aria-live="polite">
        <p className="ui-flush">
          <Trans i18nKey="sites.move.fromTo" values={values} components={{ code: <code /> }} />
        </p>
        {move.running && !undoing && (
          <ul className="ui-flush" aria-label={t("sites.move.progress")}>
            {moveSteps.map((s, i) => (
              <li key={s.key} aria-current={i === step ? "step" : undefined}>
                {i < step ? "✓" : i === step ? "…" : "○"} {t(`sites.move.${s.key}`)}
              </li>
            ))}
          </ul>
        )}
        {move.running && move.pass && (
          <p className="ui-hint ui-flush">
            {t(move.pass.final ? "sites.move.soFarFinal" : "sites.move.soFar", { files: formatCount(move.pass.files), bytes: formatBytes(move.pass.bytes) })}
          </p>
        )}
        {move.stopped && <Notice tone="warn" title={t("sites.move.stopped")} />}
        {undoing && move.running && <Notice tone="warn" title={t(move.phase === "aborting" ? "sites.move.aborting" : "sites.move.reverting")} />}
        {move.cancelRequested && move.running && !undoing && <Notice tone="info" title={t("sites.move.cancelRequested")} />}
        {move.phase === "done" && (
          <Notice tone="ok" title={t("sites.move.done", { pool: move.toPool })}>
            {move.oldCopy && (
              <Trans
                i18nKey="sites.move.oldCopy"
                values={{ pool: move.fromPool, name: move.oldCopy, date: move.finishedAt ? formatDateTime(new Date(new Date(move.finishedAt).getTime() + moveShownFor)) : "" }}
                components={{ code: <code /> }}
              />
            )}
          </Notice>
        )}
        {move.phase === "failed" && (
          <Notice tone="err" title={t("sites.move.failed", { pool: move.fromPool })}>
            {move.error}
          </Notice>
        )}
        {move.phase === "canceled" && <Notice tone="info" title={t("sites.move.canceled", { pool: move.fromPool })} />}
        {error && <Notice tone="err" title={error} />}
        {cancelable && (
          <div className="ui-row">
            <Button disabled={busy} onClick={() => void cancel()}>
              {t("sites.move.cancel")}
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
