# Third own review: bugs, security and performance (2026-12-03)

**Scope:** the code on `main` at commit `d513fce` (PR 801), with the focus on what was built since the [second own review](2026-11-26-second-own-review.md): the agency role (ADR-0088), the MCP endpoint (ADR-0073), the S3 backup target (ADR-0081), moving a site between storage pools (ADR-0082), PHP pools on demand (ADR-0085), nginx directives for reverse proxy sites (ADR-0086), per-site Git deploy numbers (PR 800) and creating missing folders in the file manager (PR 801).

**Method:** reading the code at every trust boundary, and for each finding a test that fails without the fix. This is a code review by the project itself. It is **not a penetration test** and does not replace one (ADR-0010, [05-security](../05-security.md) section 5.9). Every statement is marked: **[V]** verified (code read, test run or tool output), **[A]** assumption, **[E]** estimate.

## Result

No critical or high finding. Three findings were fixed with tests in PR 806, one commit each; the rest are notes.

| # | Finding | Severity | State |
|---|---|---|---|
| 1 | An agency could set reverse proxy targets in the private network when creating a site or changing its type | Medium | fixed, PR 806 |
| 2 | A staging refresh checked access to the clone but not to its source | Low | fixed, PR 806 |
| 3 | Parallel logins could exhaust the panel's memory | Medium | fixed, PR 806 |
| 4 | Notes | Info | – |

Severity is the project's own rating: how bad the effect is, weighed by what an attacker needs [E].

## Findings

### 1. Private proxy targets through create and type change (Medium, fixed)

ADR-0088 keeps proxy targets in a private network with admins and managers (`sites.proxy.private:write`). `PUT /api/v1/sites/{name}/proxy` checked this since PR 572 [V]. Creating a site with `type: proxy` and `POST /api/v1/sites/{name}/type` only checked the target's form (`checkProxy`) [V]. Before ADR-0088 both were manager actions, so the gap did not matter; since ADR-0088 an agency may do both on its own sites. An agency could therefore publish any host of the server's private network under its own domain, for example a hypervisor's web UI, a router or a database [V: `TestProxyPrivateTargetAgency` creates such a site without the fix].

Fix (PR 806): `checkProxy` refuses a private target unless the request allows it; creating a site, changing its type and the proxy route use the same check. The panel passes the role's permission; the CloudPanel import (admins only) allows private targets. [A] A name that resolves to a public address when saved and to a private one later is still not caught, as ADR-0054 states.

### 2. Staging refresh without access to the source (Low, fixed)

`POST /api/v1/sites/{name}/clone/refresh` copies the source's files and databases into the clone and can put the source into maintenance [V: `internal/hosting/clone.go`]. The route only checked the clone [V]. An agency with a grant for a clone but not for its source, for example after an admin took the customer's site away but forgot the staging copy, could copy current data of another customer into a site it controls. A token whose site list holds only the clone could do the same, for every role [V: `TestCloneRefreshNeedsSource`]. It needs such a grant or token, so it is unlikely [E].

Fix (PR 806): the route also needs the source, through its grant and the token's site list; otherwise it answers `403 source_forbidden`.

### 3. Memory exhaustion through parallel logins (Medium, fixed)

Each Argon2id hash holds 64 MiB while it runs [V: `internal/auth/password.go`]. The login rate limiters check whether an address is blocked before the hash and count the failure after it [V: `internal/auth/service.go`], so a burst of parallel requests from one address passes the limiter. 100 parallel logins take about 6.4 GB [E]. The panel's unit sets no `MemoryMax`, and nginx sets no `limit_req` in front of the panel login [V], so the OOM killer ends the panel or another service.

Fix (PR 806): at most min(CPUs, 4) hashes run at once, further ones wait for a slot; the memory for hashes stays at 256 MiB or less. Test `TestHashSlotsBoundParallelHashes` [V]. [A] The queue still costs CPU time, as every password hash does; fail2ban bans the address after its failures.

### 4. Notes (Info)

- **Wildcards of an agency:** an agency may set domains and, on proxy and redirect sites, `*.<domain>`. Exact names of other sites win in nginx, but unused subdomains of another customer's domain that point to the server reach the agency's site [V code, A effect]. The same holds for managers; ADR-0088 accepts it.
- **Database server list:** every role sees `db_servers:list`, agencies too; it holds no secrets (already noted in the second review).
- **PHP sessions in backups:** since PR 772 sessions live in `<home>/.sessions` (0700, created without following links [V]) and are therefore part of the restic backups. A privacy detail, not a defect.
- **DNS check of a migration** (PR 760) asks every authoritative name server; a name server whose name points to an internal address gets DNS queries. Admins only, UDP port 53 only [A].

## What was checked and found sound

| Area | What was looked at | Result |
|---|---|---|
| Agency role (ADR-0088) | `internal/authz` table, `allow`, `alsoAllowed`, grants, `GrantNewSiteTo` (maximum in the insert's transaction), no pool choice, clones count against the maximum | sound apart from findings 1 and 2 [V] |
| MCP endpoint (ADR-0073) | each tool is served by its API route with the same token; path arguments without `/`, `.` or `..` and escaped; browser sessions refused; rate limit per token | sound [V] |
| S3 backup target (ADR-0081) | keys reach restic only through the environment, secret file checked for length and characters, own CA as a file, admins only | sound [V] |
| Site move (ADR-0082) | copy through file descriptors, hard links of other owners skipped, only `user.*` and POSIX ACL attributes copied | sound [V] |
| PHP on demand (ADR-0085) | socket `<site>:www-data 0660`, runtime directory kept on stop, idle detection with `pm = ondemand` | sound [V] |
| Session directory (PR 772) | `openat` with `O_NOFOLLOW`, owner checked, root refused | sound [V] |
| Page cache purge signal (ADR-0080) | only the signal file's time is read (`Lstat`), never its content; unit without capabilities | sound [V] |
| WordPress dumps (ADR-0080) | fixed name form, outside `htdocs` | sound [V] |
| File manager parents (PR 801) | runs as the site user, links are not followed | sound [V] |
| Git deploy numbers (PR 800) | numbered inside the write transaction | sound [V] |
| CloudPanel scan over SSH | host key pinned | sound [V] |
| Checkmk local check (ADR-0083) | line breaks and tabs removed from texts | sound [V] |

## Performance

The [performance baseline](../performance-baseline.md) of 2026-12-01 is current; its larger fixes (daemon-reload, D-Bus, parallel backups) are in. New in this review is only finding 3. The site list loads its marks and grants with a few queries for all sites, and the idle check of PHP pools reads all units in one D-Bus call [V]. Not measured: the frontend bundle and load times in the browser.

## Not checked

The frontend in detail, the installer scripts, the asset cache (PR 803, open at the time) and dependencies (CI runs `vulnerabilities.yml`).
