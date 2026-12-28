// SPDX-License-Identifier: AGPL-3.0-or-later

// The panel's languages (ADR-0071): English, the default and fallback,
// and German. The catalogs ship with the bundle, so i18next starts
// synchronously and the first frame is already in the right language.
import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import { ApiError, request } from "./api";
import { brandName, onBrandChange } from "./branding";
import de from "./locales/de";
import en, { type Catalog } from "./locales/en";

/** The languages of the UI. */
export const languages = ["en", "de"] as const;
export type Lang = (typeof languages)[number];

/** An account's setting: "auto" follows the browser. */
export type Language = "auto" | Lang;

declare module "i18next" {
  interface CustomTypeOptions {
    defaultNS: "translation";
    resources: { translation: Catalog };
  }
}

const isLang = (s: string): s is Lang => (languages as readonly string[]).includes(s);

/**
 * resolveLanguage turns a setting into the language shown. "auto" takes the
 * first browser language the panel has, by its primary subtag ("de-AT"
 * is German), and English when there is none.
 */
export function resolveLanguage(setting: Language, browser: readonly string[] = browserLanguages()): Lang {
  if (setting !== "auto") return setting;
  for (const tag of browser) {
    const primary = tag.toLowerCase().split("-")[0] ?? "";
    if (isLang(primary)) return primary;
  }
  return "en";
}

// browserLanguages lists the browser's languages, led by the one picked on
// the login page in this browser, if any.
function browserLanguages(): readonly string[] {
  const picked = pickedLanguage();
  const nav: readonly string[] =
    typeof navigator === "undefined"
      ? []
      : Array.isArray(navigator.languages) && navigator.languages.length > 0
        ? navigator.languages
        : navigator.language
          ? [navigator.language]
          : [];
  return picked ? [picked, ...nav] : nav;
}

// The language picked on the login page is kept in this browser only. It
// stands in for the browser's own setting: it decides the pages before
// login and the panel of accounts set to "auto", but never overrides an
// account that chose English or German.
const pickedKey = "hostashi.language";

/** pickedLanguage is the language picked on the login page in this browser. */
function pickedLanguage(): Lang | null {
  try {
    const v = localStorage.getItem(pickedKey) ?? "";
    return isLang(v) ? v : null;
  } catch {
    return null;
  }
}

/** pickLanguage shows the pages before login in a language and keeps it for this browser. */
export function pickLanguage(lang: Lang): void {
  try {
    localStorage.setItem(pickedKey, lang);
  } catch {
    // Private mode or blocked storage: the pick holds until the page reloads.
  }
  if (i18n.language !== lang) void i18n.changeLanguage(lang);
  document.documentElement.lang = lang;
}

void i18n.use(initReactI18next).init({
  resources: { en: { translation: en }, de: { translation: de } },
  lng: resolveLanguage("auto"),
  fallbackLng: "en",
  supportedLngs: [...languages],
  // The catalogs are in the bundle: no loading, no waiting.
  initAsync: false,
  // React escapes what it renders; escaping here would show "&amp;".
  // {{brand}} is the own name of the panel (ADR-0104) in every text.
  interpolation: { escapeValue: false, defaultVariables: { brand: brandName() } },
  returnNull: false,
});
document.documentElement.lang = i18n.language;
onBrandChange(() => {
  if (i18n.options.interpolation) i18n.options.interpolation.defaultVariables = { brand: brandName() };
  // The texts on the page are rendered again, as after a language switch.
  void i18n.changeLanguage(i18n.language);
});

/** currentLang is the language shown now. */
export const currentLang = (): Lang => (isLang(i18n.language) ? i18n.language : "en");

/**
 * docsUrl links a page of the public documentation in the language shown now:
 * German under hostashi.com/de/docs (ADR-0093), English under hostashi.com/docs.
 * page is the path below docs/, such as "Metrics/". The documentation is not
 * versioned: one site for every release.
 */
export const docsUrl = (page = ""): string =>
  `https://hostashi.com/${currentLang() === "de" ? "de/" : ""}docs/${page}`;

/** setLanguage shows the panel in the language of a setting and returns it. */
export function setLanguage(setting: Language): Lang {
  const lang = resolveLanguage(setting);
  if (i18n.language !== lang) void i18n.changeLanguage(lang);
  document.documentElement.lang = lang;
  return lang;
}

/** saveLanguage stores the language setting of the logged-in account. */
export async function saveLanguage(language: Language): Promise<Language> {
  const r = await request<{ language: Language }>("PATCH", "/me", { language });
  return r.language;
}

/**
 * apiErrorText is the sentence for an error of the API in the current
 * language: errors.<code> when the catalog has it, else the server's
 * English message (ADR-0071). Other errors say the server is not
 * reachable (fetch failed) or that something went wrong.
 */
export function apiErrorText(err: unknown): string {
  if (err instanceof ApiError) {
    const key = `errors.${err.code}`;
    if (i18n.exists(key)) return i18n.t(key as "errors.busy");
    const m = err.message.trim();
    return m === "" ? i18n.t("common.errors.unknown", { code: err.code }) : m.charAt(0).toUpperCase() + m.slice(1) + (/[.!?]$/.test(m) ? "" : ".");
  }
  if (err instanceof TypeError) return i18n.t("common.errors.unreachable");
  return i18n.t("common.errors.generic");
}

/**
 * areaErrorText is apiErrorText with texts of a page first: a page whose
 * codes mean something special there keeps them under <prefix>.<code>, for
 * example account.email.errors.rate_limited.
 */
export function areaErrorText(prefix: string, err: unknown): string {
  if (err instanceof ApiError) {
    const key = `${prefix}.${err.code}`;
    if (i18n.exists(key)) return (i18n.t as (k: string) => string)(key);
  }
  return apiErrorText(err);
}

export default i18n;
