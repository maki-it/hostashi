// SPDX-License-Identifier: AGPL-3.0-or-later

import { MapPinPlus, Plus, Trash } from "@phosphor-icons/react";
import { useEffect, useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import { ApiError } from "./api";
import {
  fail2banMessage,
  getNeverBlock,
  neverBlockWidth,
  setNeverBlock,
  wideBits4,
  wideBits6,
  type NeverBlock,
  type NeverBlockEntry,
} from "./fail2ban";
import { Button, Card, Field, IconButton, Notice, UnsavedNote } from "./ui";

type Draft = { address: string; note: string };

const toDrafts = (l: NeverBlockEntry[]): Draft[] => l.map((e) => ({ address: e.address, note: e.note ?? "" }));

const toEntries = (d: Draft[]): NeverBlockEntry[] =>
  d
    .filter((e) => e.address.trim() !== "" || e.note.trim() !== "")
    .map((e) => (e.note.trim() ? { address: e.address.trim(), note: e.note.trim() } : { address: e.address.trim() }));

const same = (a: NeverBlockEntry[], b: NeverBlockEntry[]) => JSON.stringify(a) === JSON.stringify(b);

// NeverBlockCard edits fail2ban's never-block list (ADR-0078 addendum 2):
// addresses and ranges that no jail blocks, SSH included. It saves at once
// and has no rollback, because the list can only lift blocks, never add
// one. The form warns about wide ranges; the server refuses ranges wider
// than a /16 or /32 and checks every entry. Addresses newly on the list
// are unblocked by the save.
export function NeverBlockCard({ onUnblocked }: { onUnblocked?: () => void }) {
  const { t } = useTranslation();
  const [nb, setNb] = useState<NeverBlock | null>(null);
  const [rows, setRows] = useState<Draft[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [done, setDone] = useState<string[] | null>(null);

  useEffect(() => {
    getNeverBlock().then(
      (l) => {
        setNb(l);
        setRows(toDrafts(l.entries));
      },
      (err: unknown) => setError(fail2banMessage(err)),
    );
  }, []);

  const entries = toEntries(rows);
  const dirty = nb !== null && !same(entries, nb.entries);
  const full = nb !== null && rows.length >= nb.maxEntries;
  const mineListed = !!nb?.yourAddress && entries.some((e) => e.address === nb.yourAddress);

  const setRow = (i: number, change: Partial<Draft>) => {
    setRows(rows.map((r, j) => (j === i ? { ...r, ...change } : r)));
    setDone(null);
  };

  const addRow = (r: Draft) => {
    setRows([...rows, r]);
    setDone(null);
  };

  // check says what is wrong (error) or risky (hint) about one address.
  function check(address: string): { error?: string; hint?: string } {
    if (!nb || address.trim() === "") return {};
    const w = neverBlockWidth(address);
    if (!w) return { error: t("server.neverBlock.notAddress") };
    const min = w.family === "v4" ? nb.minBits4 : nb.minBits6;
    if (w.bits < min) return { error: t("server.neverBlock.tooWide", { bits: min }) };
    if (w.bits < (w.family === "v4" ? wideBits4 : wideBits6)) return { hint: t("server.neverBlock.wide") };
    return {};
  }

  async function save(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    setDone(null);
    try {
      const l = await setNeverBlock(entries);
      setNb(l);
      setRows(toDrafts(l.entries));
      setDone(l.unblocked ?? []);
      if (l.unblocked?.length) onUnblocked?.();
    } catch (err) {
      setError(
        err instanceof ApiError && err.code === "never_block_rejected"
          ? t("server.neverBlock.rejected", { detail: err.message })
          : fail2banMessage(err),
      );
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card
      title={t("server.neverBlock.title")}
      actions={
        nb && (
          <div className="ui-row">
            {nb.yourAddress && !mineListed && (
              <IconButton
                label={t("server.neverBlock.addMineLabel", { ip: nb.yourAddress })}
                text={t("server.neverBlock.addMine")}
                icon={<MapPinPlus size={16} aria-hidden="true" />}
                disabled={full}
                onClick={() => addRow({ address: nb.yourAddress ?? "", note: "" })}
              />
            )}
            <Button icon={<Plus size={16} aria-hidden="true" />} disabled={full} onClick={() => addRow({ address: "", note: "" })}>
              {t("server.neverBlock.add")}
            </Button>
          </div>
        )
      }
    >
      {nb === null && !error ? (
        <p aria-busy="true">{t("common.status.loading")}</p>
      ) : (
        <form className="ui-stack" onSubmit={(e) => void save(e)}>
          <p className="ui-hint ui-flush">{t("server.neverBlock.intro")}</p>
          {rows.length === 0 ? (
            <p className="ui-hint ui-flush">{t("server.neverBlock.none")}</p>
          ) : (
            <ul className="ui-port-rows">
              {rows.map((r, i) => {
                const c = check(r.address);
                return (
                  <li key={i} aria-label={t("server.neverBlock.row", { n: i + 1 })} className="ui-port-row ui-neverblock-row">
                    <Field label={t("server.neverBlock.address")} {...c}>
                      <input
                        className="ui-input ui-mono"
                        value={r.address}
                        onChange={(e) => setRow(i, { address: e.target.value })}
                        placeholder={t("server.neverBlock.addressPlaceholder")}
                        spellCheck={false}
                        autoCapitalize="off"
                      />
                    </Field>
                    <Field label={t("server.neverBlock.note")}>
                      <input
                        className="ui-input"
                        value={r.note}
                        onChange={(e) => setRow(i, { note: e.target.value })}
                        placeholder={t("server.neverBlock.notePlaceholder")}
                        maxLength={nb?.maxNote ?? 100}
                      />
                    </Field>
                    <IconButton
                      label={t("server.neverBlock.removeLabel", { n: i + 1 })}
                      text={t("server.neverBlock.remove")}
                      icon={<Trash size={16} />}
                      danger
                      onClick={() => {
                        setRows(rows.filter((_, j) => j !== i));
                        setDone(null);
                      }}
                    />
                  </li>
                );
              })}
            </ul>
          )}
          {error && <Notice tone="err" title={error} />}
          {done !== null && !dirty && (
            <Notice tone="ok" title={t("server.neverBlock.saved")}>
              {done.length > 0 && t("server.neverBlock.unblocked", { count: done.length, list: done.join(", ") })}
            </Notice>
          )}
          <div className="ui-row">
            <Button type="submit" variant="primary" disabled={busy || !dirty}>
              {busy ? t("common.status.saving") : t("common.actions.save")}
            </Button>
            <UnsavedNote dirty={dirty} />
          </div>
        </form>
      )}
    </Card>
  );
}
