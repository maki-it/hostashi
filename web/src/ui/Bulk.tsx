// SPDX-License-Identifier: AGPL-3.0-or-later

// The shared parts of bulk actions in lists (ADR-0100): a selection kept by
// row key, the checkbox column, the bar above the table and the panel that
// confirms, runs and reports a bulk action item by item.

import { CheckSquare, X } from "@phosphor-icons/react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Trans, useTranslation } from "react-i18next";
import { bulkCounts, newBulkId, runBulk, type BulkItem, type BulkResult, type BulkState } from "../bulk";
import { Badge, type Tone } from "./Badge";
import { Button } from "./Button";
import { CopyButton } from "./Copy";
import { Field } from "./Field";
import { Notice } from "./Notice";
import type { Column } from "./Table";

/** A selection of rows by key. picked holds only keys that still exist, in the order of keys. */
export type Selection = {
  picked: string[];
  has: (key: string) => boolean;
  toggle: (key: string) => void;
  /** Selects exactly these keys. */
  set: (keys: readonly string[]) => void;
  clear: () => void;
};

/**
 * useSelection keeps the selected keys of a list. keys are the rows that
 * exist now; a selected row that is gone after a refresh drops out of
 * picked, and comes back if the row does.
 */
export function useSelection(keys: readonly string[]): Selection {
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  return {
    picked: keys.filter((k) => selected.has(k)),
    has: (k) => selected.has(k),
    toggle: (k) =>
      setSelected((s) => {
        const n = new Set(s);
        if (!n.delete(k)) n.add(k);
        return n;
      }),
    set: (ks) => setSelected(new Set(ks)),
    clear: () => setSelected(new Set()),
  };
}

/** A selection with a select mode: the select boxes show after "Select" or while a row is selected (Kim, 2026-12-18). */
export type SelectMode = {
  sel: Selection;
  /** The select boxes show. */
  active: boolean;
  /** "Select" starts the mode; "Done" clears the selection and ends it. */
  toggle: () => void;
  /** After a run: the failed keys stay selected, or the mode ends. */
  end: (failed: string[]) => void;
};

/** useSelectMode is useSelection with the select mode of a list with bulk actions. */
export function useSelectMode(keys: readonly string[]): SelectMode {
  const sel = useSelection(keys);
  const [on, setOn] = useState(false);
  const active = on || sel.picked.length > 0;
  return {
    sel,
    active,
    toggle: () => {
      if (active) sel.clear();
      setOn(!active);
    },
    end: (failed) => {
      if (failed.length > 0) {
        sel.set(failed);
        return;
      }
      sel.clear();
      setOn(false);
    },
  };
}

/** SelectToggle is the "Select" / "Done" button at the end of a list's filters. */
export function SelectToggle({ mode }: { mode: SelectMode }) {
  const { t } = useTranslation();
  return (
    <button type="button" className="ui-btn ui-select-toggle" aria-pressed={mode.active} onClick={mode.toggle}>
      {mode.active ? <X size={16} aria-hidden="true" /> : <CheckSquare size={16} aria-hidden="true" />}
      {mode.active ? t("ui.bulk.done") : t("ui.bulk.select")}
    </button>
  );
}

/**
 * selectColumn is the checkbox column of a list. The header box selects
 * the rows shown, which are the rows after filter and search: never
 * hidden ones (ADR-0100 point 1).
 */
export function selectColumn<T>(sel: Selection, shown: readonly T[], rowKey: (row: T) => string, names: { all: string; one: (row: T) => string }): Column<T> {
  const keys = shown.map(rowKey);
  const all = keys.length > 0 && keys.every((k) => sel.has(k));
  const some = !all && keys.some((k) => sel.has(k));
  return {
    key: "select",
    header: names.all,
    srHeader: true,
    headerCell: (
      <label className="ui-check-cell ui-bulk-select">
        <input
          type="checkbox"
          className="ui-check"
          aria-label={names.all}
          checked={all}
          ref={(el) => {
            if (el) el.indeterminate = some;
          }}
          disabled={keys.length === 0}
          onChange={() => sel.set(all ? sel.picked.filter((k) => !keys.includes(k)) : [...new Set([...sel.picked, ...keys])])}
        />
      </label>
    ),
    cell: (row) => (
      <label className="ui-check-cell ui-bulk-select">
        <input type="checkbox" className="ui-check" aria-label={names.one(row)} checked={sel.has(rowKey(row))} onChange={() => sel.toggle(rowKey(row))} />
      </label>
    ),
  };
}

/** SelectionBar sits above a table while rows are selected: the count, the actions, and "Clear selection". */
export function SelectionBar({ label, count, onClear, children }: { label: string; count: number; onClear: () => void; children: ReactNode }) {
  const { t } = useTranslation();
  if (count === 0) return null;
  return (
    <div className="ui-selection-bar" role="region" aria-label={label}>
      <strong>{t("ui.bulk.selected", { count })}</strong>
      {children}
      <Button small onClick={onClear}>
        {t("ui.bulk.clear")}
      </Button>
    </div>
  );
}

/** applyLabel is the button text of an action that fits only some selected rows: "Purge page cache (3 of 5)". */
export function applyLabel(label: string, applies: number, selected: number): string {
  return applies === selected ? label : `${label} (${applies}/${selected})`;
}

const tones: Record<BulkState, Tone> = { waiting: "off", running: "warn", done: "ok", skipped: "off", failed: "err" };

type BulkPanelProps<T> = {
  /** The action, as on its button: "Purge page cache". */
  title: string;
  items: readonly BulkItem<T>[];
  run: (row: T) => Promise<unknown>;
  errorText: (err: unknown) => string;
  /**
   * The words to type before the run starts, for actions that delete,
   * revoke or take a site offline: "3 databases". Without it the run starts
   * at once.
   */
  confirm?: string;
  /** The text of the start button after a confirmation: "Delete 3 databases". */
  confirmButton?: string;
  /** Requests at the same time; 1 runs the items one after another. */
  concurrency?: number;
  /** A note above the list, for example that backups run one after another. */
  note?: ReactNode;
  /** Shows a link to the audit log entries of the run: for roles that may read it. */
  auditLink?: boolean;
  /** Called after the run ends and the user closes the panel, or cancels the confirmation, with the keys of the failed items. */
  onClose: (failed: string[]) => void;
  /** Called after each run ends, for example to read the list again. */
  onFinished?: () => void;
};

/**
 * BulkPanel confirms a bulk action if it needs it, runs it item by item and
 * shows how each went. While it runs the browser asks before the tab is
 * closed; "Stop" leaves the items that have not started (ADR-0100).
 */
export function BulkPanel<T>({ title, items, run, errorText, confirm, confirmButton, concurrency, note, auditLink = false, onClose, onFinished }: BulkPanelProps<T>) {
  const { t } = useTranslation();
  const [todo, setTodo] = useState<readonly BulkItem<T>[]>(items);
  const [typed, setTyped] = useState("");
  const [results, setResults] = useState<BulkResult[] | null>(null);
  const [running, setRunning] = useState(false);
  const [runId, setRunId] = useState("");
  const stop = useRef(false);
  const started = useRef(false);
  const live = useRef(true);

  useEffect(() => {
    live.current = true;
    return () => {
      live.current = false;
      stop.current = true;
    };
  }, []);

  const start = (list: readonly BulkItem<T>[]) => {
    const id = newBulkId();
    stop.current = false;
    setRunId(id);
    setRunning(true);
    void runBulk(list, run, {
      id,
      errorText,
      ...(concurrency !== undefined && { concurrency }),
      onChange: (r) => live.current && setResults(r),
      stopped: () => stop.current,
    }).then(() => {
      if (!live.current) return;
      setRunning(false);
      onFinished?.();
    });
  };

  // Without a confirmation the run starts when the panel opens.
  useEffect(() => {
    if (confirm !== undefined || started.current) return;
    started.current = true;
    start(items);
    // The panel runs its items once; a new action opens a new panel.
  }, []);

  useEffect(() => {
    if (!running) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [running]);

  const failed = (results ?? []).filter((r) => r.state === "failed").map((r) => r.key);

  if (results === null && confirm !== undefined) {
    const runnable = todo.filter((it) => it.skip === undefined);
    return (
      <section className="ui-bulk ui-stack" aria-label={title}>
        <h3 className="ui-flush">{title}</h3>
        {note}
        <BulkList results={todo.map((it) => (it.skip !== undefined ? { key: it.key, label: it.label, state: "skipped", message: it.skip } : { key: it.key, label: it.label, state: "waiting" }))} showWaiting={false} />
        <form
          className="ui-stack"
          onSubmit={(e) => {
            e.preventDefault();
            if (typed.trim() !== confirm || runnable.length === 0) return;
            start(todo);
          }}
        >
          <div className="ui-narrow">
            <Field
              label={<Trans i18nKey="ui.bulk.confirm" values={{ phrase: confirm }} components={{ code: <code className="ui-confirm-phrase" /> }} />}
              hint={t("ui.bulk.confirmHint", { count: runnable.length })}
              actions={<CopyButton icon text={confirm} label={t("ui.bulk.copyPhrase")} />}
            >
              <input className="ui-input" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} />
            </Field>
          </div>
          <div className="ui-row">
            <Button variant="danger" type="submit" disabled={typed.trim() !== confirm || runnable.length === 0}>
              {confirmButton ?? title}
            </Button>
            <Button onClick={() => onClose([])}>{t("ui.bulk.cancel")}</Button>
          </div>
        </form>
      </section>
    );
  }

  const c = bulkCounts(results ?? []);
  return (
    <section className="ui-bulk ui-stack" aria-label={title}>
      <h3 className="ui-flush">{title}</h3>
      {note}
      {running ? (
        <Notice tone="info" title={t("ui.bulk.running", { done: c.done + c.failed, count: c.done + c.failed + c.running + c.waiting })}>
          {t("ui.bulk.keepOpen")}
        </Notice>
      ) : (
        <Notice tone={c.failed > 0 ? "err" : "ok"} title={t("ui.bulk.summary", { done: c.done, skipped: c.skipped, failed: c.failed, waiting: c.waiting })} />
      )}
      <BulkList results={results ?? []} showWaiting />
      <div className="ui-row">
        {running ? (
          <Button
            disabled={stop.current}
            onClick={() => {
              stop.current = true;
              setResults((r) => (r ? [...r] : r));
            }}
          >
            {t("ui.bulk.stop")}
          </Button>
        ) : (
          <>
            {failed.length > 0 && (
              <Button
                variant="primary"
                onClick={() => {
                  const again = todo.filter((it) => failed.includes(it.key));
                  setTodo(again);
                  start(again);
                }}
              >
                {t("ui.bulk.retry", { count: failed.length })}
              </Button>
            )}
            <Button onClick={() => onClose(failed)}>{t("ui.bulk.close")}</Button>
            {auditLink && runId && (
              <a className="ui-btn ui-btn-sm" href={`#/audit?bulk=${runId}`}>
                {t("ui.bulk.audit")}
              </a>
            )}
          </>
        )}
      </div>
    </section>
  );
}

function BulkList({ results, showWaiting }: { results: readonly BulkResult[]; showWaiting: boolean }) {
  const { t } = useTranslation();
  return (
    <ul className="ui-bulk-list">
      {results.map((r) => (
        <li key={r.key}>
          <span className="ui-break">{r.label}</span>
          {(showWaiting || r.state !== "waiting") && <Badge tone={tones[r.state]}>{t(`ui.bulk.states.${r.state}`)}</Badge>}
          {r.message && <span className="ui-hint ui-break">{r.message}</span>}
        </li>
      ))}
    </ul>
  );
}
