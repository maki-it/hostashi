// SPDX-License-Identifier: AGPL-3.0-or-later

import { request } from "./api";

/** The kinds of note a site has (ADR-0099). */
export type NoteKind = "internal" | "agency";

/** A note of a site; an empty body is no note. */
export type SiteNote = { kind: NoteKind; body: string; maxLength: number; updatedAt?: string; updatedBy?: string };

const notePath = (site: string, kind: NoteKind) => "/sites/" + encodeURIComponent(site) + "/notes/" + kind;

export const getNote = (site: string, kind: NoteKind) => request<SiteNote>("GET", notePath(site, kind));
/** Saves a note as plain text; an empty body deletes it. */
export const setNote = (site: string, kind: NoteKind, body: string) => request<SiteNote>("PUT", notePath(site, kind), { body });

/**
 * noteKinds lists the notes a role reads and writes: admins and managers
 * both, an agency the agency note of its sites, a user none.
 */
export function noteKinds(role: string): NoteKind[] {
  if (role === "admin" || role === "manager") return ["internal", "agency"];
  if (role === "agency") return ["agency"];
  return [];
}

/** A piece of a note: plain text, a web link or an email address. */
export type NotePart = { text: string; href?: string };

// Links end before blank space, quotes and angle brackets; punctuation at
// the end belongs to the sentence, not to the link.
const linkPattern = /(https?:\/\/[^\s<>"'`]+|[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,})/g;
const trailing = /[.,;:!?)\]}]+$/;

/**
 * noteParts splits a note into text and links. Only http(s) addresses and
 * email addresses become links; everything else stays text, so a note can
 * never run script or point to another scheme.
 */
export function noteParts(body: string): NotePart[] {
  const out: NotePart[] = [];
  let last = 0;
  for (const m of body.matchAll(linkPattern)) {
    let link = m[0];
    const end = trailing.exec(link);
    // Keep a closing parenthesis that pairs with one inside the link.
    if (end && !(end[0] === ")" && link.includes("("))) link = link.slice(0, link.length - end[0].length);
    const at = m.index;
    if (at > last) out.push({ text: body.slice(last, at) });
    out.push({ text: link, href: link.includes("://") ? link : "mailto:" + link });
    last = at + link.length;
  }
  if (last < body.length) out.push({ text: body.slice(last) });
  return out;
}
