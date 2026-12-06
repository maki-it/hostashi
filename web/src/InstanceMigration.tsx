// SPDX-License-Identifier: AGPL-3.0-or-later

import type { TFunction } from "i18next";
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import { areaErrorText } from "./i18n";
import {
  allowMigration,
  applyInstanceImport,
  busy,
  cancelMigration,
  closeInstanceImport,
  finishMigration,
  getGrant,
  getInstanceImport,
  getInstanceSource,
  resumeInstanceImport,
  setInstanceHostKey,
  setInstanceSource,
  sideOf,
  startFinalSync,
  startInstanceImport,
  type Grant,
  type ImportStatus,
  type InstanceSource,
  type Problem,
} from "./instance";
import { Badge, Button, Card, CopyValue, Field, Notice, Progress, RelTime, Table, type Column } from "./ui";

const message = (err: unknown) => areaErrorText("instance.errors", err);

// pollMs is how often the page looks again while a job or step runs.
const pollMs = 3000;

type State = { grant: Grant; status: ImportStatus; source: InstanceSource };

// InstanceMigration moves this whole Hostashi instance to a new server, or
// takes one over (ADR-0094). Which side this panel is on follows from what
// it answers: a grant or a freeze is the old server, a source or an import
// the new one; before either, a switch picks which start form shows.
export function InstanceMigration() {
  const { t } = useTranslation();
  const [state, setState] = useState<State | null>(null);
  const [error, setError] = useState("");
  const [pick, setPick] = useState<(typeof sides)[number]>("new");

  const load = useCallback(async () => {
    try {
      const [grant, status, source] = await Promise.all([getGrant(), getInstanceImport(), getInstanceSource()]);
      setState({ grant, status, source });
      setError("");
    } catch (err) {
      setError(message(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const moving = state !== null && busy(state.status);
  useEffect(() => {
    if (!moving) return;
    const id = window.setInterval(() => void load(), pollMs);
    return () => window.clearInterval(id);
  }, [moving, load]);

  if (!state) {
    return error ? <Notice tone="err" title={error} /> : <p aria-busy="true">{t("common.status.loading")}</p>;
  }

  const side = sideOf(state.grant, state.status, state.source);
  const shown = side === "none" ? pick : side;
  const set = (p: Partial<State>) => setState({ ...state, ...p });

  return (
    <div className="ui-stack">
      {error && <Notice tone="err" title={error} />}
      {side === "none" && (
        <>
          <p className="ui-flush">{t("instance.intro")}</p>
          <div className="ui-row ui-side-pick">
            <span id="instance-side">{t("instance.side.label")}</span>
            <div className="ui-seg" role="radiogroup" aria-labelledby="instance-side">
              {sides.map((s) => (
                <button key={s} type="button" role="radio" aria-checked={pick === s} className="ui-seg-btn" onClick={() => setPick(s)}>
                  {t(`instance.side.${s}`)}
                </button>
              ))}
            </div>
          </div>
        </>
      )}
      {shown === "new" && <NewServer state={state} onSource={(source) => set({ source })} onStatus={(status) => set({ status })} reload={load} />}
      {shown === "old" && <OldServer grant={state.grant} onGrant={(grant) => set({ grant })} />}
    </div>
  );
}

// The sides a panel can pick before it is either. The new server comes
// first: a migration starts there.
const sides = ["new", "old"] as const;

// useAction runs one request at a time and keeps its error.
function useAction() {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const run = async (f: () => Promise<void>) => {
    setPending(true);
    setError("");
    try {
      await f();
    } catch (err) {
      setError(message(err));
    } finally {
      setPending(false);
    }
  };
  return { pending, error, run, setError };
}

// ConfirmPhrase asks to type a value before a step that cannot be undone;
// the value stands out and can be copied (Kim, UI rule).
function ConfirmPhrase({ phrase, hint, value, onChange }: { phrase: string; hint: ReactNode; value: string; onChange: (v: string) => void }) {
  return (
    <div className="ui-narrow">
      <Field label={<Trans i18nKey="instance.confirm.type" values={{ phrase }} components={{ code: <code className="ui-confirm-phrase" /> }} />} hint={hint}>
        <input className="ui-input" value={value} onChange={(e) => onChange(e.target.value)} autoComplete="off" spellCheck={false} />
      </Field>
    </div>
  );
}

// ---- Old server -----------------------------------------------------------

function OldServer({ grant, onGrant }: { grant: Grant; onGrant: (g: Grant) => void }) {
  if (!grant.frozen && !grant.active) return <AllowCard onGrant={onGrant} />;
  return <FrozenCard grant={grant} onGrant={onGrant} />;
}

function AllowCard({ onGrant }: { onGrant: (g: Grant) => void }) {
  const { t } = useTranslation();
  const [code, setCode] = useState("");
  const [from, setFrom] = useState("");
  const [days, setDays] = useState(7);
  const a = useAction();

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void a.run(async () => onGrant(await allowMigration(code.trim(), from.trim(), days)));
  };

  return (
    <Card title={t("instance.old.title")}>
      <form className="ui-stack" onSubmit={submit} data-unsaved="ignore">
        <p className="ui-flush">{t("instance.old.description")}</p>
        <div className="ui-narrow ui-stack">
          <Field label={t("instance.old.code")} hint={t("instance.old.codeHint")}>
            <input className="ui-input ui-mono" value={code} onChange={(e) => setCode(e.target.value)} autoComplete="off" spellCheck={false} required />
          </Field>
          <Field label={t("instance.old.from")} hint={t("instance.old.fromHint")}>
            <input className="ui-input ui-mono" value={from} onChange={(e) => setFrom(e.target.value)} autoComplete="off" spellCheck={false} required />
          </Field>
          <Field label={t("instance.old.days")} hint={t("instance.old.daysHint")}>
            <input className="ui-input ui-input-num" type="number" min={1} max={30} value={days} onChange={(e) => setDays(Number(e.target.value))} required />
          </Field>
        </div>
        <Notice tone="warn" title={t("instance.old.freezeTitle")}>
          {t("instance.old.freezeText")}
        </Notice>
        {a.error && <Notice tone="err" title={a.error} />}
        <div className="ui-row">
          <Button type="submit" variant="primary" disabled={a.pending || code.trim() === "" || from.trim() === ""}>
            {a.pending ? t("instance.old.allowing") : t("instance.old.allow")}
          </Button>
        </div>
      </form>
    </Card>
  );
}

function FrozenCard({ grant, onGrant }: { grant: Grant; onGrant: (g: Grant) => void }) {
  const { t } = useTranslation();
  const [finishing, setFinishing] = useState(false);
  const [typed, setTyped] = useState("");
  const a = useAction();
  const finished = grant.finished === true;

  return (
    <Card
      title={t("instance.old.title")}
      actions={finished ? <Badge tone="off">{t("instance.old.finished")}</Badge> : <Badge tone="warn">{t("instance.old.frozen")}</Badge>}
    >
      <div className="ui-stack">
        <p className="ui-flush">{finished ? t("instance.old.finishedText") : t("instance.old.frozenText")}</p>
        {grant.active && (
          <>
            <p className="ui-flush">
              <Trans i18nKey="instance.old.readable" values={{ from: grant.from }} components={{ b: <b /> }} />{" "}
              {grant.expires && <RelTime iso={grant.expires} />}
              {grant.expires && "."}
            </p>
            <Field label={t("instance.old.hostKey")} hint={t("instance.old.hostKeyHint")}>
              <CopyValue value={grant.hostKey ?? ""} label={t("instance.old.copyHostKey")} />
            </Field>
          </>
        )}
        {!grant.active && !finished && <Notice tone="warn" title={t("instance.old.expired")} />}
        {a.error && <Notice tone="err" title={a.error} />}
        {finished ? null : !finishing ? (
          <div className="ui-row">
            <Button onClick={() => void a.run(async () => onGrant(await cancelMigration()))} disabled={a.pending}>
              {t("instance.old.cancel")}
            </Button>
            <Button variant="danger" onClick={() => setFinishing(true)} disabled={a.pending}>
              {t("instance.old.finish")}
            </Button>
          </div>
        ) : (
          <form
            className="ui-stack"
            data-unsaved="ignore"
            onSubmit={(e) => {
              e.preventDefault();
              void a.run(async () => onGrant(await finishMigration()));
            }}
          >
            <ConfirmPhrase phrase={t("instance.old.finishPhrase")} hint={t("instance.old.finishHint")} value={typed} onChange={setTyped} />
            <div className="ui-row">
              <Button type="submit" variant="danger" disabled={a.pending || typed !== t("instance.old.finishPhrase")}>
                {t("instance.old.finishNow")}
              </Button>
              <Button onClick={() => setFinishing(false)} disabled={a.pending}>
                {t("common.actions.cancel")}
              </Button>
            </div>
          </form>
        )}
      </div>
    </Card>
  );
}

// ---- New server -----------------------------------------------------------

type NewProps = {
  state: State;
  onSource: (s: InstanceSource) => void;
  onStatus: (s: ImportStatus) => void;
  reload: () => Promise<void>;
};

function NewServer({ state, onSource, onStatus, reload }: NewProps) {
  const { status, source } = state;
  const st = status.state;
  return (
    <>
      {(!st || st === "importing") && <ConnectCard source={source} onSource={onSource} />}
      {source.ready && (!st || st === "importing") && <FetchCard status={status} onStatus={onStatus} reload={reload} />}
      {(st === "imported" || st === "sites_ready") && <RunCard status={status} onStatus={onStatus} />}
      {st === "copied" && <FinalCard status={status} onStatus={onStatus} />}
      {st === "copied" && <CloseCard status={status} source={source} onStatus={onStatus} />}
      {st === "closed" && <ClosedCard status={status} />}
    </>
  );
}

function ConnectCard({ source, onSource }: { source: InstanceSource; onSource: (s: InstanceSource) => void }) {
  const { t } = useTranslation();
  const [host, setHost] = useState(source.host ?? "");
  const [port, setPort] = useState(source.port ?? 22);
  const [key, setKey] = useState("");
  const a = useAction();

  return (
    <Card title={t("instance.new.title")} actions={source.ready ? <Badge tone="ok">{t("instance.new.connected")}</Badge> : undefined}>
      <div className="ui-stack">
        <p className="ui-flush">{t("instance.new.description")}</p>
        <form
          className="ui-stack"
          data-unsaved="ignore"
          onSubmit={(e) => {
            e.preventDefault();
            void a.run(async () => onSource(await setInstanceSource(host.trim(), port)));
          }}
        >
          <div className="ui-host-port">
            <Field label={t("instance.new.host")} hint={t("instance.new.hostHint")}>
              <input className="ui-input ui-mono" value={host} onChange={(e) => setHost(e.target.value)} autoComplete="off" spellCheck={false} required />
            </Field>
            <Field label={t("instance.new.port")}>
              <input className="ui-input" type="number" min={1} max={65535} value={port} onChange={(e) => setPort(Number(e.target.value))} required />
            </Field>
          </div>
          <div className="ui-row">
            <Button type="submit" disabled={a.pending || host.trim() === ""}>
              {source.host ? t("instance.new.saveHost") : t("instance.new.connect")}
            </Button>
          </div>
        </form>
        {source.code && (
          <Field label={t("instance.new.code")} hint={t("instance.new.codeHint")}>
            <CopyValue value={source.code} label={t("instance.new.copyCode")} />
          </Field>
        )}
        {source.code && !source.ready && (
          <form
            className="ui-stack"
            data-unsaved="ignore"
            onSubmit={(e) => {
              e.preventDefault();
              void a.run(async () => onSource(await setInstanceHostKey(key.trim())));
            }}
          >
            <Field label={t("instance.new.hostKey")} hint={t("instance.new.hostKeyHint")}>
              <textarea className="ui-input ui-mono" rows={2} value={key} onChange={(e) => setKey(e.target.value)} spellCheck={false} required />
            </Field>
            <div className="ui-row">
              <Button type="submit" variant="primary" disabled={a.pending || key.trim() === ""}>
                {t("instance.new.trust")}
              </Button>
            </div>
          </form>
        )}
        {source.ready && source.hostKey && (
          <p className="ui-flush ui-break">
            <Trans i18nKey="instance.new.trusted" values={{ key: source.hostKey }} components={{ code: <code /> }} />
          </p>
        )}
        {a.error && <Notice tone="err" title={a.error} />}
      </div>
    </Card>
  );
}

function problemText(t: TFunction, p: Problem): string {
  switch (p.code) {
    case "version_mismatch":
      return t("instance.problems.version_mismatch", { detail: p.detail ?? "" });
    case "schema_mismatch":
      return t("instance.problems.schema_mismatch");
    case "target_not_empty":
      return t("instance.problems.target_not_empty");
    case "pool_missing":
      return t("instance.problems.pool_missing", { detail: p.detail ?? "" });
    case "php_missing":
      return t("instance.problems.php_missing", { detail: p.detail ?? "" });
  }
  return p.detail ? `${p.code}: ${p.detail}` : p.code;
}

function FetchCard({ status, onStatus, reload }: { status: ImportStatus; onStatus: (s: ImportStatus) => void; reload: () => Promise<void> }) {
  const { t } = useTranslation();
  const [typed, setTyped] = useState("");
  const a = useAction();
  const job = status.job;
  const man = status.manifest;
  const running = job && (job.state === "queued" || job.state === "running");
  const ready = job?.state === "done" && man !== undefined;

  return (
    <Card title={t("instance.fetch.title")}>
      <div className="ui-stack">
        <p className="ui-flush">{t("instance.fetch.description")}</p>
        {running && (
          <div className="ui-stack-tight" aria-live="polite">
            <p className="ui-flush">{t("instance.fetch.running", { step: job.step ?? "" })}</p>
            <Progress value={job.bytes ?? 0} max={job.size ?? 0} label={t("instance.fetch.progress")} detail={job.size ? `${Math.round(((job.bytes ?? 0) / job.size) * 100)} %` : ""} />
          </div>
        )}
        {job?.state === "failed" && <Notice tone="err" title={t("instance.fetch.failed")}>{job.error}</Notice>}
        {ready && (
          <>
            <p className="ui-flush">
              {t("instance.fetch.found", { count: man.sites.length, version: man.version })}{" "}
              {t("instance.fetch.secrets", { sealed: job.sealed ?? 0, certs: job.certs ?? 0 })}
            </p>
            {status.problems.length > 0 ? (
              <Notice tone="err" title={t("instance.fetch.problems")}>
                <ul className="ui-flush">
                  {status.problems.map((p) => (
                    <li key={p.code + (p.detail ?? "")}>{problemText(t, p)}</li>
                  ))}
                </ul>
              </Notice>
            ) : (
              <form
                className="ui-stack"
                data-unsaved="ignore"
                onSubmit={(e) => {
                  e.preventDefault();
                  void a.run(async () => {
                    onStatus(await applyInstanceImport());
                    // Every session ends with the apply, also this one.
                    window.location.reload();
                  });
                }}
              >
                <Notice tone="warn" title={t("instance.fetch.applyTitle")}>
                  {t("instance.fetch.applyText")}
                </Notice>
                <ConfirmPhrase phrase={t("instance.fetch.applyPhrase")} hint={t("instance.fetch.applyHint")} value={typed} onChange={setTyped} />
                <div className="ui-row">
                  <Button type="submit" variant="danger" disabled={a.pending || typed !== t("instance.fetch.applyPhrase")}>
                    {t("instance.fetch.apply")}
                  </Button>
                </div>
              </form>
            )}
          </>
        )}
        {a.error && <Notice tone="err" title={a.error} />}
        {!running && (
          <div className="ui-row">
            <Button
              variant={job ? "secondary" : "primary"}
              disabled={a.pending}
              onClick={() =>
                void a.run(async () => {
                  onStatus(await startInstanceImport());
                  await reload();
                })
              }
            >
              {job ? t("instance.fetch.again") : t("instance.fetch.start")}
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}

function stepLabel(t: TFunction, step: string): string {
  switch (step) {
    case "sites":
      return t("instance.run.steps.sites");
    case "files":
      return t("instance.run.steps.files");
    case "final":
      return t("instance.run.steps.final");
  }
  return step;
}

function RunCard({ status, onStatus }: { status: ImportStatus; onStatus: (s: ImportStatus) => void }) {
  const { t } = useTranslation();
  const a = useAction();
  const run = status.run;

  return (
    <Card title={t("instance.run.title")}>
      <div className="ui-stack">
        <p className="ui-flush">{t("instance.run.description")}</p>
        {run && (
          <div className="ui-stack-tight" aria-live="polite">
            <p className="ui-flush">
              {t("instance.run.progress", { step: stepLabel(t, run.step), done: run.done, total: run.total })}
              {run.site ? ` ${t("instance.run.site", { site: run.site })}` : ""}
            </p>
            <Progress value={run.done} max={run.total} label={stepLabel(t, run.step)} detail={t("instance.run.count", { done: run.done, total: run.total })} />
          </div>
        )}
        {status.error && <Notice tone="err" title={t("instance.run.failed")}>{status.error}</Notice>}
        {a.error && <Notice tone="err" title={a.error} />}
        {!run?.running && (
          <div className="ui-row">
            <Button variant="primary" disabled={a.pending} onClick={() => void a.run(async () => onStatus(await resumeInstanceImport()))}>
              {t("instance.run.resume")}
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}

type SiteRow = { name: string; synced: string | undefined; pending: boolean };

function FinalCard({ status, onStatus }: { status: ImportStatus; onStatus: (s: ImportStatus) => void }) {
  const { t } = useTranslation();
  const a = useAction();
  const [picked, setPicked] = useState<string[]>([]);
  const final = status.final ?? { total: 0, synced: {}, pending: [] };
  const run = status.run;
  const running = run?.running === true;
  const names = (status.manifest?.sites ?? []).filter((s) => s.home).map((s) => s.name);
  const all = names.length > 0 ? names : Object.keys(final.synced);
  const rows: SiteRow[] = all.map((name) => ({ name, synced: final.synced[name], pending: final.pending.includes(name) }));
  const done = rows.filter((r) => r.synced).length;

  const toggle = (name: string) => setPicked((p) => (p.includes(name) ? p.filter((n) => n !== name) : [...p, name]));

  const columns: Column<SiteRow>[] = [
    {
      key: "pick",
      header: t("instance.final.pick"),
      cell: (r) => <input type="checkbox" aria-label={t("instance.final.pickSite", { site: r.name })} checked={picked.includes(r.name)} onChange={() => toggle(r.name)} disabled={running} />,
    },
    { key: "name", header: t("instance.final.site"), cell: (r) => <code>{r.name}</code> },
    {
      key: "synced",
      header: t("instance.final.synced"),
      cell: (r) =>
        r.pending ? (
          <Badge tone="warn">{running ? t("instance.final.copying") : t("instance.final.waiting")}</Badge>
        ) : r.synced ? (
          <RelTime iso={r.synced} />
        ) : (
          <Badge tone="warn">{t("instance.final.notYet")}</Badge>
        ),
    },
  ];

  const start = (sites: string[]) =>
    void a.run(async () => {
      onStatus(await startFinalSync(sites));
      setPicked([]);
    });

  return (
    <Card title={t("instance.final.title")} actions={<Badge tone={done === final.total && final.total > 0 ? "ok" : "off"}>{t("instance.final.count", { done, total: final.total })}</Badge>}>
      <div className="ui-stack">
        <p className="ui-flush">{t("instance.final.description")}</p>
        <Notice tone="info" title={t("instance.final.maintenanceTitle")}>
          {t("instance.final.maintenanceText")}
        </Notice>
        {running && run && (
          <div className="ui-stack-tight" aria-live="polite">
            <Progress value={run.done} max={run.total} label={stepLabel(t, run.step)} detail={t("instance.run.count", { done: run.done, total: run.total })} />
          </div>
        )}
        {status.error && <Notice tone="err" title={t("instance.run.failed")}>{status.error}</Notice>}
        <Table columns={columns} rows={rows} rowKey={(r) => r.name} label={t("instance.final.title")} />
        {a.error && <Notice tone="err" title={a.error} />}
        <div className="ui-row">
          <Button variant="primary" disabled={a.pending || running || picked.length === 0} onClick={() => start(picked)}>
            {picked.length === 0 ? t("instance.final.startNone") : t("instance.final.startPicked", { count: picked.length })}
          </Button>
          <Button disabled={a.pending || running} onClick={() => start([])}>
            {t("instance.final.startAll")}
          </Button>
        </div>
      </div>
    </Card>
  );
}

function CloseCard({ status, source, onStatus }: { status: ImportStatus; source: InstanceSource; onStatus: (s: ImportStatus) => void }) {
  const { t } = useTranslation();
  const a = useAction();
  const [typed, setTyped] = useState("");
  const final = status.final;
  const ready = final !== undefined && final.total > 0 && Object.keys(final.synced).length >= final.total && final.pending.length === 0 && !status.run?.running;
  const phrase = source.host ?? t("instance.close.phrase");

  return (
    <Card title={t("instance.close.title")}>
      <form
        className="ui-stack"
        data-unsaved="ignore"
        onSubmit={(e) => {
          e.preventDefault();
          void a.run(async () => onStatus(await closeInstanceImport()));
        }}
      >
        <p className="ui-flush">{t("instance.close.description")}</p>
        <ul className="ui-flush">
          <li>{t("instance.close.dns")}</li>
          <li>{t("instance.close.takesOver")}</li>
          <li>{t("instance.close.noWayBack")}</li>
        </ul>
        {!ready && <Notice tone="info" title={t("instance.close.notReady")} />}
        {ready && <ConfirmPhrase phrase={phrase} hint={t("instance.close.hint")} value={typed} onChange={setTyped} />}
        {a.error && <Notice tone="err" title={a.error} />}
        <div className="ui-row">
          <Button type="submit" variant="danger" disabled={a.pending || !ready || typed !== phrase}>
            {t("instance.close.submit")}
          </Button>
        </div>
      </form>
    </Card>
  );
}

function ClosedCard({ status }: { status: ImportStatus }) {
  const { t } = useTranslation();
  return (
    <Card title={t("instance.closed.title")} actions={<Badge tone="ok">{t("instance.closed.badge")}</Badge>}>
      <div className="ui-stack">
        <p className="ui-flush">{t("instance.closed.description")}</p>
        {status.warnings && status.warnings.length > 0 && (
          <Notice tone="warn" title={t("instance.closed.warnings")}>
            <ul className="ui-flush">
              {status.warnings.map((w) => (
                <li key={w}>{w}</li>
              ))}
            </ul>
          </Notice>
        )}
      </div>
    </Card>
  );
}
