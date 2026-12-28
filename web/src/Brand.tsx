// SPDX-License-Identifier: AGPL-3.0-or-later

import { Lifebuoy } from "@phosphor-icons/react";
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

/** The operator's support link, beside the docs in the sidebar's foot. */
export function SupportLink({ className }: { className: string }) {
  const { t } = useTranslation();
  const { supportUrl } = useBrand();
  if (supportUrl === "") return null;
  return (
    <a href={supportUrl} className={className} {...newTab(supportUrl)}>
      <Lifebuoy size={14} aria-hidden="true" />
      {t("branding.links.support")}
    </a>
  );
}

/** The operator's imprint and privacy links, those that are set, as list items. */
export function LegalItems() {
  const { t } = useTranslation();
  const { imprintUrl, privacyUrl } = useBrand();
  return (
    <>
      {imprintUrl !== "" && (
        <li>
          <a href={imprintUrl} {...newTab(imprintUrl)}>
            {t("branding.links.imprint")}
          </a>
        </li>
      )}
      {privacyUrl !== "" && (
        <li>
          <a href={privacyUrl} {...newTab(privacyUrl)}>
            {t("branding.links.privacy")}
          </a>
        </li>
      )}
    </>
  );
}

/** One line below the login form: the operator's links and the licenses. */
export function LoginLinks() {
  const { t } = useTranslation();
  const { supportUrl } = useBrand();
  return (
    <ul className="ui-link-row">
      {supportUrl !== "" && (
        <li>
          <a href={supportUrl} {...newTab(supportUrl)}>
            {t("branding.links.support")}
          </a>
        </li>
      )}
      <LegalItems />
      <li>
        <LicenseLink />
      </li>
    </ul>
  );
}

// A mail program opens beside the panel anyway.
const newTab = (href: string) => (href.startsWith("mailto:") ? {} : { target: "_blank", rel: "noopener noreferrer" });

/** The link to the source and its license (AGPL-3.0). It stays with an own brand. */
export function LicenseLink() {
  const { t } = useTranslation();
  return (
    <a href={sourceUrl} target="_blank" rel="noopener noreferrer">
      {t("branding.links.licenses")}
    </a>
  );
}
