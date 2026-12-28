// SPDX-License-Identifier: AGPL-3.0-or-later

import { useTranslation } from "react-i18next";
import { brandName, sourceUrl, useBrand } from "./branding";

/** The mark: the own logo (ADR-0104), the first letter of an own name, or Hostashi's "H". */
export function Mark() {
  const b = useBrand();
  if (b.logo) {
    return (
      <span className="app-mark app-mark-logo" aria-hidden="true">
        {/* Only ever an <img>: a script in an SVG does not run there. */}
        <img src={b.logo} alt="" />
      </span>
    );
  }
  if (b.name) {
    return (
      <span className="app-mark app-mark-letter" aria-hidden="true">
        {[...b.name][0]?.toUpperCase()}
      </span>
    );
  }
  return (
    <span className="app-mark" aria-hidden="true">
      <svg viewBox="0 0 32 32" width="18" height="18">
        <path d="M9 8v16M23 8v16M9 16h14" stroke="currentColor" strokeWidth="3.5" strokeLinecap="round" fill="none" />
      </svg>
    </span>
  );
}

/** The own name or Hostashi. */
export function BrandName() {
  useBrand();
  const name = brandName();
  return (
    <span className="app-brand-text" data-long={[...name].length > 14} title={name}>
      {name}
    </span>
  );
}

/** The operator's links: support, imprint and privacy, those that are set. */
export function BrandLinks({ className }: { className: string }) {
  const { t } = useTranslation();
  const b = useBrand();
  const links = [
    { href: b.supportUrl, label: t("branding.links.support") },
    { href: b.imprintUrl, label: t("branding.links.imprint") },
    { href: b.privacyUrl, label: t("branding.links.privacy") },
  ].filter((l) => l.href !== "");
  if (links.length === 0) return null;
  return (
    <ul className={className}>
      {links.map((l) => (
        <li key={l.label}>
          <a href={l.href} {...(l.href.startsWith("mailto:") ? {} : { target: "_blank", rel: "noopener noreferrer" })}>
            {l.label}
          </a>
        </li>
      ))}
    </ul>
  );
}

/** The link to the source and its license (AGPL-3.0). It stays with an own brand. */
export function LicenseLink() {
  const { t } = useTranslation();
  return (
    <a href={sourceUrl} target="_blank" rel="noopener noreferrer">
      {t("branding.links.licenses")}
    </a>
  );
}
