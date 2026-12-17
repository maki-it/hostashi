# ADR-0099 Notes per site

**Status:** Proposed. **Date drafted:** 2026-12-17. **Decides:** Kim. **Related:** ADR-0018 (public API), ADR-0035 (roles), ADR-0072 (display name), ADR-0073 (MCP server), ADR-0088 (agency role), ADR-0094 (instance migration).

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
| **A. One internal note per site, admins and managers read and write it** | Simple; nothing about a customer leaks to the customer or the agency; one table | An agency cannot keep its own notes in the panel |
| B. Like A, plus a second note the agency (and user) of the site sees and edits | Agency gets notes for its own customers | Two notes per site, two cards, more API; users rarely need it [A] |
| C. One note, every role with the site sees it | Smallest | Internal remarks reach customers; Kim would have to keep them out by hand |
| D. Notes as Markdown with formatting | Headings, lists, links | Renderer and sanitiser in the panel, an XSS surface for little gain |

## Recommendation

**Option A.** B can follow as an addendum if the agency asks for it.

1. **Who.** Read and write: admins and managers (`sites.note:read`, `sites.note:write`, both manager site actions with token scopes `sites:read` / `sites:write`). Agencies and users see neither the note nor that one exists. **Open question for Kim:** is that right, or should the agency see (B) the note of its own sites?
2. **Content.** Plain text, up to 10,000 characters, line breaks and tabs kept, other control and format characters refused (as for the display name). The panel shows it as text and makes `http(s)://` links and email addresses clickable; nothing else is interpreted. Not Markdown (option D).
3. **Not for secrets.** The card says "No passwords: notes are stored in plain text". The panel does not try to detect secrets.
4. **Storage.** Migration 0092: table `site_notes (site_id INTEGER PRIMARY KEY REFERENCES sites (id) ON DELETE CASCADE, body TEXT NOT NULL CHECK (length(body) <= 10000), updated_at, updated_by)`. An empty note deletes the row. A separate table keeps the note out of the site list query and out of `siteJSON`, so it cannot reach other roles by accident. The note never goes to the agent.
5. **Lifecycle.** Deleting a site deletes its note. A domain change or a pool move keeps it (same site). A clone or staging copy does not copy it. Parking a site (ADR-0048) drops it. An instance migration (ADR-0094) carries it with the panel database.
6. **API.** `GET` and `PUT /api/v1/sites/{name}/note` with `{ "body": "…" }`; the answer also gives `updatedAt` and `updatedBy`. A `noteExists` flag in the site list is filled only for admins and managers. OpenAPI updated.
7. **Audit log.** Entry `site.note` with the site and the old and new length, not the text, so the audit log does not become a second copy of the notes that outlives a deleted note.
8. **Panel.** A card "Notes" on the site's Overview tab, for admins and managers only: text area, Save, "last changed by … on …". A small note icon in the site list for sites with a note, with the first line as tooltip. Screenshots before the UI PR.
9. **Not now.** No search in notes (Ctrl K), no note history, no MCP tool (the fixed tool list of ADR-0073 would need an addendum), no notes on parked domains.
10. **Docs.** The sites page in English and German describes the card.

## Consequences

- Admins and managers can keep customer facts next to the site; agencies and users notice nothing.
- Notes are plain text in the panel database and go along with an instance migration; the card warns against passwords.
- One migration (0092), two site actions, one API route, one card.
- If Kim later wants option B or search, each is an addendum.
