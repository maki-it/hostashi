# Performance baseline: 25 to 1000 sites

Date: 2026-12-01. Question: how do memory, CPU and the panel's response times grow with the number of sites on one server, and what should the install docs ask for? Short answer: **memory grows with the sites, almost everything else stays small.** Each PHP site costs about 12 MB of RAM while idle, and that is nearly all of the growth. The panel and the agent stay under about 110 MB and 35 MB, even at 1000 sites. The run found five limits that stopped or slowed servers with a few hundred sites. All five are fixed (#762, #764, #765).

Labels as in the rest of the docs: **verified** (measured or read in the code), **assumption**, **estimate**.

## How it was measured

`packaging/test/perf-baseline.sh IMAGE BINARY [STEP...]` (not part of CI, about an hour for the full run):

- Installs Hostashi in a container with systemd as PID 1, the same way as `container-test.sh`, with an admin, an API token and metrics switched on.
- Adds plain PHP sites (`sNNNN.bench.example.com`, PHP 8.4, defaults) through `POST /api/v1/sites` in steps: 25, 50, 100, 250, 500, 750 (log only) and 1000.
- At each step it requests every site once, so each site has started a PHP worker. Then it waits 60 s. PHP-FPM runs `pm = ondemand` with `process_idle_timeout = 10s`, so the workers have ended by then and only the FPM masters stay.
- Memory: PSS from `/proc/*/smaps_rollup`, grouped by systemd unit. PSS counts shared pages proportionally, so the groups add up without counting anything twice.
- CPU: `utime + stime` per group over 60 s of idle time, as a percentage of **one** core.
- API: median of five requests per endpoint, with a bearer token, all answers 200.
- nginx: `nginx -t` and reload. Restarts: the time until the panel or the agent answers again.

Machine (verified): cloud container, 4 vCPU Intel Xeon 2.1 GHz, 16 GB RAM, Debian 13 image. The container shares the host's kernel, so the numbers are the services' own use, without the kernel, the page cache and the OS of a whole server. Assumption: a current server with NVMe is as fast or faster.

During the steps from 500 on, a restic benchmark ran at the same time on the same machine (see "Backups" below). The create times from 500 on are therefore an upper bound (assumption).

## Results

Final run, with all the fixes below. Memory in MB (PSS):

| Sites | Total | PHP-FPM | nginx | Panel | Agent | MariaDB | Rest | Idle CPU (one core) |
|---|---|---|---|---|---|---|---|---|
| 25 | 579 | 319 | 15 | 50 | 31 | 111 | 54 | 1.0 % |
| 50 | 877 | 608 | 23 | 49 | 33 | 111 | 54 | 1.3 % |
| 100 | 1 472 | 1 183 | 39 | 50 | 33 | 110 | 57 | 2.3 % |
| 250 | 3 261 | 2 908 | 91 | 53 | 34 | 110 | 65 | 5.0 % |
| 500 | 6 242 | 5 783 | 172 | 62 | 35 | 110 | 80 | 7.5 % |
| 1000 | 12 203 | 11 536 | 335 | 109 | 33 | 92 | 97 | 15.3 % |

"Rest" is every other process: systemd, journald, fail2ban, cron and the measuring script itself.

Times:

| Sites | Create a site (avg / max) | Agent restart | Panel restart | `nginx -t` / reload | nginx config | systemd units |
|---|---|---|---|---|---|---|
| 25 | 1.0 / 1.1 s | 0.8 s | 0.45 s | 71 / 105 ms | 140 KiB | 242 |
| 50 | 1.2 / 1.4 s | 1.0 s | 0.49 s | 72 / 112 ms | 252 KiB | 292 |
| 100 | 1.5 / 1.8 s | 1.6 s | 0.49 s | 75 / 126 ms | 472 KiB | 392 |
| 250 | 2.3 / 3.1 s | 3.3 s | 0.48 s | 71 / 156 ms | 1.1 MiB | 692 |
| 500 | 3.8 / 5.4 s | 6.2 s | 0.44 s | 71 / 187 ms | 2.2 MiB | 1 192 |
| 1000 | 8.0 / 13.9 s | 12.4 s | 0.53 s | 96 / 348 ms | 4.4 MiB | 2 192 |

API, median in ms:

| Sites | Sites list | Dashboard | Services | Backups | Usage | System | Metrics |
|---|---|---|---|---|---|---|---|
| 25 | 2 | 1 | 17 | 2 | 6 | 8 | 1 |
| 100 | 4 | 1 | 68 | 2 | 27 | 8 | 2 |
| 250 | 6 | 1 | 112 | 2 | 63 | 9 | 1 |
| 500 | 11 | 2 | 206 | 2 | 104 | 7 | 1 |
| 1000 | 23 | 2 | 458 | 2 | 194 | 8 | 1 |

What the numbers say (verified unless marked):

- **PHP-FPM is the memory.** Every PHP site has its own FPM master (ADR-0019), about 11.5 to 12.8 MB each while idle. Everything else together is about 260 MB at 25 sites and about 670 MB at 1000.
- Formula that fits all steps within 2 %: **RAM of the services ≈ 270 MB + 12 MB × PHP sites**, idle. It does not include the OS, the page cache, or PHP workers that serve requests.
- Idle CPU stays low, about 1.5 % of one core per 100 sites, mostly the PHP masters and systemd. Traffic, not the number of sites, decides how much CPU a server needs (assumption).
- Adding a site gets slower with the number of sites, because each change writes the whole nginx configuration and checks it. At 1000 sites it takes about 8 s, which is acceptable for an action a person starts by hand. Bulk imports of hundreds of sites take minutes.
- The agent restart (for example during an update) checks every site's units: about 12 s at 1000 sites. Websites keep running during that time; only the panel waits.
- The number of systemd units grows by two per site. The services page reads the state of all of them and is the slowest API call: 458 ms at 1000 sites.

## Limits found, and what changed

The first runs used the build from before this check. Each step below was found by a run that stopped or slowed down.

| Limit | Seen at | Cause | Fix |
|---|---|---|---|
| nginx stopped answering | 168 sites | nginx opens three log files per site; systemd's soft limit is 1024 open files | `LimitNOFILE=65536` in nginx's drop-in, applied on update (#762) |
| Agent start grew quadratically | 100 sites: 42 s | `systemctl enable --now` did a full `daemon-reload` for every PHP unit | `--no-reload`; 100 sites now 1.6 s (#762) |
| No more sites accepted | about 200 sites | `web.apply` sends the whole web state in one agent frame of 64 KiB | Frame 4 MiB, `MaxSites` 2000 (Kim's decision); a test checks 2000 typical sites use less than half (#764) |
| `nginx -t` failed in the agent | 340 sites | Go raises its own open-files limit, but its child processes get the old soft limit of 1024 | `LimitNOFILE=65536` for the agent (#764) |
| nginx warning about `server_names_hash` | about 300 sites | default hash size | `server_names_hash_max_size 16384` (#764) |
| Services page slow | 100 sites: 441 ms | one `systemctl show` per unit, about 4 ms each | read over the system bus, pipelined; 100 sites 68 ms (#765) |

Before and after, same steps:

| Sites | Agent restart before / after | Services page before / after |
|---|---|---|
| 25 | 5.4 s / 0.8 s | 117 / 17 ms |
| 50 | 14.9 s / 1.0 s | 232 / 28 ms |
| 100 | 42 s / 1.6 s | 441 / 68 ms |

Memory and the other times did not change.

## Backups

A backup run calls restic once per item: site files, each database and the panel. Every call opens the repository and loads its index again, so with many small sites the length of a run depends on the round trips, not on the amount of data.

- Local repository (verified): 0.52 to 0.72 s per call, growing with the repository. 1000 calls took 11 minutes. `forget` and `snapshots` took about 0.7 s each.
- Over SFTP, 200 small sites, latency added by a proxy (verified), time per site:

| Items at once | about 2 ms round trip | about 20 ms round trip |
|---|---|---|
| 1 | 1.04 s | 2.29 s |
| 2 | 0.59 s | 1.40 s |
| 4 | 0.37 s | 0.86 s |
| 8 | 0.25 s | 0.56 s |

`forget` took 0.9 to 2 s. With this, a run saves two items at the same time from 51 sites and four from 200 sites (#766, ADR-0008 addendum). Estimate for 1000 small sites at 20 ms: about 38 minutes one at a time, about 14 minutes with four. Hourly backups therefore work up to about 1000 small sites. Large sites add the time to read and upload their data on top (estimate).

## Virus scan

Not measured in this run. From the code and the user docs (estimate): a scan loads the signatures for each run and needs about 1.5 GB while it runs. Only one scan runs at a time on the whole server, so this does not grow with the number of sites. The real-time mode keeps the daemon loaded and needs about 1.5 GB permanently. The scan card already warns below 2 GB and 4 GB of RAM ([Virus scan](../website/docs/docs/Virus-scan.md)).

## Requirements derived from this

Estimate, for the install docs. Idle RAM is measured; the headroom for visitors is an assumption. Each busy PHP worker needs about 30 to 80 MB, more for large shops.

| Sites | Measured idle RAM of the services | Recommended RAM | vCPU |
|---|---|---|---|
| up to 25 | 0.6 GB | 2 to 4 GB | 2 |
| 50 | 0.9 GB | 4 GB | 2 |
| 100 | 1.5 GB | 4 to 8 GB | 2 to 4 |
| 250 | 3.3 GB | 8 GB | 4 |
| 500 | 6.2 GB | 16 GB | 4 to 8 |
| 1000 | 12.2 GB | 24 to 32 GB | 8 |

Add 1.5 GB for the virus scan, and another 1.5 GB if the real-time mode is on.

## Not covered, and when to look again

- **Load from visitors.** The run measures idle sites. How many requests a server serves depends on the sites themselves (WordPress, caches, database), not on Hostashi.
- **Sites with TLS certificates.** The sites in the run had no certificates (no public DNS). Certificates add one file each to the nginx config and a renewal check; estimate: no significant memory.
- **Other site types.** Node.js, Python and static sites have no FPM master. A static site costs only its share of nginx (about 0.3 MB at 1000 sites). An app site costs whatever the app needs.
- **PHP-FPM memory.** The FPM master per site is the largest item. Starting it only on the first request (socket activation) or stopping idle masters would save most of it, but needs an ADR first.
- **Snippets.** Custom nginx snippets of up to 64 KiB still count against the 4 MiB agent frame. With dozens of maximum-size snippets this needs another look.
- Look again before raising `MaxSites` above 2000, or if a change adds work per site to the agent's start or to `web.apply`.
