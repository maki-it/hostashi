# ADR-0078 fail2ban bans in the panel

**Status:** Accepted (Kim, 2026-11-26). **Date drafted:** 2026-11-26. **Decides:** Kim. **Related:** ADR-0021 (fail2ban), ADR-0034 (firewall rules in the panel), ADR-0035 (roles), ADR-0052 (services), ADR-0053 (site logs), ADR-0059 (real IP), ADR-0066 (basic auth and IP rules).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

fail2ban runs on every server with the jails `sshd`, `hostashi-panel`, `hostashi-site-auth` and `recidive` (ADR-0021) [V: `packaging/fail2ban/hostashi.conf`]. The panel shows only whether the service runs (Services page, doctor check `service.fail2ban` over its socket) [V: `internal/agent/doctor.go`]. Everything else needs SSH and `fail2ban-client`.

Two cases from practice:

- **A customer is locked out.** Ten wrong passwords on a password-protected site (for example a staging copy, ADR-0070) ban the visitor for one hour on ports 80 and 443; three such bans in a day ban them for a week on all ports through `recidive` [V: jail settings]. Today only the admin's shell can lift that.
- **A jail that silently counts nothing.** On web3 the jail `hostashi-site-auth` counted zero failures for a day because nginx's workers kept writing to rotated logs (fixed in PR 595) [V: web3, 2026-11-26]. "0 failed" next to a running jail was the only sign, and nobody saw it without SSH.

Constraints:

- Security before features: the panel runs without root; the agent runs typed operations only. No `os/exec` exception exists for fail2ban today; the never-ban list of trusted proxies is written as a file and fail2ban is reloaded through systemd [V: `internal/f2bproxies`, `internal/agent/agent.go`]. A new `os/exec` exception needs an ADR (project rule 1).
- fail2ban's own socket speaks Python pickle [U]; reimplementing that protocol in Go is not boring tech.
- fail2ban keeps its bans in a SQLite file, `/var/lib/fail2ban/fail2ban.sqlite3`, table `bans` [U: default `dbfile`]. It is an internal format of fail2ban.

## Options

**Part 1: what the panel shows and does**

| Option | Pro | Contra |
|---|---|---|
| A. Status only (jails, counters, banned addresses) | Read-only, no risk | The lock-out case still needs SSH |
| **B. Status plus unban of one address** | Covers both cases; unban only lifts a block, it never blocks anyone | One write operation, which needs audit and a role check |
| C. B plus editing jail settings (maxretry, bantime, own jails) and manual bans | Full control | A settings UI for fail2ban to maintain; wrong values can lock out the admin or make the jails useless; manual bans overlap with the firewall rules of ADR-0034 |

**Part 2: how the agent talks to fail2ban**

| Option | Pro | Contra |
|---|---|---|
| **A. `fail2ban-client` with fixed arguments in a new package `internal/f2bctl`** | The documented interface of fail2ban [U]; works the same on Debian 13 and Ubuntu 26.04; small | New `os/exec` exception; parses text output, so a test pins the format |
| B. Read the SQLite file, unban through the client | No exec for reading | Two ways to one daemon; the file is an internal format and lags behind the live state [A]; unban still needs exec |
| C. Speak the socket protocol (pickle) | No exec | Unpickling data in Go, own protocol code; not boring |

## Recommendation

**1B + 2A.**

**What the panel shows (Firewall page, new card "Blocked addresses").** For each Hostashi jail: whether it runs, currently failed, total failed, currently banned, total banned, and the banned addresses with the time of the ban and when it ends. Shown to admins only, like the rest of the Firewall page (`firewall:read`). A short line explains each jail in plain words ("SSH logins", "Panel logins", "Password-protected sites", "Repeat offenders").

**What the panel does.** "Unblock" next to each address, for admins (`firewall:write`), with a confirmation that names the address. It lifts the ban in that jail; an address banned by `recidive` and by a site jail is unblocked in both with one action, because otherwise the button seems to do nothing [A]. Every unblock goes into the audit log with jail and address. There is no manual ban and no settings editor; thresholds stay in the installer's file, and an own `jail.d` file stays the way to change them (ADR-0021).

**Health.** A doctor warning when one of the four jails is not running, linking to the Firewall page. A jail that runs and counts zero is normal on a quiet server, so it does not warn [A].

**Agent.** Two typed operations:

- `fail2ban.status` (read): returns the four jails. It runs `fail2ban-client status <jail>` and `fail2ban-client get <jail> banip --with-time` for each jail name from a fixed list in the code; never a jail name from the request.
- `fail2ban.unban` (write): request `{address}`. The address must be an IPv4 or IPv6 address in canonical form (checked with `netip.ParseAddr`), so no other string reaches the command line. It runs `fail2ban-client set <jail> unbanip <address>` for each of the four jails and returns the jails that had banned it.

`internal/f2bctl` is the only package allowed to start `/usr/bin/fail2ban-client`, by absolute path, with these three argument shapes, a timeout and a size limit on the output. It is added to the `no-exec` exceptions in `.golangci.yml` with a comment pointing here. No shell, no other sub-command.

**API and CLI.** `GET /api/v1/firewall/bans` and `DELETE /api/v1/firewall/bans/{address}`, described in OpenAPI (ADR-0058), and `hostashi firewall bans` / `hostashi firewall unban <address>`.

## Consequences

- One new `os/exec` exception (`internal/f2bctl`), limited to fixed sub-commands of `fail2ban-client`. No new table or migration.
- The output of `fail2ban-client` becomes an interface Hostashi depends on. Unit tests pin it with captured output of fail2ban 1.1 (Debian 13: 1.1.0-8 [V: package]); the installer test checks status and unban against the real daemon, extending the ban check of PR 595.
- Addresses are personal data. They are shown only to admins, are not stored by Hostashi, and appear in the audit log only for an unblock [A: same as the firewall rules today].
- An admin can unblock an attacker by mistake; the ban comes back after the next failures. That is the same risk as `fail2ban-client` on the shell.
- Behind Cloudflare a ban on the server does not stop the visitor, because the traffic comes from Cloudflare's addresses (ADR-0059). The card says so when a site trusts the Cloudflare preset [A].
- Work: agent package and operations, API, CLI, UI card, doctor check, wiki page "Firewall", tests [E: 4 to 5 small PRs].

## Open questions for Kim

1. ~~Firewall page or Health?~~ Decided (Kim, 2026-11-26): the Firewall page.
2. ~~Unblock in all jails at once or per jail?~~ Decided (Kim, 2026-11-26): in all jails at once.

In v1 (Kim, 2026-11-26).

## Addendum 1: many blocked addresses (Kim's request, 2026-11-27)

**Context.** Kim asked how the card looks with hundreds or thousands of blocked addresses, and wants to filter by block type and address, and the Firewall page split into two tabs. The first version had not considered it [V: code]: `fail2ban.status` sent every ban of every jail in one answer, and an agent frame holds at most 64 KiB (`agentrpc.MaxFrame`). At about 1,000 bans (an address in two jails counts twice) the answer no longer fit and the card showed only an error. Below that, the browser drew every row. `f2bctl` also cut the client's output at 256 KiB per jail (about 4,000 bans) in the middle of a line, which failed the whole reading.

**Decision.**

- The agent filters and pages. `fail2ban.status` takes `{jail, address, offset, limit}` and returns the jail counters, one page of addresses merged per address (with every jail that blocks it, newest first), the number of matches and `truncated`. A page holds at most 100 addresses; a test checks that a full page of the longest IPv6 addresses blocked in all four jails stays below half a frame. The jail filter accepts only the four names; the address filter only hex digits, `.`, `:` and `/` (at most 64 characters), and a `/` must form a valid range. A range keeps the addresses inside it; other text keeps addresses that contain it or equal it.
- `f2bctl` reads up to 4 MiB per command (about 65,000 bans per jail). Beyond that it keeps the full lines, and the panel warns that the list is incomplete; the counters stay exact.
- One reading of fail2ban (nine client processes) is kept for 5 seconds, so paging and filtering do not start them again for every keystroke; an unblock drops it.
- `GET /api/v1/firewall/bans` takes `jail`, `address`, `page` and `perPage` and answers `{jails, addresses, total, page, perPage, truncated}`. This replaces the per-jail `bans` lists, a breaking API change before 1.0. `hostashi firewall bans` reads every page and takes `-jail` and `-address`.
- The Firewall page has the tabs **Firewall** (rules and API token allowlist) and **Blocked addresses** (`?tab=blocked`, also the link target of the Health check). The rules stay mounted on the other tab, so a change waiting for confirmation is not lost.

No new `os/exec` shape, no migration.

## Addendum 2: never-block list (Kim's request, 2026-12-03)

**Status:** Accepted (Kim, 2026-12-03). **Date drafted:** 2026-12-03. **Decides:** Kim.

**Context.** Kim declined a separate jail for scanners (ADR-0089) and asked instead for a server-wide list of addresses and ranges that no jail ever blocks, for example the office, a VPN or the monitoring server. Today an admin can only unblock after the fact (this ADR) or edit fail2ban's files over SSH (ADR-0021). fail2ban already has the setting for it, `ignoreip`, and Hostashi already writes one for the trusted proxies of the sites (ADR-0059): the file `/etc/fail2ban/jail.d/hostashi-proxies.local`, which replaces the installer's `ignoreip` in `[DEFAULT]` for every jail [V: `internal/f2bproxies`]. No jail of the installer sets its own `ignoreip` [V: `packaging/fail2ban/hostashi.conf`], so the value applies to all four.

**Options.**

| Option | Pro | Contra |
|---|---|---|
| **A. Store the list in the panel's settings, send it with `web.apply`, write it into the existing `ignoreip` file next to the proxies** | No new agent operation, file, migration or `os/exec` exception; one place where `ignoreip` is written; same path as the panel's own trusted proxies (ADR-0059) | A change of the list runs a whole `web.apply` (nginx is only reloaded when its files change) |
| B. A new agent operation with its own state file in the agent | Saving does not touch nginx | A second writer of the same `ignoreip` line, which must also know the proxies after a restart; more code |
| C. `ignoreip = file:/…` with a list file fail2ban reads itself | fail2ban would pick up changes without a reload [U] | Not in the man page of fail2ban 1.1 [V: `jail.conf(5)`, Debian 13]; not boring |

**Decision: A.**

- **What an entry is.** An IPv4 or IPv6 address or a CIDR range, with an optional note of at most 100 characters on one line. The note stays in the panel; only the addresses reach the agent and the file. At most 100 entries.
- **What is refused,** in the panel and again in the agent (`agentapi.CheckNeverBan`): text that is not an address or range, zones and IPv4-mapped IPv6 addresses; ranges wider than **/16 (IPv4)** or **/32 (IPv6)**, so `0.0.0.0/0`, `::/0` or a `/8` can never switch fail2ban off; loopback (always ignored already), link-local, multicast and unspecified addresses; the same range twice. Ranges wider than /24 or /48 are allowed, and the form warns that nobody in them is ever blocked. Addresses are stored in canonical form (`203.0.113.9/24` becomes `203.0.113.0/24`, `198.51.100.7/32` becomes `198.51.100.7`).
- **Where.** A card **Never block** on the Firewall page, tab **Blocked addresses**, under the list, for admins (`firewall:read` / `firewall:write`). It has **My address** (the address the panel sees for this browser) and **Add entry**, and saves at once without rollback: the list can only lift blocks, never lock anyone out.
- **Bans already in place.** fail2ban keeps a ban that started before the address was ignored [A]. Saving therefore unblocks, in every jail, the blocked addresses that fall into a new entry (at most 100 per entry), writes each unblock into the audit log as `firewall.unban` with the reason, and the card names them.
- **Agent.** `web.apply` gets `neverBan []string`, checked in `WebApplyRequest.Validate`. The agent writes the proxies and the list sorted and deduplicated into the existing file and reloads fail2ban only when the file changed; an empty set removes the file. A failed reload is logged, as for the proxies.
- **API.** `GET` and `PUT /api/v1/firewall/never-block`, described in OpenAPI; the body is `{entries: [{address, note}]}`, an invalid entry answers 422 `never_block_rejected`. Every change goes into the audit log as `firewall.never_block` with the old and new list.

**Consequences.**

- No migration (settings key `fail2ban.neverban`), no new agent operation, no new `os/exec` exception.
- An address on the list can try passwords without limit on SSH, the panel and password-protected sites. The panel's own login limit (ADR-0021: 10 attempts in 15 minutes) and two-factor login still apply to it; SSH has only fail2ban. The card says so in its first line.
- A dynamic home address changes; the old one stays on the list until removed. The note helps to find it.
- Behind Cloudflare the never-block list does not help a visitor of a site, because fail2ban sees Cloudflare's addresses, which are ignored already (ADR-0059).
