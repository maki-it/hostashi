# ADR-0096 Memory per PHP request

**Status:** Accepted (Kim, 2026-12-08: option A as recommended). **Date drafted:** 2026-12-08. **Decides:** Kim. **Related:** ADR-0007 (isolation per site), ADR-0019/0036 (PHP), ADR-0049 (PHP settings), ADR-0053 (site logs), ADR-0063 (resource usage per site), ADR-0085 (PHP pools on demand), ADR-0090 (OPcache in the memory breakdown).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- The Usage tab of a site has the card "Memory breakdown" (PR 836, 841, ADR-0090). It shows how much RAM each PHP-FPM process takes right now, but not which request made a worker grow [V: `internal/sitestats/memory.go`].
- Kim wants to find single requests that need a lot of memory, for example an export, a search with filters or a plugin page, so a customer can fix them or the site gets more `memory_limit` on purpose [V: Kim, 2026-12-08, "stage 2" of the breakdown].
- Pools run `pm = ondemand` with `pm.process_idle_timeout = 10s` and `pm.max_requests = 500`; no status page, no access log, no slow log [V: `internal/php/php.go`]. With ADR-0085 a whole pool may sleep.
- Checked in the sandbox (Ubuntu 24.04, PHP-FPM 8.3, a pool like Hostashi's, a script that holds 40 MB for 3 s), 2026-12-08 [V]:
  - `pm.status_listen` creates a second, hidden pool `<pool>_status`. It runs a worker as the **site user**, takes `listen.owner`, `listen.group` and `listen.mode` from the site's pool (with `0660` and owner `nobody` the status socket got the same), and **executes any PHP script** sent to it, not only the status path.
  - The full status (`?full&json`) of a worker that is still running reports the script, URI and duration, but `last request memory: 0`. The memory (44044288 bytes) appears only after the request has ended, as "last request" of an idle worker, and that worker ends 10 s later.
  - The FPM access log with `%{bytes}M` writes one line per finished request with its peak memory (42 MB for the test script), duration and CPU. Lines are written for requests of any length, also when the worker ends right after.
- PHP's peak memory (`memory_get_peak_usage`) is what `memory_limit` counts. It is not the RSS of the worker: OPcache, shared libraries and the allocator's free pages are not in it [U: PHP manual].
- A request that a cgroup OOM kill ends writes no access log line; FPM logs "child exited on signal 9" in the pool's `error.log` [U].
- The access log of the site's pool is opened by the root master and inherited by the workers, so the site's own PHP code can write to it [A: same as `error.log` today]. Its lines are data from the site.

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. FPM access log per pool with peak memory, duration and CPU; the agent reads it and lists the heaviest requests** | Every request is seen, also short ones and those of workers that end; history for hours or days; works for sleeping pools; no socket, no FastCGI client, no PHP code; rotation and retention exist (ADR-0053) | One log line per PHP request (disk); memory only after the request ends; peak PHP memory, not RSS |
| B. Status socket per pool (`pm.status_listen`), the agent queries it as FastCGI client | Shows the script of a request that is still running | Memory of a running request is 0 [V]; the worker and its "last request" are gone 10 s after the request; the hidden pool runs PHP scripts as the site user and its socket gets the site pool's owner and mode, so "root only" is not possible without more pool changes [V]; the agent becomes a FastCGI client of a process the site controls; one more process per query, and a query must not wake a sleeping pool |
| C. A and B together | Running scripts plus history | All the cost of B for a snapshot that rarely holds anything with 10 s idle workers |
| D. PHP code in the site (`auto_prepend_file`, shutdown function) logs the memory | Could log more (memory per function) | Runs inside the site, which can change or break it; conflicts with sites that set `auto_prepend_file` themselves |
| E. Nothing new | No work | Kim's question stays open |

## Recommendation

**Option A.** It answers "which requests need much memory" for every request, also those that are over before anyone looks, and it adds no socket or process to the pool. Option B was the first idea for stage 2; the sandbox showed that it would mostly show nothing and that it cannot be made root-only, so it is not recommended.

1. **Pool file.** Every pool gets `access.log = /var/log/hostashi/php/<site>/requests.log` and a fixed `access.format` with space-separated fields: time (Unix seconds), method, status, duration, peak memory in bytes, CPU percent, and the path last, because only the path can hold arbitrary characters. FPM writes `\t` literally instead of a tab, so the separator is a space [V: sandbox]. The script name is left out: with front controllers it is nearly always `index.php`, and a file name may contain spaces. No client address, no user agent.
2. **Path without query string.** nginx passes one more parameter, `HOSTASHI_PATH`, the request path without the query string (an `http`-level `map` of `$request_uri`), and the log uses it. Tokens and search terms in query strings do not reach this log. nginx's own access log keeps the full URI as today.
3. **Rotation and retention.** The file lies in the PHP log directory that logrotate already rotates daily with the panel's retention, and the existing `USR1` makes the masters reopen it [V: `internal/logrotate/logrotate.go`]. Nothing new to configure.
4. **Agent.** A new read operation `sites.php_requests` reads the site's log from the end, at most the last 24 hours and at most 64 MiB of it [E: about 120 bytes per line, so about 500,000 requests]. It returns the 50 requests with the highest peak memory in the chosen window (1 h or 24 h), plus count, median and maximum of all requests and the site's `memory_limit`. Lines it cannot parse are skipped and counted; fields are length-limited because the site can write to the file. No `os/exec`.
5. **Panel.** Below "Memory breakdown" in the Usage tab: a card "Memory per request" with the window switch, a short summary ("12,400 PHP requests, median 4 MiB, highest 187 MiB of 256 MiB limit") and a table: time, method and path, status, peak memory with a bar relative to `memory_limit`, duration, CPU. Requests above 80 % of the limit are marked. A hint says that the value is PHP's own memory and that OPcache and shared memory are in the card above. Screenshots (German, English, light, dark, phone) before the UI PR.
6. **API, CLI, MCP.** `GET /api/v1/sites/{name}/php-requests?window=1h|24h` with scope `sites.usage:read` (like `/memory`), OpenAPI updated. The MCP server gets a read tool for it, because finding a heavy request is a typical question to an assistant.
7. **Rights.** Everyone who sees the Usage tab of the site sees the card. Paths without query string are what the site owner already sees in the nginx access log (ADR-0053).
8. **Not in scope:** live view of running requests (option B), RSS per request, slow log with backtraces (`request_slowlog_timeout`), changing `memory_limit` from the card.

Recommended order: one PR for the pool file and the nginx parameter, one for the agent operation, API and MCP, one for the panel and the docs (English and German).

## Consequences

- Kim and site owners see which requests come close to `memory_limit`, with path, time and duration, for the last 24 hours [A: enough to find recurring heavy requests; a single rare one older than 24 h is still in the rotated logs on the server].
- One more log line per PHP request. With 100,000 PHP requests a day that is about 12 MB a day before compression per site [E]; most requests that the page cache answers never reach PHP and are not logged.
- The value is PHP's peak memory, not the RSS of the worker. A request killed by the cgroup or one that is still running does not appear in the list; the first shows in the PHP error log, the second in the process table of the card above.
- Changing the pool file restarts or reloads each pool once on the upgrade, like other pool changes [A: same path as ADR-0049 changes]. Sleeping pools (ADR-0085) read the new file on the next start.
- No new socket, process, capability, `os/exec` exception or migration. One new `fastcgi_param` and one `map` in the nginx configuration.
