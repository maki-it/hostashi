---
tags:
  - Monitoring
  - Performance
---

# Site usage

**For:** a site's own usage, everyone who may see the site. The ranking of all sites, admins only.
{ .hs-for }

Hostashi shows how much CPU, memory, disk I/O and web traffic each site uses, so you can see which site loads the server most.

## Usage of a site

Open the site and the tab **Operations › Usage**. Pick the range at the top right: **1h**, **24h**, **7d** or **30d**.

- **CPU**: 100 % is the cores the site may use. With a CPU limit (see [Limits](Limits.md)) that is the limit, without one all cores of the server. The heading says which.
- **Memory**: memory the site's processes use, without the file cache. With a memory limit the chart goes up to it.
- **Web traffic**: bytes per second that visitors sent to the site and that nginx sent back.
- **Disk I/O**: bytes per second read from and written to disk.
- Above each chart: the average (Ø) and the peak of every line over the range. In the longer ranges a light band above the line shows the highest 15-second value within each point, as on the [server dashboard](Services-and-dashboard.md).
- The line below the charts shows the cores in use now, requests per second, processes and the file cache.

Counted are the site's PHP, Node.js or Python processes, its cron jobs, Git deploys and the SSH and SFTP sessions of its user. Not counted are queries in the shared database server and nginx's own work.

## What the memory is made of

Below the charts, the card **Memory breakdown** splits the site's memory at this moment. It reads it again every 5 seconds while the tab is open and keeps no history.

![The card Memory breakdown of a site](images/site-memory.png)

- **In use** is the same number as in the memory chart. The bar splits it into five parts:
  - **Processes**: memory that PHP, Node.js, Python or another program of the site allocated itself. A PHP script that loads a lot of data shows up here.
  - **OPcache**: PHP's cache of compiled code, with its maximum next to it (`opcache.memory_consumption`, 128 MiB by default). Every PHP site has its own, filled by the workers and kept by the PHP master while the pool runs. It grows with the code of the site's plugins and themes, so a WordPress site with page builders and many add-ons holds more than a small one. A value close to the maximum means the cache is nearly full.
  - **Shared**: other shared memory and files in memory, mostly the site's private `/tmp` (on Debian 13 `/tmp` lives in memory).
  - **File cache**: site files the kernel read recently and keeps in memory. It is freed when memory runs short.
  - **Kernel**: what the kernel needs for the site's processes and files.
- Older file cache is not counted at all; the line below the legend says how much there is.
- **By service** shows the same parts for each unit of the site, and for PHP-FPM the OPcache in use and its maximum: PHP-FPM, object cache, app, cron jobs, the file manager, Git deploys and the SSH and SFTP sessions. **Left by ended processes** is file cache and shared memory that processes which have ended left behind (cron jobs, deploys, an import, a PHP pool stopped by on-demand mode); the kernel frees it first. With it the services add up to the number in the chart.
- **By process** lists each process with:
  - **Private**: memory only this process has. It is what the process costs on its own and what is freed when it ends. The list is sorted by it, so the most expensive PHP worker is on top.
  - **Share (PSS)**: its fair share of everything it maps, shared pages split between the processes that use them.
  - **Mapped (RSS)**: everything it maps, shared pages counted in full. Adding up RSS counts the OPcache once per worker.
  - **Swap** and when the process started.

PHP starts its workers when requests come in and stops them after 10 seconds without one. The workers of a slow page show up while it loads. The 100 largest processes are listed.

## Memory per request

For PHP sites, the card **Memory per request** below shows which requests needed the most memory in the last hour or the last 24 hours. Use it to find a page, an export or an admin screen that comes close to the PHP memory limit.

![The card Memory per request of a site](images/site-php-requests.png)

- The line on top counts the PHP requests in the window and gives the median and the highest peak memory, next to the site's `memory_limit` from [PHP settings](PHP-settings.md).
- The table lists the 50 requests with the highest peak memory: method and path, status, peak memory with a bar relative to `memory_limit`, duration, CPU and when it ended. Requests at 80 % of the limit or above are marked **near the limit**.
- **Peak memory** is what PHP itself allocated for the request, the value `memory_limit` counts. OPcache and shared memory are not in it; they are in **Memory breakdown**.
- A request shows up when it has ended. A request that is still running is in **By process** above; one that the server's memory limit killed is in the PHP error log under [Logs](Site-logs.md).
- Requests the page cache answers never reach PHP and are not counted. Requests that do not come through the site's web server show **not from the web server** instead of a path.

The paths have no query string, so tokens and search terms stay out. PHP-FPM writes one line per request to `/var/log/hostashi/php/SITE/requests.log` (time, method, status, duration, peak memory, CPU, path; no address). It rotates with the PHP error log and is kept as long as the other logs. The card reads at most the last 64 MiB of it, about 500,000 requests; if a busy site had more in 24 hours, it says that the oldest are missing.

## Sites by usage

The **Overview** shows the card **Sites by usage** below the server load, for admins. Each row is a site over the chosen range: average and peak CPU, average and peak memory, web traffic with the number of requests, and disk I/O.

CPU in each row is measured against the cores that site may use, so a site close to its own limit is on top when you sort by CPU. Click a column to sort by it, and a site's name to open its usage.

## How it is measured

The agent reads each site's cgroup every 15 seconds. Web traffic comes from a small extra nginx log per site, `traffic.log`, with only time, status and sizes: no addresses and no paths. It rotates with the site's logs.

The last hour is kept in memory; 5-minute averages are kept for 48 hours and hourly averages for 30 days, each with its highest 15-second value, as for the [server dashboard](Services-and-dashboard.md). Samples of a deleted site are deleted with it.

## API and metrics

- `GET /api/v1/sites/NAME/usage?range=1h` (or `24h`, `7d`, `30d`), scope `sites:read`. `cpu` is in percent of one core; `cpus` is the server's cores and `cores` the cores the site may use.
- `GET /api/v1/sites/NAME/memory`, scope `sites:read`: the split of **Memory breakdown**, all sizes in bytes. `processes`, `opcache`, `shared`, `cache` and `kernel` add up to `inUse`; each PHP unit in `units` has `opcacheMax`; `processList` holds the processes.
- `GET /api/v1/sites/NAME/php-requests?window=1h` (or `24h`), scope `sites:read`: **Memory per request**. `count`, `medianBytes` and `maxBytes` for the window, `top` with the 50 heaviest requests (`memoryBytes`, `durationMicros`, `cpuPercent`, `path`, `status`), and `memoryLimit`. The MCP tool `get_site_php_requests` returns the same.
- `GET /api/v1/usage/sites?range=24h&sort=cpu` (or `memory`, `traffic`, `io`), admins, scope `services:read`.
- [`/metrics`](Metrics.md) has `hostashi_site_cpu_seconds_total`, `hostashi_site_memory_bytes`, `hostashi_site_tasks`, `hostashi_site_io_bytes_total`, `hostashi_site_http_bytes_total` and `hostashi_site_http_requests_total`, each with the label `site`.
