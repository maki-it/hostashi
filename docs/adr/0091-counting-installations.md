# ADR-0091 Counting Hostashi installations

**Status:** Proposed. **Date drafted:** 2026-12-04. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0013 (business model, "no telemetry"), ADR-0029 (custom nginx snippets), ADR-0050 (signed releases and apt repository), ADR-0054 (site types), ADR-0062 (Git deploy), ADR-0079 (website on Hostashi).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge. Nothing here is legal advice.

## Context

- Kim wants to know how many Hostashi installations exist (2026-12-04).
- Today nothing is counted. `get.hostashi.com` (install script, apt repository, WP-CLI mirror) is served by GitHub Pages, which offers no access logs or download numbers [V: ADR-0079, `packaging/get/`; U: GitHub Pages has no logs]. The apt repository is fetched by every `apt update`, but nobody sees those requests.
- ADR-0013 (Accepted 2026-11-27) says "No telemetry by default", and its acceptance note says "no telemetry and no license-key checks" [V: `docs/adr/0013-business-model-and-governance.md`]. Any counting from inside Hostashi changes that decision and needs Kim's explicit consent here.
- The panel (web process) runs as the unprivileged user `hostashi` and may already open IPv4/IPv6 sockets (`RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6`), which it uses for SMTP [V: `packaging/systemd/hostashi.service`; ADR-0044]. The agent has no network.
- The installer is non-interactive: options are flags, `apply` needs `--yes`, and the options are saved to `/etc/hostashi/install.options` for `upgrade` [V: `packaging/install.sh`]. Opt-in features already work this way (`--auto-update`, `--malware-scan`).
- hostashi.com runs as a site on a web server of the maintainer that itself runs Hostashi (ADR-0079). Per-site snippets may contain `access_log off` [V: `internal/snippet/snippet.go`]. The server keeps nginx logs for 7 days [V: privacy page `website/docs/privacy.md`].
- The privacy page hostashi.com/privacy/ (German and English) lists what hostashi.com and get.hostashi.com process [V: `website/docs/privacy.md`].
- Law, stated without a legal check [U]:
  - An IP address is personal data under the GDPR (CJEU C-582/14, Breyer), and every HTTPS request carries one, even if it is never stored. Many Hostashi servers are run by companies, some by individuals.
  - § 25 TDDDG (Germany, formerly TTDSG, implementing Art. 5(3) ePrivacy Directive) requires consent for storing or reading information on a user's terminal equipment unless it is strictly necessary for a service the user asked for. Whether a self-administered server is "terminal equipment" of its operator, and whether a self-reported ping "reads" it, is disputed; a conservative reading treats an automatic ping as needing consent.
  - Opt-out telemetry would rest on legitimate interest (Art. 6(1)(f) GDPR) with a clear notice and an easy opt-out. Opt-in rests on consent and avoids the § 25 question.
- Self-hosting users are sensitive to "phoning home"; projects that switched telemetry on by default have met public criticism [U]. Hostashi's pitch includes "no lock-in" and a small, auditable footprint [V: `docs/02-vision-scope.md`].

## Options

### What to count

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Daily ping from each installation that takes part** | Direct number of running installations, plus versions and distributions | Code in the product, a collector to run, a change to ADR-0013 |
| B. Count apt fetches: move the apt repository from GitHub Pages to a server with logs | No code in the panel; no change to ADR-0013 | Needs IP addresses in logs to tell servers apart; NAT, proxies, mirrors and caches distort the number; moving apt off the CDN costs availability (ADR-0079 kept it on Pages on purpose) |
| C. Count install script downloads | Trivial | Same hosting problem as B; counts attempts, CI runs and reinstalls, not running servers |
| D. Ask: "Who uses Hostashi?" page, GitHub stars, discussions | No data processing at all | Only a small, self-selected part answers |

### Consent

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Opt-in**: off unless the admin turns it on (installer flag `--usage-ping` or a switch in the panel) | Fits ADR-0013 ("no telemetry by default") and the "no lock-in" story; avoids the § 25 TDDDG question; nothing leaves a server the admin did not agree to | Only a part of the installations is counted, so the number is a lower bound [E: often 10 to 30 % of installations opt in; no data for Hostashi] |
| B. Opt-out: on by default, off with `--no-usage-ping` or the panel switch | Counts nearly all installations | Contradicts ADR-0013 as accepted; legal risk under § 25 TDDDG and the GDPR rests on a disputed reading [U]; reputation risk with self-hosters [U] |
| C. Opt-out with a notice in the panel first: on by default, but the first ping waits until an admin saw a banner and did not switch it off | Most installations counted; admins are told before anything is sent | Still opt-out legally [U]; one more UI element; servers never opened in the panel still send after a grace period, or never, depending on detail |

### Instance identity

| Option | Pro | Contra |
|--------|-----|--------|
| **A. No identifier.** Each installation sends at most one ping per UTC day; the collector only counts pings per day. The count of one day is the number of active installations | Nothing links two pings to the same server; nothing on the collector side is a pseudonym | No churn or retention figures; a server that is offline for a day is missing that day; a doubled ping (restored database) counts twice for a day |
| B. Random instance ID (UUID) created at the first ping, sent each time | Exact unique counts over weeks, first-seen and last-seen, churn | A stable pseudonym per server; together with the transport IP it is personal data for longer [U]; a cloned VM sends the same ID |
| C. Random ID that changes every month | Unique counts within a month | Same as B within the month; more logic |

### Who sends the ping

| Option | Pro | Contra |
|--------|-----|--------|
| **A. The panel (web process), in a goroutine once per day, with Go's `net/http`** | Already unprivileged and allowed to open network sockets; the switch is a panel setting; no new unit, no agent operation, no `os/exec` | The ping stops while the panel is stopped, which is fine |
| B. A systemd timer with its own oneshot unit and user | Separate from the panel | Turning it on and off from the panel needs a new agent operation to enable the timer; more files |

### Where the collector runs

| Option | Pro | Contra |
|--------|-----|--------|
| **A. A small Go program in this repository (`tools/usage-collector/`), run as a Hostashi app site (ADR-0054) on the maintainer's web server at `ping.hostashi.com`, with `access_log off` for that site** | Code is public and auditable next to the client; boring stack (Go, SQLite, nginx in front); no third party | One more site to run; DNS record needed |
| B. A third-party analytics endpoint (Rybbit event, Plausible) | Nothing to write | Sends data to an analytics product built for browsers; harder to promise "no IP"; less transparent |
| C. Serverless function at a cloud provider | No server to run | New provider, new processor, costs, and the logs are out of our hands |

## Recommendation

**What A, consent A (opt-in), identity A (no ID), sender A, collector A.**

1. **Payload.** One HTTPS `POST https://ping.hostashi.com/v1/ping` with a fixed JSON body and nothing else:

   ```json
   {"v":1,"version":"1.24.0","os":"debian","osVersion":"13","arch":"amd64"}
   ```

   - `version`: the Hostashi release (development builds send `dev`).
   - `os`, `osVersion`: `ID` and `VERSION_ID` from `/etc/os-release`, each checked against `[a-z0-9.]{1,16}`, else `other`.
   - `arch`: `GOARCH`.
   - Never sent: host name, domains, IP addresses as data, site or user counts, an instance ID, panel settings, error reports. The request sets no cookies and a fixed `User-Agent: hostashi-usage-ping/1`.
2. **Schedule.** Once per UTC day, at a random minute chosen when the switch is turned on (spreads the load). The panel stores the date of the last successful ping; a restart does not send twice. One attempt, timeout 10 s, no retries until the next day. Failure is logged at debug level only and never shown as a warning.
3. **Switch (opt-in).**
   - Installer flag `--usage-ping`, saved in `install.options`, sets the initial panel setting. Without the flag nothing is ever sent.
   - Panel: System → Settings gets "Send anonymous usage ping" (admin only), off by default, with the exact body shown next to it and a link to the docs page. Changes are audit-logged.
   - API: the setting is part of the existing system settings route (`mux.Op`, OpenAPI updated), CLI follows (ADR-0058).
   - Environment override for images and CI: the CI and e2e setups never turn it on; tests point the client at a local test server.
4. **Collector** (`tools/usage-collector/`, own `main` package, not shipped in the `.deb`):
   - Accepts only `POST /v1/ping` with the schema above, body at most 512 bytes, unknown fields refused; everything else returns 404.
   - Never reads the client address or forwarded headers. It increments one row `(day, version, os, osVersion, arch, count)` in SQLite (modernc, as the panel). No raw request is stored anywhere.
   - Aggregates older than 13 months are reduced to monthly counts [A: enough for trends].
   - Abuse: anyone can inflate the counter. Accepted, because the number is an estimate anyway; nginx `limit_req` keyed by address (memory only, never written) caps one source at a few requests per minute [A: limit_req keeps state only in shared memory, U].
   - Runs as an app site on the maintainer's web server with `access_log off` and error log only; the site's Hostashi audit and backups contain the SQLite file, which holds no personal data.
   - Read access: a small `GET /v1/stats` behind basic auth (ADR-0066) for Kim, or publish the totals on hostashi.com later.
5. **Disclosure.**
   - Docs page "Usage ping" (Reference): what is sent, when, the exact body, how to turn it on and off, how to check (`journalctl` debug line, or watch the request), and that the collector's code is in the repository.
   - README and the install docs mention the flag in one line.
   - Privacy page hostashi.com/privacy/ (German and English) gets a section "ping.hostashi.com": purpose (count installations), data (the fields above), IP address processed only to answer the request, not stored, no logs; legal basis consent (Art. 6(1)(a) GDPR) for opt-in [U]; storage of aggregates; withdrawal by switching it off. Kim checks the wording, as for the existing page.
6. **Security.**
   - No change to the agent, no new agent operation, no `os/exec`, no new dependency (standard library `net/http`, the existing TLS stack with system CAs) [A: no extra dependency is needed].
   - Outbound only; nothing on the server listens for the collector. The response body is read up to 1 KB and ignored, so the collector cannot steer installations (no update hints, no commands).
   - The URL is a constant in the binary; it is not configurable, so the switch cannot be abused to send data elsewhere.
7. **ADR-0013.** Accepting this ADR amends ADR-0013's "no telemetry" to "no telemetry unless the admin turns on the usage ping of ADR-0091". An addendum to ADR-0013 records this.
8. **Steps** (small PRs, after Accepted): ADR + ADR-0013 addendum; collector with tests; panel setting, client and installer flag with tests (fake server, once-per-day, opt-in default off, body schema); docs and privacy page; Kim sets up DNS, the site and the deploy on the web server (outward-facing, with Kim's approval).

Option B (apt logs) stays available as a later cross-check if the apt repository ever moves off GitHub Pages for other reasons; it is not a reason to move it.

## Consequences

- Kim gets a daily lower bound of running installations by version and distribution. With opt-in the number can be much smaller than the real one [E]; the docs should not present it as a total.
- ADR-0013 changes in one sentence. Opt-out would change it in substance and carries the legal and reputation risks named above.
- New code: a panel setting, a daily client in the web process, one installer flag, a collector program in `tools/`. No migration if the setting fits the existing settings table [A: to be checked during implementation].
- Kim runs one more small site and keeps the privacy page current. The collector must stay without access logs; a later change to the site's snippets must keep `access_log off`.
- Forks keep the constant URL unless they change it; their installations would be counted as Hostashi if their admins opt in [A: acceptable].

## Open questions for Kim

1. Opt-in (recommended) or opt-out?
2. No identifier and daily counts (recommended), or a random instance ID for unique counts and churn?
3. Collector at `ping.hostashi.com` as an app site on the maintainer's web server (recommended), or elsewhere?
4. Publish the totals on hostashi.com, or keep them private?
