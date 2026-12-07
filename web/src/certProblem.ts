// SPDX-License-Identifier: AGPL-3.0-or-later

// Let's Encrypt errors as people can read them. The panel stores the raw
// error of lego (one long line with ACME problem types, URLs and status
// codes); certProblem picks out what went wrong so the UI can say it in a
// short sentence and keep the raw text one click away.

/** The kinds of failure the panel can name; "other" for the rest. */
export type CertProblemKind =
  | "elsewhere"
  | "notFound"
  | "dns"
  | "connection"
  | "tls"
  | "rateLimited"
  | "caa"
  | "rejected"
  | "txt"
  | "unreachable"
  | "other";

export type CertProblem = {
  kind: CertProblemKind;
  /** The name the problem is about, where the error names one. */
  domain: string;
  /** The address Let's Encrypt connected to. */
  ip: string;
  /** The host that answered in the end, where it is not the domain. */
  host: string;
  /** The HTTP status of that answer. */
  status: string;
  /** How many more names had a problem in the same attempt. */
  more: number;
};

const typeRe = /urn:ietf:params:acme:error:([A-Za-z]+)\s*::\s*/;
// lego writes "[domain: problem]" for each name that failed.
const domainRe = /\[([a-z0-9*][a-z0-9.*-]*\.[a-z0-9-]+): /gi;
// The address Let's Encrypt connected to leads the detail: "1.2.3.4: …" or "2001:db8::1: …".
const ipRe = /^((?:\d{1,3}\.){3}\d{1,3}|[0-9a-f]*:[0-9a-f:]+):\s/i;
const responseRe = /Invalid response from (\S+?):? "?(\d{3})/i;
const fetchRe = /Fetching (https?:\/\/\S+?):/i;
const lookupRe = /looking up (?:A|AAAA|CAA|TXT) for (\S+)/i;

function hostOf(url: string): string {
  try {
    return new URL(url).hostname.toLowerCase();
  } catch {
    return "";
  }
}

// sameSite reports whether host is the domain, or its www twin.
function sameSite(host: string, domain: string): boolean {
  const strip = (s: string) => s.toLowerCase().replace(/^www\./, "");
  return strip(host) === strip(domain);
}

/** certProblem reads a stored certificate error. Never throws; unknown text is "other". */
export function certProblem(raw: string): CertProblem {
  const domains = [...raw.matchAll(domainRe)].map((m) => m[1]!.toLowerCase());
  const p: CertProblem = { kind: "other", domain: domains[0] ?? "", ip: "", host: "", status: "", more: Math.max(0, domains.length - 1) };

  const tm = typeRe.exec(raw);
  const type = tm?.[1] ?? "";
  // The detail runs to the end of this name's problem.
  let detail = tm ? raw.slice(tm.index + tm[0].length) : raw;
  const end = detail.search(/\] \[|\]$|, url: /);
  if (end >= 0) detail = detail.slice(0, end);
  detail = detail.trim();

  const ipm = ipRe.exec(detail);
  if (ipm) p.ip = ipm[1]!;
  const resp = responseRe.exec(detail);
  if (resp) p.status = resp[2]!;
  const url = resp?.[1] ?? fetchRe.exec(detail)?.[1] ?? "";
  const answered = url ? hostOf(url) : "";
  if (!p.domain) p.domain = lookupRe.exec(detail)?.[1]?.replace(/\.$/, "").toLowerCase() ?? (url && !resp ? answered : "");

  switch (type) {
    case "unauthorized":
    case "incorrectResponse":
      if (/TXT record/i.test(detail)) p.kind = "txt";
      else if (resp && answered && p.domain && !sameSite(answered, p.domain)) {
        p.kind = "elsewhere";
        p.host = answered;
      } else p.kind = "notFound";
      break;
    case "dns":
      p.kind = /TXT/i.test(detail) ? "txt" : "dns";
      break;
    case "connection":
      p.kind = "connection";
      break;
    case "tls":
      p.kind = "tls";
      break;
    case "rateLimited":
      p.kind = "rateLimited";
      break;
    case "caa":
      p.kind = "caa";
      break;
    case "rejectedIdentifier":
    case "invalidContact":
      p.kind = "rejected";
      break;
    default:
      if (/propagation|TXT record/i.test(raw)) p.kind = "txt";
      else if (!type && /acme-v02\.api\.letsencrypt\.org|acme-staging|directory|dial tcp|i\/o timeout|no such host/i.test(raw)) p.kind = "unreachable";
  }
  return p;
}
