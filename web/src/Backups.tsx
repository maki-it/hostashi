// SPDX-License-Identifier: AGPL-3.0-or-later

import { ArrowCounterClockwise, CheckCircle, Circle, ClockCounterClockwise, CloudArrowUp, XCircle } from "@phosphor-icons/react";
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import {
  backupMessage,
  confirmHostKey,
  createDatabase,
  deletedSnapshots,
  excludeSite,
  exclusionOf,
  includeSite,
  getBackups,
  getImport,
  getRestore,
  getSiteRun,
  groupBackups,
  restoreParts,
  type Backup,
  runSiteBackup,
  type SiteRun,
  everyText,
  importDump,
  intervals,
  isS3,
  overdueHours,
  keepBackups,
  listDeleted,
  markRemoval,
  listSites,
  poll,
  runBackup,
  saveSettings,
  scanHostKey,
  siteBackups,
  siteSnapshots,
  startDeletedRestore,
  startRestore,
  type BackupInfo,
  type DeletedSite,
  type Exclusion,
  type Restore,
  type RestorePart,
  type Settings,
  type Site,
  type Snapshot,
  type Target,
} from "./backups";
import { presetOf, S3Fields, s3Form, s3Target, TestConnection, type Preset, type S3Form } from "./BackupS3";
import { isPostgres, listServers, type DBServer } from "./databases";
import { formatBytes, formatCount } from "./format";
import i18n from "./i18n";
import { formatHash } from "./routes";
import { Badge, Button, Card, CodeBlock, CopyButton, exactTime, Field, IconButton, Notice, PageHead, RelTime, RowActions, Table, tabPanelProps, Tabs, type Column, type Sort, type Tone } from "./ui";

type QueryProps = {
  /** The address query: site (snapshots of that site) or deleted (of a deleted site), sort, dir. */
  query: URLSearchParams;
  /** Replaces the query in the address without a new history entry. */
  onQuery: (q: URLSearchParams) => void;
};

type BackupTab = "status" | "config";

// Backups is the backup page (ADR-0037): "Back up now", then two tabs: the
// status and the snapshots of a site in a table with restore, and target,
// schedule and host key. Before the first setup, status and setup only.
export function Backups({ query, onQuery, role = "admin" }: QueryProps & { role?: string }) {
  if (role !== "admin") return <SiteBackups query={query} onQuery={onQuery} role={role} />;
  return <ServerBackups query={query} onQuery={onQuery} />;
}

// SiteBackups is the page for everyone but admins (ADR-0088): the snapshots
// of the sites they reach, to restore. Managers and agencies may also leave
// a site out of the backups; the target and the schedule stay with admins.
function SiteBackups({ query, onQuery, role }: QueryProps & { role: string }) {
  const { t } = useTranslation();
  return (
    <>
      <PageHead title={t("backups.title")} description={t("backups.siteDescription")} />
      <SnapshotsCard query={query} onQuery={onQuery} info={null} canExclude={role === "manager" || role === "agency"} onExcluded={() => undefined} />
    </>
  );
}

function ServerBackups({ query, onQuery }: QueryProps) {
  const { t } = useTranslation();
  const [info, setInfo] = useState<BackupInfo | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");

  const load = useCallback(async () => {
    try {
      setInfo(await getBackups());
      setError("");
    } catch (err) {
      setError(backupMessage(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  // Once set up, two tabs (Kim, 2026-11-29): status and snapshots, and
  // the configuration. The tab is part of the address (?tab=config).
  const tab: BackupTab = query.get("tab") === "config" ? "config" : "status";
  const backupTabs = [
    { id: "status", label: t("backups.tabs.status") },
    { id: "config", label: t("backups.tabs.config") },
  ] as const;

  async function run() {
    setBusy(true);
    setError("");
    setNote("");
    try {
      await runBackup();
      setNote(t("backups.started"));
      await load();
    } catch (err) {
      setError(backupMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHead
        title={t("backups.title")}
        description={t("backups.description")}
        actions={
          info?.ready && (
            <Button variant="primary" icon={<CloudArrowUp size={16} aria-hidden="true" />} disabled={busy || info.status.running} onClick={() => void run()}>
              {t("backups.backUpNow")}
            </Button>
          )
        }
      />
      {error && <Notice tone="err" title={error} />}
      {note && <Notice tone="info" title={note} />}
      {!info ? (
        !error && <p aria-busy="true">{t("common.status.loading")}</p>
      ) : !info.ready ? (
        // Before the first setup there is nothing to see but the setup.
        <>
          <StatusCard info={info} />
          <TargetCard info={info} onSaved={setInfo} />
          {info.settings.target && !isS3(info.settings.target) && <HostKeyCard info={info} onConfirmed={setInfo} />}
        </>
      ) : (
        <>
          <Tabs
            label={t("backups.title")}
            tabs={backupTabs}
            active={tab}
            onChange={(id) => {
              const next = new URLSearchParams(query);
              if (id === "config") next.set("tab", id);
              else next.delete("tab");
              onQuery(next);
            }}
            idPrefix="backups"
          />
          <div {...tabPanelProps("backups", tab)} className="ui-stack">
            {tab === "status" && (
              <>
                <StatusCard info={info} />
                <SnapshotsCard query={query} onQuery={onQuery} info={info} canExclude onExcluded={(excluded) => setInfo({ ...info, excluded })} />
              </>
            )}
            {/* The settings stay mounted on the other tab: unsaved changes are kept. */}
            <div className="ui-stack" hidden={tab !== "config"}>
              <TargetCard info={info} onSaved={setInfo} />
              {info.settings.target && !isS3(info.settings.target) && <HostKeyCard info={info} onConfirmed={setInfo} />}
            </div>
          </div>
        </>
      )}
    </>
  );
}

function statusOf(info: BackupInfo): { tone: Tone; word: string; summary: ReactNode } {
  const t = i18n.t;
  const st = info.status;
  if (!info.ready) return { tone: "off", word: t("backups.status.notSetUp"), summary: t("backups.status.notSetUpText") };
  if (st.running) return { tone: "warn", word: t("backups.status.running"), summary: t("backups.status.runningText") };
  if (!st.started) return { tone: "off", word: t("backups.status.none"), summary: t("backups.status.noneText") };
  if (info.overdue) {
    const h = info.settings.intervalHours;
    return {
      tone: "warn",
      word: t("backups.status.overdue"),
      summary: <Trans i18nKey="backups.status.overdueText" values={{ hours: overdueHours(h), every: everyText(h) }} components={{ code: <code /> }} />,
    };
  }
  if (st.ok) return { tone: "ok", word: t("backups.status.ok"), summary: t("backups.status.okText") };
  return { tone: "err", word: t("backups.status.failed"), summary: st.error ? t("backups.status.failedWith", { error: st.error }) : t("backups.status.failedText") };
}

const timeOrNever = (t?: string) => (t ? <RelTime iso={t} /> : i18n.t("backups.status.never"));

// kindLabel names what a failed item of a run backed up.
const kindLabel = (kind: string) => (kind === "files" || kind === "db" || kind === "panel" ? i18n.t(`backups.status.kinds.${kind}`) : kind);

function StatusCard({ info }: { info: BackupInfo }) {
  const { t } = useTranslation();
  const st = info.status;
  const failed = st.items.filter((i) => i.error);
  const s = statusOf(info);

  return (
    <Card title={t("backups.status.title")} actions={<Badge tone={s.tone}>{s.word}</Badge>}>
      <div className="ui-stack">
        <p className="ui-flush">{s.summary}</p>
        {st.started && (
          <dl className="ui-facts">
            <dt>{t("backups.status.lastRun")}</dt>
            <dd>{timeOrNever(st.started)}</dd>
            <dt>{t("backups.status.finished")}</dt>
            <dd>{timeOrNever(st.finished)}</dd>
            <dt>{t("backups.status.lastCheck")}</dt>
            <dd>{timeOrNever(st.lastCheck)}</dd>
            <dt>{t("backups.status.lastDataCheck")}</dt>
            <dd>{timeOrNever(st.lastReadCheck)}</dd>
          </dl>
        )}
        {failed.length > 0 && (
          <ul className="ui-error ui-flush">
            {failed.map((i) => (
              <li key={i.kind + (i.site ?? "") + (i.database ?? "")}>
                {kindLabel(i.kind)} {i.site ?? ""} {i.database ?? ""}: {i.error}
              </li>
            ))}
          </ul>
        )}
        {!st.maintenanceOk && st.maintenance && <p className="ui-error ui-flush">{t("backups.status.maintenance", { error: st.maintenance })}</p>}
        {st.removed && st.removed.length > 0 && (
          <ul className="ui-flush">
            {st.removed.map((x) => (
              <li key={x.site}>
                <Trans
                  i18nKey={x.expired ? "backups.status.removedExpired" : "backups.status.removed"}
                  count={x.snapshots}
                  values={{ count: x.snapshots, site: x.site }}
                  components={{ code: <code /> }}
                />
              </li>
            ))}
          </ul>
        )}
        {st.removeError && <p className="ui-error ui-flush">{t("backups.status.removeFailed", { error: st.removeError })}</p>}
        {info.excluded && info.excluded.length > 0 && (
          <p className="ui-flush">
            {t("backups.status.excluded", { count: info.excluded.length })}{" "}
            {info.excluded.map((x, i) => (
              <span key={x.site}>
                {i > 0 && ", "}
                <a href={formatHash({ page: "backups", query: new URLSearchParams({ site: x.site }) })}>
                  <code>{x.site}</code>
                </a>
              </span>
            ))}
          </p>
        )}
      </div>
    </Card>
  );
}

// A Hetzner Storage Box serves SFTP on port 23 and has its own key setup;
// the form only adds hints for it, the target itself stays plain SFTP.
const isStorageBox = (host: string) => /\.your-storagebox\.de$/.test(host.trim().toLowerCase());

function num(v: string, fallback: number) {
  const n = Number.parseInt(v, 10);
  return Number.isNaN(n) ? fallback : n;
}

// targetKey names the repository a target points at: a new key means a
// new, empty repository (ADR-0081, recommendation 9).
function targetKey(t?: Target) {
  if (!t) return "";
  if (isS3(t)) return ["s3", t.s3?.endpoint, t.s3?.bucket, t.s3?.prefix ?? ""].join("|");
  return ["sftp", t.user, t.host, t.port, t.path].join("|");
}

function TargetCard({ info, onSaved }: { info: BackupInfo; onSaved: (i: BackupInfo) => void }) {
  const { t } = useTranslation();
  const s = info.settings;
  const [kind, setKind] = useState<"sftp" | "s3">(isS3(s.target) ? "s3" : "sftp");
  const [s3, setS3] = useState<S3Form>(() => s3Form(s.target?.s3));
  const [preset, setPreset] = useState<Preset>(() => presetOf(s.target?.s3));
  const [typed, setTyped] = useState("");
  const [user, setUser] = useState(s.target?.user ?? "");
  const [host, setHost] = useState(s.target?.host ?? "");
  const [port, setPort] = useState(String(s.target?.port ?? 22));
  const [path, setPath] = useState(s.target?.path ?? "hostashi");
  const [hourly, setHourly] = useState(String(s.retention.hourly ?? 0));
  const [daily, setDaily] = useState(String(s.retention.daily));
  const [weekly, setWeekly] = useState(String(s.retention.weekly));
  const [monthly, setMonthly] = useState(String(s.retention.monthly));
  const [yearly, setYearly] = useState(String(s.retention.yearly ?? 0));
  const [interval, setIntervalHours] = useState(String(s.intervalHours ?? 24));
  const [start, setStart] = useState(String(s.windowStart));
  const [end, setEnd] = useState(String(s.windowEnd));
  const [parts, setParts] = useState(String(s.readParts));
  const [goneDays, setGoneDays] = useState(String(s.deletedSiteDays ?? 0));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const storageBox = isStorageBox(host);
  const savedStorageBox = isStorageBox(s.target?.host ?? "");

  const target: Target =
    kind === "s3" ? s3Target(s3) : { user: user.trim(), host: host.trim().toLowerCase(), port: num(port, 22), path: path.trim() };
  // Switching to another repository asks to type the new bucket or host
  // (ADR-0081, recommendation 9); the first target does not.
  const moving = !!s.target && targetKey(target) !== targetKey(s.target);
  const phrase = kind === "s3" ? (target.s3?.bucket ?? "") : target.host;
  const confirmed = !moving || (phrase !== "" && typed.trim() === phrase);
  // A saved target is tested as saved; a changed S3 target before saving.
  // SFTP needs its host key, so it is tested once saved and trusted.
  const unchanged = !!s.target && !moving && (kind !== "s3" || s3.secret === "");
  const testBlocked = unchanged ? (info.ready ? "" : t(isS3(s.target) ? "backups.test.needSecret" : "backups.test.needHostKey")) : kind === "s3" ? "" : t("backups.test.saveFirst");

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!confirmed) return;
    setBusy(true);
    setError("");
    setSaved(false);
    const next: Settings = {
      version: s.version,
      target,
      retention: { hourly: num(hourly, 0), daily: num(daily, 7), weekly: num(weekly, 4), monthly: num(monthly, 6), yearly: num(yearly, 0) },
      intervalHours: num(interval, 24),
      windowStart: num(start, 1),
      windowEnd: num(end, 5),
      readParts: num(parts, 12),
      deletedSiteDays: num(goneDays, 0),
    };
    try {
      onSaved(await saveSettings(next));
      setSaved(true);
      setTyped("");
      setS3((f) => ({ ...f, secret: "" }));
    } catch (err) {
      setError(backupMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={t("backups.target.title")}>
      <form className="ui-stack" onSubmit={(e) => void submit(e)}>
        <fieldset className="ui-fieldset ui-group ui-stack">
          <legend>{t("backups.target.where")}</legend>
          <div className="ui-stack-tight" role="radiogroup" aria-label={t("backups.target.kind")}>
            <label className="ui-check">
              <input type="radio" name="backup-kind" value="sftp" checked={kind === "sftp"} onChange={() => setKind("sftp")} />
              {t("backups.target.kindSftp")}
            </label>
            <label className="ui-check">
              <input type="radio" name="backup-kind" value="s3" checked={kind === "s3"} onChange={() => setKind("s3")} />
              {t("backups.target.kindS3")}
            </label>
          </div>
          {kind === "s3" ? (
            <S3Fields
              form={s3}
              onChange={setS3}
              preset={preset}
              onPreset={setPreset}
              secretSet={!!info.s3SecretSet}
              savedKeyId={isS3(s.target) ? (s.target?.s3?.accessKeyId ?? "") : ""}
            />
          ) : (
            <>
            <div className="ui-fields ui-fields-server">
              <Field label={t("backups.target.user")}>
                <input className="ui-input" value={user} onChange={(e) => setUser(e.target.value)} required placeholder={t("backups.target.userExample")} autoComplete="off" />
              </Field>
              <Field label={t("backups.target.host")} hint={t("backups.target.hostHint")}>
                <input className="ui-input" value={host} onChange={(e) => setHost(e.target.value)} required placeholder="backup.example.com" autoComplete="off" />
              </Field>
              <Field
                label={t("backups.target.port")}
                {...(storageBox && (port.trim() === "23" ? { hint: t("backups.target.portStorageBox") } : { error: t("backups.target.portStorageBoxWrong") }))}
              >
                <input className="ui-input" value={port} onChange={(e) => setPort(e.target.value)} inputMode="numeric" required />
              </Field>
            </div>
            <div className="ui-wide">
              <Field label={t("backups.target.directory")} hint={t("backups.target.directoryHint")}>
                <input className="ui-input" value={path} onChange={(e) => setPath(e.target.value)} required />
              </Field>
            </div>
            </>
          )}
          <TestConnection candidate={unchanged ? undefined : target} blocked={testBlocked} />
        </fieldset>
        <fieldset className="ui-fieldset ui-group ui-stack">
          <legend>{t("backups.target.keep")}</legend>
          <div className="ui-fields ui-fields-num">
            <Field label={t("backups.target.hourly")}>
              <input className="ui-input" value={hourly} onChange={(e) => setHourly(e.target.value)} inputMode="numeric" required />
            </Field>
            <Field label={t("backups.target.daily")}>
              <input className="ui-input" value={daily} onChange={(e) => setDaily(e.target.value)} inputMode="numeric" required />
            </Field>
            <Field label={t("backups.target.weekly")}>
              <input className="ui-input" value={weekly} onChange={(e) => setWeekly(e.target.value)} inputMode="numeric" required />
            </Field>
            <Field label={t("backups.target.monthly")}>
              <input className="ui-input" value={monthly} onChange={(e) => setMonthly(e.target.value)} inputMode="numeric" required />
            </Field>
            <Field label={t("backups.target.yearly")}>
              <input className="ui-input" value={yearly} onChange={(e) => setYearly(e.target.value)} inputMode="numeric" required />
            </Field>
          </div>
          <p className="ui-hint ui-flush">{t("backups.target.keepHint")}</p>
          <div className="ui-fields ui-fields-num">
            <Field label={t("backups.target.deletedDays")} hint={t("backups.target.deletedDaysHint")}>
              <input className="ui-input" value={goneDays} onChange={(e) => setGoneDays(e.target.value)} inputMode="numeric" required />
            </Field>
          </div>
        </fieldset>
        <fieldset className="ui-fieldset ui-group ui-stack">
          <legend>{t("backups.target.schedule")}</legend>
          <div className="ui-fields ui-fields-num">
            <Field label={t("backups.target.run")}>
              <select className="ui-select" value={interval} onChange={(e) => setIntervalHours(e.target.value)}>
                {intervals.map((h) => (
                  <option key={h} value={String(h)}>
                    {h === 24 ? t("backups.target.onceADay") : t("backups.target.every", { count: h })}
                  </option>
                ))}
              </select>
            </Field>
            {interval === "24" && (
              <>
                <Field label={t("backups.target.startFrom")}>
                  <input className="ui-input" value={start} onChange={(e) => setStart(e.target.value)} inputMode="numeric" required />
                </Field>
                <Field label={t("backups.target.startUntil")}>
                  <input className="ui-input" value={end} onChange={(e) => setEnd(e.target.value)} inputMode="numeric" required />
                </Field>
              </>
            )}
          </div>
          <p className="ui-hint ui-flush">
            {interval === "24" ? t("backups.target.windowHint") : t("backups.target.intervalHint")}
          </p>
          <div className="ui-fields ui-fields-num">
            <Field label={t("backups.target.readParts")} hint={t("backups.target.readPartsHint")}>
              <input className="ui-input" value={parts} onChange={(e) => setParts(e.target.value)} inputMode="numeric" required />
            </Field>
          </div>
        </fieldset>
        {moving && (
          <Notice tone="warn" title={t("backups.target.moveTitle")}>
            <div className="ui-stack-tight">
              <p className="ui-flush">{t("backups.target.moveText")}</p>
              <div className="ui-narrow">
                <Field
                  label={
                    <Trans
                      i18nKey={kind === "s3" ? "backups.target.moveConfirmBucket" : "backups.target.moveConfirmHost"}
                      values={{ name: phrase }}
                      components={{ code: <code className="ui-confirm-phrase" /> }}
                    />
                  }
                  {...(phrase && { actions: <CopyButton icon text={phrase} label={t("backups.target.moveCopy", { name: phrase })} /> })}
                >
                  <input className="ui-input ui-mono" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
                </Field>
              </div>
            </div>
          </Notice>
        )}
        {error && <Notice tone="err" title={error} />}
        {saved && <Notice tone="ok" title={t("backups.target.saved")} />}
        <div className="ui-row">
          <Button variant="primary" type="submit" disabled={busy || !confirmed}>
            {t("common.actions.save")}
          </Button>
        </div>
        {info.publicKey && kind === "sftp" && !isS3(s.target) && (
          <div className="ui-stack-tight">
            <p className="ui-flush">
              <Trans i18nKey="backups.target.addKey" components={{ code: <code /> }} />
              {savedStorageBox && <> {t("backups.target.addKeyStorageBox")}</>}
            </p>
            <CodeBlock label={t("backups.target.publicKey")} actions={<CopyButton icon text={info.publicKey} label={t("backups.target.copyKey")} />}>
              {info.publicKey}
            </CodeBlock>
          </div>
        )}
      </form>
    </Card>
  );
}

function HostKeyCard({ info, onConfirmed }: { info: BackupInfo; onConfirmed: (i: BackupInfo) => void }) {
  const { t } = useTranslation();
  const [scanned, setScanned] = useState<{ key: string; fingerprint: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function scan() {
    setBusy(true);
    setError("");
    try {
      setScanned(await scanHostKey());
    } catch (err) {
      setError(backupMessage(err));
    } finally {
      setBusy(false);
    }
  }

  async function confirm() {
    if (!scanned) return;
    setBusy(true);
    setError("");
    try {
      onConfirmed(await confirmHostKey(scanned.key));
      setScanned(null);
    } catch (err) {
      setError(backupMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={t("backups.hostKey.title")}>
      {info.hostKey ? (
        <p>
          <Trans i18nKey="backups.hostKey.trusted" values={{ key: info.hostKey }} components={{ code: <code /> }} />
        </p>
      ) : (
        <p>{t("backups.hostKey.unconfirmed")}</p>
      )}
      {scanned && (
        <>
          <p>
            <Trans
              i18nKey={isStorageBox(info.settings.target?.host ?? "") ? "backups.hostKey.compareStorageBox" : "backups.hostKey.compare"}
              values={{ fingerprint: scanned.fingerprint }}
              components={{ code: <code /> }}
            />
          </p>
          <Button variant="primary" disabled={busy} onClick={() => void confirm()}>
            {t("backups.hostKey.trust")}
          </Button>
        </>
      )}
      {error && <Notice tone="err" title={error} />}
      <Button disabled={busy} onClick={() => void scan()}>
        {info.hostKey ? t("backups.hostKey.checkAgain") : t("backups.hostKey.fetch")}
      </Button>
    </Card>
  );
}

const snapLabel = (s: Snapshot) => (s.kind === "db" ? i18n.t("backups.snapshots.database", { name: s.database ?? "" }) : i18n.t("backups.snapshots.files"));
// restoreWhat is the snapshot's content inside a sentence ("Restore files of …").
const restoreWhat = (s: Snapshot) =>
  s.kind === "db" ? i18n.t("backups.snapshots.restoreDatabase", { name: s.database ?? "" }) : i18n.t("backups.snapshots.restoreFiles");
// backupLabel lists a backup's content: "Files + databases blog_log, blog_wp".
const backupLabel = (b: Backup) => {
  const dbs = b.parts.filter((p) => p.kind === "db").map((p) => p.database ?? "");
  if (b.parts.length > 1 && b.parts[0]?.kind === "files") return i18n.t("backups.snapshots.contentWith", { count: dbs.length, names: dbs.join(", ") });
  return b.parts.map(snapLabel).join(", ");
};
// backupSize is the size of the backup's content, "" when unknown (made before restic 0.17).
const backupSize = (b: Backup) => (b.bytes ? formatBytes(b.bytes) : "");
// backupWhat is what a restore of these parts restores, inside a sentence.
const backupWhat = (parts: Snapshot[]) => (parts.length === 1 && parts[0] ? restoreWhat(parts[0]) : i18n.t("backups.snapshots.restoreBackup"));

// SnapshotsCard lists a site's snapshots to restore. Without info (not an
// admin) it shows only the caller's sites, no deleted ones, and reads the
// exclusion from the site's own list.
function SnapshotsCard({
  query,
  onQuery,
  info,
  canExclude,
  onExcluded,
}: QueryProps & { info: BackupInfo | null; canExclude: boolean; onExcluded: (x: Exclusion[]) => void }) {
  const { t } = useTranslation();
  const admin = info !== null;
  const [ownExclusion, setOwnExclusion] = useState<Exclusion | undefined>(undefined);
  const [sites, setSites] = useState<Site[] | null>(null);
  // Deleted sites, and earlier sites of a reused name, with snapshots
  // (ADR-0074); only administrators get the list.
  const [deleted, setDeleted] = useState<DeletedSite[]>([]);
  const [snaps, setSnaps] = useState<Snapshot[] | null>(null);
  const [error, setError] = useState("");
  // The restore under way: the backup, the parts asked for and, after a
  // restore in place, how loading each dump over its database went.
  const [active, setActive] = useState<{ backup: Backup; parts: Snapshot[]; replace: boolean; restore: Restore | null; loads?: Record<string, Load> } | null>(null);
  // The backup whose restore the user is choosing how to do.
  const [pick, setPick] = useState<Backup | null>(null);
  // An undo opens the choice for the safety backup with "replace" set.
  const [pickReplace, setPickReplace] = useState(false);
  const [restoreError, setRestoreError] = useState("");
  const [into, setInto] = useState("");

  const gone = query.get("deleted") || (sites && sites.length === 0 ? (deleted[0]?.name ?? "") : "");
  const goneInfo = deleted.find((d) => d.name === gone);
  const site = gone ? "" : query.get("site") || sites?.[0]?.name || "";
  const set = (changes: Record<string, string>) => {
    const next = new URLSearchParams(query);
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v);
      else next.delete(k);
    }
    onQuery(next);
  };

  const loadDeleted = () =>
    !admin
      ? Promise.resolve()
      : listDeleted()
      .then(setDeleted)
      .catch(() => setDeleted([]));

  useEffect(() => {
    listSites()
      .then(setSites)
      .catch((err: unknown) => setError(backupMessage(err)));
    void loadDeleted();
  }, []);

  useEffect(() => {
    if (!site && !gone) return;
    setSnaps(null);
    setActive(null);
    setPick(null);
    if (!admin && !gone) {
      siteBackups(site)
        .then((b) => {
          setSnaps(b.snapshots);
          setOwnExclusion(b.excluded);
        })
        .catch((err: unknown) => setError(backupMessage(err)));
      return;
    }
    (gone ? deletedSnapshots(gone) : siteSnapshots(site))
      .then(setSnaps)
      .catch((err: unknown) => setError(backupMessage(err)));
  }, [site, gone]);

  // An earlier site's snapshots go back into the site of that name; a
  // deleted site's into the first site until the administrator picks one.
  useEffect(() => {
    setInto(goneInfo?.earlier ? goneInfo.name : (sites?.[0]?.name ?? ""));
  }, [goneInfo, sites]);

  const reloadSnaps = () => {
    (admin ? siteSnapshots(site) : siteBackups(site).then((b) => b.snapshots)).then(setSnaps, () => undefined);
  };

  // doRestore restores parts of a backup as a copy or, with replace, in
  // place (ADR-0008 addenda 1 and 2): the restore unit takes a safety
  // snapshot of every part and swaps the files; each dump then goes over
  // its live database, one after another.
  async function doRestore(backup: Backup, parts: Snapshot[], replace = false) {
    setPick(null);
    setActive({ backup, parts, replace, restore: null });
    setRestoreError("");
    const [main, ...rest] = parts;
    if (!main) return;
    const include = rest.map((p) => p.id);
    try {
      const r = gone ? await startDeletedRestore(gone, main.id, into, include) : await startRestore(site, main.id, replace, include);
      setActive({ backup, parts, replace, restore: r });
      // Each poll shows the steps the restore unit finished.
      const end = await poll(
        async () => {
          const x = await getRestore(r.id);
          setActive({ backup, parts, replace, restore: x });
          return x;
        },
        (x) => x.state === "done" || x.state === "failed",
      );
      setActive({ backup, parts, replace, restore: end });
      if (!replace) return;
      reloadSnaps();
      if (end.state !== "done") return;
      const dbs = restoreParts(end).filter((p) => p.kind === "db");
      const loads: Record<string, Load> = {};
      for (const p of dbs) loads[p.database ?? ""] = { state: "running" };
      for (const p of dbs) {
        const database = p.database ?? "";
        setActive({ backup, parts, replace, restore: end, loads: { ...loads } });
        try {
          const job = await importDump(end.id, database, true, end.parts?.length ? database : "");
          const done = await poll(() => getImport(job.id), (j) => j.state !== "running");
          loads[database] = done.state === "failed" ? { state: "failed", error: done.error ?? t("backups.snapshots.unknownError") } : { state: "done" };
        } catch (err) {
          loads[database] = { state: "failed", error: backupMessage(err) };
        }
      }
      setActive({ backup, parts, replace, restore: end, loads: { ...loads } });
    } catch (err) {
      setActive(null);
      setRestoreError(backupMessage(err));
    }
  }

  const loading = Object.values(active?.loads ?? {}).some((l) => l.state === "running");
  // The safety backup of the restore in place just done: the group that
  // undoes it as a whole.
  const safetyIds = active?.restore?.replace ? restoreParts(active.restore).map((p) => p.safetySnapshot).filter(Boolean) : [];
  const undo = safetyIds.length > 0 && snaps ? groupBackups(snaps).find((b) => b.parts.some((p) => p.id === safetyIds[0])) : undefined;
  const startUndo = undo
    ? () => {
        setActive(null);
        setPickReplace(true);
        setPick(undo);
      }
    : undefined;
  const restoring = (active !== null && active.restore?.state !== "done" && active.restore?.state !== "failed") || loading;
  const exclusion = (name: string) => (admin ? exclusionOf(info, name) : name === site ? ownExclusion : undefined);
  const siteOption = (name: string) => (exclusion(name) ? t("backups.snapshots.excludedSite", { name }) : name);
  const columns: Column<Backup>[] = [
    {
      key: "time",
      header: t("backups.snapshots.time"),
      main: true,
      sortValue: (b) => b.time,
      cell: (b) => (
        <>
          <RelTime iso={b.time} />
          <span className="ui-phone-only ui-compact-meta">{[backupLabel(b), backupSize(b)].filter(Boolean).join(" · ")}</span>
        </>
      ),
    },
    {
      key: "kind",
      header: t("backups.snapshots.content"),
      sortValue: backupLabel,
      cell: (b) =>
        b.reason === "pre-restore" ? (
          <>
            {backupLabel(b)} <Badge tone="off">{t("backups.inPlace.safetyBadge")}</Badge>
          </>
        ) : (
          backupLabel(b)
        ),
    },
    {
      key: "size",
      header: t("backups.snapshots.size"),
      sortValue: (b) => b.bytes,
      cell: (b) => {
        const only = b.parts.length === 1 ? b.parts[0] : undefined;
        if (!b.bytes) return <span className="ui-hint">{t("backups.snapshots.sizeUnknown")}</span>;
        if (only?.kind === "files" && only.files) {
          return (
            <span
              className="ui-time"
              data-tip={t("backups.snapshots.fileCount", { count: only.files, n: formatCount(only.files) })}
              tabIndex={0}
              aria-label={`${backupSize(b)}, ${t("backups.snapshots.fileCount", { count: only.files, n: formatCount(only.files) })}`}
            >
              {backupSize(b)}
            </span>
          );
        }
        return backupSize(b);
      },
    },
    {
      key: "actions",
      header: t("backups.snapshots.actions"),
      srHeader: true,
      cell: (b) => (
        <RowActions>
          <IconButton
            label={t("backups.snapshots.restoreLabel", { what: backupWhat(b.parts), time: exactTime(new Date(b.time)) })}
            text={t("backups.snapshots.restore")}
            icon={<ClockCounterClockwise size={16} />}
            disabled={restoring || (gone !== "" && !into)}
            onClick={() => {
              if (gone && b.parts.length === 1) {
                void doRestore(b, b.parts);
                return;
              }
              setPickReplace(false);
              setPick(b);
            }}
          />
        </RowActions>
      ),
    },
  ];
  const sortKey = query.get("sort");
  const sort: Sort = sortKey ? { key: sortKey, dir: query.get("dir") === "asc" ? "asc" : "desc" } : { key: "time", dir: "desc" };
  const r = active?.restore;

  return (
    <Card title={t("backups.snapshots.title")} padded={false}>
      <div className="ui-filters">
        {sites && (sites.length > 0 || deleted.length > 0) && (
          <select
            className="ui-select"
            aria-label={t("backups.snapshots.site")}
            value={gone ? "d:" + gone : "s:" + site}
            onChange={(e) => {
              const v = e.target.value;
              set(v.startsWith("d:") ? { deleted: v.slice(2), site: "" } : { site: v.slice(2), deleted: "" });
            }}
          >
            {deleted.length === 0 ? (
              sites.map((s) => (
                <option key={s.name} value={"s:" + s.name}>
                  {siteOption(s.name)}
                </option>
              ))
            ) : (
              <>
                {sites.length > 0 && (
                  <optgroup label={t("backups.snapshots.sites")}>
                    {sites.map((s) => (
                      <option key={s.name} value={"s:" + s.name}>
                        {siteOption(s.name)}
                      </option>
                    ))}
                  </optgroup>
                )}
                <optgroup label={t("backups.snapshots.deletedSites")}>
                  {deleted.map((d) => (
                    <option key={d.name} value={"d:" + d.name}>
                      {d.earlier ? t("backups.snapshots.earlierSite", { name: d.name }) : t("backups.snapshots.deletedSite", { name: d.name })}
                    </option>
                  ))}
                </optgroup>
              </>
            )}
          </select>
        )}
        {gone && sites && sites.length > 0 && (
          <label className="ui-filter-inline">
            {t("backups.snapshots.restoreInto")}
            <select className="ui-select" value={into} disabled={goneInfo?.earlier} onChange={(e) => setInto(e.target.value)}>
              {sites.map((s) => (
                <option key={s.name} value={s.name}>
                  {s.name}
                </option>
              ))}
            </select>
          </label>
        )}
        {gone ? (
          <p className="ui-hint ui-filters-note">
            {goneInfo?.earlier ? (
              <Trans i18nKey="backups.snapshots.earlierNote" values={{ site: gone }} components={{ code: <code /> }} />
            ) : (
              <Trans i18nKey="backups.snapshots.deletedNote" values={{ site: gone }} components={{ code: <code /> }} />
            )}
          </p>
        ) : (
          <p className="ui-hint ui-filters-note">
            <Trans i18nKey="backups.snapshots.note" components={{ code: <code /> }} />
          </p>
        )}
      </div>
      {!gone && site && !exclusion(site) && (
        <BackUpSite
          key={"backup-now:" + site}
          site={site}
          onDone={reloadSnaps}
        />
      )}
      {pick && (site || gone) && (
        <div className="ui-card-body">
          <RestoreChoice
            key={pick.id + String(pickReplace)}
            site={site || into}
            backup={pick}
            copyOnly={gone !== ""}
            initialReplace={pickReplace}
            onCancel={() => setPick(null)}
            onStart={(parts, replace) => void doRestore(pick, parts, replace)}
          />
        </div>
      )}
      {(error || restoreError || active || (gone && sites?.length === 0)) && (
        <div className="ui-card-body ui-stack">
          {error && <Notice tone="err" title={error} />}
          {restoreError && <Notice tone="err" title={restoreError} />}
          {active && restoring && !hasSteps(active.parts, active.replace) && (
            <p aria-busy="true">
              {active.replace
                ? t("backups.inPlace.replacing", { what: backupWhat(active.parts) })
                : t("backups.snapshots.restoring", { what: backupWhat(active.parts) })}
            </p>
          )}
          {active && restoring && hasSteps(active.parts, active.replace) && (
            <h3 className="ui-flush">{t("backups.steps.title", { time: exactTime(new Date(active.backup.time)) })}</h3>
          )}
          {active && (restoring || r?.state === "failed") && <RestoreSteps parts={active.parts} restore={r ?? null} replace={active.replace} loads={active.loads} />}
          {r?.state === "failed" && <Notice tone="err" title={t("backups.snapshots.restoreFailed", { error: r.error ?? t("backups.snapshots.unknownError") })} />}
          {active && r?.state === "done" && r.replace && !loading && (
            <ReplacedNotice restore={r} time={active.backup.time} loads={active.loads} {...(startUndo ? { onUndo: startUndo } : {})} />
          )}
          {r?.state === "done" && !r.replace && <RestoredNotice restore={r} />}
          {r?.state === "done" &&
            !r.replace &&
            restoreParts(r)
              .filter((p) => p.kind === "db")
              .map((p) => <ImportForm key={r.id + p.database} site={r.site} restore={r} part={p} several={(r.parts?.length ?? 0) > 1} />)}
          {gone && sites && sites.length === 0 && <Notice tone="warn" title={t("backups.snapshots.createSiteFirst")} />}
        </div>
      )}
      {sites && sites.length === 0 && deleted.length === 0 ? (
        <p className="ui-empty">{t("backups.snapshots.noSites")}</p>
      ) : !snaps ? (
        !error && <p className="ui-empty" aria-busy="true">{t("common.status.loading")}</p>
      ) : (
        <Table
          label={t("backups.snapshots.tableLabel", { site: gone || site })}
          columns={columns}
          rows={groupBackups(snaps)}
          rowKey={(b) => b.id}
          sort={sort}
          onSort={(x) => set({ sort: x.key, dir: x.dir })}
          empty={t("backups.snapshots.empty")}
          compact
        />
      )}
      {goneInfo && <DeleteBackups key={"delete:" + goneInfo.name} site={goneInfo} onChange={() => void loadDeleted()} />}
      {!gone && site && canExclude && (
        <SiteExclusion
          key={"exclusion:" + site}
          site={site}
          exclusion={exclusion(site)}
          onChange={(x) => {
            setOwnExclusion(x.find((e) => e.site === site));
            onExcluded(x);
          }}
        />
      )}
      {!gone && site && !canExclude && exclusion(site) && (
        <div className="ui-card-body">
          <Notice tone="warn" title={t("backups.exclude.isExcluded")}>
            <p>
              <Trans i18nKey="backups.exclude.isExcludedText" values={{ site, since: exactTime(new Date(exclusion(site)!.since)) }} components={{ code: <code /> }} />
            </p>
          </Notice>
        </div>
      )}
    </Card>
  );
}

// BackUpSite backs up one site now (ADR-0008 addendum 1) and follows the
// job until it ends. Everyone with the site may; every role but admin
// waits 30 minutes between two backups of the same site.
function BackUpSite({ site, onDone }: { site: string; onDone: () => void }) {
  const { t } = useTranslation();
  const [run, setRun] = useState<SiteRun | null>(null);
  const [error, setError] = useState("");
  const busy = run !== null && (run.state === "queued" || run.state === "running");

  async function start() {
    setError("");
    try {
      const r = await runSiteBackup(site);
      setRun(r);
      const end = await poll(() => getSiteRun(r.id), (x) => x.state === "done" || x.state === "failed");
      setRun(end);
      if (end.state === "done") onDone();
    } catch (err) {
      setRun(null);
      setError(backupMessage(err));
    }
  }

  return (
    <div className="ui-card-body ui-stack">
      <div className="ui-list-row">
        <p className="ui-hint">
          <Trans i18nKey="backups.siteRun.hint" values={{ site }} components={{ code: <code /> }} />
        </p>
        <Button onClick={() => void start()} disabled={busy} aria-busy={busy}>
          <CloudArrowUp size={16} aria-hidden="true" />
          {busy ? t("backups.siteRun.running") : t("backups.siteRun.button")}
        </Button>
      </div>
      {error && <Notice tone="err" title={error} />}
      {busy && <p aria-busy="true">{t("backups.siteRun.inProgress", { site })}</p>}
      {run?.state === "done" && <Notice tone="ok" title={t("backups.siteRun.done", { site })} />}
      {run?.state === "failed" && <Notice tone="err" title={t("backups.siteRun.failed", { error: run.error || run.items.find((i) => i.error)?.error || t("backups.snapshots.unknownError") })} />}
    </div>
  );
}

// DeleteBackups marks the snapshots of a deleted site, or of an earlier
// site of a reused name, for removal by the next backup run (ADR-0074, 4).
// Until that run the mark can be taken back.
function DeleteBackups({ site, onChange }: { site: DeletedSite; onChange: () => void }) {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const { t } = useTranslation();

  async function act(f: () => Promise<unknown>) {
    setBusy(true);
    setError("");
    try {
      await f();
      setTyped("");
      onChange();
    } catch (err) {
      setError(backupMessage(err));
    } finally {
      setBusy(false);
    }
  }

  if (site.markedAt) {
    return (
      <div className="ui-card-body ui-stack">
        <Notice tone="warn" title={t("backups.delete.marked")}>
          <p>
            <Trans i18nKey={site.earlier ? "backups.delete.markedTextEarlier" : "backups.delete.markedText"} components={{ b: <strong /> }} />
          </p>
        </Notice>
        {error && <Notice tone="err" title={error} />}
        <div className="ui-row">
          <Button disabled={busy} onClick={() => void act(() => keepBackups(site.name))}>
            {t("backups.delete.keep")}
          </Button>
        </div>
      </div>
    );
  }

  return (
    <form
      className="ui-card-body ui-stack"
      onSubmit={(e) => {
        e.preventDefault();
        void act(() => markRemoval(site.name, typed));
      }}
    >
      <h3 className="ui-flush">{t("backups.delete.title")}</h3>
      <div className="ui-narrow">
        <Field
          label={<Trans i18nKey="backups.delete.confirm" values={{ name: site.name }} components={{ phrase: <code className="ui-confirm-phrase" /> }} />}
          hint={t(site.earlier ? "backups.delete.hintEarlier" : "backups.delete.hint", { n: site.snapshots })}
        >
          <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
        </Field>
      </div>
      {error && <Notice tone="err" title={error} />}
      <div className="ui-row">
        <Button variant="danger" type="submit" disabled={busy || typed !== site.name}>
          {t("backups.delete.submit", { name: site.name })}
        </Button>
      </div>
    </form>
  );
}

// SiteExclusion leaves a site out of the backups or takes it back in
// (ADR-0084). Excluding asks first and says plainly what stops; the
// snapshots that exist stay.
function SiteExclusion({ site, exclusion, onChange }: { site: string; exclusion: Exclusion | undefined; onChange: (x: Exclusion[]) => void }) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function act(f: () => Promise<Exclusion[]>) {
    setBusy(true);
    setError("");
    try {
      onChange(await f());
      setAsking(false);
    } catch (err) {
      setError(backupMessage(err));
    } finally {
      setBusy(false);
    }
  }

  if (exclusion) {
    return (
      <div className="ui-card-body ui-stack">
        <Notice tone="warn" title={t("backups.exclude.isExcluded")}>
          <p>
            <Trans i18nKey="backups.exclude.isExcludedText" values={{ site, since: exactTime(new Date(exclusion.since)) }} components={{ code: <code /> }} />
          </p>
        </Notice>
        {error && <Notice tone="err" title={error} />}
        <div className="ui-row">
          <Button disabled={busy} onClick={() => void act(() => includeSite(site))}>
            {t("backups.exclude.include")}
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div className="ui-card-body ui-stack">
      <h3 className="ui-flush">{t("backups.exclude.title")}</h3>
      {!asking ? (
        <>
          <p className="ui-hint ui-flush">{t("backups.exclude.hint")}</p>
          <div className="ui-row">
            <Button onClick={() => setAsking(true)}>{t("backups.exclude.start")}</Button>
          </div>
        </>
      ) : (
        <>
          <Notice tone="warn" title={t("backups.exclude.confirmTitle", { site })}>
            <p>
              <Trans i18nKey="backups.exclude.confirmText" values={{ site }} components={{ code: <code className="ui-confirm-phrase" /> }} />
            </p>
          </Notice>
          {error && <Notice tone="err" title={error} />}
          <div className="ui-row">
            <Button variant="danger" disabled={busy} onClick={() => void act(() => excludeSite(site))}>
              {t("backups.exclude.confirm", { site })}
            </Button>
            <Button disabled={busy} onClick={() => setAsking(false)}>
              {t("common.actions.cancel")}
            </Button>
          </div>
        </>
      )}
    </div>
  );
}

// Load is the state of loading a dump over the live database after a
// restore in place.
type Load = { state: "running" | "done" | "failed"; error?: string };

// RestoreChoice asks what of a backup to restore and how: as a copy,
// which never touches the live site, or in place (ADR-0008 addendum 1),
// which needs the site's name typed and says what goes and that a safety
// backup comes first. A backup of files and databases offers each part
// (ADR-0008 addendum 2); a database on another server only as a copy.
function RestoreChoice({
  site,
  backup,
  copyOnly,
  initialReplace = false,
  onCancel,
  onStart,
}: {
  site: string;
  backup: Backup;
  /** Only a copy, as for a deleted site's backup (ADR-0074). */
  copyOnly: boolean;
  /** Starts with "replace the live site" chosen, as for an undo. */
  initialReplace?: boolean;
  onCancel: () => void;
  onStart: (parts: Snapshot[], replace: boolean) => void;
}) {
  const { t } = useTranslation();
  const [replace, setReplace] = useState(initialReplace && !copyOnly);
  const [typed, setTyped] = useState("");
  const [chosen, setChosen] = useState<Set<string>>(() => new Set(backup.parts.map((p) => p.id)));
  const several = backup.parts.length > 1;
  const usable = (p: Snapshot) => !replace || !p.copyOnly;
  const parts = backup.parts.filter((p) => chosen.has(p.id) && usable(p));
  const only = parts.length === 1 ? parts[0] : undefined;
  const db = only?.kind === "db";
  const radio = "restore-mode-" + backup.id;
  const title = t("backups.inPlace.title", { what: backupWhat(several ? backup.parts : parts), time: exactTime(new Date(backup.time)) });
  const ready = parts.length > 0 && (!replace || typed === site);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!ready) return;
    onStart(parts, replace);
  }

  function toggle(id: string, on: boolean) {
    const next = new Set(chosen);
    if (on) next.add(id);
    else next.delete(id);
    setChosen(next);
  }

  const replaceText = (p: Snapshot) => (
    <Trans
      i18nKey={p.kind === "db" ? "backups.inPlace.replaceDb" : "backups.inPlace.replaceFiles"}
      values={{ site, database: p.database ?? "" }}
      components={{ code: <code /> }}
    />
  );

  return (
    <form className="ui-stack" onSubmit={submit} aria-label={title}>
      <h3 className="ui-flush">{title}</h3>
      {several && (
        <fieldset className="ui-fieldset ui-stack-tight">
          <legend>{t("backups.inPlace.partsLegend")}</legend>
          {backup.parts.map((p) => (
            <label key={p.id} className="ui-check ui-check-hint">
              <input type="checkbox" checked={chosen.has(p.id) && usable(p)} disabled={!usable(p)} onChange={(e) => toggle(p.id, e.target.checked)} />
              <span>
                <span>
                  <strong>{snapLabel(p)}</strong>
                  {p.bytes ? <span className="ui-hint"> · {formatBytes(p.bytes)}</span> : null}
                </span>
                {replace && p.copyOnly && <span className="ui-hint ui-flush">{t("backups.inPlace.copyOnlyPart")}</span>}
              </span>
            </label>
          ))}
        </fieldset>
      )}
      {!copyOnly && (
        <fieldset className="ui-fieldset ui-stack-tight">
          <legend>{t("backups.inPlace.legend")}</legend>
          <label className="ui-check ui-check-hint">
            <input type="radio" name={radio} checked={!replace} onChange={() => setReplace(false)} />
            <span>
              <strong>{t("backups.inPlace.copy")}</strong>
              <span className="ui-hint ui-flush">
                <Trans i18nKey={several ? "backups.inPlace.copyParts" : db ? "backups.inPlace.copyDb" : "backups.inPlace.copyFiles"} components={{ code: <code /> }} />
              </span>
            </span>
          </label>
          <label className="ui-check ui-check-hint">
            <input type="radio" name={radio} checked={replace} onChange={() => setReplace(true)} />
            <span>
              <strong>{t("backups.inPlace.replace")}</strong>
              <span className="ui-hint ui-flush">{several ? t("backups.inPlace.replaceParts") : only ? replaceText(only) : null}</span>
            </span>
          </label>
        </fieldset>
      )}
      {copyOnly && several && (
        <p className="ui-hint ui-flush">
          <Trans i18nKey="backups.inPlace.copyParts" components={{ code: <code /> }} />
        </p>
      )}
      {replace && (
        <>
          {several && parts.length > 0 ? (
            <Notice tone="warn" title={t("backups.inPlace.replacesTitle")}>
              <ul className="ui-flush">
                {parts.map((p) => (
                  <li key={p.id}>{replaceText(p)}</li>
                ))}
              </ul>
              <p>{t("backups.inPlace.safetyParts")}</p>
            </Notice>
          ) : (
            <Notice tone="warn" title={t("backups.inPlace.safety")} />
          )}
          <div className="ui-narrow">
            <Field
              label={<Trans i18nKey="sites.confirm.type" values={{ name: site }} components={{ code: <code className="ui-confirm-phrase" /> }} />}
              actions={<CopyButton icon text={site} label={t("backups.inPlace.copyName", { name: site })} />}
            >
              <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
            </Field>
          </div>
        </>
      )}
      {parts.length === 0 && <p className="ui-hint ui-flush">{t("backups.inPlace.nothingChosen")}</p>}
      <div className="ui-row">
        <Button type="submit" variant={replace ? "danger" : "primary"} disabled={!ready}>
          {replace ? t("backups.inPlace.submitReplace") : t("backups.inPlace.submitCopy")}
        </Button>
        <Button onClick={onCancel}>{t("common.actions.cancel")}</Button>
      </div>
    </form>
  );
}

// ReplacedNotice tells how a restore in place ended: the files and each
// database, with the safety snapshots that hold the state from before.
function ReplacedNotice({ restore, time: at, loads, onUndo }: { restore: Restore; time: string; loads: Record<string, Load> | undefined; onUndo?: () => void }) {
  const { t } = useTranslation();
  const time = exactTime(new Date(at));
  const parts = restoreParts(restore);
  const ids = parts.map((p) => p.safetySnapshot?.slice(0, 8)).filter(Boolean);
  const safety =
    ids.length > 0 ? (
      <p>
        <Trans i18nKey={ids.length > 1 ? "backups.inPlace.safetyNoteParts" : "backups.inPlace.safetyNote"} values={{ id: ids.join(", ") }} components={{ code: <code /> }} />
      </p>
    ) : undefined;
  const dbs = parts.filter((p) => p.kind === "db");
  const files = parts.some((p) => p.kind === "files");
  const running = dbs.find((p) => !loads || loads[p.database ?? ""]?.state === "running");
  if (running) return <p aria-busy="true">{t("backups.inPlace.loadingDb", { database: running.database ?? "" })}</p>;
  const undo = onUndo && (
    <div className="ui-row">
      <Button onClick={onUndo}>
        <ArrowCounterClockwise size={16} aria-hidden="true" />
        {t("backups.inPlace.undo")}
      </Button>
    </div>
  );
  const failed = dbs.filter((p) => loads?.[p.database ?? ""]?.state === "failed");

  if (failed.length > 0) {
    return (
      <Notice tone="err" title={failed.map((p) => t("backups.inPlace.loadDbFailed", { database: p.database ?? "", error: loads?.[p.database ?? ""]?.error ?? "" })).join(" ")}>
        {parts.length > 1 && <p>{t("backups.inPlace.partlyDone")}</p>}
        {safety}
        {undo}
      </Notice>
    );
  }

  const title =
    parts.length > 1
      ? t("backups.inPlace.replacedParts", { site: restore.site, time })
      : files
        ? t("backups.inPlace.replacedFiles", { site: restore.site, time })
        : t("backups.inPlace.replacedDb", { database: dbs[0]?.database ?? "", time });

  return (
    <Notice tone="ok" title={title}>
      {safety}
      {files && <p>{t("backups.inPlace.permissionsHint")}</p>}
      {undo}
    </Notice>
  );
}

type StepState = "done" | "running" | "waiting" | "failed";

// hasSteps tells whether a restore shows its steps: more than one part,
// or a restore in place, which also takes a safety backup.
const hasSteps = (parts: Snapshot[], replace: boolean) => parts.length > 1 || replace;

// RestoreSteps shows how far a restore is (ADR-0008 addendum 2): the
// safety backup, each part, and after a restore in place each database
// loaded. The restore unit records each finished step; the first open one
// runs, or failed when the restore failed.
function RestoreSteps({ parts: asked, restore, replace, loads }: { parts: Snapshot[]; restore: Restore | null; replace: boolean; loads: Record<string, Load> | undefined }) {
  const { t } = useTranslation();
  const parts: RestorePart[] = restore ? restoreParts(restore) : asked.map((p) => ({ snapshot: p.id, kind: p.kind, database: p.database, dir: "", files: 0, bytes: 0 }));
  const steps: { label: string; done: boolean; failed?: boolean }[] = [];
  if (replace) steps.push({ label: t("backups.steps.safety"), done: parts.every((p) => p.safetySnapshot) });
  // The restore unit writes the dumps first, then the files.
  for (const p of [...parts.filter((x) => x.kind === "db"), ...parts.filter((x) => x.kind !== "db")]) {
    const label =
      p.kind === "files"
        ? replace
          ? t("backups.steps.replaceFiles")
          : t("backups.steps.files")
        : t("backups.steps.dump", { database: p.database ?? "" });
    steps.push({ label, done: restore?.state === "done" || p.restored === true });
  }
  if (replace) {
    for (const p of parts.filter((x) => x.kind === "db")) {
      const l = loads?.[p.database ?? ""];
      steps.push({ label: t("backups.steps.load", { database: p.database ?? "" }), done: l?.state === "done", failed: l?.state === "failed" });
    }
  }
  if (!hasSteps(asked, replace)) return null;
  const failed = restore?.state === "failed";
  const stepWords: Record<StepState, string> = {
    done: t("backups.steps.done"),
    running: t("backups.steps.running"),
    waiting: t("backups.steps.waiting"),
    failed: t("backups.steps.failed"),
  };
  const current = steps.findIndex((s) => !s.done);
  const stateOf = (i: number): StepState => {
    const s = steps[i]!;
    if (s.failed) return "failed";
    if (s.done) return "done";
    if (i === current) return failed ? "failed" : "running";
    return "waiting";
  };

  return (
    <ol className="ui-steps" aria-label={t("backups.steps.label")}>
      {steps.map((s, i) => {
        const st = stateOf(i);
        return (
          <li key={i} className={"ui-step ui-step-" + st}>
            {st === "done" && <CheckCircle size={18} weight="fill" aria-hidden="true" />}
            {st === "failed" && <XCircle size={18} weight="fill" aria-hidden="true" />}
            {st === "waiting" && <Circle size={18} aria-hidden="true" />}
            {st === "running" ? <span aria-busy="true">{s.label}</span> : <span>{s.label}</span>}
            <span className="ui-sr-only">{stepWords[st]}</span>
          </li>
        );
      })}
    </ol>
  );
}

// RestoredNotice tells where a restore as a copy put the files and dumps.
function RestoredNotice({ restore: r }: { restore: Restore }) {
  const { t } = useTranslation();
  const parts = restoreParts(r);
  const files = parts.find((p) => p.kind === "files");
  const dumps = parts.find((p) => p.kind === "db");

  return (
    <Notice tone="ok" title={t("backups.snapshots.restored")}>
      {(files || parts.length === 1) && (
        <p>
          <Trans
            i18nKey={r.source ? "backups.snapshots.restoredFilesOf" : "backups.snapshots.restoredFiles"}
            count={files?.files ?? r.files}
            values={{ count: files?.files ?? r.files, dir: files?.dir ?? r.dir, site: r.site }}
            components={{ code: <code /> }}
          />
        </p>
      )}
      {files && dumps && (
        <p>
          <Trans i18nKey="backups.snapshots.restoredDumps" values={{ dir: dumps.dir }} components={{ code: <code /> }} />
        </p>
      )}
    </Notice>
  );
}

// ImportForm loads a restored dump into a new database of the site. A
// PostgreSQL dump (.dump, ADR-0051) needs a database on a PostgreSQL
// server, a MariaDB dump one on this machine or a MariaDB/MySQL server.
function ImportForm({ site, restore, part, several }: { site: string; restore: Restore; part: RestorePart; several: boolean }) {
  const { t } = useTranslation();
  const postgres = part.dumpFile?.endsWith(".dump") ?? false;
  const [name, setName] = useState((part.database ?? site) + "_restored");
  const [servers, setServers] = useState<DBServer[] | null>(null);
  const [server, setServer] = useState("");
  const [state, setState] = useState<"idle" | "busy" | "done">("idle");
  const [error, setError] = useState("");

  useEffect(() => {
    listServers()
      .then((all) => {
        const fit = all.filter((s) => isPostgres(s) === postgres);
        setServers(fit);
        setServer((fit.find((s) => s.default) ?? fit[0])?.name ?? "");
      })
      // Without the list the default server takes the dump, as before.
      .catch(() => setServers([]));
  }, [postgres]);

  if (postgres && servers && servers.length === 0) {
    return <Notice tone="warn" title={t("backups.import.needPostgres")} />;
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    setState("busy");
    setError("");
    try {
      await createDatabase(site, name.trim(), server);
      const job = await importDump(restore.id, name.trim(), false, several ? (part.database ?? "") : "");
      const end = await poll(() => getImport(job.id), (j) => j.state !== "running");
      if (end.state === "failed") throw new Error(end.error ?? t("backups.snapshots.unknownError"));
      setState("done");
    } catch (err) {
      setError(err instanceof Error && !(err instanceof TypeError) && !("code" in err) ? t("backups.import.failed", { error: err.message }) : backupMessage(err));
      setState("idle");
    }
  }

  if (state === "done") {
    return (
      <Notice tone="ok" title={t("backups.import.done", { name })} />
    );
  }

  return (
    <form className="ui-stack" onSubmit={(e) => void submit(e)}>
      {several && <h4 className="ui-flush">{t("backups.import.dumpOf", { database: part.database ?? "" })}</h4>}
      <Field label={t("backups.import.into")}>
        <input className="ui-input" value={name} onChange={(e) => setName(e.target.value)} required />
      </Field>
      {servers && servers.length > 1 && (
        <Field label={t("backups.import.server")}>
          <select className="ui-select" value={server} onChange={(e) => setServer(e.target.value)}>
            {servers.map((s) => (
              <option key={s.name} value={s.name}>
                {s.local ? t("backups.import.thisMachine", { name: s.name }) : s.name}
              </option>
            ))}
          </select>
        </Field>
      )}
      {error && <Notice tone="err" title={error} />}
      <Button variant="primary" type="submit" disabled={state === "busy" || servers === null}>
        {t("backups.import.submit")}
      </Button>
    </form>
  );
}
