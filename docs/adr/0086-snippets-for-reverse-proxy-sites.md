# ADR-0086 Custom nginx snippets for reverse proxy sites

**Status:** Accepted (Kim, 2026-12-01: as recommended). **Date drafted:** 2026-12-01. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0018 (API), ADR-0027 (maintenance pages), ADR-0029 (custom nginx snippets), ADR-0035 (roles), ADR-0054 (site types: Node.js, reverse proxy, redirect), ADR-0056 (security headers), ADR-0066 (basic auth and IP rules).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants own nginx directives for sites that pass requests on to an app or another server, for cases such as a WebSocket path with a long timeout, a path with its own headers or a different upstream setting [V: Kim, 2026-12-01].
- Custom snippets exist since ADR-0029: two slots per site (server block and inside Hostashi's `location /`), an allowlist of directives with typed argument checks in the panel and again in the agent, then `nginx -t` with rollback. They work today for static, PHP, Node.js and Python sites. Only admins may write them (`sites.snippets:write`) and every change goes to the audit log [V: `internal/snippet`, `internal/hosting/snippets.go`, `internal/authz/authz.go`].
- **Reverse proxy sites have no snippets.** ADR-0054 deferred them because the check works on a site's home and a proxy site has no account and no home [V: ADR-0054, "Site snippets for reverse proxy sites come later"]. The web state refuses snippets on proxy and redirect sites, the panel hides the nginx tab, and the service answers `ErrSiteType` [V: `internal/web/state.go`, `web/src/SiteNav.tsx`, `internal/hosting/snippets.go`]. The CloudPanel importer leaves a proxy site's custom directives behind with a review reason [V: ADR-0054].
- A proxy site's `location /` is rendered by Hostashi with `proxy_pass` to an `upstream` block of addresses that the agent resolved and checked (no loopback, link-local or own addresses), plus `proxy_http_version 1.1`, the `Host`, `Upgrade`, `Connection`, `X-Real-IP` and `X-Forwarded-*` headers and, for `https` targets, `proxy_ssl_verify` with the system CA [V: `internal/web/nginx.go`].
- Checked in the sandbox with nginx 1.24 (2026-12-01) [V]:
  - A second `proxy_pass`, `proxy_http_version`, `proxy_read_timeout` or `client_max_body_size` at the same level fails `nginx -t` with "directive is duplicate". So a `location /` snippet that sets one of Hostashi's own directives is refused by `nginx -t` today, with a message that does not say which slot or why.
  - A second `proxy_set_header Host` at the same level passes `nginx -t`; nginx then has two values for the header. Passing that through unchecked is a correctness risk, not a privilege one.
  - Proxy and app sites render `client_max_body_size 0` at the server level, so a server snippet that sets `client_max_body_size` fails `nginx -t` on these sites. This also affects Node.js and Python sites today.
- A snippet `location /ws { proxy_pass ...; }` on a proxy site needs the target's address. Under ADR-0029 a literal host in `proxy_pass` is resolved by nginx itself at load time, so it bypasses the agent's address checks of ADR-0054, and it does not get Hostashi's headers or the TLS verification of `location /` [V: ADR-0029 `checkProxyPass`; nginx resolves literal hosts at start U].

## Options

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Same snippets (ADR-0029) for proxy sites, without file directives, plus "own target": a `proxy_pass` to the site's own target is rendered to the checked upstream with Hostashi's connection settings** | One system, one allowlist, one check in panel and agent, same UI. The common case ("this path, same target, other timeout") is one line and stays on checked addresses with TLS verification | A small renderer rule to maintain. The person must write the target URL exactly as configured |
| B. Same snippets, nothing else | Least work | Own locations either reach the target through a literal host (bypasses the address check, no TLS verification, no forwarded headers) or not at all |
| C. Typed settings for proxy sites only (timeouts, WebSocket paths, body size, extra headers) | No free text at all | Covers only the cases we foresee; every new need is a new field and migration. Snippets with an allowlist already exist and are reviewed |
| D. Free nginx text for admins, checked only by `nginx -t` | Everything works | Rejected in ADR-0029: the nginx master runs as root and opens log paths, so free text is a path from the panel to root |

## Recommendation

**Option A.** Scope: **reverse proxy sites**, because every other site type except redirect already has snippets. Redirect sites stay without: they answer with `return` before anything else, so there is nothing to configure. The "own target" and the duplicate checks below also apply to Node.js and Python sites, so the app types behave the same.

**Slots and rendering**

- The same two slots as ADR-0029. **Server**: after Hostashi's `location /`, inside the serving server block. **location /**: inside Hostashi's `location /`, before its `proxy_pass` lines.
- Not rendered while the site is disabled or in maintenance, as for every other type (ADR-0027).
- Server snippet sets `client_max_body_size`: Hostashi leaves out its own `client_max_body_size 0`, as it already does for PHP sites (ADR-0049). Same for Node.js and Python sites. This fixes the duplicate error from Context.

**What the check allows on a proxy site**

- The ADR-0029 allowlist, with these differences:
  - No file directives: `root`, `alias`, `auth_basic_user_file`, `try_files`, `index`, `autoindex` and `fastcgi_pass` are refused with "a reverse proxy site has no files". Basic auth comes from the typed access protection (ADR-0066). This also holds when a proxy site kept its account after a type change [A: such a site has a home, but nginx serves nothing from it]. A snippet location without `proxy_pass` or `return` would serve nginx's built-in default directory, because a proxy site has no `root` [A]; Hostashi therefore renders `root /nonexistent` on proxy sites (the Debian convention for a path that never exists), so such a location answers 404.
  - In the **location /** slot, directives that Hostashi sets there itself are refused with a clear reason instead of a failing `nginx -t`: `proxy_pass`, `proxy_http_version`, and `proxy_set_header` for `Host`, `Upgrade`, `Connection`, `X-Real-IP`, `X-Forwarded-For`, `X-Forwarded-Proto`, `X-Forwarded-Host` (and `Authorization` while the access protection forwards it). Same rule for the app's `location /` on Node.js and Python sites.
  - The `Host` header stays the existing switch of ADR-0054 ("visitor's host" or "target's host").
- **Own target.** In the server slot, `proxy_pass` whose scheme, host and port equal the site's configured target (path optional, for example `proxy_pass https://app.internal:8443;` or `proxy_pass https://app.internal:8443/socket/;`) is rendered as `proxy_pass <scheme>://hostashi_proxy_<site>/<path>`, that is to the upstream of addresses the agent checked. Hostashi renders its connection lines into that location before the snippet's own lines: `proxy_http_version 1.1`, the headers above and, for `https`, the same SNI and certificate verification as `location /`. The snippet must not set those itself (same list as above). On a Node.js or Python site the same applies to `proxy_pass http://127.0.0.1:<the app's port>`.
- Any other `proxy_pass` keeps the ADR-0029 rule (literal `http(s)` host or IP, loopback only with a port, never `unix:` or variables). Named risk: such a target is resolved by nginx, not checked by the agent, and gets no TLS verification unless the snippet could set it, which the allowlist does not allow [A: rare on a proxy site, since the own target covers the usual case].

**Checks, storage, API, roles**

- The agent's `snippet.check` operation gets the site's type and, for a proxy site, its target, so it can run the proxy rules without an account. The `web.apply` path checks again, as for every snippet (ADR-0004). No new agent operation, no new `os/exec` exception.
- Storage, limits (64 KiB per slot, 500 directives), audit log and the API (`GET`/`PUT /api/v1/sites/{name}/snippets`, `sites.snippets:write`, admins only) stay as they are. No migration [V: snippets are stored per site id in `site_snippets`].
- The headers check (ADR-0056) and the access check (ADR-0066) run for proxy sites the same way they run for other types.

**Panel**

- The nginx tab appears on proxy sites, with a short hint: no file directives, `proxy_pass` to the site's own target gets Hostashi's connection settings, and an example for a WebSocket path with a long timeout. Screenshots (light and dark, German and English, phone) before the UI PR.

**Import**

- The CloudPanel importer offers a proxy site's custom directives as a snippet draft, through the same review screen as other types, instead of leaving them behind. A `proxy_pass` to the imported target becomes the own target. Separate PR, after the rest.

## Consequences

- Proxy sites can handle special paths, timeouts, headers and caching without editing generated files, which the next apply overwrites.
- The allowlist gets a site type; every rule that differs by type needs a test with a hostile example (ADR-0029).
- The own-target rule keeps snippet traffic on checked addresses with TLS verification; a snippet that uses another host is still possible and named as a risk above.
- Node.js and Python sites get the clearer error for duplicate directives in `location /`, and a server snippet may set `client_max_body_size` there too.
- Effort [E]: backend (check, agent request, renderer, tests) one PR, panel one PR, importer one PR.

## Open questions

1. ~~Proxy sites only, as recommended, or also redirect sites?~~ Decided by Kim (2026-12-01): proxy sites only, not redirect.
2. ~~Should `proxy_pass` to another host than the own target stay allowed on proxy sites?~~ Decided by Kim (2026-12-01): yes, the ADR-0029 rule applies, with the named risk.
