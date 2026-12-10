---
tags:
  - Monitoring
  - Server admin
---

# Services and dashboard

**For:** admins. Managers and users see neither the services nor the dashboard.
{ .hs-for }

Hostashi shows the system services the panel depends on, restarts them on request and keeps a history of the server's load: CPU, memory, network, disk I/O and disks, and of how much CPU and memory Hostashi itself uses.

## Dashboard

The **Overview** shows the card **Server load** below the site and health cards.

- Pick the range at the top right: **1h**, **24h**, **7d** or **30d**.
- **CPU** shows the busy share of all cores and the share spent waiting for the disk.
- **Memory** shows memory in use out of the server's total.
- **Network** shows incoming and outgoing traffic of all interfaces together, in bits per second.
- **Disk I/O** shows how much is read from and written to the disks of the root file system and the storage pools together, in bytes per second. Next to the title is how busy the busiest disk is now: the share of time it had requests in flight. Near 100 % the disk is the bottleneck. btrfs and ZFS file systems have no counters and are left out. The disk I/O of one site is on its **Usage** tab.
- **Disks** shows each file system and the swap as they are now. A bar turns orange at 80 % and red at 90 %.
- Above each chart, every line shows its average (Ø) and its peak over the range, with the time of the peak.
- In the 24-hour, 7-day and 30-day ranges each point is an average. A light band above the line reaches up to the highest 15-second value within that point, so a short spike stays visible.
- Point at a chart, or tap it on a phone, to see the values at that time. Near a spike the pointer jumps to it. **Show as table** lists every value.

The panel takes a sample every 15 seconds. The last hour is kept in memory; 5-minute averages are kept for 48 hours and hourly averages for 30 days, each with the highest 15-second value within it. After a restart of the panel the last hour starts empty again.

## Hostashi's own use

**System → Panel** shows the card **Hostashi's own use**: how much CPU and memory Hostashi's own processes take, without the sites.

![Hostashi's own use on System → Panel](images/system-hostashi-usage.png)

- The table lists each part as it is now: **Panel (web and API)**, **Agent**, **Database tool (Adminer)** while it runs, and **Background jobs** such as backups, virus scans, imports and installs, with how many run. **Total** adds them up.
- CPU is in percent of the whole server, the same as on the dashboard, and in cores: 0.25 cores is a quarter of one core. Memory is what the processes use, without the file cache the kernel can drop.
- The two charts show the total CPU and memory over the range you pick, with average, peak and the light band of the highest 15-second values, like the dashboard.
- Not counted: PHP-FPM, object caches, apps, cron jobs, Git deploys and the file manager of a site. They belong to the site and are on its **Usage** tab.
- A background job that starts and ends between two samples, within 15 seconds, is not counted.

## Services

Open **Services** in the Server part of the menu.

![The Services page with the virus scan's services](images/services.png)

The table lists each service with its state, how long it has been running, its memory and how often systemd restarted it after a crash in the last 24 hours.

| Service | What you can do |
|---------|-----------------|
| Web server (nginx) | Start, restart, reload. Reload and restart first check the configuration. |
| MariaDB | Start, stop, restart. Stopping asks you to type `stop mariadb`, because every site with a local database stops working. |
| SSH server | Reload only, after checking its configuration. |
| Brute-force protection (fail2ban) | Start, stop, restart, reload. |
| Firewall | Reload only. |
| Database tool (Adminer) | Start, stop, restart. |
| Virus scan signatures (freshclam) | Start, restart. Listed while the [virus scan](Virus-scan.md) is on. |
| Virus scanner (clamd), Real-time virus scan (clamonacc) | Start, restart. Listed while the real-time mode is on. Turn the scan or the real-time mode off on the **Virus scan** page. |
| Panel, Agent | Nothing: Hostashi manages them itself. |
| PHP-FPM of a site | Start, restart, reload. |
| Object cache (Valkey) of a site | Start, restart. |
| Node.js app, Python app or App of a site | Start, stop, restart, also while it is stopped. An app stopped on its site page stays stopped: start it there. |

Stopping a service always asks first. A site's own PHP, Valkey and app services also have their own tab on the site page: **Operations → Services** (for administrators). **Actions → Restart PHP** (or **Services**) opens it.

![The Services tab of a site](images/site-services.png)

**Recent events** below the table lists the last 30 days: automatic restarts after a crash, failures, a failed service running again, and every action someone took, with the account's name. Every action is also written to the [audit log](Audit-log.md).

With email set up, Hostashi also sends an email when a service is down or keeps crashing, and again when it runs; see [Email notifications](Email-notifications.md).

nginx and MariaDB are restarted by systemd 5 seconds after a crash. The installer sets this up.

## API

API tokens use the scopes `services:read` and `services:write`, only for admins:

- `GET /api/v1/dashboard?range=1h` (or `24h`, `7d`, `30d`) returns the points and the step between them in seconds.
- `GET /api/v1/dashboard/hostashi?range=1h` returns Hostashi's own use per point: for each part its CPU in percent of one core (`cpu`, `cpuMax`), its memory in bytes (`mem`, `memMax`) and how many units ran (`units`), plus the number of CPUs of the server (`cpus`).
- `GET /api/v1/services` and `GET /api/v1/sites/NAME/services` list the services.
- `GET /api/v1/services/events` with the optional query values `service`, `site` and `limit`.
- `POST /api/v1/services/ID/ACTION` and `POST /api/v1/sites/NAME/services/ID/ACTION` run an action. Stopping MariaDB needs the body `{"confirm": "stop mariadb"}`.

## Command line

See [Command line](Command-line.md#services).
