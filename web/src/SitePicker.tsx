// SPDX-License-Identifier: AGPL-3.0-or-later

import { MagnifyingGlass, Signpost, X } from "@phosphor-icons/react";
import { useId, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Badge, Button, Field, IconButton } from "./ui";

/** searchFrom is the number of sites from which the picker offers a search and the bulk buttons. */
export const searchFrom = 8;

/** matchSites returns the sites whose name contains the query, ignoring case and spaces around it. */
export function matchSites(sites: readonly string[], query: string): string[] {
  const q = query.trim().toLowerCase();
  return q === "" ? [...sites] : sites.filter((s) => s.toLowerCase().includes(q));
}

type SitePickerProps = {
  /** Every site that can be picked, sorted. */
  sites: readonly string[];
  /** The picked sites. */
  value: readonly string[];
  onChange: (sites: string[]) => void;
  legend: ReactNode;
  hint?: ReactNode;
  disabled?: boolean;
  /**
   * Parked domains that can be picked in the same list, after the sites and
   * marked as parked (ADR-0088 addendum 1). Only for agencies.
   */
  parked?: { domains: readonly string[]; value: readonly string[]; onChange: (domains: string[]) => void };
};

// An entry of the list: a site or a parked domain. Keys keep the two apart,
// since nothing stops a site from having the name of a domain.
type Entry = { key: string; name: string; parked: boolean };

/**
 * SitePicker picks the sites an account may reach (ADR-0035, ADR-0088).
 * With more than a handful of sites it gets a search, buttons for every
 * match and for none, and shows the picked ones above the list, each with
 * a button that takes it out, so a pick stays visible while the list is
 * filtered.
 */
export function SitePicker({ sites, value, onChange, legend, hint, disabled = false, parked }: SitePickerProps) {
  const { t } = useTranslation();
  const [query, setQuery] = useState("");
  const hintId = useId();
  const entries: Entry[] = [
    ...sites.map((name) => ({ key: "s:" + name, name, parked: false })),
    ...(parked?.domains ?? []).map((name) => ({ key: "p:" + name, name, parked: true })),
  ];
  const many = entries.length > searchFrom;
  const shownNames = new Set(many ? matchSites(entries.map((e) => e.name), query) : entries.map((e) => e.name));
  const shown = entries.filter((e) => shownNames.has(e.name));
  const picked = new Set([...value.map((n) => "s:" + n), ...(parked?.value ?? []).map((n) => "p:" + n)]);
  const pickedEntries = entries.filter((e) => picked.has(e.key));
  const set = (next: Set<string>) => {
    onChange(sites.filter((s) => next.has("s:" + s)));
    parked?.onChange(parked.domains.filter((d) => next.has("p:" + d)));
  };
  const toggle = (key: string, on: boolean) => {
    const next = new Set(picked);
    if (on) next.add(key);
    else next.delete(key);
    set(next);
  };
  const parkedBadge = <Badge tone="off">{t("users.picker.parked")}</Badge>;

  return (
    <fieldset className="ui-fieldset ui-pick" aria-describedby={hint !== undefined ? hintId : undefined} disabled={disabled}>
      <legend>{legend}</legend>
      {hint !== undefined && (
        <p className="ui-hint ui-flush" id={hintId}>
          {hint}
        </p>
      )}
      {entries.length === 0 && <p className="ui-hint ui-flush">{t("users.picker.noSites")}</p>}
      {many && (
        <>
          <div className="ui-narrow">
            <Field
              label={parked ? t("users.picker.searchAll") : t("users.picker.search")}
              actions={
                query === "" ? (
                  <span className="ui-pick-icon" aria-hidden="true">
                    <MagnifyingGlass size={16} />
                  </span>
                ) : (
                  <IconButton label={t("users.picker.clear")} icon={<X size={16} aria-hidden="true" />} onClick={() => setQuery("")} />
                )
              }
            >
              <input
                className="ui-input"
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={parked ? t("users.picker.searchAllPlaceholder") : t("users.picker.searchPlaceholder")}
                autoComplete="off"
                spellCheck={false}
              />
            </Field>
          </div>
          <div className="ui-row ui-pick-bar">
            <span className="ui-hint" aria-live="polite">
              {t("users.picker.picked", { n: pickedEntries.length, total: entries.length })}
            </span>
            <Button small disabled={shown.every((e) => picked.has(e.key))} onClick={() => set(new Set([...picked, ...shown.map((e) => e.key)]))}>
              {query.trim() === "" ? t("users.picker.all") : t("users.picker.allShown", { count: shown.length })}
            </Button>
            <Button small disabled={pickedEntries.length === 0} onClick={() => set(new Set())}>
              {t("users.picker.none")}
            </Button>
          </div>
          {pickedEntries.length > 0 && (
            <ul className="ui-pick-chips" aria-label={t("users.picker.pickedList")}>
              {pickedEntries.map((e) => (
                <li key={e.key} className="ui-pick-chip">
                  {e.parked && <Signpost size={14} aria-label={t("users.picker.parked")} className="ui-pick-parked" />}
                  <span>{e.name}</span>
                  <button type="button" aria-label={t("users.picker.remove", { site: e.name })} onClick={() => toggle(e.key, false)}>
                    <X size={12} aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {entries.length > 0 && (
        <div className={many ? "ui-pick-list" : "ui-stack-tight"}>
          {shown.map((e) => (
            <label key={e.key} className="ui-check">
              <input type="checkbox" checked={picked.has(e.key)} onChange={(ev) => toggle(e.key, ev.target.checked)} />
              {e.name}
              {e.parked && <> {parkedBadge}</>}
            </label>
          ))}
          {shown.length === 0 && <p className="ui-hint ui-flush">{t("users.picker.noMatch", { query: query.trim() })}</p>}
        </div>
      )}
    </fieldset>
  );
}
