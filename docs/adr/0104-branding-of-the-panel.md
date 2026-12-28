# ADR-0104 Branding of the panel

**Status:** Accepted (Kim, 2026-12-28: option A with the license link, SVG logos allowed). **Date drafted:** 2026-12-28. **Decides:** Kim. **Related:** ADR-0002 (license), ADR-0010 (scope), ADR-0013 (trademark), ADR-0027 (maintenance and parking pages), ADR-0037 (panel UI), ADR-0038 (web database tool), ADR-0044 (outgoing email), ADR-0071 (languages), ADR-0088 (agency role), ADR-0094 (instance migration).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants more white-label options [V: Kim, 2026-12-28]. Clients and agencies log in to the panel and get its emails (ADR-0035, ADR-0088).
- White label is "later" in `02-vision-scope.md`, and ADR-0010 puts it out of v1 and asks for an ADR before scope changes [V].
- Adjustable today: maintenance and parking pages with a default page (ADR-0027), and the sender name and address of the panel's emails [V: `internal/mail/config.go`]. The built-in pages do not name Hostashi [V: `internal/statuspage/builtin`].
- Fixed today [V]: mark, name and colours in the panel and at login (`web/src/Shell.tsx`, `web/src/App.tsx`, `web/src/ui/tokens.css`), browser title and icons (`web/index.html`), header, subjects and footer of the emails (`internal/mail`), the look and some messages of the database tool (`packaging/adminer`), the default issuer for authenticator apps and the passkey display name (`internal/auth`), and help texts in the language files that name Hostashi.
- The panel's CSP allows styles and images only from the panel itself, plus `data:` and `blob:` images [V: `internal/ui/ui.go`]. The colour tokens are tested for WCAG AA contrast [V: `web/src/ui/tokens.test.ts`].
- License: AGPL section 13 obliges whoever **modifies** the program to offer its users the source prominently [V: `LICENSE`]. Changing a setting is not a modification in our reading [A: not legal advice]. The panel shows no license or source notice today [V: search in `web/src`].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. One brand per server, everywhere clients look** | One setting covers panel, login, emails, database tool and authenticator apps | Agencies on the server see the operator's brand, not their own |
| B. Name and logo only | Small | Colours, emails and database tool still say Hostashi |
| C. A, plus a brand per agency | Clients of an agency see only the agency | The login page needs one panel domain and certificate per agency; passkeys are bound to a domain [U: WebAuthn]; close to reseller, a non-goal for v1 (ADR-0010) |
| D. Free CSS and HTML | Anything is possible | Markup and styles from outside on the login page, breaks with every UI change |

## Recommendation

**Option A** (scope chosen by Kim, 2026-12-28). Option C can build on it with its own ADR.

1. **Settings.** Name (1 to 40 characters, no control or format characters, no `<>"`), a logo (square fits best), one accent colour, and up to three links: support (`https:` or `mailto:`), imprint and privacy (`https:`). Every field is optional; an empty field means the Hostashi default.
2. **Who.** Only admins in the browser, with the existing actions for panel settings (`settings:read`, `settings:write`); no API token scope. Changes go to the audit log, for the logo only its hash.
3. **Logo.** PNG or SVG (Kim, 2026-12-28), at most 512 KiB. The same image is the browser icon.
   - *PNG:* at most 1024 × 1024 pixels. The dimensions are checked before decoding; the panel then decodes the image with Go's standard library and stores its own re-encoded PNG, so nothing of the uploaded file is served as it came.
   - *SVG:* an SVG is a document that can carry scripts. The panel checks that it is well-formed XML with an `svg` root and without a document type declaration, and stores it unchanged; it does not try to clean it. The boundary is how it is served: always with `Content-Type: image/svg+xml`, `nosniff` and its own policy `default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox`. The panel uses it only in `<img>` elements and as the icon, never inline in a page. Opened directly, it runs no script, loads nothing from elsewhere and has no access to the panel's origin.
4. **Colour.** One `#rrggbb` value. The panel derives the tokens for accent, focus and main actions in light and dark and shifts the lightness until the contrast pairs of `tokens.test.ts` hold. Colours for errors, warnings and success stay. The settings page shows a preview and says when the colour was adjusted.
5. **Delivery.** The login page needs the brand before anyone is signed in. The panel writes name, links and icon into `index.html`, escaped, so nothing flashes; logo and a generated stylesheet are public, read-only routes below `/api/branding/`. The stylesheet contains only validated hex values. The CSP of the panel stays as it is.
6. **Where it shows.** Sidebar, login, setup and invitation pages, browser title and icon; header, subjects and footer of emails (a coloured tile with the first letter, still no images, ADR-0044 addendum 1); logo, colours and messages of the database tool (its nginx port passes the logo on from the panel, name and colours come with the ticket); the issuer for authenticator apps and the passkey display name. The links stand below the login form and in the sidebar. The link to the Hostashi documentation shows for everyone; a setting takes it away from everyone but admins (Kim, 2026-12-28).
7. **Existing logins.** Authenticator entries keep the name they were set up with; only new ones get the new name. The passkey domain does not change, so passkeys keep working.
8. **Texts.** Texts that agencies and users can see take the name from the setting. Admin-only texts about the product itself (updates, migration, server health) keep "Hostashi".
9. **What stays Hostashi.** Package, command, service names, paths, HTTP headers, API document, documentation, comments in generated files.
10. **License link.** A small neutral link "Open-source licenses" below the login form and on the account page leads to the source repository with the AGPL text. It names no version, because only admins see which one runs. It cannot be switched off in the settings. Whoever modifies the code sets the address of their own source at build time.
11. **Storage.** Migration 0096: one table with a single row for the settings and the logo. It goes along with an instance migration (ADR-0094). No agent operation is added and no new `os/exec` exception; the ticket of the database tool gets the name and the colours as typed fields, checked again by the agent.
12. **API.** `GET` and `PUT /api/v1/settings/branding`, `PUT` and `DELETE /api/v1/settings/branding/logo`, in the OpenAPI document. No MCP tool.

**Order of work:** settings, API and panel UI first (screenshots before the PR), then emails and authenticator apps, then the database tool. User documentation in English and German with each step.

## Consequences

- Clients and agencies see the operator's brand; admins still see that the product is Hostashi.
- A brand can imitate another company. Only the server's admin can set it, and that admin controls the server anyway [A].
- The public routes tell anyone who opens the login page the operator's name, which is their purpose.
- Every new text for agencies or users must use the name from the setting. A test over the language files keeps the list of allowed "Hostashi" mentions.
- This lifts the white-label exclusion of ADR-0010 for one brand per server only. Reseller functions stay out.

## Open questions for Kim

None left. Decided on 2026-12-28: one brand per server (option A), the license link as in item 10, and SVG next to PNG as in item 3.
