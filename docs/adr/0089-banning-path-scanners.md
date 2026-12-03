# ADR-0089 Banning path scanners with fail2ban

**Status:** Proposed. **Date drafted:** 2026-12-03. **Decides:** Kim. **Related:** ADR-0017 (hardening rules), ADR-0021 (fail2ban), ADR-0027 (maintenance pages), ADR-0033 (hardening baseline), ADR-0042 (panel on port 443), ADR-0048 (parked domains), ADR-0053 (site logs), ADR-0054 (site types), ADR-0059 (real client IP), ADR-0078 (fail2ban bans in the panel).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

Kim asked whether Hostashi can do something about the bots that fill the access logs while they look for well-known files such as `.env`, `.git` or `config.js` (2026-12-03).

What happens today:

- Sites that serve files answer these requests with 404: hidden files (except `/.well-known/`), dumps, backups and editor copies never leave the server (ADR-0017) [V: `internal/web/hardening.go`]. The requests do no harm, but every one of them is a line in the site's access log, and a scanner keeps going until it has tried its whole list.
- On web3 on 2026-12-02/03, one address asked a WordPress site for about 120 paths in 35 seconds (`/wp-includes/*/`, `/vendor/phpunit/…`, `/ALFA_DATA/`, `/cgi-bin/`, `/admin/fckeditor/…`), answered with 403 and 404 [V: site access log via the panel]. A static site got repeated `GET /wp-admin/install.php` from Cloudflare addresses (`104.22.43.77`, `172.64.192.110`, `172.71.172.58`, inside Cloudflare's `104.16.0.0/13` and `172.64.0.0/13`), so from Cloudflare Workers, not from a visitor behind Cloudflare [V: same log, ranges in `internal/agentapi`]. The same static site got `POST /xmlrpc.php` from "Jetpack by WordPress.com" [V].
- fail2ban runs the jails `sshd`, `hostashi-panel`, `hostashi-site-auth` and `recidive`; bans go into nftables, an IPv6 address is banned with its /64 [V: `packaging/fail2ban/hostashi.conf`, `hostashi-nftables.conf`]. The panel shows the jails and can unblock an address (ADR-0078). Thresholds cannot be changed in the panel by design.
- Each site writes `/var/log/nginx/sites/<site>/access.log`, root-owned so a site cannot write fake lines (ADR-0021). Requests for unknown host names (scans by IP) go to the default server, which answers 444 and logs to `/var/log/nginx/hostashi/access.log` [V: `internal/web/nginx.go`].
- Sites with "Real client IP" on (ADR-0059) see the visitor's address, but a ban of that address does not stop traffic that comes through the proxy. Trusted proxy ranges are in fail2ban's `ignoreip` only when a site uses them [V: `internal/f2bproxies`].

## Options

**Part 1: what reacts to scanners**

| Option | Pro | Contra |
|---|---|---|
| A. Nothing, only filter the log view | No risk of banning anyone | The scanner keeps going; the log files keep growing |
| **B. A fail2ban jail that counts requests for bait paths** | Uses what is already installed and shown in the panel (ADR-0021, ADR-0078); a scanner is cut off after a few requests on all sites at once | The first requests still land in the log; shared addresses can be banned (see risks) |
| C. nginx `limit_req` on 404s | No extra daemon | Throttles, does not stop; hits slow real visitors with broken links too; needs a zone per site |
| D. A block list from outside (CrowdSec, AbuseIPDB) | Bans scanners before they try here | A data flow to a third party and an account; ADR-0021 put CrowdSec after v1 |

**Part 2: where fail2ban reads the hits**

| Option | Pro | Contra |
|---|---|---|
| A. The site access logs with a regex over the request line | No nginx change | A glob over one file per site (new sites need a reload); the regex runs over text the attacker writes (path, user agent), so log injection must be ruled out by hand [U]; every line of every site is parsed |
| **B. nginx decides and writes a separate log with only time and address** | nginx matches path and status with one `map`; the file holds `$msec $remote_addr` and nothing an attacker controls, so the filter cannot be tricked; one small file for the whole server | One more `access_log` line per server block; the bait list lives in the nginx template |

## Recommendation

**1B + 2B: a fifth jail `hostashi-scanner`, fed by a scanner log that nginx writes.**

### What counts as a hit

A request counts when **both** are true:

1. The answer is **403, 404 or 444**. A site that really has the path (a Spring app with `/actuator/`, a site that keeps a `phpinfo.php`) answers 200 and is never counted. Redirects (301 to HTTPS or to the bare domain) do not count, so one bait request counts once, not twice.
2. The path of `$request_uri` (up to `?`, case-insensitive) matches the **bait list**. `$request_uri` is the original request, so a front controller that rewrites to `/index.php` does not hide the path. A percent-encoded path (`/%2eenv`) is not matched; that only means a missed hit, never a wrong one.

The bait list is fixed in the code (`internal/agentapi`), pinned by tests, and only holds paths that no browser asks for on its own and no page links to:

| Group | Paths |
|---|---|
| Secrets and version control | `.env` and `.env.*` at any depth; `/.git/`, `/.svn/`, `/.hg/`, `/.aws/`, `/.ssh/`, `/.docker/`, `/.htpasswd`, `/.DS_Store`, `/.vscode/sftp.json`, `/sftp-config.json` |
| Configuration copies and dumps | `/wp-config.php` with `.bak`, `.old`, `.orig`, `.save`, `.swp`, `.txt` or `~`; `/(backup\|dump\|database\|db).sql` with optional `.gz` or `.zip` |
| Info pages | `/phpinfo.php`, `/info.php`, `/php_info.php`, `/server-status`, `/server-info` |
| Known exploits and web shells | `/vendor/phpunit/`, `/cgi-bin/`, `/_ignition/execute-solution`, `/actuator/`, `/boaform/`, `/HNAP1`, `/ALFA_DATA/`, `/admin/fckeditor/` |

Never on the list:

- `/.well-known/` and everything under it (RFC 8615, ACME) [A: excluded by the regex itself, a test pins it].
- **`config.js`, `config.json`, `test.php`** and other names a real site may reference and lose: a page that links a missing `config.js` would get every visitor banned after five page views.
- **`/wp-login.php`, `/xmlrpc.php`, `/wp-admin/`**: WordPress apps and Jetpack call them legitimately, also on sites that are no longer WordPress [V: Jetpack on web3]. Brute force against WordPress stays a matter for `hostashi-site-auth` and the hardening rate limit.
- **`/autodiscover/`**: mail clients ask the domain for it on their own [U].
- Generic folders (`/admin/`, `/uploads/`, `/images/`, `/backup/`): too many sites have them.

Changes to the list come by pull request with a reason, like any other code.

### nginx

- Two `map`s at the `http` level: one over `$request_uri` for the bait list, one over `$status` combined with it, giving `$hostashi_scanner` = 1 or 0. Maps are evaluated when the log line is written, so `$status` is the final status [U: nginx docs].
- `log_format hostashi_scanner '$msec $remote_addr';` and in every server block that serves visitors: `access_log /var/log/nginx/hostashi/scanner.log hostashi_scanner if=$hostashi_scanner;`. That covers sites of every type, redirect domains, parked domains, maintenance and disabled sites, the default server (scans by IP, status 444) and the panel's server blocks.
- **Not** in the server blocks of a site with "Real client IP" on, and not in the panel's when the panel's own setting is on: the address there is the visitor behind the proxy, and a ban could not stop that traffic (ADR-0059). Blocking there is the proxy's job (for example Cloudflare's WAF rules); the site card says so.
- The site's own access log is unchanged: the first hits of a scanner stay visible there, and the site owner can see that the site was scanned.
- `logrotate` already covers `/var/log/nginx/hostashi/*.log` [V: `internal/logrotate`].

### fail2ban

```ini
[hostashi-scanner]
enabled = true
backend = auto
filter = hostashi-scanner
logpath = /var/log/nginx/hostashi/scanner.log
port = http,https
findtime = 10m
maxretry = 5
bantime = 1d
```

- **Filter:** `failregex = ^\d+\.\d+ <ADDR>$` with `datepattern = {EPOCH}` [U: fail2ban syntax, the installer test checks it against the real daemon]. The line holds nothing but a number and an address that nginx wrote, so there is nothing to inject.
- **Thresholds:** 5 hits in 10 minutes. A scanner asks for dozens to hundreds of paths within a minute [V: web3]; a person who mistypes a URL does not hit five baits [A]. **Ban for one day, web ports only**, so a wrong ban never cuts SSH. With a ban of one day, `recidive` (3 bans within one day) does not escalate scanner bans to a week on all ports [A: the second ban can only start after the first one ended].
- **Never banned in this jail:** loopback, the trusted proxies of ADR-0059, the never-block list below, and **always the shipped Cloudflare ranges**, whether a site uses the Cloudflare preset or not. Cloudflare Workers scan from these ranges [V: web3], and a ban of an edge would cut off every visitor of every site behind Cloudflare on that edge. fail2ban reads a jail's own `ignoreip` instead of the `[DEFAULT]` one [U], so `f2bproxies` writes the scanner jail's line in full.

### Panel

On the Firewall page, tab **Blocked addresses** (ADR-0078):

- The jail appears as "Scanners" ("Requests for files like .env or .git that every scanner tries") with its counters, and its bans can be unblocked like the others.
- **A switch On/Off** for this jail only. Off writes `[hostashi-scanner] enabled = false` into `/etc/fail2ban/jail.d/hostashi-scanner.local` and reloads fail2ban through systemd, like `f2bproxies` does today. The other four jails keep no switch.
- **A never-block list** ("Never block these addresses"), server-wide for **all** Hostashi jails, for the admin's office, a monitoring server or a customer's company network. At most 64 entries, IPv4 or IPv6 addresses or ranges, parsed with `net/netip`; refused are `0.0.0.0/0`, `::/0`, IPv4 shorter than `/8`, IPv6 shorter than `/16`, and loopback (already excluded). This also covers the self-lockout risk ADR-0021 names, beyond this jail.
- Both are admin only (`firewall:write`), go into the audit log with old and new values, and are in the API (`GET`/`PUT /api/v1/firewall/fail2ban`, OpenAPI record) and the CLI (`hostashi firewall scanner on|off`, `hostashi firewall never-block …`).
- Health: the doctor warns when the jail is switched on but not running, as for the other jails (ADR-0078).

### Agent and storage

- `agentapi.Fail2banJails` gets `hostashi-scanner`, so status and unblock cover it without a new command shape in `internal/f2bctl`.
- A new typed operation `fail2ban.configure` with `{scanner bool, neverBlock []netip.Prefix}`: checks again, writes the `.local` files from fixed templates and reloads fail2ban through systemd. No new `os/exec` exception.
- The two values are settings keys (`fail2ban.scanner`, `fail2ban.never_block`); **no migration**.
- The installer writes the jail and filter on new servers and on upgrades, and `fail2ban-client -t` checks them [V: installer already runs it].

### Default

**On**, on new servers and on upgrade, with a line in the release notes. The jail only counts requests that no real visitor sends, and it bans only the web ports for a day.

## Consequences

- Scanners are cut off after five bait requests on all sites and the panel at once, for one day. The site logs get noticeably shorter, but not empty: the first hits stay, and scanners that rotate addresses or only try generic paths are not caught [A].
- One more log file (a few KB per day on a quiet server [E]), one more `access_log` per server block; nginx evaluates two maps per request [U: negligible].
- The bait list becomes part of Hostashi's behaviour; a wrong entry can ban real visitors. Tests list paths that must never match (`/.well-known/acme-challenge/x`, `/config.js`, `/wp-login.php`, `/xmlrpc.php`, `/admin/`, `/images/`).
- The never-block list also exempts its addresses from SSH and panel bans. That is intended, and it is why only admins can edit it.
- Not in this ADR: per-site switches or own bait paths, thresholds in the panel, hiding bait hits from the site logs, block lists from outside (CrowdSec).
- Work: nginx maps and log line with template tests; jail, filter and installer check; agent operation, API, CLI and `f2bproxies` extension; panel switch and list (screenshots first); docs page "Firewall" [E: 3 to 4 small PRs].

## Risks to name openly

- **Shared addresses.** Carrier-grade NAT, company networks and VPN exits put many people behind one address, and IPv6 bans cover the whole /64. One infected or curious device there blocks the others from all sites for a day. Mitigations: only bait paths count, five hits are needed, web ports only, unblock in the panel, never-block list.
- **Own addresses.** An admin who tries a bait path five times (for example to check that `.env` is hidden) blocks their own address from the sites and from a panel on port 443 (ADR-0042). Mitigation: never-block list, unblock from another address, the provider's console.
- **Sites behind a CDN or proxy.** Without "Real client IP", the address nginx sees is the proxy's. Cloudflare's ranges are always excluded; **other CDNs and own load balancers are not**, and a scanner behind them would ban the proxy for one day, which blocks every visitor through it. Mitigation: switch "Real client IP" on for such sites (then they are not counted at all), or put the proxy on the never-block list. The site card for proxy and real-IP settings says so.
- **Bait list mistakes.** An app that legitimately answers 403 or 404 on a listed path to real users (for example a Git web UI under `/.git/` that is not there) bans them. Mitigation: switch the jail off; the list is conservative and reviewed.
- **Not a security control.** The bans reduce noise and slow scanners down; they do not protect a site that really exposes `.env`. The hardening rules (ADR-0017) stay the protection.

## Open questions for Kim

1. Default on, also on upgrades? Recommendation above: yes.
