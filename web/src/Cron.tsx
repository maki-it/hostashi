// SPDX-License-Identifier: AGPL-3.0-or-later

import { DotsThree, Pause, PencilSimple, Play, Plus, Terminal, Trash, X } from "@phosphor-icons/react";
import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import i18n from "./i18n";
import {
  commandProblem,
  createCron,
  cronMessage,
  cronOutput,
  cronRuns,
  defaultNice,
  defaultTimeoutMin,
  deleteCron,
  describeSchedule,
  formatTime,
  inputOf,
  lastRun,
  lastRunTone,
  listCron,
  maxCronJobs,
  maxTimeoutMin,
  niceProblem,
  runCron,
  runLabel,
  runResult,
  runStatus,
  scheduleProblem,
  timeoutProblem,
  updateCron,
  type CronInput,
  type CronJob,
  type CronList,
  type CronOutput,
  type CronRun,
} from "./cron";
import type { Site } from "./sites";
import { Badge, Button, Card, CopyButton, Field, ListBulk, Menu, Notice, RowActions, selectColumn, SelectToggle, useSelectMode, type ListBulkAction, type MenuItem } from "./ui";

// CronSettings lists the cron jobs of a site and adds, changes, pauses,
// runs and deletes them. Jobs run as the site user in its home.
export function CronSettings({ site }: { site: Site }) {
  const { t } = useTranslation();
  const [list, setList] = useState<CronList | null>(null);
  const [loadError, setLoadError] = useState("");
  const [adding, setAdding] = useState(false);
  const [done, setDone] = useState("");

  const load = useCallback(async () => {
    try {
      setList(await listCron(site.name));
      setLoadError("");
    } catch (err) {
      setLoadError(cronMessage(err));
    }
  }, [site.name]);

  useEffect(() => {
    void load();
  }, [load]);

  // Bulk actions (ADR-0100): the select boxes show after "Select".
  const mode = useSelectMode((list?.jobs ?? []).map((j) => String(j.id)));
  const picked = (list?.jobs ?? []).filter((j) => mode.sel.has(String(j.id)));
  const select = mode.active && list ? selectColumn(mode.sel, list.jobs, (j) => String(j.id), { all: t("cron.bulk.selectAll"), one: (j) => t("cron.bulk.selectOne", { command: j.command }) }) : null;
  const cols = select ? 6 : 5;

  // A started run shows up in the status a moment later: look again while
  // a job runs.
  const running = list?.jobs.some((j) => j.status?.running) ?? false;
  useEffect(() => {
    if (!running) return;
    const timer = setInterval(() => void load(), 5000);
    return () => clearInterval(timer);
  }, [running, load]);

  const changed = async (msg: string) => {
    setDone(msg);
    await load();
  };

  return (
    <Card
      title={t("cron.title")}
      actions={
        list && !adding ? (
          <>
            {list.jobs.length > 1 && <SelectToggle mode={mode} />}
            {list.jobs.length < maxCronJobs && (
              <Button
                variant="primary"
                icon={<Plus size={16} aria-hidden="true" />}
                onClick={() => {
                  setDone("");
                  setAdding(true);
                }}
              >
                {t("cron.add")}
              </Button>
            )}
          </>
        ) : undefined
      }
    >
      <div className="ui-stack">
        <p className="ui-flush">{t("cron.intro", { user: site.name })}</p>
        {site.disabled && <Notice tone="warn" title={t("cron.siteDisabled")} />}
        {!list ? (
          loadError ? (
            <Notice tone="err" title={loadError} />
          ) : (
            <p aria-busy="true">{t("cron.loading")}</p>
          )
        ) : (
          <>
            {loadError && <Notice tone="err" title={loadError} />}
            {adding && (
              <JobForm
                title={t("cron.newTitle")}
                submitLabel={t("cron.add")}
                onCancel={() => setAdding(false)}
                onSubmit={async (input) => {
                  await createCron(site.name, input);
                  setAdding(false);
                  await changed(input.paused ? t("cron.addedPaused") : t("cron.added"));
                }}
              />
            )}
            {list.jobs.length === 0 ? (
              <p className="ui-hint ui-flush">{t("cron.none")}</p>
            ) : (
              <>
                {!list.statusKnown && <p className="ui-hint ui-flush">{t("cron.statusUnknown")}</p>}
                <ListBulk
                  label={t("cron.bulk.bar")}
                  picked={picked}
                  rowKey={(j) => String(j.id)}
                  rowLabel={(j) => j.command}
                  actions={cronActions(site.name)}
                  errorText={cronMessage}
                  onClear={mode.sel.clear}
                  onClose={mode.end}
                  onFinished={() => void load()}
                />
                {/* No scroll box around the table: it would cut off the More menu. */}
                <div>
                  <table className="ui-table ui-table-actions-below" aria-label={t("cron.tableAria", { site: site.name })}>
                    <thead>
                      <tr>
                        {select && <th scope="col">{select.headerCell}</th>}
                        <th scope="col">{t("cron.columns.schedule")}</th>
                        <th scope="col">{t("cron.columns.command")}</th>
                        <th scope="col">{t("cron.columns.lastRun")}</th>
                        <th scope="col">{t("cron.columns.nextRun")}</th>
                        <th scope="col">
                          <span className="ui-sr-only">{t("cron.columns.actions")}</span>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {list.jobs.map((j) => (
                        <JobRow key={j.id} site={site} job={j} onChange={changed} select={select?.cell(j)} cols={cols} />
                      ))}
                    </tbody>
                  </table>
                </div>
              </>
            )}
            {done && <Notice tone="ok" title={done} />}
            {list.jobs.length >= maxCronJobs && <p className="ui-hint ui-flush">{t("cron.max", { max: maxCronJobs })}</p>}
          </>
        )}
      </div>
    </Card>
  );
}

/**
 * cronActions are the bulk actions of a site's cron jobs (ADR-0100). The
 * jobs the panel keeps itself, such as WordPress's real cron, can only be
 * paused, as on their own row.
 */
export function cronActions(site: string): ListBulkAction<CronJob>[] {
  const t = i18n.t.bind(i18n);
  return [
    { id: "pause", label: t("cron.bulk.pause"), skip: (j) => (j.paused ? t("cron.bulk.skip.paused") : undefined), run: (j) => updateCron(site, j.id, { ...inputOf(j), paused: true }) },
    { id: "resume", label: t("cron.bulk.resume"), skip: (j) => (j.paused ? undefined : t("cron.bulk.skip.running")), run: (j) => updateCron(site, j.id, { ...inputOf(j), paused: false }) },
    {
      id: "delete",
      label: t("cron.bulk.delete"),
      danger: true,
      skip: (j) => (j.managed ? t("cron.bulk.skip.managed") : undefined),
      run: (j) => deleteCron(site, j.id),
      confirm: (count) => ({ phrase: t("cron.bulk.phrase", { count }), button: t("cron.bulk.deleteButton", { count }) }),
    },
  ];
}

function JobRow({ site, job, onChange, select, cols }: { site: Site; job: CronJob; onChange: (msg: string) => Promise<void>; select?: ReactNode; cols: number }) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [showOutput, setShowOutput] = useState(false);

  async function act(f: () => Promise<string>) {
    setBusy(true);
    setError("");
    try {
      await onChange(await f());
    } catch (err) {
      setError(cronMessage(err));
    } finally {
      setBusy(false);
    }
  }

  const words = describeSchedule(job.schedule);
  const st = job.status;
  const limit = job.timeoutSec === 0 ? defaultTimeoutMin : Math.round(job.timeoutSec / 60);

  if (editing) {
    return (
      <tr>
        <td colSpan={cols}>
          <JobForm
            title={t("cron.changeTitle", { id: job.id })}
            submitLabel={t("cron.save")}
            initial={job}
            onCancel={() => setEditing(false)}
            onSubmit={async (input) => {
              await updateCron(site.name, job.id, input);
              setEditing(false);
              await onChange(t("cron.saved"));
            }}
          />
        </td>
      </tr>
    );
  }

  const run = () =>
    void act(async () => {
      await runCron(site.name, job.id);
      return t("cron.started");
    });
  const togglePause = () =>
    void act(async () => {
      await updateCron(site.name, job.id, { ...inputOf(job), paused: !job.paused });
      return job.paused ? t("cron.resumed") : t("cron.pausedDone");
    });
  const hasRun = Boolean(st?.lastStart);
  const more: MenuItem[] = [
    ...(hasRun
      ? [{ label: showOutput ? t("cron.menu.hideOutput") : t("cron.menu.showOutput"), icon: <Terminal size={16} aria-hidden="true" />, onSelect: () => setShowOutput(!showOutput) }]
      : []),
    ...(job.managed ? [] : [{ label: t("cron.menu.change"), icon: <PencilSimple size={16} aria-hidden="true" />, onSelect: () => setEditing(true) }]),
    { label: job.paused ? t("cron.menu.resume") : t("cron.menu.pause"), icon: job.paused ? <Play size={16} aria-hidden="true" /> : <Pause size={16} aria-hidden="true" />, onSelect: togglePause },
    ...(job.managed ? [] : [{ label: t("cron.menu.delete"), icon: <Trash size={16} aria-hidden="true" />, danger: true, onSelect: () => setConfirming(true) }]),
  ];

  return (
    <>
      <tr aria-label={t("cron.detailsAria", { id: job.id })}>
        {select !== undefined && <td>{select}</td>}
        <td>
          <div className="ui-stack-tight">
            <span className="ui-row ui-row-tight">
              <code>{job.schedule}</code>
              {job.paused && <Badge tone="warn">{t("cron.paused")}</Badge>}
              {job.managed && <Badge tone="off">{t(`cron.managed.${job.managed}.badge`)}</Badge>}
            </span>
            {words && <span className="ui-hint">{words}</span>}
          </div>
        </td>
        <td data-label={t("cron.columns.command")}>
          <div className="ui-stack-tight">
            <code className="ui-cron-cmd">{job.command}</code>
            <span className="ui-hint">{t("cron.limits", { minutes: limit, nice: job.nice ?? defaultNice })}</span>
            {job.managed && <span className="ui-hint">{t(`cron.managed.${job.managed}.hint`)}</span>}
          </div>
        </td>
        <td data-label={t("cron.columns.lastRun")}>
          {st && st.result && st.lastStart && !st.running ? (
            <button
              type="button"
              className="ui-cron-last"
              aria-expanded={showOutput}
              title={showOutput ? t("cron.hideRun") : t("cron.showRun")}
              onClick={() => setShowOutput(!showOutput)}
            >
              <Badge tone={lastRunTone(st)}>{lastRun(st)}</Badge>
            </button>
          ) : st ? (
            lastRun(st)
          ) : (
            t("cron.unknown")
          )}
        </td>
        <td data-label={t("cron.columns.nextRun")}>
          {job.paused ? t("cron.paused") : site.disabled ? t("cron.nextSiteDisabled") : st?.next ? formatTime(st.next) : st ? t("cron.notPlanned") : t("cron.unknown")}
        </td>
        <td data-actions="">
          <RowActions>
            <Button small icon={<Play size={14} aria-hidden="true" />} disabled={busy || site.disabled || st?.running === true} onClick={run}>
              {t("cron.runNow")}
            </Button>
            <Menu
              label={t("cron.actionsLabel", { id: job.id })}
              buttonLabel={t("cron.moreLabel", { id: job.id })}
              buttonClass="ui-btn ui-btn-sm"
              button={
                <>
                  <DotsThree size={14} aria-hidden="true" />
                  {t("cron.more")}
                </>
              }
              items={more}
            />
          </RowActions>
        </td>
      </tr>
      {showOutput && (
        <tr>
          <td colSpan={cols}>
            <JobOutput site={site} job={job} onClose={() => setShowOutput(false)} />
          </td>
        </tr>
      )}
      {(confirming || error) && (
        <tr>
          <td colSpan={cols}>
            {confirming && (
              <div className="ui-row" role="alertdialog" aria-label={t("cron.deleteAria", { id: job.id })}>
                <span>
                  <Trans i18nKey="cron.deleteConfirm" values={{ command: job.command }} components={{ code: <code /> }} />
                </span>
                <Button
                  variant="danger"
                  disabled={busy}
                  onClick={() =>
                    void act(async () => {
                      await deleteCron(site.name, job.id);
                      return t("cron.deleted");
                    })
                  }
                >
                  {t("cron.deleteButton")}
                </Button>
                <Button disabled={busy} onClick={() => setConfirming(false)}>
                  {t("common.actions.cancel")}
                </Button>
              </div>
            )}
            {error && <Notice tone="err" title={error} />}
          </td>
        </tr>
      )}
    </>
  );
}

// JobOutput shows what a run of a job wrote, as the journal kept it, below
// the job's row: the last runs to choose from (ADR-0028 Addendum 2), how
// the chosen run went, then its lines with numbers, scrolled to the end
// where errors usually are. Without a choice it follows the last run and
// loads again when a new run has ended.
function JobOutput({ site, job, onClose }: { site: Site; job: CronJob; onClose: () => void }) {
  const { t } = useTranslation();
  const [out, setOut] = useState<CronOutput | null>(null);
  const [error, setError] = useState("");
  const [runs, setRuns] = useState<CronRun[] | null>(null);
  const [runsError, setRunsError] = useState("");
  // chosen is the id of an earlier run; "" follows the last run.
  const [chosen, setChosen] = useState("");
  const [wrap, setWrap] = useState(true);
  const runKey = `${job.status?.lastStart ?? 0}-${job.status?.running ? 1 : 0}`;
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let live = true;
    setRunsError("");
    cronRuns(site.name, job.id).then(
      (r) => live && setRuns(r.runs),
      (err: unknown) => live && setRunsError(cronMessage(err)),
    );
    return () => {
      live = false;
    };
  }, [site.name, job.id, runKey]);

  useEffect(() => {
    let live = true;
    setError("");
    setOut(null);
    cronOutput(site.name, job.id, chosen || undefined).then(
      (o) => live && setOut(o),
      (err: unknown) => live && setError(cronMessage(err)),
    );
    return () => {
      live = false;
    };
  }, [site.name, job.id, runKey, chosen]);

  useEffect(() => {
    const el = box.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [out]);

  const run = chosen ? runs?.find((r) => r.id === chosen) : undefined;
  const st = run ? runStatus(run) : job.status;
  const lines = out?.lines ?? [];
  const text = lines.join("\n");
  const label = t("cron.output.aria", { id: job.id });
  const tone = lastRunTone(st);
  const took = st?.lastStart && st.lastEnd && st.lastEnd >= st.lastStart ? runDuration(st.lastEnd - st.lastStart) : "";
  const shown = chosen || runs?.[0]?.id || "";

  return (
    <section className={"ui-cron-output ui-cron-output-" + tone} aria-label={label}>
      <header className="ui-cron-output-head">
        <div className="ui-stack-tight">
          <strong>{run ? t("cron.output.titleRun", { when: formatTime(run.start) }) : t("cron.output.title")}</strong>
          <span className="ui-hint">
            {[
              run ? runLabel(run) : st?.running ? t("cron.last.running") : lastRun(st),
              took && t("cron.output.took", { time: took }),
              out?.ran && lines.length > 0 && (out.truncated ? t("cron.output.linesCut", { count: lines.length }) : t("cron.output.lines", { count: lines.length })),
            ]
              .filter(Boolean)
              .join(" · ")}
          </span>
        </div>
        <span className="ui-row ui-row-tight">
          {lines.length > 0 && (
            <Button small aria-pressed={wrap} onClick={() => setWrap(!wrap)}>
              {t("cron.output.wrap")}
            </Button>
          )}
          {text && <CopyButton text={text} label={t("cron.output.copy")} />}
          <Button small icon={<X size={14} aria-hidden="true" />} onClick={onClose}>
            {t("cron.output.close")}
          </Button>
        </span>
      </header>
      <div className="ui-cron-output-body">
        <nav className="ui-cron-runs" aria-label={t("cron.runs.aria", { id: job.id })}>
          <strong className="ui-cron-runs-title">{t("cron.runs.title")}</strong>
          {runsError ? (
            <p className="ui-hint ui-flush">{runsError}</p>
          ) : !runs ? (
            <p aria-busy="true" className="ui-hint ui-flush">
              {t("cron.runs.loading")}
            </p>
          ) : runs.length === 0 ? (
            <p className="ui-hint ui-flush">{t("cron.runs.none")}</p>
          ) : (
            <ol>
              {runs.map((r, i) => {
                const d = r.end && r.end >= r.start ? runDuration(r.end - r.start) : "";
                const dot = r.result || r.running ? lastRunTone(runStatus(r)) : "off";
                return (
                  <li key={r.id}>
                    <button
                      type="button"
                      className="ui-cron-run"
                      aria-current={r.id === shown ? "true" : undefined}
                      title={runLabel(r)}
                      onClick={() => setChosen(i === 0 ? "" : r.id)}
                    >
                      <span className={"ui-cron-run-dot ui-cron-run-dot-" + dot} aria-hidden="true" />
                      <span className="ui-cron-run-when">{formatTime(r.start)}</span>
                      <span className="ui-cron-run-meta">{[i === 0 && t("cron.runs.latest"), runResult(r), d].filter(Boolean).join(" · ")}</span>
                    </button>
                  </li>
                );
              })}
            </ol>
          )}
        </nav>
        <div className="ui-cron-output-main">
          {error ? (
            <Notice tone="err" title={error} />
          ) : !out ? (
            <p aria-busy="true" className="ui-cron-output-empty">
              {t("cron.output.loading")}
            </p>
          ) : !out.ran ? (
            <p className="ui-cron-output-empty">{t("cron.output.notRan")}</p>
          ) : lines.length === 0 ? (
            <p className="ui-cron-output-empty">{t("cron.output.empty")}</p>
          ) : (
            <div ref={box} className={"ui-cron-output-lines" + (wrap ? "" : " ui-cron-output-nowrap")} role="log" aria-label={label} tabIndex={0}>
              {out.truncated && <div className="ui-cron-output-cut">{t("cron.output.cut")}</div>}
              <ol>
                {lines.map((l, i) => (
                  <li key={i} className={lineClass(l)}>
                    {l || "\u00a0"}
                  </li>
                ))}
              </ol>
            </div>
          )}
        </div>
      </div>
      <p className="ui-hint ui-flush">{t("cron.output.footer")}</p>
    </section>
  );
}

// lineClass marks lines that read like errors or warnings, so they stand
// out in a long output. Only a hint: the text is shown as written.
function lineClass(l: string): string | undefined {
  if (/\b(warning|deprecated)\b/i.test(l)) return "ui-cron-line-warn";
  if (/\b(error|fatal|failed|exception|denied|traceback)\b/i.test(l)) return "ui-cron-line-err";
  return undefined;
}

function runDuration(s: number): string {
  const t = i18n.t;
  if (s < 60) return t("cron.duration.s", { s });
  if (s < 3600) return s % 60 === 0 ? t("cron.duration.min", { min: s / 60 }) : t("cron.duration.minS", { min: Math.floor(s / 60), s: s % 60 });
  const m = Math.round(s / 60);
  return m % 60 === 0 ? t("cron.duration.h", { h: m / 60 }) : t("cron.duration.hMin", { h: Math.floor(m / 60), min: m % 60 });
}

function JobForm({
  title,
  submitLabel,
  initial,
  onSubmit,
  onCancel,
}: {
  title: string;
  submitLabel: string;
  initial?: CronJob;
  onSubmit: (input: CronInput) => Promise<void>;
  onCancel: () => void;
}) {
  const { t } = useTranslation();
  const [schedule, setSchedule] = useState(initial?.schedule ?? "");
  const [command, setCommand] = useState(initial?.command ?? "");
  const [timeout, setTimeoutMin] = useState(
    String(initial && initial.timeoutSec > 0 ? Math.round(initial.timeoutSec / 60) : defaultTimeoutMin),
  );
  const [nice, setNice] = useState(String(initial?.nice ?? defaultNice));
  const [paused, setPaused] = useState(initial?.paused ?? false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const words = describeSchedule(schedule);

  async function submit(e: FormEvent) {
    e.preventDefault();
    const min = Number(timeout);
    const n = Number(nice);
    const problem =
      scheduleProblem(schedule) || commandProblem(command) || (timeout.trim() === "" ? timeoutProblem(NaN) : timeoutProblem(min)) || (nice.trim() === "" ? niceProblem(NaN) : niceProblem(n));
    if (problem) {
      setError(problem);
      return;
    }
    setBusy(true);
    setError("");
    try {
      await onSubmit({
        schedule: schedule.trim(),
        command,
        // The defaults stay defaults, so a later change of them applies.
        timeoutSec: min === defaultTimeoutMin && (initial?.timeoutSec ?? 0) === 0 ? 0 : min * 60,
        nice: n === defaultNice && (initial?.nice ?? null) === null ? null : n,
        paused,
      });
    } catch (err) {
      setError(cronMessage(err));
      setBusy(false);
    }
  }

  return (
    <form className="ui-stack" onSubmit={(e) => void submit(e)} noValidate aria-label={title}>
      <strong>{title}</strong>
      <Field
        label={t("cron.form.schedule")}
        hint={t("cron.form.scheduleHint")}
      >
        <input className="ui-input ui-mono" value={schedule} onChange={(e) => setSchedule(e.target.value)} autoComplete="off" spellCheck={false} />
      </Field>
      {words && <p className="ui-hint ui-flush">{t("cron.form.runs", { words })}</p>}
      <Field label={t("cron.form.command")} hint={t("cron.form.commandHint")}>
        <input className="ui-input ui-mono" value={command} onChange={(e) => setCommand(e.target.value)} autoComplete="off" spellCheck={false} />
      </Field>
      <div className="ui-narrow ui-stack">
        <Field label={t("cron.form.timeLimit")} hint={t("cron.form.timeLimitHint", { max: maxTimeoutMin })}>
          <input className="ui-input" type="number" min={1} max={maxTimeoutMin} value={timeout} onChange={(e) => setTimeoutMin(e.target.value)} />
        </Field>
        <Field label={t("cron.form.priority")} hint={t("cron.form.priorityHint")}>
          <input className="ui-input" type="number" min={0} max={19} value={nice} onChange={(e) => setNice(e.target.value)} />
        </Field>
      </div>
      <label className="ui-check">
        <input type="checkbox" checked={paused} onChange={(e) => setPaused(e.target.checked)} />
        {t("cron.form.paused")}
      </label>
      {error && <Notice tone="err" title={error} />}
      <div className="ui-row">
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t("common.status.saving") : submitLabel}
        </Button>
        <Button disabled={busy} onClick={onCancel}>
          {t("common.actions.cancel")}
        </Button>
      </div>
    </form>
  );
}
