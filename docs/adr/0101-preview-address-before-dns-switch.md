# ADR-0101 Preview address for a site before its DNS points here

**Status:** Proposed. **Date drafted:** 2026-12-27. **Decides:** Kim. **Related:** ADR-0026 (CloudPanel migration), ADR-0031 (DNS cut-over), ADR-0046 (page cache), ADR-0054 (site types), ADR-0056 (security headers), ADR-0059 (real client IP), ADR-0066 (access protection), ADR-0070 (staging), ADR-0076 (DNS-01), ADR-0088 (agency role), ADR-0094 (instance migration).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim picked this idea on 2026-12-26: test imported sites over HTTPS before the DNS switch, also by a colleague who looks after their own sites, without editing a hosts file.
- ADR-0031 left it open: a site can be tested only with a hosts file entry and over HTTP, "a test host name below the panel's domain is possible later" [V].
- An imported site has no certificate before the switch, so it is served over plain HTTP only [V: ADR-0031]. A WordPress whose address is `https://` then sends `/wp-admin/` to `https://<real domain>`, which has no HTTPS here yet [V: spike below].
- A plain second domain on the site is not enough: WordPress stores its address in the database, TYPO3 in `config/sites/*/config.yaml`, and both build links and redirects from it [V: spike].
- Unknown host names are refused (444, or no TLS handshake) [V: `internal/web/nginx.go`].
- nginx in the installer's setup has `sub_filter`; the maintenance pages use it already [V: `internal/web/nginx.go`].

## Spike (2026-12-26)

nginx 1.24, PHP 8.3, WordPress 7.2 and TYPO3 13.4.42, both installed for a made-up `https://` domain. A TLS server for the preview name passed requests over a Unix socket to the site's own server block with the **real** domain as `Host`, and translated the answer back. The application files and databases were not changed. Checked with curl and Chromium:

| Check | Result |
|-------|--------|
| WordPress front page, REST index, dashboard, editor page | 200, no real domain left in the HTML or JSON [V] |
| WordPress login, saving a post through the REST API, opening it | works [V] |
| TYPO3 front page, backend login, dashboard with its module menu | works [V] |
| TYPO3 without `SERVER_PORT=443` on the Unix socket | 500, trusted host check fails [V] |
| Link to the preview address typed into a post | **stored in the database as the preview address** [V] |

Not tested: shops and payment plugins, page builders, multisite, several languages on separate domains, uploads, WebSockets.

## Options

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Translating proxy in nginx: the site sees its real domain, the visitor sees the preview name** | No change to files or database, so the final sync and the switch need no cleanup; the same for WordPress, TYPO3 and other PHP software; no new process | Text replacement misses addresses built in JavaScript or stored in unusual encodings; content saved in the preview can contain the preview address |
| B. Add the preview name as a domain and rewrite the application (`search-replace`, TYPO3 base) | The application really runs there | Changes the copy that goes live, must be undone, a final sync overwrites it, own code per application |
| C. A staging clone (ADR-0070) under a test domain | Exists today | Tests a copy, not the site that goes live; doubles files and databases; TYPO3 needs manual steps |
| D. Keep the hosts file | Nothing to build | HTTP only, not possible on most phones, too technical for customers |

## Recommendation

**Option A**, for static and PHP sites first.

**Preview domain (once per server)**

- An admin sets a base domain, for example `preview.example.net`, and creates one DNS record `*.preview.example.net` that points to the server. The panel checks a random name below it.
- Certificates: one wildcard certificate over DNS-01 when a DNS account covers the domain (ADR-0076). Otherwise one HTTP-01 certificate per preview; this works because the preview name already points here [A]. Such names appear in public certificate logs and count towards Let's Encrypt's limits [U], so the wildcard is recommended.
- **Use a domain that is not related to the panel.** Panel cookies are `SameSite=Strict` and the panel refuses requests a browser marks as cross-site [V: `internal/serve/auth_api.go`]. A preview below the panel's own domain counts as same-site, which weakens that protection against a hacked customer site [U]. The panel warns when the last two labels match. That is only a hint, it does not know public suffixes such as `co.uk`.

**Per site**

- "Create preview" gives the site one address `<site>-<8 random characters>.<base domain>`. The random part keeps it from being guessed; it is not a password. The address can be copied, renewed (the old one stops at once) and turned off.
- It ends by itself after 14 days [E], can be extended, and ends when the cut-over watch of ADR-0031 reports that all domains point here.
- Every answer carries `X-Robots-Tag: noindex, nofollow`. HSTS of the site is not sent.
- Access protection (ADR-0066), maintenance and hardening rules of the site apply as usual.
- Works for every site, not only imports, for example a new site whose DNS is not ready.

**nginx**

- The site gets one more server block from the same template, with its real names, listening only on a Unix socket for previews in a directory that site users cannot enter. There PHP gets `HTTPS=on` and `SERVER_PORT=443`; the client address comes from a header that only the preview server sets.
- The preview server has the preview name and certificate and passes everything to that socket with `Host: <real domain>`. It translates `Origin` and `Referer` on the way in, and `Location`, cookie domains and the site's own domains in HTML, CSS, JavaScript, JSON and XML on the way out (`https://`, `http://`, `//` and the JSON form `https:\/\/`).
- Answers are not compressed between the two blocks. The page cache is bypassed, so previews never fill the live cache.
- All values are validated host names, so no nginx syntax can get in. No snippet runs in the preview server itself.

**Storage, API and UI**

- Migration 0093: table `site_previews` (site, label, created by, created at, expires at), removed with the site. The base domain is a setting.
- `GET/PUT/DELETE /api/v1/settings/preview-domain` (admin), `GET/POST/DELETE /api/v1/sites/{name}/preview`, with OpenAPI, CLI through `hostashi api`, and audit entries.
- Admins, managers, and agencies and users on their own sites may create a preview [A: Kim decides, question 2].
- UI: a card "Preview" on the site's domains tab and a link in the CloudPanel plan. Screenshots go to Kim before the PR.

## Limits to state in the UI and docs

- **For looking and testing, not for editing.** Content saved in the preview can contain the preview address, and the next import run may overwrite it.
- The site is real: forms send mail, shops can charge cards, cron jobs run if they are on.
- Requests the site sends to its own domain, such as WordPress's loopback check, still reach the old server until DNS changes [A: normal name resolution].
- Logins bound to the real domain (passkeys, OAuth, reCAPTCHA) and licenses bound to it may fail [U].

## Consequences

- No new `os/exec` exception, no new process, no change to site files.
- Every active preview adds two server blocks and a reload. Text replacement costs some CPU, only for previews [A].
- A new public way to reach a site before its launch. Random name, `noindex`, expiry and the site's own access rules limit it, but anyone with the link can open it.
- Effort [E]: 4 to 5 PRs: nginx part with tests; setting, certificate and migration; API and expiry; UI; docs in English and German.
- Tests: golden files, header and body translation against real nginx, spoofed client address header, socket not reachable by a site user, expiry and renewal, a site deleted with an active preview, and an installer test that opens a WordPress preview over HTTPS.

## Open questions for Kim

1. Accept option A, the translating proxy?
2. May agencies and users create previews for their own sites? Recommended: yes, so your colleague can test without you.
3. Which base domain on your server? Recommended: a domain unrelated to the panel address, because it must not share the domain of the panel. The name stays out of this repository.
