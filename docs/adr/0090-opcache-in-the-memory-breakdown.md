# ADR-0090 OPcache in the memory breakdown of a site

**Status:** Accepted (Kim, 2026-12-04: as recommended). **Date drafted:** 2026-12-04. **Decides:** Kim. **Related:** ADR-0007 (isolation per site), ADR-0019/0036 (PHP), ADR-0049 (PHP settings), ADR-0063 (resource usage per site), ADR-0085 (PHP pools on demand).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- The Usage tab of a site has a card "Memory breakdown" (PR 836, 841). It splits the site's working set into processes, shared, file cache and kernel, and lists units and processes. "Shared" is `shmem` of the site's slice: OPcache plus the unit's private `/tmp` [V: `internal/sitestats/memory.go`, `internal/agentapi/metrics.go`].
- On web3, WordPress sites sit at a plateau of 130–150 MiB while only the PHP-FPM master runs (one task), after about 15 MiB right after a restart [V: site usage of savoro and claudiapotschigmann, 2026-12-03/04]. Kim wants to see how much of that is OPcache, to judge what plugins cost and whether the cache is full [V: Kim, 2026-12-04].
- Every PHP site has its own FPM master and so its own OPcache (ADR-0007). Hostashi sets no OPcache values; the distribution defaults apply, for example `opcache.memory_consumption = 128` [V: no `opcache` in `internal/php/php.go`; 128 in the sandbox].
- Checked in the sandbox (Ubuntu 24.04, PHP-FPM 8.3, `pm = ondemand`, 1500 small classes loaded through one request), 2026-12-04 [V]:
  - OPcache is one shared mapping in the master, `rw-s ... /dev/zero (deleted)`, whose size is `memory_consumption` (131072 kB).
  - After the request, `opcache_get_status()` reported 17.5 MB `used_memory` and 1502 scripts, but the master's `Rss` of the mapping stayed at 2.6 MB: the workers touched the pages, the master did not. `smaps_rollup` of the master therefore does not show OPcache.
  - `fstat` of `/proc/<master>/map_files/<range>` returns `st_blocks` of the shared object: 22200 blocks of 512 bytes, 11.4 MB. That is the memory the cache really holds in RAM and charges to the site, independent of which process touched it. `used_memory` is larger because it counts reserved structures that were never written.
  - Opening `map_files` needs `CAP_SYS_ADMIN` [U: proc(5)]. The agent has it in its bounding set [V: `packaging/systemd/hostashi-agent.service`].
- Fill level, hit rate, number of scripts and restarts after "cache full" exist only inside PHP, through `opcache_get_status()` [U].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. The agent reads the OPcache mapping of each PHP master: its size (maximum) from `/proc/<pid>/maps`, the memory in use from `fstat` of `/proc/<pid>/map_files/<range>`** | Only reads `/proc`, like the existing operation; no PHP runs; works for sleeping pools (shows 0) without waking them; exact RAM cost | No hit rate, script count or "full" flag; the "in use" value is RAM, not OPcache's own bookkeeping |
| B. The agent sends a FastCGI request to the site's pool with a fixed script that returns `opcache_get_status()` | All OPcache figures, including fill level and restarts | The agent becomes a FastCGI client of a process the site user controls and parses its output; the script lies outside `open_basedir`, so the request must override PHP settings over FastCGI; wakes pools that sleep (ADR-0085); `opcache.restrict_api` interplay [U] |
| C. A status page per pool (`pm.status_listen`) | Built into PHP-FPM | Shows processes and requests, not OPcache [U] |
| D. Nothing new; explain "Shared" in the help text | No work | Does not answer Kim's question |

## Recommendation

**Option A.** It answers "how much RAM does OPcache take, out of how much" with the same kind of read the breakdown already does, and nothing runs inside the site.

1. **Agent.** The existing operation `sites.memory` gets, per PHP unit, the OPcache of its master: `opcacheMax` (sum of the sizes of the master's shared `/dev/zero (deleted)` mappings) and `opcacheUsed` (sum of `st_blocks × 512` of those mappings through `map_files`). The master is the process with the FPM master role the operation already detects. A mapping that cannot be opened yields no value, not an error. Bounds: at most 8 such mappings per master [E: one for the cache, one more if JIT has its own buffer; U].
2. **Split.** `opcacheUsed` is taken out of "Shared" into its own part, so the parts still add up to the working set: processes, OPcache, other shared memory (`/tmp`), file cache, kernel. If `opcacheUsed` is larger than the unit's shared memory (pages charged to another cgroup), the part shows the unit's shared memory and the card says so.
3. **Panel.** The card shows OPcache as its own colour in the bar and a line "OPcache: 46 MiB in use of 128 MiB" per PHP unit. A hint explains that every site has its own OPcache, that it grows with the code of plugins and themes, and that file cache is given back when the server needs memory. Screenshots (light, dark, German, English, phone) before the UI PR.
4. **API.** `GET /api/v1/sites/{name}/memory` gets the new fields, OpenAPI updated (`TestOpenAPIDocument -update`). The MCP tool for site memory, if any, gets them too. No new scope, no migration.
5. **Not in scope:** changing OPcache size per site. That would be a PHP setting under ADR-0049 with its own ADR, and the data from this ADR first shows whether any site needs it.

## Consequences

- Kim sees per site how much of the plateau is OPcache and how close it is to its maximum [A: "in use" near "maximum" means the cache is close to full; the exact fill level needs option B].
- No PHP code runs for the reading, no new socket, no new `os/exec`, no new capability [V: capability already in the bounding set].
- The reading depends on how PHP maps OPcache (`/dev/zero` shared mapping, the default `mmap` memory model). Another memory model (`shm`, `posix`) shows no value instead of a wrong one [U]. A test with each supported PHP version guards it.
- Work: one PR for the agent and API, one for the panel and docs [E].
