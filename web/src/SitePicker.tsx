// SPDX-License-Identifier: AGPL-3.0-or-later

import { MagnifyingGlass, X } from "@phosphor-icons/react";
import { useId, useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Button, Field, IconButton } from "./ui";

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
  /** What is picked: sites (the default) or parked domains, which only changes the wording. */
  kind?: "sites" | "domains";
};

/**
 * SitePicker picks the sites an account may reach (ADR-0035, ADR-0088).
 * With more than a handful of sites it gets a search, buttons for every
 * match and for none, and shows the picked ones above the list, each with
 * a button that takes it out, so a pick stays visible while the list is
 * filtered.
 */
export function SitePicker({ sites, value, onChange, legend, hint, disabled = false, kind = "sites" }: SitePickerProps) {
  const { t } = useTranslation();
  const k = kind === "domains" ? "users.domainPicker" : "users.picker";
  const [query, setQuery] = useState("");
  const hintId = useId();
  // Parked domains always get the full layout, so that both pickers on the
  // invite form look alike.
  const many = kind === "domains" ? sites.length > 0 : sites.length > searchFrom;
  const shown = many ? matchSites(sites, query) : [...sites];
  const picked = new Set(value);
  const set = (next: Set<string>) => onChange(sites.filter((s) => next.has(s)));
  const toggle = (site: string, on: boolean) => {
    const next = new Set(picked);
    if (on) next.add(site);
    else next.delete(site);
    set(next);
  };

  return (
    <fieldset className="ui-fieldset ui-pick" aria-describedby={hint !== undefined ? hintId : undefined} disabled={disabled}>
      <legend>{legend}</legend>
      {hint !== undefined && (
        <p className="ui-hint ui-flush" id={hintId}>
          {hint}
        </p>
      )}
      {sites.length === 0 && <p className="ui-hint ui-flush">{t(`${k}.noSites`)}</p>}
      {many && (
        <>
          <div className="ui-narrow">
            <Field
              label={t(`${k}.search`)}
              actions={
                query === "" ? (
                  <span className="ui-pick-icon" aria-hidden="true">
                    <MagnifyingGlass size={16} />
                  </span>
                ) : (
                  <IconButton label={t(`${k}.clear`)} icon={<X size={16} aria-hidden="true" />} onClick={() => setQuery("")} />
                )
              }
            >
              <input
                className="ui-input"
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t(`${k}.searchPlaceholder`)}
                autoComplete="off"
                spellCheck={false}
              />
            </Field>
          </div>
          <div className="ui-row ui-pick-bar">
            <span className="ui-hint" aria-live="polite">
              {t(`${k}.picked`, { n: value.length, total: sites.length })}
            </span>
            <Button small disabled={shown.every((s) => picked.has(s))} onClick={() => set(new Set([...picked, ...shown]))}>
              {query.trim() === "" ? t(`${k}.all`) : t(`${k}.allShown`, { count: shown.length })}
            </Button>
            <Button small disabled={value.length === 0} onClick={() => set(new Set())}>
              {t(`${k}.none`)}
            </Button>
          </div>
          {value.length > 0 && (
            <ul className="ui-pick-chips" aria-label={t(`${k}.pickedList`)}>
              {value.map((s) => (
                <li key={s} className="ui-pick-chip">
                  <span>{s}</span>
                  <button type="button" aria-label={t(`${k}.remove`, { site: s })} onClick={() => toggle(s, false)}>
                    <X size={12} aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
      {sites.length > 0 && (
        <div className={many ? "ui-pick-list" : "ui-stack-tight"}>
          {shown.map((s) => (
            <label key={s} className="ui-check">
              <input type="checkbox" checked={picked.has(s)} onChange={(e) => toggle(s, e.target.checked)} />
              {s}
            </label>
          ))}
          {shown.length === 0 && <p className="ui-hint ui-flush">{t(`${k}.noMatch`, { query: query.trim() })}</p>}
        </div>
      )}
    </fieldset>
  );
}
