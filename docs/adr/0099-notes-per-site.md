# ADR-0099 Notes per site

**Status:** Accepted (Kim, 2026-12-17: option B). **Date drafted:** 2026-12-17. **Decides:** Kim. **Related:** ADR-0018 (public API), ADR-0035 (roles), ADR-0072 (display name), ADR-0073 (MCP server), ADR-0088 (agency role), ADR-0094 (instance migration).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants a free-text note per site for contacts and special cases, for example "customer X, contact Y, never update plugin Z without asking" [V: Kim, 2026-12-17].
- Today such facts live outside the panel. The only free text a site has is its display name, at most 64 characters, which every role with the site sees and changes (`sites.title:write`, ADR-0072) [V: migration 0065, `internal/authz/authz.go`].
- Roles: admins and managers reach every site; an agency and a user only the sites granted to them (ADR-0035, ADR-0088) [V: `internal/authz/authz.go`]. Kim hosts sites of a web designer colleague who has the agency role [V: project notes, 2026-12-02].
- A note about a customer often holds things the customer or the agency should not read, for example prices, complaints or "pays late" [A].
- People put passwords into free-text fields if they can [A]. The panel database seals only known secret fields with AES-256-GCM; other columns are plain text in `/var/lib/hostashi/hostashi.db` and go along with an instance migration (ADR-0094) [V: `internal/secrets`, ADR-0094 context].
- Site tables reference `sites (id)` with `ON DELETE CASCADE` [V: migrations 0006, 0015].

## Options

| Option | Pro | Contra |
|---|---|---|
| A. One internal note per site, admins and managers read and write it | Simple; nothing about a customer leaks to the customer or the agency; one table | An agency cannot keep its own notes in the panel |
| **B. Like A, plus a second note the agency of the site sees and edits** | Agency gets notes for its own customers; internal remarks stay internal | Two notes per site, more API and UI |
| C. One note, every role with the site sees it | Smallest | Internal remarks reach customers; Kim would have to keep them out by hand |
| D. Notes as Markdown with formatting | Headings, lists, links | Renderer and sanitiser in the panel, an XSS surface for little gain |

## Recommendation

**Option B** (Kim, 2026-12-17: "additionally an agency note"). Two notes per site: an internal note and an agency note.

1. **Who.**
   - *Internal note:* admins and managers read and write it (`sites.note.internal:read`, `sites.note.internal:write`, manager site actions). Agencies and users see neither the note nor that one exists.
   - *Agency note:* admins, managers and an agency with a grant for the site read and write it (`sites.note.agency:read`, `sites.note.agency:write`, agency site actions as in ADR-0088). Users see nothing.
   - Token scopes `sites:read` / `sites:write`, as for the other site actions.
2. **Content.** Plain text, up to 10,000 characters per note, line breaks and tabs kept, other control and format characters refused (as for the display name). The panel shows it as text and makes `http(s)://` links and email addresses clickable; nothing else is interpreted. Not Markdown (option D).
3. **Not for secrets.** Each card says "No passwords: notes are stored in plain text". The panel does not try to detect secrets.
4. **Storage.** Migration 0092: table `site_notes (site_id INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE, kind TEXT NOT NULL CHECK (kind IN ('internal', 'agency')), body TEXT NOT NULL CHECK (length(body) <= 10000), updated_at, updated_by, PRIMARY KEY (site_id, kind))`. An empty note deletes its row. A separate table keeps the notes out of the site list query and out of `siteJSON`, so they cannot reach other roles by accident. Notes never go to the agent.
5. **Lifecycle.** Deleting a site deletes both notes. A domain change or a pool move keeps them (same site). A clone or staging copy does not copy them. Parking a site (ADR-0048) drops them. Taking a grant away from an agency keeps the agency note for the next agency or for the admins. An instance migration (ADR-0094) carries them with the panel database.
6. **API.** `GET` and `PUT /api/v1/sites/{name}/notes/internal` and `…/notes/agency` with `{ "body": "…" }`, each with its own action; the answer also gives `updatedAt` and `updatedBy`. A role without the internal note gets 403 on its route for every site alike, so an agency does not learn whether an internal note exists (implementation note, 2026-12-18: one route per kind, as the route table needs one action per route). The site list carries `notes: ["internal", "agency"]` only with the kinds the caller may read and that are not empty. OpenAPI updated.
7. **Audit log.** Entry `site.note` with the site, the kind and the old and new length, not the text, so the audit log does not become a second copy of the notes that outlives a deleted note.
8. **Panel.** A card "Notes" on the site's Overview tab. Admins and managers see two text areas, "Internal (only admins and managers)" and "Agency (also the agency of this site)"; an agency sees only the agency note; users see no card. Each with Save and "last changed by … on …". A small note icon in the site list for sites with a note the caller may read, with the first line as tooltip. Screenshots before the UI PR.
9. **Not now.** No search in notes (Ctrl K), no note history, no MCP tool (the fixed tool list of ADR-0073 would need an addendum), no notes on parked domains, no note for users.
10. **Docs.** The sites page and the roles page in English and German describe the notes.

## Consequences

- Admins and managers keep internal customer facts next to the site; the agency of a site has its own note there; users notice nothing.
- Notes are plain text in the panel database and go along with an instance migration; the card warns against passwords.
- One migration (0092), four site actions, one API route with two kinds, one card.
- If Kim later wants search or a note for users, each is an addendum.
