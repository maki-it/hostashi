# Fourth own review: bugs and security (2026-12-18)

**Scope:** the code on `main` at commit `98e092f` (PR 1010), with the focus on what was built since the [third own review](2026-12-03-third-own-review.md): restores by users and in place (ADR-0008 addenda 1 and 2), mail from PHP sent by the server itself (ADR-0097), instance migration (ADR-0094), token rotation (ADR-0018 addendum 1), per-site notes (ADR-0099), bulk actions (ADR-0100), the overview for non-admins, parked domains owned by agencies (ADR-0088 addendum 1), PHP request memory (ADR-0096) and AI crawler rules (ADR-0095).

**Method:** reading the code at every trust boundary, a script that compares every registered route with the authorization table, and the test suites (Go with the race detector for the touched packages, the web tests). This is a code review by the project itself. It is **not a penetration test** and does not replace one (ADR-0010, [05-security](../05-security.md) section 5.9). Every statement is marked: **[V]** verified (code read, test run or tool output), **[A]** assumption, **[E]** estimate.

## Result

No finding of any severity. Nothing had to be fixed.

The only bug seen during the review, duplicate "back up now" rows on the Backups page after switching sites, had already been found and is fixed in PR 1011 (duplicate React keys of siblings) [V].

## What was checked and found sound

| Area | What was looked at | Result |
|---|---|---|
| Authorization of all routes | a script matched every `mux.Op`/`HandleFunc` with its `allow`/`allowSite`/`sessionAllow` action and the rule in `internal/authz`; every `{name}` route without a site rule is admin-only (deleted sites, limit presets, pools, profiles, CloudPanel migrations, services); routes without a wrapper are login, setup, invitations, account security and the webhook | sound [V] |
| Restore of a snapshot | every id of `include` must be a snapshot of the current site, earlier sites of the same name stay with admins (ADR-0074) | sound [V] |
| Restore in place | live entries move into a root-owned `.restore-old-<time>` 0700 through `renameat` on open directories, `openat2` with `RESOLVE_NO_SYMLINKS`; the restore directory must still be root-owned; rollback on a failed move | sound [V] |
| Import of a restored dump | over the live database only for an in-place restore with a safety snapshot and only into the database the dump was taken of; otherwise only into a database created after the restore; the dump is opened beneath the home with `openat2`, must be a regular file of the site user | sound [V] |
| Mail from PHP (ADR-0097) | the gateway names the sender by `SO_PEERCRED`, never by the request; root refused; the panel's intake socket is 0600 below `/var/lib/hostashi` (0750) with `UMask=0077`; the From address must be on a domain of the site or a verified sender domain; Bcc removed, recipients and size bounded, rate limits per site | sound [V] |
| Token rotation | owner, scopes and site list checked against the role and grants at rotation time; a site list that loses all its sites stays limited (`site_limited`) | sound [V] |
| Site notes (ADR-0099) | one action per kind of note; the UI makes only `http(s)` and `mailto` links, rendered as text, no HTML | sound [V] |
| Overview for non-admins | filtered by `siteFilter` like the site list; no backup error texts | sound [V] |
| Parked domains of agencies | read through `allowParked`, change and delete check the owner in the service; changing the owner is an admin session action | sound [V] |
| MCP endpoint (ADR-0073) | path arguments without `/`, `\`, `.` or `..` and escaped; the inner request carries the same token and passes the same checks | sound [V] |
| Proxy targets | loopback, unspecified, link-local, multicast, IPv4-compatible and NAT64 forms and the server's own addresses refused; nginx connects only to the addresses checked when saving | sound [V] |
| Header values for nginx | allowlists per header, no control characters, `$`, braces, backslash or quotes | sound [V] |
| ZIP extraction (file manager) | entry count and unpacked bytes bounded, also against lying headers; no absolute or `..` names; symlink entries skipped; runs as the site user | sound [V] |
| PHP request log (ADR-0096) | read from the root-owned log directory 0750, regular files only | sound [V] |
| Client address | taken from `X-Real-IP` only on the nginx socket (`www-data` 0660); the TCP listener never trusts a header | sound [V] |
| Deploy webhook | HMAC or token compared in constant time; only known webhook ids count against the rate limit | sound [V] |
| CSRF | unsafe methods need a same-origin `Origin` and no cross-site `Sec-Fetch-Site`; cookies `SameSite=Strict`; API answers with `default-src 'none'` | sound [V] |

## Notes (Info)

- **Instance migration** takes the old server's state as it is: accounts, sites and settings are copied without further checks, as ADR-0094 intends. A compromised old server therefore hands over its accounts; the host key of the old server is pinned [V].
- **Webhook replay:** a signed call of a Git host can be sent again to start another deploy of the same branch. The rate limit per webhook bounds it; deploying the same commit again does no harm [A].

## Tests

- Web: 110 files, 1451 tests passed [V].
- Go with `-race`: `internal/sitemail`, `internal/backup` and `internal/auth` passed. `internal/serve` and `internal/hosting` hit the 10-minute test timeout on a 4-core machine without a race report; CI runs them without the race detector [V].
- `go vet ./...` without findings [V].

## Not checked

The agent operations of features older than the third review beyond samples, the installer scripts, the frontend beyond the test run and key check, and dependencies (CI runs `vulnerabilities.yml`).
