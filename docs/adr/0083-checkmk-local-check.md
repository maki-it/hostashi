# ADR-0083 Checkmk local check from hostashi doctor

**Status:** Accepted (Kim, 2026-12-01). **Date drafted:** 2026-11-30. **Decides:** Kim. **Related:** ADR-0008 (backups), ADR-0022 (metrics), ADR-0044 (email notifications), ADR-0055 (service warnings), ADR-0060 (system settings over D-Bus).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

Kim monitors the servers with Checkmk; on web3 it reported failed units (`freshclam-once`, `hostashi-cpscan@`) before anyone saw them in the panel [V: Kim, 2026-11-30]. A full Checkmk plugin (agent plugin plus check plugin in Python, shipped as `.mkp`) was declined earlier [V: project memory].

What exists:

- `hostashi doctor` runs about 30 read-only checks in the agent and prints them as text or JSON, with exit code 3 when one failed [V: `cmd/hostashi/doctor.go`, `internal/agent/doctor.go`].
- The checks do not cover the backup run or failed systemd units. The panel mails a failed or missing backup (ADR-0044) [V: `internal/notify/watch.go`], but a monitoring system cannot see it.
- `/metrics` serves Prometheus series (ADR-0022); Checkmk can read them only through a Prometheus server [U].

Checkmk's **local check** is a script in `/usr/lib/check_mk_agent/local/` whose output lines `<state> "<service>" <metrics> <text>` become services on the host, without any code on the Checkmk server [U: Checkmk documentation "Local checks"]. A subdirectory named by a number of seconds makes the agent run the script asynchronously and cache its output that long [U].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. `hostashi doctor -checkmk` plus a two-line script** | Reuses every doctor check; thresholds stay in Hostashi, the same as in the panel and in emails; no code on the Checkmk server | Thresholds cannot be changed in Checkmk rules; few metrics |
| B. Checkmk agent plugin plus check plugin (`.mkp`) | Service discovery, rules and graphs in Checkmk's own way | Python code in a second ecosystem to maintain and test against Checkmk versions; was declined |
| C. Prometheus integration only | Nothing new in Hostashi | Needs a Prometheus server; metrics have no states or hints; doctor's checks are not in them |

## Recommendation

**A.**

**Output.** `hostashi doctor -checkmk` prints one local check line per check ID, and per site for a site's check, named `Hostashi <id>` or `Hostashi <id> <site>` (for example `Hostashi system.disk`, `Hostashi site.tls shop`). Checks with the same ID and site, such as the free space of several file systems, become one service with the worst state and their summaries joined. ok, warn and fail map to 0, 1 and 2; an unknown status from a newer agent to 3. The hint goes into the long output. Two checks carry a metric: `cert_days_left` (site.tls) and `backup_age_hours` (system.backup). The command always exits 0, since the states are in the output; when the agent does not answer it prints one critical service `Hostashi agent`.

**Script.** The package ships `/usr/share/hostashi/checkmk/hostashi`, which only runs `hostashi doctor -checkmk`. Nothing runs it until the admin links it into the Checkmk agent's local directory; the documentation recommends the cached subdirectory `300` (5 minutes), as the checks read the whole server. Hostashi does not create `/usr/lib/check_mk_agent`, so servers without Checkmk get no stray directory.

**Two new checks**, useful in the panel too:

- `system.backup`: not set up or no run yet (warn), last run failed or did not save every item (fail), a scheduled run missing per `BackupOverdue` (fail), repository maintenance failed (warn), else ok. It reads the agent's backup settings and status; the daily digest leaves it out, because backups have their own emails.
- `system.units`: every unit systemd shows as failed is a warning, naming up to ten units. The agent asks systemd's manager with `ListUnitsFiltered(["failed"])` on the system bus, a read-only method added as a constant to `internal/sysconf` (ADR-0060), the only importer of the D-Bus library.

## Consequences

- No new `os/exec` exception, no new Go dependency, no API route, no migration.
- `internal/sysconf` now also reads systemd's manager; its rule stays: bus names, paths and methods are constants, none comes from a caller.
- Checkmk also reports failed units with its own systemd check [U]; with both, a failed unit shows up twice. The documentation says so.
- Service names follow check IDs. Renaming a check ID renames the service in Checkmk; IDs are treated as stable.
- A failed unit stays a warning on the Health page until it is reset (`systemctl reset-failed`), also for one-shot jobs that failed once.
- Work: one PR (checks, output, script, docs page "Checkmk") [E].
