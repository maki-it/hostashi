# ADR-0097 PHP `mail()` through the panel's SMTP relay, per site

**Status:** Proposed. **Date drafted:** 2026-12-09. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0010 (v1 scope, no mail server), ADR-0015 (limits per site), ADR-0033 (hardening, `disable_functions`), ADR-0035 (roles), ADR-0041 (secrets sealed with the server key), ADR-0044 (outgoing email through an SMTP relay), ADR-0049 (PHP settings per site), ADR-0053 (site logs), ADR-0085 (PHP pools on demand).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim asked whether PHP's `mail()` works on Hostashi sites (WordPress uses it by default through PHPMailer), and then: "Can we turn sendmail off per site?" [V: Kim, project chat, 2026-12-09]. This ADR reads that as: make `mail()` usable, with a switch per site.
- **Today `mail()` fails on every site.** It is not in `disable_functions` (`exec,passthru,shell_exec,system,proc_open,popen,pcntl_exec`) [V: `internal/php/php.go`], but Hostashi installs no `sendmail` and no MTA (ADR-0044: "installs no Postfix or `sendmail`"), and the pool sets no `sendmail_path` [V: `internal/php/php.go`, pool template]. So PHP's default `sendmail -t -i` is not found and `mail()` returns `false` [U: PHP manual, default `sendmail_path`]. `sendmail_path` and `mail.*` are not among the PHP settings a site may change (ADR-0049) [V: ADR-0049 list of 12 keys].
- Sites can already send mail over SMTP themselves: the PHP unit allows `AF_INET`/`AF_INET6` and has no `IPAddressDeny` [V: `packaging/systemd/hostashi-php@.service`], so a plugin such as an SMTP plugin with the customer's own mailbox works today [A: not tested on web3].
- The panel already sends its own mail through one external relay: settings key `mail.relay`, password sealed with purpose `smtp`, `go-mail`, an outbox with retries, 10 mails per recipient and 100 per server per hour [V: ADR-0044, `internal/mail`]. That relay is the operator's account (for Kim: his own mail server or a service), so its reputation is shared by everything that sends through it.
- `mail()` starts `sendmail_path` through `/bin/sh -c` from inside the PHP worker, as the site user. `disable_functions` does not stop this, because `mail()` does not call the PHP function `popen` [U: PHP source, `ext/standard/mail.c`]. With `NoNewPrivileges=yes` the started program cannot gain rights: whatever it is, it runs as the site user, in the PHP unit's sandbox [V: unit file].
- Everything the site user can read, the site's PHP code can read. A relay password in a file the sendmail program reads would be readable by every site that may send [A: follows from the point above].
- The kernel tells a Unix socket server the uid of the connecting process (`SO_PEERCRED`); the agent already authorizes callers this way [V: `internal/agentrpc/server.go`]. Every site has its own system user [V: ADR-0007].
- msmtp, the usual small "sendmail that forwards to a relay": upstream 1.8.34 (2026-07-31); Debian 13 ships 1.8.28-3, forky/sid 1.8.33-1 [V: marlam.de/msmtp news, sources.debian.org API, 2026-12-09]. GPL-3.0-or-later [U]. It reads its account (including the password, or a `passwordeval` command) from a config file as the calling user [U: msmtp manual].
- Many receivers check DMARC: a `From:` on a customer domain sent through a relay that is not in that domain's SPF and does not sign with its DKIM key fails DMARC and lands in spam or is rejected [U]. Kim has many customer domains and one relay (see Kim's relay notes, 2026-12-07) [A].

## Options

| Option | Pro | Contra |
|---|---|---|
| A. Status quo, document "use an SMTP plugin" | No work, no shared reputation risk | Contact forms and WordPress default mails silently fail until someone installs and configures a plugin; Kim's question stays open |
| B. msmtp as `sendmail`, one account with the panel's relay credentials | Proven, small, packaged | The password must be readable by the site user, so every site that may send can read the relay credentials and send without any limit; no per-site limit, no central log, no queue (msmtpq is a shell script per user); a second copy of the relay settings next to `mail.relay`; Debian 13 is six releases behind upstream |
| B2. msmtp with one relay account per site | No shared password | The operator creates and rotates an account per site at the relay; still no limits or log in Hostashi; doesn't fit "one relay per server" of ADR-0044 |
| C. Postfix as null client | Proven queue, rate limits via policy | A mail server on the host in all but name; ADR-0044 already rejected it; outside v1 scope (ADR-0010) |
| **D. A small Hostashi `sendmail` program that hands the message over a Unix socket to the panel, which sends it through the existing relay and outbox** | The relay password never leaves the panel; the kernel names the site (uid), so a site cannot send as another; per-site switch, limits and log in one place; reuses `internal/mail`, the outbox and retries; no new daemon, no port, no MTA | Own code for a small sendmail command line and message parsing; the panel gets a second socket that every site user can connect to |

## Recommendation

**Option D**, with the switch off by default.

1. **Program.** A small Go binary `/usr/lib/hostashi/sendmail` in the .deb (not `/usr/sbin/sendmail`, so Hostashi does not claim the system's mail transport and conflicts with no MTA package). It accepts the sendmail flags PHP and common libraries use (`-t`, `-i`, `-oi`, `-f <addr>`, `-F <name>`, `-r <addr>`, recipients as arguments) and rejects everything else. It reads at most 10 MiB from stdin [E], connects to `/run/hostashi-mail/mail.sock`, sends the arguments and the message, and exits 0 when the panel has queued it, 75 (`EX_TEMPFAIL`) for limits and relay trouble, and 1 for a refusal, with one line on stderr. That line ends up in the site's PHP error log through `catch_workers_output` [A: to verify in the spike]. No `os/exec`, no config file, no secret.
2. **PHP setting.** The installer writes `sendmail_path = /usr/lib/hostashi/sendmail -t -i` into a `conf.d` file for the FPM and CLI SAPIs of every PHP version, and the pool sets it again as `php_admin_value`, so `.user.ini` and `ini_set` cannot change it [U: `sendmail_path` is `PHP_INI_SYSTEM`]. Cron jobs and `wp-cli` (CLI) then use the same path. Nothing per site has to be rendered: who may send is decided by the panel, by uid.
3. **Socket.** A socket unit `hostashi-mail.socket` (`ListenStream=/run/hostashi-mail/mail.sock`, owner `hostashi`, mode `0666`) hands the socket to the panel, like `hostashi-panel.socket`. The panel reads `SO_PEERCRED`, maps the uid to a site, and answers every other uid (root, `hostashi`, deleted sites) with a refusal. The PHP unit sees `/run` read only; connecting to a socket on a read-only mount works [U: Linux checks the read-only flag only for files, directories and links; to verify in the spike]. The protocol is one length-prefixed request with a size limit and a 30-second deadline, no other commands.
4. **Switch per site, off by default.** New site setting "PHP may send email (`mail()`)", on the site's PHP tab. Off for new and existing sites, so nothing changes on upgrade. Only `admin` may switch it, because the relay is the server owner's account and its reputation [A: could be `manager` too, see open question 2]. Without a configured relay (ADR-0044) the switch cannot be turned on. When off, the program gets the refusal "sending email is turned off for this site", `mail()` returns `false` and the reason is in the PHP error log. `mail` is not added to `disable_functions`: plugins that check `function_exists('mail')` would take another path or stop with a fatal error [U], and the error log line is clearer.
5. **Sender and envelope.** The panel never sends with a `From:` the relay may not use:
   - Each site has a sender address, by default the panel's sender address (ADR-0044); an admin may set an address on one of the site's domains if the relay is allowed to send for that domain (SPF/DKIM are the relay's and the DNS owner's job, the panel says so next to the field).
   - The envelope sender is always the site's sender address. `-f`/`-r` from the script is only used if it equals that address.
   - If the script's `From:` differs, the panel sets `From:` to the site's sender with the script's display name ("Kontaktformular via Musterseite" stays readable), and moves the original address to `Reply-To:` unless the script set one. Replies then still reach the right person and DMARC does not fail [A].
   - No `Sender:` header is added: one `From:` is enough, and some clients show `Sender:` as "on behalf of" [U].
6. **Message checks.** The panel parses the message with `net/mail`: at most 50 recipients (To, Cc, Bcc and arguments together) [E], at most 10 MiB, header lines and addresses parsed strictly, `Bcc:` removed before sending, no bare CR or LF in headers. The body is sent as it is, so the message stays the script's message.
7. **Limits per site.** Counted in recipients, not messages: 100 per hour and 500 per day per site by default [E], changeable per site by an admin. All sites together at most 1,000 per hour [E], counted apart from the panel's own mails, so a sending site never delays invitations or alerts. Over a limit the program gets `EX_TEMPFAIL` and the message is not queued: queueing would only delay spam. The first refusal of a day sends the admins one notification (operations category "Site email", ADR-0044, at most once per site and 24 hours) and shows the site on the Health page. No automatic switch-off [A: the limit is the brake; Kim may want one, see open question 3].
8. **Queue.** Accepted messages go into the existing outbox (`mail_outbox`, body sealed, retries up to 24 hours) with the site as owner. Site messages and panel messages share the worker; panel messages go first.
9. **Log per site.** A table with time, site, envelope recipients, `Message-ID`, size, state (queued, sent, deferred, failed, refused) and the relay's status line, no subject and no body. Shown as "Email" in the site's Logs tab (ADR-0053) to everyone who can see that site, kept 14 days [E]. Panel metrics count site mails by state, without site labels. Recipient addresses are personal data; 14 days are enough to answer "did the contact form send?" [A].
10. **API, CLI, MCP, docs.** `GET/PUT /api/v1/sites/{name}/mail` (switch, sender, limits) with `sites:write` for the switch only for admins; `GET /api/v1/sites/{name}/mail/log` with `sites:read`; OpenAPI updated. MCP gets a read tool for the log. User docs in English and German: what the switch does, why `From:` is rewritten, how to use an SMTP plugin with the customer's own mailbox instead.
11. **Import.** The CloudPanel import leaves the switch off and adds a review note when the source site had a working `sendmail` [A: CloudPanel installs Postfix; to check in the scanner].
12. **Not in scope.** A mail server, inbound mail, DKIM signing, a local SMTP listener for Node.js or Python apps (they use SMTP libraries and can use the relay or their own account), content or spam scanning, a mail queue view per message, `mail()` for root or the panel itself.

**Spike before the first PR** (sandbox, Debian 13 and Ubuntu 26.04, a pool like Hostashi's): connect from inside the PHP unit to the socket on `/run`; `mail()` with the program returns `true`/`false` as expected; the stderr line reaches `error.log`; `sendmail_path` from `php_admin_value` beats `.user.ini` and `ini_set`; WordPress `wp_mail()` and a PHPMailer `isMail()` form both send through it.

Recommended order after the spike: 1. program, socket unit, panel listener with uid mapping, limits and outbox (switch only in the API); 2. migration (site mail settings, log table), API, OpenAPI, CLI; 3. panel UI (PHP tab, Logs tab "Email", Health), screenshots first; 4. docs EN/DE, import note, MCP tool.

## Consequences

- WordPress and other PHP apps can send contact forms, password resets and order mails without a plugin, on the sites an admin turned it on for.
- The relay password stays in the panel process as today; a compromised site can at most send up to its limit under the site's sender address, and the log shows it.
- New: one small binary in the .deb, one socket unit, one migration (number from the coordinator), a `conf.d` file per PHP version, one pool line. No new `os/exec` exception in Hostashi's code, no new daemon, no open port, no change to the agent.
- The panel gets a second socket that every local user can reach. Its code path is small (one request, size limit, deadline, uid check first) and gets fuzz tests for the argument and message parser.
- Site mail shares the relay's sending limits and reputation with the panel's own mail. A provider limit at the relay (ADR-0044 risk) still applies on top.
- Mail sent today through SMTP plugins is not affected.

## Risks to name openly

- **Spam from a compromised site.** A hacked WordPress is a classic spam source [U]. The switch is off by default, limits are low, refusals alert the admin, and the log names the site. It does not stop spam within the limit; up to 100 messages an hour can still hurt the relay's reputation [E].
- **Shared reputation.** All sites with the switch on send through one account; one bad site can get the relay or its IP blocked for everyone, including the panel's alerts. A dedicated relay account for sites is possible later (open question 1).
- **Rewritten `From:`.** Scripts that expect their own `From:` (newsletters, shop systems) will see the site's sender instead. This is deliberate for DMARC; sites that need their own domain as sender should get the relay allowed for it or use their own SMTP account.
- **A new local attack surface.** Any local process can connect to the socket; only site uids get further. A bug in the parser runs in the unprivileged panel process, not as root.
- **Personal data.** Recipient addresses are stored for 14 days per site. Customers using contact forms are responsible for their own privacy notice; this is no legal advice.

## Open questions

1. Same relay as the panel's mails, or an optional second relay just for sites? Recommendation: same relay in v1, a second one later if needed.
2. May a `manager` turn the switch on, or only `admin`? Recommendation: only `admin`.
3. Automatically switch a site off after it hits its hourly limit several times in a day? Recommendation: no, notify only.
4. Default limits 100 recipients per hour and 500 per day per site: fine for Kim's sites?
