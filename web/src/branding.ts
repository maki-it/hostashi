// SPDX-License-Identifier: AGPL-3.0-or-later

// The operator's brand of the panel (ADR-0104): own name, logo, colour and
// links. The server writes it into index.html (internal/ui/brand.go), so
// it is known before the first frame, also on the login page.
import { useSyncExternalStore } from "react";
import { request } from "./api";

export type Brand = { name: string; logo: string; supportUrl: string; imprintUrl: string; privacyUrl: string; hideDocs: boolean };

export type Colors = { brand: string; onBrand: string; light: string; dark: string };

export type BrandingSettings = { name: string; color: string; supportUrl: string; imprintUrl: string; privacyUrl: string; hideDocs: boolean };
export type Branding = BrandingSettings & { logo: string; colors?: Colors };

export const defaultName = "Hostashi";

/** Where the source and its license are (AGPL-3.0). A changed build names its own source here. */
export const sourceUrl: string = (import.meta.env["VITE_SOURCE_URL"] as string | undefined) || "https://github.com/maki-it/hostashi";

const none: Brand = { name: "", logo: "", supportUrl: "", imprintUrl: "", privacyUrl: "", hideDocs: false };

/** parseBrand reads the content of <meta name="hostashi-brand">. */
export function parseBrand(json: string | null | undefined): Brand {
  if (!json) return none;
  try {
    const v = JSON.parse(json) as Partial<Record<keyof Brand, unknown>>;
    const s = (k: Exclude<keyof Brand, "hideDocs">): string => {
      const x = v[k];
      return typeof x === "string" ? x : "";
    };
    return { name: s("name"), logo: s("logo"), supportUrl: s("supportUrl"), imprintUrl: s("imprintUrl"), privacyUrl: s("privacyUrl"), hideDocs: v.hideDocs === true };
  } catch {
    return none;
  }
}

let current = parseBrand(document.querySelector<HTMLMetaElement>('meta[name="hostashi-brand"]')?.content);
const listeners = new Set<() => void>();

/** currentBrand is the brand in use. */
export const currentBrand = (): Brand => current;

/** brandName is the own name or Hostashi. */
export const brandName = (): string => current.name || defaultName;

/** onBrandChange calls fn after every change. */
export function onBrandChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

/** useBrand follows the brand in use. */
export const useBrand = (): Brand => useSyncExternalStore(onBrandChange, currentBrand);

/**
 * applyBranding shows saved settings in this tab at once: texts, logo,
 * browser icon and colours. Other tabs follow with their next load.
 */
export function applyBranding(b: Branding) {
  current = { name: b.name, logo: b.logo, supportUrl: b.supportUrl, imprintUrl: b.imprintUrl, privacyUrl: b.privacyUrl, hideDocs: b.hideDocs };

  document.getElementById("hostashi-theme")?.remove();
  if (b.color) {
    const link = document.createElement("link");
    link.id = "hostashi-theme";
    link.rel = "stylesheet";
    link.href = `/api/branding/theme.css?v=${b.color.slice(1)}`;
    document.head.append(link);
  }

  const icon = b.logo || "/favicon.svg";
  const shown = document.head.querySelectorAll('link[rel="icon"], link[rel="apple-touch-icon"]');
  if (![...shown].some((l) => l.getAttribute("href") === icon)) {
    shown.forEach((l) => l.remove());
    const link = document.createElement("link");
    link.rel = "icon";
    link.href = icon;
    document.head.append(link);
  }

  for (const fn of listeners) fn();
}

export const getBranding = () => request<Branding>("GET", "/settings/branding");
export const setBranding = (s: BrandingSettings) => request<Branding>("PUT", "/settings/branding", s);
export const deleteLogo = () => request<Branding>("DELETE", "/settings/branding/logo");

export function uploadLogo(file: File) {
  const f = new FormData();
  f.append("file", file, file.name);
  return request<Branding>("PUT", "/settings/branding/logo", f);
}

/** The logo's limit, as on the server. */
export const maxLogoBytes = 512 * 1024;

// The colours of the preview, derived as in internal/branding/color.go;
// its testdata/colors.json keeps the two equal.
const lightGround = "#eef3ef";
const darkGround = "#1a2c22";
export const ink = "#0d1f1a";
const white = "#ffffff";

export const validColor = (s: string) => /^#[0-9a-f]{6}$/i.test(s);

const parse = (hex: string) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255) as [number, number, number];
const toHex = (c: number[]) => "#" + c.map((v) => Math.floor(v * 255 + 0.5).toString(16).padStart(2, "0")).join("");

function luminance(hex: string): number {
  const [r, g, b] = parse(hex).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

function shift(color: string, ground: string, to: 0 | 1): string {
  const c = parse(color);
  for (let step = 0; step <= 50; step++) {
    const t = step / 50;
    const h = toHex(c.map((v) => v * (1 - t) + to * t));
    if (contrast(h, ground) >= 4.5) return h;
  }
  return color;
}

/** deriveColors returns what the panel draws for a valid "#rrggbb". */
export function deriveColors(color: string): Colors {
  const c = color.toLowerCase();
  return { brand: c, onBrand: contrast(white, c) > contrast(ink, c) ? white : ink, light: shift(c, lightGround, 0), dark: shift(c, darkGround, 1) };
}
