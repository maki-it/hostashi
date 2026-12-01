# ADR-0085 Starting PHP pools on demand

**Status:** Accepted (Kim, 2026-12-01); Addendum 1 Accepted (Kim, 2026-12-01). **Date drafted:** 2026-12-01. **Decides:** Kim. **Related:** ADR-0007 (isolation per site), ADR-0015 (limits per site), ADR-0019/0036 (PHP), ADR-0033 (hardening), ADR-0049 (PHP settings), ADR-0052 (services page), ADR-0083 (Checkmk local check).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

Every PHP site has its own PHP-FPM master, `hostashi-php-<version>@<site>.service`, enabled and running all the time. Its workers already start on demand (`pm = ondemand`) and end after 10 s idle [V: `internal/php/php.go`]. The master itself stays.

- An idle master costs about 12 MB [V: docs/performance-baseline.md; 12.7 MB `MemoryCurrent` of an idle site in the 1000-site container, 2026-12-01]. With 1000 sites the PHP masters take 11.5 GB of the 12.2 GB the server uses [V: performance-baseline.md]. On a server with many small sites most of them get no request for hours [A].
- Every running master also counts towards the agent's start time and the number of units systemd keeps active [V: performance-baseline.md, agent restart 12.4 s at 1000 sites before the fix in PR 769].

PHP-FPM has no documented systemd socket activation; the RFC for it was never merged [U]. A spike on 2026-12-01 (Debian 13, systemd 257, PHP 8.4, container from `packaging/test/perf-baseline.sh`) tested two ways:

1. **Inherited socket (`FPM_SOCKETS`).** PHP-FPM takes over listening sockets from the environment variable `FPM_SOCKETS=<listen path>=<fd>`; it uses this itself across a graceful reload (USR2) [V: in the spike, the log says `using inherited socket fd=3`; U: the variable is internal and not documented, present since PHP 5.3]. A systemd `.socket` unit holds the socket nginx connects to and passes it as fd 3.
   - FPM deletes the socket file of its `listen` path when it stops [V: with the same path in both places, the socket file was gone after the first stop and nginx answered 502]. With `listen` set to an internal path that never exists, and `FPM_SOCKETS` naming that path, the socket unit's file stays and every stop and request worked [V: 5 of 5 stop/request cycles, 20 parallel requests on a stopped pool all 200, graceful reload 200].
   - The service's `RuntimeDirectory` must be kept on stop (`RuntimeDirectoryPreserve=yes`), or systemd removes the socket's directory [V].
   - Cold start of the first request: 87–121 ms for a one-line script, 136–149 ms for a script that includes 1500 files (5.9 MB) whose warm time is 33–38 ms [V: 4 vCPU container]. Warm requests are unchanged (under 1 ms) because nginx talks to FPM directly [V].
2. **`systemd-socket-proxyd`** in front of FPM, with `--exit-idle-time` and `StopWhenUnneeded=` on the FPM unit. It stops idle pools by itself but puts a proxy process into every request and needs a third unit per site [U: systemd documentation]. Not measured further, because option 1 works without the extra hop.

Neither way stops an idle master by itself: systemd starts a service on the first connection but never stops it again. Something has to decide when a pool is idle.

Two more findings:

- **Sessions.** The pool keeps sessions, uploads in progress and temp files in the unit's private `/tmp` (`PrivateTmp=yes`, `session.save_path = /tmp`) [V: pool file]. systemd discards that `/tmp` when the unit stops [U: systemd.exec]. Stopping an idle pool would log out every user of the site whose session is older than the idle time. Today this already happens on every restart of a pool, for example after a PHP setting change [V: same mechanism], but rarely.
- **OPcache.** The cache lives in the master. After a stop the first requests compile the code again [U]. For a real application (WordPress) the extra time of the first request is about 0.1–0.5 s [E: from the spike's 110 ms for 1500 small files; not measured with WordPress].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. Socket unit per pool with the inherited socket, the agent stops idle pools** | No extra process per request; nginx config unchanged; no new dependency; idle time is a Hostashi setting | Relies on `FPM_SOCKETS`, an internal variable of PHP-FPM; the agent needs an idle check |
| B. `systemd-socket-proxyd` per pool | Idle stop built into systemd; only documented interfaces | A proxy hop and a process per busy site; three units per site; FPM still needs `StopWhenUnneeded` wiring |
| C. Shared FPM master per PHP version with one pool per site | One master per version instead of per site | Breaks ADR-0007/0033: one root master for all sites, no slice per site, no private `/tmp` or mount namespace per site |
| D. Keep the masters running | Nothing changes; no cold starts | About 12 MB per idle site stays used |

## Recommendation

**A, as an opt-in server setting, off by default.**

1. **Units.** The agent writes `hostashi-php-<version>@.socket` next to the service template: `ListenStream=/run/hostashi-php/%i/php-fpm.sock` (the path nginx already uses), owner the site user, group `www-data`, mode 0660. The service gets `FPM_SOCKETS=/run/hostashi-php/%i/fpm.sock=3`, `RuntimeDirectoryPreserve=yes`, `Requires=` and `After=` on its socket. The pool file sets `listen = /run/hostashi-php/<site>/fpm.sock`, a path that only serves as the key and never exists. The service stays in the site's slice with all hardening unchanged.
2. **When the setting is on**, the agent enables and starts the socket units and no longer enables the services. When it is off, it enables the services as today and stops and disables the socket units. Recover follows the same rule.
3. **Idle stop.** The agent checks the sleeping-capable pools once a minute over D-Bus. A pool is idle when the CPU time of its unit (`CPUUsageNSec`) has not grown by more than a small threshold and it has no worker process (`TasksCurrent` is 1) for the whole idle time; then the agent stops the service and the socket keeps listening. The idle time defaults to 15 minutes [E: long enough that an active visitor never sees a cold start, short enough to save memory overnight]. If the CPU accounting is not available, the worker count alone decides [A: Debian 13 enables CPU accounting on cgroup v2; the test container did not report it].
4. **Sessions move out of the private `/tmp`.** `session.save_path` becomes a directory of the site that survives a stop, for example `/home/<site>/.sessions` (mode 0700, owner the site user, inside `open_basedir`, counted in the site's quota). Debian's PHP leaves session cleanup to a cron job that only knows `/var/lib/php/sessions` [U], so the pool sets `session.gc_probability` so that PHP cleans up the directory itself. This applies to all pools, also with the setting off, so a restart no longer logs users out.
5. **Per-site exception.** A site can be marked "keep PHP running" (for example a shop or an API where 0.1–0.5 s on the first request matters). Its pool is enabled as today.
6. **What shows a sleeping pool.**
   - The services page and Health show a sleeping pool as "idle", not as stopped or failed; a failed socket unit is a failure.
   - Site usage (ADR-0063) shows 0 MB memory for a sleeping pool.
   - `system.units` (ADR-0083) is unchanged: an inactive service is not a failed one.
   - Log rotation and PHP setting changes do not wake a sleeping pool (`try-restart`, `try-reload`); the next start reads the new files.
7. **No new `os/exec` exception**: units and D-Bus calls only, through the existing `phpctl` and `sysconf` paths.

Recommended next step: one PR for sessions (point 4) on its own, because it helps even without the setting; then one PR for the socket units, the idle check and the setting; then one for the UI.

## Consequences

- With the setting on, memory of idle sites drops by about 12 MB each [V: per master]; with 1000 mostly idle sites that is up to about 11 GB [E]. The real saving depends on how many sites get traffic within the idle time [A].
- The first request after an idle period is slower: about 0.1 s for small scripts [V], about 0.1–0.5 s for applications such as WordPress [E]. Uptime monitors that request a site every few minutes keep it awake.
- Hostashi depends on `FPM_SOCKETS`, an internal interface of PHP-FPM. Every new PHP version needs a test that a pool starts from its socket; the installer tests get one [A: the variable has been unchanged since PHP 5.3, U].
- Sessions survive restarts and stops of the pool; existing sessions in the old private `/tmp` are lost once when the change rolls out.
- Two units per PHP site instead of one; daemon-reload and `systemctl list-units` grow accordingly [E: socket units are cheap to load, not measured].
- Work: three PRs (sessions, units and idle stop, UI and docs) [E].

## Addendum 1: the mode per site (2026-12-01)

Kim wants single sites on demand while all others keep running. The per-site exception (point 5) becomes a choice of three:

- **As set for the server** (default): the server setting decides.
- **On demand**: the site's PHP starts on demand even with the server setting off.
- **Always**: the site's PHP keeps running even with the server setting on.

Migration 0080 replaces `sites.php_keep_running` (migration 0079, never released) with `sites.php_mode` (`''`, `on_demand`, `always`); a site marked "keep running" becomes `always`. The API route `PUT /api/v1/sites/{name}/php-mode` replaces `.../php-keep-running`. The agent needs no change: it already gets the decision per pool and checks every pool started on demand for idleness, whatever the server setting is [V: `internal/agent/phpidle.go`].
