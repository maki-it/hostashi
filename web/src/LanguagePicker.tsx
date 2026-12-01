// SPDX-License-Identifier: AGPL-3.0-or-later

import { Translate } from "@phosphor-icons/react";
import { useTranslation } from "react-i18next";
import { currentLang, languages, pickLanguage, type Lang } from "./i18n";

// Each language is named in itself, so a visitor finds theirs whatever the
// page shows now.
const names: Record<Lang, string> = { en: "English", de: "Deutsch" };

// LanguagePicker sits below the pages before login: login, setup, an
// invitation, an email confirmation and the second factor. The pick is kept
// in this browser; after login an account set to English or German keeps
// its own language (ADR-0071).
export function LanguagePicker() {
  const { t } = useTranslation();
  const lang = currentLang();
  return (
    <label className="ui-auth-lang">
      <Translate size={16} aria-hidden="true" />
      <span className="ui-sr-only">{t("auth.language")}</span>
      <select className="ui-select" value={lang} onChange={(e) => pickLanguage(e.target.value as Lang)}>
        {languages.map((l) => (
          <option key={l} value={l} lang={l}>
            {names[l]}
          </option>
        ))}
      </select>
    </label>
  );
}
