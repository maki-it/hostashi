# ADR-0092 A page for addresses blocked by the web jails

**Status:** Rejected (Kim, 2026-12-05). **Date drafted:** 2026-12-05. **Decides:** Kim. **Related:** ADR-0005 (nginx), ADR-0021 and its addendum 1 (fail2ban, WordPress login jail), ADR-0027 and ADR-0047 (stored pages), ADR-0059 (real client IP), ADR-0066 (site passwords, jail `hostashi-site-auth`), ADR-0078 (bans in the panel, never-block list).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Decision

**Rejected (Kim, 2026-12-05): option D, the web jails keep blocking in nftables.** A block page is a convenience for a rare case: a real visitor needs 10 failed logins in 10 minutes, and unblocking and the never-block list (ADR-0078) already cover it. Option A would add a second way of blocking, nginx reloads, a delay of up to 15 seconds and blocked bots that reach nginx again, which fits badly with "security before features" and boring tech. The gap behind CDNs is real but limited to customer sites behind one, where the CDN already filters bots; the user documentation names it, and a new ADR can take it up when a customer is affected.

Correction to the draft below: showing the address or the end of the block would not need the agent to render pages per address; the value of nginx's `geo` list can carry it into the page through `sub_filter`. The recommendation would have been to show the address and say "about an hour" instead of the end time, because the time tells an attacker when to resume and `recidive` can extend the block.

The text below is the draft as proposed.

## Context

- Kim asked on 2026-12-05 whether a blocked address can see an own HTML page, like the maintenance and parking pages, instead of a refused connection.
- Today every jail bans through nftables: fail2ban adds the address to a set and a rule rejects its packets before any service sees them [V: `packaging/fail2ban/hostashi-nftables.conf`, `hostashi.conf`]. The two web jails, `hostashi-site-auth` and `hostashi-wp-login`, only cover `http,https` [V: same files, ADR-0021 addendum 1]. A blocked visitor sees "connection refused" in the browser and cannot tell why. With the WordPress login jail more real visitors behind a shared address can meet this [A].
- Behind a CDN or proxy, fail2ban reads the real client address (ADR-0059) from the site logs, but the packets come from the CDN, whose addresses are never banned [V: `internal/f2bproxies`]. So for such sites the web jails count and ban, yet the ban blocks nothing [A: follows from the two facts].
- The agent already reads fail2ban's bans, without a shell, through `fail2ban-client` with fixed arguments [V: `internal/f2bctl`, ADR-0078], and it writes nginx's configuration and reloads nginx [V: `internal/web`].
- Stored pages exist in the kinds `maintenance` and `parking`, each with a built-in page; disabled sites reuse the maintenance pages instead of a kind of their own [V: ADR-0047, `internal/statuspage`]. The page kind is a `CHECK` in the database [V: `internal/store/migrations/0013_status_pages.sql`].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. The web jails stop banning in nftables; the agent turns their bans into an nginx list and nginx answers those addresses with a page (403)** | Works behind CDNs, because nginx matches the real address (ADR-0059); one place decides per request; no new `os/exec` exception (the agent already reads the bans); pages reuse ADR-0027 | A blocked address still reaches nginx (a cheap static answer, never PHP); nginx reloads when the list changes, delayed by up to the agent's interval; a second way of blocking to explain |
| B. Keep the nftables ban, but redirect ports 80/443 of banned addresses to a separate nginx listener that serves only the page | Immediate, no nginx reload per ban | HTTPS needs the visitor's certificate on that listener (certificate by SNI variable for every domain); NAT rules next to fail2ban's table; QUIC/HTTP/3 needs its own handling; still blocks nothing behind CDNs |
| C. A custom fail2ban action that writes the address into an nginx file and reloads nginx itself | Immediate | Shell commands in fail2ban's action run as root and touch nginx's files outside the agent; one reload per ban; two writers of nginx config |
| D. Leave it | Nothing to build | Blocked visitors see a refused connection; bans stay useless behind CDNs |

## Recommendation

**Option A.**

- **Which jails.** Only `hostashi-site-auth` and `hostashi-wp-login`. Their ban action becomes fail2ban's `dummy` action, which keeps the ban in fail2ban (with its time, `recidive` and unblock as today) and touches no firewall [U: `action.d/dummy.conf` ships with fail2ban]. `sshd`, `hostashi-panel` and `recidive` keep the nftables ban: an address banned by `recidive` is still refused on all ports, so it never sees the page.
- **The list.** The agent reads the bans of the two jails every 15 seconds [E: same reading the panel uses, cached 5 s] and writes `geo $hostashi_blocked` with one line per address (IPv6 as its /64, like today's ban) into one file under nginx's Hostashi directory, sorted. It reloads nginx only when the file changed. A never-blocked address (ADR-0078) never enters the list, also when fail2ban has it banned from before.
- **What nginx does.** In every site, parked domain and the panel's server on 443, before any other location: if `$hostashi_blocked` is set, `return 403` with the block page from `/.hostashi/page/<id>/`, `Cache-Control: no-store`, without PHP. The page's assets stay reachable for the blocked address. These answers go to a separate log, never to the site access log, so the jails do not count them. A limit per address (for example 30 requests per minute) keeps a blocked bot from filling the logs [E].
- **The page.** A server-wide setting "Block page" under **Firewall › Blocked addresses**: a stored page of kind `maintenance` (as for disabled sites, ADR-0047) or a new built-in block page in English and German that says the address was blocked after failed logins, for about an hour, and whom to contact. No new page kind, so no migration.
- **Sites behind a CDN** gain a working block for the first time: nginx compares the real address. The CDN may cache a 403 for a URL [U]; `no-store` asks it not to.
- **Agent and API.** No new agent operation: the list comes from the existing reading, the page from `web.apply` (`blockPage` next to the pages it already sends). API `GET`/`PUT /api/v1/firewall/block-page`, audit `firewall.block_page`.

## Consequences

- A blocked address reaches nginx again for HTTP(S). That costs a static answer per request instead of a dropped packet; PHP is never woken, so ADR-0085's pools still go idle [A].
- A ban takes effect up to about 15 seconds later than today; an unblock in the panel lifts it on the next round or at once when the panel asks the agent to write the list [E].
- nginx reloads more often: at most once per round, only on change [E: on Kim's server a few dozen bans a day]. With many sites a reload costs memory for a short while (old workers finish their requests) [U].
- The installer's jail file changes (`banaction = dummy` for the two web jails); the container test checks that a ban shows the page with 403 and that recidive still refuses the connection.
- Work: about three PRs (agent list and nginx rule, page setting and API, panel card and docs) [E].

## Open questions for Kim

1. Should the block page show the blocked address and the end of the block? That needs the agent to render the page per address (or nginx `sub_filter`), not a static file [A]. Recommendation: no, a fixed text is enough.
