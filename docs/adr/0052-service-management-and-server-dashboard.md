# ADR-0052 Service management and server dashboard

**Status:** Accepted (2026-11-21, by Kim). **Date drafted:** 2026-11-21. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0015 (per-site resource limits), ADR-0022 (metrics), ADR-0033 (system hardening), ADR-0035 (users and roles), ADR-0045 (object cache per site), [`03-features.md`](../03-features.md) section 3.0 and rows "Manage services" and "Dashboard with CPU/RAM/disk/network" (both P0), [`04-architecture.md`](../04-architecture.md) section 4.7.

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Both rows are P0 and part of release 1.0 (PR #315) [V: `03-features.md` 3.0]. The feature row says: "Nginx, PHP-FPM, DB, Redis. systemd restarts crashed services automatically (`Restart=`), the panel shows restarts". The dashboard row says: "Local ring buffer, no external TSDB" [V].
- `04-architecture.md` 4.7 plans the ring buffer in the panel, for example 30 days with tiered resolution, and says Prometheus or Influx must not be required [V]. ADR-0022's `/metrics` is an optional export and does not replace it [V].
- The panel runs as `hostashi` with `ProcSubset=pid` and `ProtectProc=invisible` [V: `packaging/systemd/hostashi.service`]. It cannot read `/proc/stat`, `/proc/meminfo` or `/proc/net/dev`, and it has no way to talk to systemd [V: unit file; A: not tried in the unit, follows from `ProcSubset=pid`]. Host numbers and unit states must come from the agent.
- The agent already runs `/usr/bin/systemctl` through `internal/phpctl`, an `os/exec` exception with fixed argument lists and unit names checked against fixed patterns or a fixed list [V: `internal/phpctl/phpctl.go`, `system.go`]. `systemctl show --property=... --value` is used there to read states [V].
- Units on a Hostashi server [V: `packaging/`, `internal/`]:
  - From the distribution: `nginx.service`, `mariadb.service`, `ssh.service`, `fail2ban.service`.
  - Hostashi's own: `hostashi.service` (panel), `hostashi-agent.service`, `hostashi-firewall.service` (oneshot, loads nftables), `hostashi-adminer.service`.
  - Per site: `hostashi-php-<version>@<site>.service` (one FPM pool per site, there is no shared PHP-FPM service), `hostashi-valkey@<site>.service` (object cache, ADR-0045).
- `Restart=on-failure` is set on Hostashi's own long-running units and the per-site PHP and Valkey units [V: grep over `packaging/`]. nginx and MariaDB use the distribution's units; Debian's `nginx.service` has no `Restart=` and MariaDB's has `Restart=on-abort` [U: from memory of the packages, check in the container test].
- systemd counts automatic restarts per unit in the property `NRestarts` [U]. A manual `systemctl restart` resets the counter [U: to verify in the container test]. So the counter alone cannot give a history; the panel has to note changes.
- Since the panel sits behind nginx on port 443 (ADR-0042), stopping nginx from the panel cuts the panel off; only SSH brings it back [V: ADR-0042; A: consequence].
- Roles: service actions are a server setting, so `admin` only (ADR-0035) [V]. The audit log is built in a parallel thread; service actions must write to it [A: interface not merged yet].

## Options

### Who talks to systemd

| Option | Pro | Contra |
|--------|-----|--------|
| **A. New typed agent operations, systemctl through `internal/phpctl` with a fixed catalog of units and actions** | No new `os/exec` exception, the same checks as today, one place that knows which unit may do what | phpctl's scope grows beyond PHP (it already covers firewall and cron units) |
| B. systemd over D-Bus (`github.com/coreos/go-systemd/dbus` or `godbus`) | No process start, structured properties | A new dependency and a socket into PID 1 with a much larger API than our five verbs [A]. The agent unit would need `AF_UNIX` to the system bus, it has it, but any bug could call any method [A] |
| C. A general `service.action(unit, verb)` operation | Flexible | Exactly the general exec-like interface rule 1 forbids |

### Where the dashboard numbers come from

| Option | Pro | Contra |
|--------|-----|--------|
| **D. Agent operation `host.stats` returns raw counters, the panel samples every 15 s [E] and keeps the ring buffer** | Agent stays stateless and read-only, rates are computed in one place, the panel already owns SQLite | One agent call every 15 s [E: cheap, reads five small files] |
| E. Agent samples and keeps the buffer itself | Survives a panel restart without SQLite | State in the root process, a second store to back up |
| F. Scrape our own `/metrics` or a node_exporter | Reuses Prometheus | `/metrics` is off by default, has no host series, and node_exporter is an extra service [V: ADR-0022] |

## Recommendation

**Option A and option D.**

### Service catalog

The catalog is a fixed table in `internal/agentapi`. The panel never sends a unit name; it sends a service ID (and a site name for per-site services), and the agent maps that to the unit.

| ID | Unit | Status | Start | Stop | Restart | Reload |
|----|------|--------|-------|------|---------|--------|
| `nginx` | `nginx.service` | yes | yes | **no** | yes, after `nginx -t` | yes, after `nginx -t` |
| `mariadb` | `mariadb.service` | yes | yes | yes, with confirmation | yes | no |
| `ssh` | `ssh.service` | yes | no | **no** | **no** | yes, after `sshd -t` |
| `fail2ban` | `fail2ban.service` | yes | yes | yes | yes | yes |
| `firewall` | `hostashi-firewall.service` | yes | no | **no** | no | yes (as today, ADR-0034) |
| `adminer` | `hostashi-adminer.service` | yes, if installed | yes | yes | yes | no |
| `panel` | `hostashi.service` | yes | no | no | no | no |
| `agent` | `hostashi-agent.service` | yes | no | no | no | no |
| `php` (per site) | `hostashi-php-<v>@<site>.service` | yes | yes | no (use disable site) | yes | yes |
| `valkey` (per site) | `hostashi-valkey@<site>.service` | yes, if the site has a cache | yes | no (turn the cache off) | yes | no |

- **No stop for nginx, SSH and the firewall** from the panel, because each one locks the admin out or opens the server. Restart of SSH is also left out; reload after `sshd -t` is enough to apply its config. Panel and agent are read-only: restarting them from the panel kills the request that asked for it.
- Stopping MariaDB needs a typed confirmation in the UI ("stop mariadb"), because every PHP site loses its database.
- Per-site PHP and Valkey are only started, restarted or reloaded. Turning them off stays with the existing switches (disable site, object cache off), which also change the stored target state; a stopped unit would otherwise be started again by the next reconcile [A].
- Whether a unit is installed is read from `LoadState`; a missing unit (Adminer off, fail2ban removed) is shown as "not installed" and has no actions.

### Agent operations

- `services.status` (read-only): states of all catalog units, or of one service. Fields per unit, from one `systemctl show` with a fixed property list: `LoadState`, `ActiveState`, `SubState`, `UnitFileState`, `NRestarts`, `ActiveEnterTimestamp`, `ExecMainStartTimestamp`, `MainPID`, `MemoryCurrent`, `Result`. The agent parses `key=value` lines and keeps only these keys; values are checked (enum, number, time), anything else is dropped.
- `services.action` (`service`, optional `site`, `action` from `start|stop|restart|reload`): the agent checks the action against the catalog row, runs the config test where the row says so, then `systemctl <verb> <unit>`. The answer is the new state from `services.status`.
- `host.stats` (read-only): raw counters from `/proc/stat` (CPU jiffies by kind, number of CPUs), `/proc/meminfo` (total, available, swap), `/proc/loadavg`, `/proc/uptime`, `statfs` of `/` and of each storage pool (ADR-0016), and `/proc/net/dev` bytes and packets per interface except `lo`, at most 16 interfaces whose names match `^[a-zA-Z0-9_.-]{1,15}$`. The agent has no network namespace of its own, so it sees the host's interfaces [V: `PrivateNetwork=no` in `hostashi-agent.service`].
- All three use the existing `internal/phpctl` exception (`systemctl show`, `systemctl <verb>`) plus `nginx -t` (internal/webctl, as today) and `sshd -t` (new fixed argument list in phpctl, `/usr/sbin/sshd -t`). No new package may start processes.

### Restarts

- systemd keeps restarting crashed units. Hostashi adds a drop-in with `Restart=on-failure`, `RestartSec=5s` and the default start limit to `nginx.service` and `mariadb.service` through the installer [A: the distribution's MariaDB unit may already restart; the drop-in only fills the gap].
- The panel polls `services.status` every 60 s [E] and stores an event in SQLite when `NRestarts` grows, `ExecMainStartTimestamp` changes or `ActiveState` becomes `failed`: time, service, site, kind (`crash-restart`, `started`, `failed`, `action` with the panel user). Migration 0043 adds the table `service_events`, kept for 30 days and at most 10,000 rows [E].
- The UI shows the last start, the number of automatic restarts in the last 24 hours and the event list. Panel actions also go into the audit log once it exists.

### Dashboard

- The panel calls `host.stats` every 15 s [E] and computes CPU % (busy, iowait, steal), RAM and swap use, load, disk use per mount and network bytes per second per interface.
- Ring buffer with three tiers [E]: 15 s points for 1 hour (240), 5 min averages for 48 hours (576), 1 h averages for 30 days (720). The 15 s tier stays in memory; the 5 min and 1 h tiers are written to SQLite (migration 0043, table `host_samples`) so a panel restart keeps the history. Roughly 1,300 rows of one small record [E: well under 1 MB].
- `GET /api/v1/dashboard?range=1h|24h|7d|30d` returns the series; `GET /api/v1/services` and `POST /api/v1/services/{id}/{action}` (and `/sites/{name}/services/{id}/{action}`) cover services. New scopes: `services:read` (status, events, dashboard) and `services:write` (actions, HighRisk). Both admin only, also through tokens.
- The overview page gets the graphs; a new page "Services" under server settings lists the catalog with state badges, the restart count, last start and the action buttons. A site's overview shows its PHP and Valkey state with restart and reload.
- Charts: a small SVG line chart of our own in `web/src/ui` [A: a library such as uPlot is 50 kB and MIT, but four charts do not need it; decide at implementation after checking the latest version].

## Consequences

- Three new agent operations, two new scopes, one migration (0043), one drop-in per distribution unit in the installer. No new `os/exec` exception; phpctl gains the catalog and `sshd -t`.
- Tests: catalog table test (every row, every refused action), parser tests for `systemctl show` output with odd values, `/proc` parser tests with fixtures from Debian 13 and Ubuntu 26.04, the restart detector (counter grows, counter resets after a manual restart, unit missing), tier aggregation, API tests for roles and scopes, and the container installer test for a real `restart` and `reload` of nginx and a crash restart of MariaDB (`kill -9`).
- Risk: an admin can still stop MariaDB and break every site until it is started again. Accepted as an admin action with confirmation [A].
- Not in scope: alerts and notifications on failures (P1 "Service health and disk warning"), per-site graphs of CPU and RAM (the per-site numbers stay in `/metrics`), journal logs of a service (thread "site logs"), managing other units.

## Open questions for Kim

None left.

1. ~~Is the catalog right, in particular no stop for nginx, SSH and the firewall, and stop for MariaDB only with a typed confirmation?~~ Decided (Kim, 2026-11-21): yes, as drafted.
2. ~~Drop-ins with `Restart=on-failure` for the distribution's nginx and MariaDB units: yes?~~ Decided (Kim, 2026-11-21): yes.

## Addendum 1: keep the peak of each 5 min and 1 h point

**Status:** Accepted (Kim, 2026-12-01, decision card in the project thread). **Decides:** Kim. **Related:** ADR-0063 (resource usage per site), which uses the same tiers.

### Context

- The 5 min and 1 h tiers store averages of the 15 s samples [V: `internal/servermon`]. A spike of one or two samples, such as a large download, all but disappears in a 5 min average and fully in a 1 h one, so the 24 h, 7 d and 30 d charts hide it [V: tier code]. In the 1 h range one spike is one point, one or two pixels wide, and the tooltip almost always lands next to it [V: Kim's screenshots, 2026-12-01].
- Options were numbers only (average and peak of the range above the chart, from the stored averages), a band per point (needs the peak per point stored), or both. Kim chose both.

### Decision

- Migration 0081 adds nullable peak columns: `cpu_busy_max`, `cpu_iowait_max`, `load1_max`, `mem_used_max` to `host_samples`, and `cpu_max`, `mem_max`, `io_read_max`, `io_write_max`, `http_in_max`, `http_out_max` to `site_samples`. The `net` JSON of `host_samples` gains `rxMax` and `txMax` per interface. Each holds the highest 15 s value within the point's step. Rows from before the migration have NULL and read back with their average as peak. Steal, swap, file cache, tasks and requests keep averages only.
- The API returns the peaks next to the averages (`cpuBusyMax`, `memMax`, …). A 15 s point repeats its values. The ranking of sites (`/usage/sites`) takes its CPU and memory peaks from the stored peaks.
- The dashboard sums the interfaces' peaks for the network chart. That is at most the peak of the sum and the same with one interface [A: most servers have one].
- Charts: the line stays the average. A light band above it reaches up to the peak of each point. Above each chart every series shows its average over the range and its peak with the time. The tooltip shows average and peak where they differ and snaps to a spike within 8 px of the pointer.

### Consequences

- Ten more columns, about 80 bytes per row [E]; with roughly 1,300 host rows and as many per site the database grows by well under 1 MB per 10 sites [E].
- Tests: tier peaks for host and site buckets, the store round trip including rows without peaks, and the ranking's peaks.

## Addendum 2: disk I/O of the server

**Status:** Accepted (Kim, 2026-12-03, in the project thread). **Decides:** Kim. **Related:** ADR-0016 (storage pools), ADR-0063 (resource usage per site, which already has disk I/O per site), Addendum 1.

### Context

- The dashboard shows how full each disk is, and CPU time spent waiting for the disk (iowait), but not how much the disks read and write [V: `internal/servermon`]. Per site the disk I/O exists since ADR-0063 [V: `site_samples.io_read`, `io_write`]. Kim asked for the server's disk I/O as a chart (2026-12-03).
- The kernel counts sectors read and written and the time with requests in flight per block device and partition in `/proc/diskstats` [V: kernel `Documentation/admin-guide/iostats.rst`]. The device a mount is on is the `st_dev` of `stat(2)` on its path.

### Decision

- `host.stats` reads `/proc/diskstats` once per call and, for each mount it already measures (root and the storage pools), adds the counters of the device under the mount: bytes read, bytes written and busy milliseconds (`io_ticks`). It only reads; no new exec, no new privilege. A mount without a line in `/proc/diskstats` (btrfs, ZFS, tmpfs) has no I/O. Without the file the disks are still measured.
- The panel turns two samples into read and write bytes per second and a busy percentage per disk, with the tiers and peaks of Addendum 1. They go into the existing `disks` JSON of `host_samples` (`io`, `read`, `write`, `busy`, `readMax`, `writeMax`, `busyMax`): no migration. Rows from before read back with `io` false.
- The dashboard gets a fifth chart, "Disk I/O": read and write summed over the disks with counters, in bytes per second. Root and each pool are different file systems (the reader skips a second mount of the same one), so nothing counts twice [A: a pool on a partition of the root disk is its own device line]. The title shows how busy the busiest disk is now. The disk bars move next to it.
- Not now: operations per second, a line per disk, alerts on a busy disk.

### Consequences

- About 150 bytes more JSON per host row with two disks [E]; well under 1 MB in 30 days.
- A pool on LVM or RAID is counted on its `dm-*` or `md*` device, which is what the file system sees. Partitions count their own I/O; on old kernels their busy time may be missing [A].
- Tests: parsing `/proc/diskstats` (old and new field counts, broken lines), the device lookup with LVM and btrfs, rates with counter resets, tier averages and peaks, and the store round trip including old rows.

## Addendum 3: keep the last hour across panel restarts

**Status:** Accepted (Kim, 2026-12-04, decision card in the project thread). **Decides:** Kim. **Related:** ADR-0063 (resource usage per site, same 15 s tier), Addendum 1.

### Context

- The 15 s tier, which the 1 h charts of the dashboard and of each site and the 1 h ranking of sites show, lives in memory only [V: `internal/servermon`, `ring`]. Every panel restart (upgrade, reboot, crash) empties it, and the 1 h range says "No data yet" until new points come in, while 24 h still has data [V: Kim's screenshot after the upgrade to 1.23 on web3, 2026-12-04].
- Options were: (a) fill the 1 h range from the 5 min tier after a restart (no new storage, but 5 min points in a 15 s chart, and the charts space points evenly by index, so the time axis would be skewed [V: `web/src/ui/Chart.tsx`]); (b) write the ring to disk only when the panel stops (loses the hour on a crash, and the panel does not wait for the monitor on shutdown [V: `internal/serve`]); (c) write every 15 s point to SQLite as well and read the last hour back at start.

### Decision

- Option (c). Migration 0086 adds `host_live_samples` (one row per point) and `site_live_samples` (one row per site and point, deleted with the site). A row holds the point as JSON in the shape of the API, so the 15 s tier needs no column list of its own.
- The panel writes each new point right after it enters the ring; the sites of one sample go in one transaction. At start the monitor reads the last hour back into the rings before the first sample, and feeds the points into the open 5 min and 1 h buckets too, so the first stored point after a restart averages its whole step.
- The hourly prune drops points older than one hour.
- The ring in memory stays the source of the 1 h range; SQLite is only read at start.

### Consequences

- One more write every 15 s for the server and one transaction of N rows for N sites [E: about 200 bytes per row]. At most about two hours stay in the tables between prunes: about 500 host rows and 500 rows per site [E].
- The gap of the restart itself stays a gap: the first reading after the start is only the base for the next rate.
- Tests: store round trip of both tables (replace on the same time, NaN, unknown and deleted sites, prune) and a restart test in `internal/servermon` (same points, ranking and open buckets after a new monitor starts on the same database; nothing older than an hour comes back; a read error leaves an empty ring).

## Addendum 4: CPU and memory of Hostashi itself

**Status:** Accepted (Kim, 2026-12-10, decision card in the project thread). **Decides:** Kim. **Related:** ADR-0063 (resource usage per site, same cgroup counters), Addendum 1, Addendum 3.

### Context

- Kim asked how much RAM and CPU Hostashi's own processes use in total (2026-12-10). The panel shows the server and each site [V: `internal/servermon`, ADR-0063], but not the panel, the agent or Hostashi's background jobs. On the server today the only way is `systemctl status` or `systemd-cgtop` over SSH.
- systemd puts every unit into its own cgroup with `cpu.stat` (`usage_usec`) and `memory.current`/`memory.stat`; `sitestats.ReadUsage` already reads them for the sites' slices [V: `internal/sitestats/usage.go`]. The agent has `/sys/fs/cgroup` read-only (`ProtectControlGroups=yes`), which is enough to read [V: `packaging/systemd/hostashi-agent.service`].
- Hostashi's own units [V: `packaging/`, `internal/`]: `hostashi.service` (panel), `hostashi-agent.service`, `hostashi-adminer.service` (database tool, ADR-0038), and one-off jobs such as `hostashi-backup.service`, `hostashi-backup-site@`, `hostashi-scan@` (in `hostashi-scan.slice`), `hostashi-import@`, `hostashi-restore@`, `hostashi-dbjob@`, `hostashi-*-install@`, `hostashi-pagecache-purge@`, `hostashi-mail@`. Templates live in `system.slice/system-hostashi\x2d<name>.slice/`.
- Units that run a site's own code (PHP-FPM, Valkey, Node.js, Python, apps, file manager, WordPress tasks, Git deploys and builds, cron) belong to the site, normally in its slice below `hostashi-site.slice` (ADR-0015). Before a unit has moved there it can still sit in `system.slice` [V: `sitestats.PHPCgroup` fallback].
- A job's cgroup disappears when it ends. A sum of all jobs' `usage_usec` therefore falls when one ends, which `delta()` would read as a counter reset and count the remaining jobs' whole lifetime again [V: `servermon.delta`].
- Kim chose to keep the history like the dashboard: 1 h, 24 h, 7 d and 30 d (decision card, 2026-12-10).

### Decision

- `host.stats` also lists Hostashi's own units with their raw counters (`self`: part, unit, `usage_usec`, working set). It reads the units directly in `system.slice`, in the `system-hostashi*.slice` template slices and in the slices below `hostashi.slice` except `hostashi-site.slice`. A unit counts when its name starts with `hostashi`; the parts are `panel`, `agent`, `adminer` and `jobs` (everything else of Hostashi's). The site templates above are left out by name. At most 256 units [E]. A cgroup that cannot be read is left out; the server's numbers still come. Only reads, no new exec, no new privilege, no new agent operation.
- The panel turns two readings into CPU per unit, then sums per part: a unit in both readings counts its difference, a new unit its whole counter (it started after the last reading), a gone unit nothing. CPU is in percent of one core; memory is the sum of the working sets now; `units` is how many ran (for a 5 min or 1 h point the most at once). Peaks as in Addendum 1.
- The parts go into the host point as `self`: the 15 s tier keeps them in `host_live_samples` (Addendum 3, JSON, no change), the 5 min and 1 h tiers in a new JSON column `host_samples.self` (migration 0091). Rows from before read back without it.
- New route `GET /api/v1/dashboard/hostashi?range=` (scope `services:read`, admins), answering the parts per point and the number of CPUs. `GET /api/v1/dashboard` leaves `self` out, so its answer does not grow.
- UI: a card "Hostashi's own use" on System → Panel: a table with each part and the total now (CPU in percent of the server and in cores, memory), and two charts with the total CPU and memory over the chosen range.
- Not now: a line per part in the charts, the list of running jobs by name, a Prometheus series, alerts.

### Consequences

- About 200 bytes more JSON per host row [E]; well under 1 MB in 30 days.
- The agent reads up to a few dozen more small files every 15 s [E: three or four units plus running jobs].
- A job shorter than 15 s that starts and ends between two readings is not counted. A new Hostashi unit is counted as a job unless it is added to the site templates; a new site template must be added to that list, or the site's use shows up as Hostashi's until the unit is in the site's slice.
- Tests: the unit classification (core, jobs, site templates, other packages), reading a cgroup tree with site slices and a broken unit, rates when a job ends, starts or the agent restarts, tier averages and peaks, the store round trip including old rows and a broken value, the API (ranges, the dashboard without `self`, scope), and the card.
