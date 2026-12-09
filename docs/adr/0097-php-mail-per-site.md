# ADR-0097 PHP `mail()` per site, delivered directly from the server

**Status:** Accepted (Kim, 2026-12-09): option C, direct delivery from the server, no SMTP account per site and not through Kim's mail server; DNS records only warn, the customer sees them; Postfix only on demand; default limits 100/h and 500/day; everyone with PHP rights on a site may turn mail on. **Date drafted:** 2026-12-09. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0007 (isolation per site), ADR-0010 (v1 scope, no mail server), ADR-0015 (limits per site), ADR-0033 (hardening), ADR-0034 (host firewall), ADR-0035 (roles), ADR-0041 (secrets sealed with the server key), ADR-0044 (outgoing email through an SMTP relay), ADR-0049 (PHP settings per site), ADR-0053 (site logs).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim asked whether PHP's `mail()` works on Hostashi sites (WordPress uses it by default) and whether it can be turned on or off per site [V: Kim, 2026-12-09].
- Kim then set the goal: many customer sites run on one server; each should send **independently**, **not through Kim's own SMTP server**, and **without SMTP accounts**: the server delivers itself [V: Kim, thread, 2026-12-09, "Ohne SMTP" on the choice between an SMTP account per site and direct delivery].
- **This changes the v1 scope.** ADR-0010 keeps mail servers out of v1, and ADR-0044 rejected Postfix on the host. A send-only MTA has no mailboxes and accepts no mail from outside, but it is the outgoing half of a mail server. This ADR is the place where Kim decides that change.
- **Today `mail()` fails on every site.** It is not in `disable_functions` [V: `internal/php/php.go`], but Hostashi installs no `sendmail`, and PHP's default `sendmail -t -i` is not found [V: pool template; U: PHP manual default]. `sendmail_path` is not a setting a site may change (ADR-0049) [V].
- `mail()` starts `sendmail_path` through `/bin/sh -c` inside the PHP worker, as the site user; `disable_functions` does not stop it [U: `ext/standard/mail.c`]. The PHP unit runs with `NoNewPrivileges=yes` [V: `packaging/systemd/hostashi-php@.service`], so a setgid helper such as Postfix's `postdrop` cannot gain its group there [V: spike, see below]. Postfix's own `sendmail` therefore does not work from Hostashi's PHP units as they are; it even retries forever, so `mail()` would hang.
- Outside the PHP units (SSH shells, cron), every local user could run Postfix's `sendmail` or connect to `localhost:25` unless Postfix is locked down (`authorized_submit_users`, no listener) [U: Postfix docs].
- The kernel tells a Unix socket server the uid of the connecting process (`SO_PEERCRED`); the agent already authorizes callers this way [V: `internal/agentrpc/server.go`]. Every site has its own system user [V: ADR-0007].
- The host firewall is nftables, managed by Hostashi (ADR-0034) and does not limit outgoing traffic today [V: `internal/firewall`].
- Postfix: Debian 13 ships 3.10.13-0+deb13u1, forky/sid 3.11.8-2 [V: sources.debian.org API, 2026-12-09]; EPL-2.0 or IPL-1.0 [U]. It is a distro package like nginx, not a Go dependency, so the Go license allowlist does not apply [A]. DKIM in Go: `github.com/emersion/go-msgauth` v0.7.1 (2026-11-29), MIT [V: proxy.golang.org; U: license].
- **Deliverability with direct delivery** [U unless marked]:
  - Outgoing port 25 must be open. Many hosters block it for new accounts (Hetzner Cloud until unlocked on request). Whether web3's network allows it is not known [A].
  - The server's IPv4 and IPv6 need a PTR matching the HELO name, and that name an A/AAAA record.
  - Each sending domain needs the server in its SPF (`ip4:`/`ip6:` or `a:`), a DKIM key, and a DMARC policy that these pass. Microsoft and Google reject or junk mail that fails them; Google and Yahoo require SPF and DKIM and DMARC for bulk senders since 2024.
  - All sites share the server's IPs. A hacked site that sends spam lands the IP on blocklists, and then mail of every site on the server is rejected. Kim's mail server at Hetzner was throttled by Outlook on 2026-12-07 without any visible cause [V: Kim's notes].
  - Independence between sites is therefore only partial: separate limits, keys and logs, but one IP reputation. Separate IPv6 source addresses per site are possible later [A].

## Options

| Option | Pro | Contra |
|---|---|---|
| A. Status quo | No new surface | `mail()` keeps failing; Kim's goal not met |
| B. SMTP account per site (customer's provider) | Truly independent, no IP reputation risk | Kim does not want SMTP accounts [V] |
| **C. Postfix send-only, fed only by the panel; a small Hostashi `sendmail` hands PHP's mail to the panel over a Unix socket; the panel checks the site, signs DKIM, and passes the message to Postfix** | Proven MTA for queue, retries, per-destination pacing, TLS and bounces; the site is identified by the kernel (uid); limits, DKIM and log per site in one place; works under `NoNewPrivileges`; local users cannot bypass it | A send-only mail server on the host (scope change); Postfix to install, configure and update; an nftables output rule; DNS work per customer domain |
| D. As C, but the panel delivers to the recipients' MX itself (Go, no Postfix) | No MTA package | An MTA written by us (queue, MX fallback, greylisting, TLS, bounces): against "boring tech" |
| E. Postfix with its own `sendmail` as `sendmail_path` | Simplest | Does not work under `NoNewPrivileges` [U]; no per-site limits; any local user can send |

## Recommendation

**Option C.** Postfix does what an MTA must do; Hostashi only decides who may send what.

1. **Postfix, send-only.** The installer installs `postfix` from the distro (no `mailutils`, no `bsd-mailx`) only when the first site turns mail on (Kim, 2026-12-09), through a typed agent operation and a oneshot unit like the other on-demand installs (ClamAV, PHP versions). `main.cf` from Hostashi: `inet_interfaces = loopback-only`, `mydestination =` (empty, accepts nothing for local delivery), `relayhost =` (direct delivery), `authorized_submit_users =` (empty: nobody may use Postfix's own `sendmail`), `smtp_tls_security_level = may`, `smtpd` only on `127.0.0.1:10025` (a Unix socket did not work, see the spike), `myhostname` = the panel's host name, `smtp_address_preference = any`, message size limit 10 MiB. Postfix's port 25 is not opened in the firewall; nothing comes in.
2. **Only the panel may hand mail to Postfix.** An nftables rule in Hostashi's table allows connections to `127.0.0.1:10025` only for `meta skuid hostashi` and rejects every other uid. A server installed with `--no-firewall` has no such rule, so there the panel refuses to turn mail on. Postfix's `smtpd` there accepts only `127.0.0.1`, requires nothing else, and forwards nothing that did not come through the panel.
3. **Program.** A small Go binary `/usr/lib/hostashi/sendmail` (not `/usr/sbin/sendmail`). It accepts the sendmail flags PHP and common libraries use (`-t`, `-i`, `-oi`, `-f`, `-F`, `-r`, recipients) and rejects the rest, reads at most 10 MiB, connects to `/run/hostashi-mail/mail.sock`, and exits 0 when accepted, 75 (`EX_TEMPFAIL`) for limits, 1 for a refusal, with one line on stderr that ends up in the site's PHP error log [A: to verify in the spike]. No `os/exec`, no secret.
4. **PHP setting.** `sendmail_path = /usr/lib/hostashi/sendmail -t -i` in a `conf.d` file for FPM and CLI of every PHP version, and as `php_admin_value` in the pool, so a site cannot change it [U: `PHP_INI_SYSTEM`]. Cron jobs and `wp-cli` use the same path.
5. **Socket.** `hostashi-mail.socket` (`/run/hostashi-mail/mail.sock`, owner `hostashi`, mode `0666`) hands the socket to the panel. The panel reads `SO_PEERCRED`, maps the uid to a site, and refuses every other uid. One length-prefixed request per connection, size limit, 30-second deadline.
6. **Switch per site, off by default.** Site Email tab (App group, next to PHP; moved from the PHP tab, Kim 2026-12-09): "Send email with `mail()`", off for new and existing sites. Everyone who may change the site's PHP settings (`sites.php:write`: admin, manager, agency, and a user on their own sites) may turn it on (Kim, 2026-12-09). Only an admin may change the site's limits or pause a site. Turning it on is in the audit log and, the first time on the server, starts the Postfix install (point 1); admins get one notification per site that turns mail on, because every site shares the server's IP reputation. Missing DNS records never block it (point 8).
7. **Sender.** Each site has a sender address on one of its own domains (default `wordpress@<main domain>` [A]). Envelope sender = that address. If the script's `From:` is on one of the site's sender domains, it stays; a message without `From:` gets the site's sender; a message from any other domain is refused, and `mail()` returns `false` with the reason in the site's error log (Kim, 2026-12-09; first planned: rewrite `From:` and move the address to `Reply-To:`). **Further sender domains** (Kim, 2026-12-09): a site may list up to 10 domains that are not its own, for example a customer's main domain. Each gets its own DKIM key and becomes usable only once its DKIM record is found in that domain's DNS, which proves that whoever controls the domain agreed. A domain of another site on the server, or one another site lists, is refused. A site can never send with another site's domain or an unverified foreign domain in `From:`.
8. **DKIM, SPF, DMARC per domain: warn, never block** (Kim, 2026-12-09). Some of Kim's customers manage their DNS themselves, so Hostashi cannot set or require records. When mail is turned on, the panel creates an RSA-2048 DKIM key for the sender domain (selector `hostashi`; RSA only, Kim 2026-12-09: Ed25519 is still ignored by large mailbox providers and would cost customers a second record), sealed with the server key, and signs every message with `go-msgauth` before handing it to Postfix (no OpenDKIM milter); a message is signed even before the record exists, which does no harm [U]. The site's mail card shows the records to set (DKIM TXT, SPF with the server's addresses, a DMARC record if none exists) with a copy button each and a status per record from a DNS lookup (ok, missing, wrong). **Everyone who can see the site sees this card, including the customer's own `user` account**, so customers with their own DNS copy the records themselves. Missing or wrong records are warnings on the card and on the Health page; a domain whose SPF ends in `-all` without the server and whose DMARC is `p=reject` gets a red warning, because its mail will be rejected [U]. Kim or the customer sets the records (no DNS server, ADR-0010).
9. **Server prerequisites.** `hostashi doctor` and the Health page check: outgoing port 25 reachable (a TCP connect to a well-known MX, no mail sent) [A], PTR of IPv4 and IPv6 matches `myhostname`, `myhostname` resolves back. Each failure has a clear hint; the switch shows it before an admin turns mail on.
10. **Message checks.** Parsed with `net/mail`: at most 50 recipients [E], at most 10 MiB, strict header parsing, `Bcc:` removed, no bare CR or LF in headers, body unchanged.
11. **Limits per site.** Counted in recipients: 100 per hour and 500 per day by default [E], changeable by an admin. Server-wide at most 1,000 per hour [E]. Over a limit the program gets `EX_TEMPFAIL`, nothing is queued, and the admins get one notification per site and day (ADR-0044 operations category "Site email"); the site shows on the Health page. An admin can pause a site's mail with one click.
12. **Log per site.** From Postfix's log (journald, `postfix/smtp` lines by queue ID) and the panel's own handoff: time, recipients, `Message-ID`, size, state (accepted, sent, deferred, bounced, refused) and the remote server's answer; no subject, no body. In the site's Logs tab as "Email", kept 14 days [E]. Bounces from remote servers go to the site's sender address, as with any MTA.
13. **API, CLI, MCP, docs.** `GET/PUT /api/v1/sites/{name}/mail`, `GET …/mail/dns` (records and check result), `GET …/mail/log`; OpenAPI, CLI parity, a read-only MCP tool. User docs in English and German: DNS records per domain, PTR, port 25, why `From:` may be rewritten.
14. **Not in scope.** Inbound mail, mailboxes, a public port 25 listener, mail for Node.js or Python apps (later: they could use `127.0.0.1:10025` only through the same panel path), spam scanning, separate IPs per site (later, IPv6).

**Spike before the first PR** (Debian 13, Ubuntu 26.04): socket on `/run` reachable from the PHP unit; `mail()` true/false and stderr in `error.log`; `php_admin_value` beats `.user.ini` and `ini_set`; Postfix with the `main.cf` above and `authorized_submit_users =` refuses local `sendmail`; nftables `skuid` rule on loopback; `smtpd` on a Unix socket instead of a port; DKIM signature from `go-msgauth` passes at Gmail and Outlook test accounts; WordPress `wp_mail()` end to end.

Migration number 0089 is reserved for this work (coordinator, 2026-12-09). **Spike results (2026-12-09)** [V: Debian 13 container with systemd, PHP-FPM 8.4 in Hostashi's `hostashi-php@.service` sandbox, Postfix 3.10.13]:

- A PHP worker inside the sandbox connects to a socket in `/run/hostashi-mail/` (read-only `/run`); the panel side sees the site's uid through `SO_PEERCRED`.
- `mail()` with `sendmail_path` from `php_admin_value` returns `true` when the program exits 0 and `false` when it exits 1; the program's stderr line lands in the site's PHP `error.log`. `.user.ini` and `ini_set('sendmail_path', …)` do not change it (`ini_set` returns `false`). `function_exists('mail')` stays `true`.
- Postfix's own `sendmail` as a site user under `no_new_privs`: `postdrop` cannot write to `maildrop` and retries forever.
- With `authorized_submit_users =` (empty), Postfix's `sendmail` refuses every user, root included (`not allowed to submit mail`, exit 75).
- The nftables rule on `lo` port 10025 resets connections of `root`, `www-data` and site users over IPv4 and IPv6 and lets `hostashi` through; the panel's SMTP handoff on `127.0.0.1:10025` queues mail for remote delivery.
- An `smtpd` on a Unix socket in Postfix's `public/` directory did not answer the SMTP greeting, and the panel would have to join the `postdrop` group to reach it; TCP on loopback with the nftables rule is used instead.
- Not tested in the spike: delivery to real receivers and DKIM verification at Gmail and Outlook (needs a real server), WordPress end to end (comes with the panel side).

Recommended order: 1. Postfix in the installer (off until used), firewall rule, doctor checks; 2. program, socket, panel listener, limits, handoff; 3. migration (site mail settings, DKIM keys, log; number from the coordinator), DKIM, DNS check, API, CLI; 4. panel card, Logs tab, Health, screenshots first; 5. docs EN/DE, import note, MCP tool.

### Implementation notes (2026-12-09)

Deviations from points 3 and 5, found while building step 2; the decision is unchanged.

- **A gateway between the socket and the panel.** The panel runs with `PrivateUsers=yes`, so `SO_PEERCRED` shows every other user as `nobody` (65534) [V: spike]. `hostashi-mail.socket` therefore uses `Accept=yes`: per connection systemd starts `hostashi-mail@.service` as user `hostashi` without `PrivateUsers`, `PrivateNetwork=yes`, `AF_UNIX` only. It reads the caller's uid, refuses root and users without a passwd entry, writes the site's user name into the request (it never trusts one from the caller) and passes it to the panel's own socket `/var/lib/hostashi/mail-in.sock` (`0600`, only `hostashi`). A site user cannot reach that socket [V: container test].
- **The program is the `hostashi` binary.** `/usr/lib/hostashi/sendmail` is a symlink to `/usr/bin/hostashi`, which acts as the sendmail program when started under that name. One binary to ship and update.
- **Protocol:** one JSON header line (arguments, user), then the message; the answer is one line `<exit code> <text>`. Exit codes as in point 3, plus 64 for unknown flags (such as `-bs`).
- **Until the switch exists (step 3), the panel refuses every message** with "sending email is turned off for this site", which lands in the site's PHP `error.log`; `mail()` returns `false` as before. Limits come with the switch, since they need per-site state in the database.
- The CLI setting is `/etc/php/<version>/cli/conf.d/90-hostashi-mail.ini`, written by the installer for every installed PHP version and by `php-install` for new ones.
- **Step 3, switch and handoff.** Migration 0089 adds `site_mail` (switch, pause, sender, limits), `site_mail_dkim` (keys per site and domain, sealed; moved by an instance migration and sealed again), `site_mail_domains` (further sender domains and when they were verified) and `site_mail_log` (14 days; stays on the old server). Staging copies get no mail settings. The envelope sender is the final `From:` address, not always the site's sender: a `From:` on another of the site's domains keeps SPF and DKIM aligned with that domain, and its key is created on first use. Selectors: `hostashi` (RSA-2048) and `hostashi-ed` (Ed25519); both signatures use relaxed canonicalization. At most 100 recipients per message. The panel hands over with SMTP to `127.0.0.1:10025` and answers "try later" (75) while Postfix is not installed, not running, or the firewall is off. Postfix is not removed when the last site turns mail off, since its queue may still hold mail.

## Consequences

- PHP software on a site with mail turned on can send without any account or plugin, signed with the site's own DKIM key.
- Hostashi ships a send-only MTA. The v1 non-goal "no mail server" becomes "no mailboxes and no inbound mail"; ADR-0010 and ADR-0044 get a note pointing here.
- New: Postfix package and its updates (security updates from the distro), a `main.cf`, one nftables output rule, a small binary, a socket unit, a migration, a new Go dependency `go-msgauth`, DNS work per customer domain. No new `os/exec` exception.
- Kim's own mail server and the panel's relay are not used for site mail.

## Risks to name openly

- **One IP for all sites.** A hacked site sending up to its limit can still get the server's IP blocklisted; then every site's mail fails until it is delisted. The limits shorten this, they do not prevent it. This is the main cost compared to option B.
- **Deliverability is not in Hostashi's hands.** Port 25, PTR, IP history and the receivers' filters decide. Microsoft in particular throttles or junks mail from cloud IPs without a clear reason [U; V: Kim's Mailcow, 2026-12-07].
- **DNS per customer domain.** Without SPF, DKIM and DMARC records, mail is rejected or junked. Hostashi only warns; for domains whose DNS Kim does not control, the customer must set them, and until then their mail may land in spam.
- **Bounces and abuse reports** go to the site's sender address and to the IP owner (the hoster), who may lock the server after abuse complaints [U].
- **A new local attack surface:** the socket and Postfix's loopback port. Both are restricted (uid check, nftables), but Postfix is a large program running as root at its core [U].
- **Personal data.** Recipient addresses are kept 14 days per site; no legal advice.

## Open questions

1. ~~Install Postfix always, or only on demand?~~ **Decided (Kim, 2026-12-09): only when the first site turns mail on.**
2. ~~Who may turn mail on for a site?~~ **Decided (Kim, 2026-12-09): everyone with `sites.php:write`.** Limits and pausing stay admin-only.
3. ~~Default limits?~~ **Decided (Kim, 2026-12-09): 100 recipients per hour and 500 per day per site.**
4. ~~Port 25 and PTR on Kim's server?~~ **Checked (Kim, 2026-12-09):** outgoing port 25 works over IPv4 and IPv6; IPv4 and IPv6 PTR both point to the server's host name, and that name resolves back to both addresses (A and AAAA) [V: lookups 2026-12-09].
