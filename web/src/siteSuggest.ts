// SPDX-License-Identifier: AGPL-3.0-or-later

// Suggestions for the "New site" form: a system name and a display name
// made from the first domain, so a site for "www.example.com" starts as
// "example" with the display name "example.com". The form uses them only
// while the user has not typed into those fields.

import { parseDomains, siteNameProblem } from "./sites";

// decodePunycode decodes one Punycode label body (RFC 3492, without the
// "xn--" prefix). It returns "" for input that is not valid Punycode.
export function decodePunycode(input: string): string {
  const base = 36, tMin = 1, tMax = 26, skew = 38, damp = 700;
  const out: number[] = [];
  const last = input.lastIndexOf("-");
  for (let i = 0; i < Math.max(last, 0); i++) {
    const c = input.charCodeAt(i);
    if (c >= 0x80) return "";
    out.push(c);
  }
  let n = 128, i = 0, bias = 72;
  for (let pos = last > 0 ? last + 1 : 0; pos < input.length; ) {
    const oldi = i;
    for (let w = 1, k = base; ; k += base) {
      if (pos >= input.length) return "";
      const c = input.charCodeAt(pos++);
      const digit = c >= 48 && c <= 57 ? c - 22 : c >= 97 && c <= 122 ? c - 97 : c >= 65 && c <= 90 ? c - 65 : base;
      if (digit >= base) return "";
      i += digit * w;
      const t = k <= bias ? tMin : k >= bias + tMax ? tMax : k - bias;
      if (digit < t) break;
      w *= base - t;
      if (i > 0x10ffff * 64) return "";
    }
    const len = out.length + 1;
    let delta = oldi === 0 ? Math.floor((i - oldi) / damp) : (i - oldi) >> 1;
    delta += Math.floor(delta / len);
    let k = 0;
    for (; delta > ((base - tMin) * tMax) >> 1; k += base) delta = Math.floor(delta / (base - tMin));
    bias = Math.floor(k + ((base - tMin + 1) * delta) / (delta + skew));
    n += Math.floor(i / len);
    i %= len;
    if (n > 0x10ffff) return "";
    out.splice(i, 0, n);
    i++;
  }
  return String.fromCodePoint(...out);
}

// unicodeLabel shows an IDN label ("xn--mller-kva") as Unicode ("müller");
// any other label, or one that does not decode, stays as it is.
const unicodeLabel = (l: string) => (l.startsWith("xn--") && decodePunycode(l.slice(4))) || l;

// Second-level labels that belong to the public suffix under a two-letter
// country TLD, as in "example.co.uk" or "example.com.au". A short list on
// purpose: it only keeps such suffixes out of the suggested name.
const secondLevel = new Set(["ac", "co", "com", "edu", "gov", "ne", "net", "or", "org"]);

// mainDomain is the first domain of the field without "*." and "www.",
// split into its labels, or [] when there is none.
function mainLabels(domainsText: string): string[] {
  let d = parseDomains(domainsText)[0] ?? "";
  if (d.startsWith("*.")) d = d.slice(2);
  const labels = d.split(".").filter((l) => l !== "");
  if (labels.length > 2 && labels[0] === "www") labels.shift();
  return labels;
}

/** suggestTitle is the display name for a site: its first domain without "www.", in Unicode. */
export function suggestTitle(domainsText: string): string {
  return mainLabels(domainsText).map(unicodeLabel).join(".").slice(0, 64);
}

// slug turns labels into name characters: umlauts are spelled out,
// other accents dropped, anything else outside [a-z0-9] becomes "-".
function slug(labels: string[]): string {
  return labels
    .map(unicodeLabel)
    .join("-")
    .toLowerCase()
    .replace(/ä/g, "ae")
    .replace(/ö/g, "oe")
    .replace(/ü/g, "ue")
    .replace(/ß/g, "ss")
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

// fit makes a candidate a valid name: a leading digit or the reserved
// "systemd-" prefix gets "site-" in front, and the name is cut to 32 characters (room left for suffix).
function fit(s: string, suffix = ""): string {
  if (s === "") return "";
  if (!/^[a-z]/.test(s) || s.startsWith("systemd-")) s = "site-" + s;
  return s.slice(0, 32 - suffix.length).replace(/-+$/, "") + suffix;
}

/**
 * suggestSiteName is the system name for a site from its first domain:
 * the labels without the TLD ("shop.example.com" → "shop-example"). If
 * that is too short, reserved or taken, the TLD is added ("nginx-org"),
 * then a number ("example-2"). It returns "" when nothing fits.
 */
export function suggestSiteName(domainsText: string, taken: readonly string[] = []): string {
  const labels = mainLabels(domainsText);
  if (labels.length === 0) return "";
  let suffixLen = 1;
  const n = labels.length;
  if (n >= 3 && labels[n - 1]!.length === 2 && secondLevel.has(labels[n - 2]!)) suffixLen = 2;
  const ok = (v: string) => v !== "" && siteNameProblem(v) === "" && !taken.includes(v);
  const short = labels.length > suffixLen ? fit(slug(labels.slice(0, n - suffixLen))) : "";
  if (ok(short)) return short;
  const full = fit(slug(labels));
  if (ok(full)) return full;
  const stem = short !== "" && siteNameProblem(short) === "" ? short : full;
  if (stem === "") return "";
  for (let i = 2; i < 100; i++) {
    const v = fit(stem, "-" + i);
    if (ok(v)) return v;
  }
  return "";
}
