// SPDX-License-Identifier: AGPL-3.0-or-later

import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { formatHash, type Page } from "./routes";
import { formatTypeFilter, typeFilterLabel, type TypeFilter } from "./sites";
import { PageHead } from "./ui";

/** The versions pages of the languages, one tab each on the Runtimes page. */
export const runtimes: readonly { page: Page; label: string }[] = [
  { page: "php", label: "PHP" },
  { page: "node", label: "Node.js" },
  { page: "python", label: "Python" },
];

/**
 * RuntimesHead is the head of the PHP, Node.js and Python versions pages:
 * one Runtimes page with a tab per language (C2 of the UX review). The
 * tabs are links, so each keeps its own address.
 */
export function RuntimesHead({ active, description }: { active: Page; description: ReactNode }) {
  const { t } = useTranslation();
  return (
    <>
      <PageHead title={t("server.runtimes.title")} description={description} />
      <nav className="ui-seg ui-seg-nav" aria-label={t("server.runtimes.title")}>
        {runtimes.map((r) => (
          <a key={r.page} className="ui-seg-btn" href={formatHash({ page: r.page })} aria-current={r.page === active ? "page" : undefined}>
            {r.label}
          </a>
        ))}
      </nav>
    </>
  );
}

/**
 * RuntimeSites is the number of sites on a runtime version, as a link to
 * the sites list filtered by that version. No sites, no link.
 */
export function RuntimeSites({ count, filter }: { count: number | null; filter: TypeFilter }) {
  const { t } = useTranslation();
  if (count === null) return null;
  if (count === 0) return <>0</>;
  const query = new URLSearchParams({ type: formatTypeFilter(filter) });
  return (
    <a href={formatHash({ page: "sites", query })} aria-label={t("server.runtimes.showSites", { count, name: typeFilterLabel(filter) })}>
      {count}
    </a>
  );
}
