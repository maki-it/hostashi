# ADR-0095 Slowing down or blocking AI crawlers per site

**Status:** Accepted (Kim, 2026-12-07). **Date drafted:** 2026-12-07. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0005 (nginx), ADR-0017 (hardening rules, part 4), ADR-0021 (fail2ban), ADR-0029 (nginx snippets), ADR-0035 (roles), ADR-0046 (page cache), ADR-0059 (real client IP), ADR-0063 (resource usage per site), ADR-0069 (application profiles), ADR-0089 (scanner jail, rejected).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- On 2026-12-07 one WordPress site on Kim's server ran at about 40 % of its CPU core for more than seven hours, against 1 to 2 % before [V: resource usage per site, ADR-0063]. The access log showed OpenAI's `GPTBot` from one address fetching about two URLs per second, each a new combination of the site's property search filters (`/immobilien/?art=…&ort=…&preis_max=…`), each rendered by PHP in about 1.6 s [V: site access log, one timed request]. The site's `robots.txt`, written by its theme, allows `GPTBot` everything [V: fetched].
- The page cache (ADR-0046) does not help here: every filter combination is a new URL, so every request misses [A]. fail2ban (ADR-0021) bans addresses that fail, but these requests succeed with 200 [V: log].
- `robots.txt` belongs to the site: Hostashi does not write files below a site's document root, and WordPress or an SEO plugin often generates it [V: ADR-0017, this site]. Large AI crawlers say they honour `robots.txt` [U: vendor documentation], but they read it again only after some time, and some crawlers ignore it [U].
- Today the only way to stop them in nginx is a custom snippet (ADR-0029), which only admins may write [V: ADR-0035]. A snippet needs `set`/`if` chains because nginx has no AND in `if` [V: snippet tested with `internal/snippet.Check` on 2026-12-07]. That is error-prone for a common wish.
- Hostashi already renders typed per-site rules as hardening (ADR-0017 part 4, ADR-0069): they are stored in the site's profile overrides as JSON, may be changed by the site's own user (`sites.profile:write` is `ownSite`), and include a rate limit with `limit_req` [V: `internal/agentapi/hardening.go`, `internal/authz/authz.go`, `internal/web/nginx.go`].
- `limit_req` does not count requests whose key is empty [U: nginx docs]. A `map $http_user_agent` at the http level costs one regular expression match per request, cached per request [U].
- Crawlers name themselves in the User-Agent: `GPTBot`, `OAI-SearchBot`, `ChatGPT-User` (OpenAI), `ClaudeBot`, `Claude-User`, `Claude-SearchBot` (Anthropic), `PerplexityBot`, `Perplexity-User`, `CCBot` (Common Crawl), `Bytespider` (ByteDance), `Amazonbot`, `meta-externalagent`, `meta-externalfetcher` (Meta), `cohere-ai`, `Diffbot`, `DuckAssistBot`, `MistralAI-User`, `YouBot` [U: vendor pages, to be checked when the list is written]. `Google-Extended` and `Applebot-Extended` are only `robots.txt` tokens, not User-Agents, so nginx cannot see them [U]. Googlebot and Bingbot index for search and are not AI crawlers in this sense.
- A crawler can lie about its User-Agent; this ADR does not try to detect those [A].

## Options

**Where the setting lives**

| Option | Pro | Contra |
|--------|-----|--------|
| A. Nothing new, admins write snippets | No code | Admin only, fiddly, easy to get wrong |
| **B. A typed field in the site's hardening rules** | Same tab, same storage (profile overrides JSON), same role rule, profiles can set it, no migration | Hardening grows by one field |
| C. A separate setting with its own table | Clear separation | A migration, an API and a tab for one switch |

**What the switch does**

| Option | Pro | Contra |
|--------|-----|--------|
| A. Block only (403) | Simplest | Also cuts off AI search and chat answers that link to the site, which many site owners want [A] |
| B. Change the site's `robots.txt` | The polite way | Writes into the site's files; WordPress generates it; works only for crawlers that honour it, and late |
| **C. Three levels: off, slow down, block** | Owner chooses: keep AI answers but cap the load, or refuse | One more value to explain |

**How "slow down" counts**

| Option | Pro | Contra |
|--------|-----|--------|
| A. Per client address | Like the existing hardening limit | Crawlers spread over many addresses [U]; one site could still get N × the rate |
| **B. One bucket per site for all AI crawlers together** | Caps the total load on the site, whatever the number of addresses | A fast crawler starves a slow one on the same site, which does not matter here [A] |

## Recommendation

Option B for the place, option C for the levels, option B for counting:

1. **Field.** `WebHardening.AICrawlers` with the values `""` (off, default), `"limit"` and `"block"`. It is part of the profile overrides like the other hardening rules (ADR-0069); no migration. Built-in profiles leave it off. The panel shows it in the site's hardening tab as "AI crawlers: off / slow down / block", with the list of names it covers.
2. **List.** Hostashi keeps one list of AI crawler User-Agent tokens in code (`agentapi.AICrawlerAgents`), from the names above after checking each vendor's documentation. The list changes with Hostashi releases; it is not editable in the panel. Matching is case-insensitive on the token as a word.
3. **nginx.** One generated file at the http level holds `map $http_user_agent $hostashi_ai_crawler { default ""; "~*\b(?:GPTBot|…)\b" 1; }`, written only when at least one site uses the field.
   - `limit`: the site's own `limit_req_zone $hostashi_ai_crawler zone=<site>_ai:1m rate=60r/m;` and `limit_req zone=<site>_ai burst=10 nodelay; limit_req_status 429;` at the server level. Other visitors have an empty key and are never counted. 60 requests per minute with a burst of 10 for all AI crawlers together [E: a normal page view of an AI answer is a handful of requests].
   - `block`: `return 403` for AI crawlers.
   - In both levels `/robots.txt`, the ACME challenge path and the agent's health path stay open, so crawlers can still read the owner's rules. A `return` at the server level would run before any location is chosen [U: nginx rewrite phases], so the check goes into the site's locations, or into a variable that is empty for these paths; the code PR picks one and tests it against real nginx.
4. **Checks.** The agent validates the value like every hardening rule (ADR-0004). A snippet that also uses `limit_req` at the server level still works, because each `limit_req` has its own zone [U: nginx allows several]. nginx inherits `limit_req` into a location only if that location sets none of its own [U], so locations with their own limit (hardening `LimitFiles`, for example `wp-login.php`) repeat the AI crawler limit. `limit` and `block` apply to every site type that nginx serves (PHP, static, proxy, app), not to redirect sites.
5. **API and CLI.** The field goes through the existing `PUT /api/v1/sites/{name}/profile` (OpenAPI updated); the MCP server shows it in `get_site` hardening output where hardening is shown today.
6. **Docs.** A section in the English and German hardening pages (ADR-0093), including the limits below.

## Consequences

- Site owners can stop AI crawler load with one switch, without an admin and without touching `robots.txt`.
- It only works against crawlers that name themselves. Disguised crawlers, and those that rotate User-Agents, still need a CDN or the firewall [A].
- "Block" also removes the site from AI search answers of those vendors; the panel says so next to the choice.
- The crawler list ages; it is updated in Hostashi releases, like other built-in lists (for example `ConfigFileSuffixes`). A vendor that renames its crawler is missed until then.
- Requests refused with 429 or 403 still cost nginx a little but no PHP. They appear in the site's access log, so the effect is visible.
- The rejected scanner jail (ADR-0089) and the rejected block page (ADR-0092) stay rejected; this ADR bans nothing at the firewall and keeps no list of addresses.

## Open questions

None. Kim chose the three levels on 2026-12-07.
