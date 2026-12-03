# ADR-0026 Data transfer for the CloudPanel migration

**Status:** Accepted (2026-11-19, by Kim). **Date drafted:** 2026-11-19. **Decides:** Kim. **Related:** ADR-0017 (CloudPanel import as migration), ADR-0025 (database import and export), ADR-0008 (backups with restic), ADR-0004 (web/agent privilege split), [`05-security.md`](../05-security.md), spike S6 ([`REPORT.md`](../../spike/s6-adopt/REPORT.md)).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- ADR-0017 decides that the import is a migration: the old CloudPanel server is scanned read-only, the new Hostashi server gets the files and databases, and the old server is shut down afterwards [V: ADR-0017].
- Kim chose on 2026-11-19 that **the new server pulls the data over SSH**, the scan runs on the old server as in S6, and the old server is only read [V: Kim, thread]. Rejected: an export archive on the old server (needs free space on a 38 GB disk), and copying by hand.
- The scan already exists as `hostashi cloudpanel scan` and writes a JSON report with a format version [V: PR 92].
- Reading every site needs root on the old server: homes, `/etc/nginx`, crontabs and certificate keys are not readable by one site user [V: S6, the scan ran as root].
- A root SSH key on the new server that can run any command on the old server would make the new server a master key for the old one. The transfer must not need more than reading files and reading databases.
- The agent may start processes only through reviewed `os/exec` exceptions [V: `.golangci.yml`]. `golang.org/x/crypto/ssh` is already a dependency [V: `go.mod`, used for the backup host key].
- An agent call has a 10 second limit [V: ADR-0025]. Copying a site takes minutes to hours [E], so the transfer runs as a job, like a restore (`hostashi-restore@<id>.service`) [V: `packaging/systemd`].
- Sites must be copied twice: a first full copy while the old site is still live, and a short final sync just before the DNS switch, so the downtime per site stays short [A].

## Part 1: how files are read

| Option | Pro | Contra |
|--------|-----|--------|
| **A. SFTP in Go (`github.com/pkg/sftp` over `x/crypto/ssh`), old side locked to a read-only SFTP server** | No new process in Hostashi. The old side can enforce read-only in `authorized_keys`. Every write on the new side is our own code with our own checks | New dependency. No rolling-checksum delta: a changed file is copied whole |
| B. `rsync` over `ssh`, old side locked with `rrsync -ro` | Boring tech, fast deltas, resumable | New `os/exec` exception for `rsync` and `ssh`. rsync on the receiving side runs as root and writes into a site-owned tree, which needs care against symlink races [A] |
| C. Read-only `sshfs` mount, then the S6 scanner and a local copy | One code path for scan and copy | FUSE on the new server, a mount as root, a third process [A] |

**Recommendation: A.** The old server is protected by its own configuration, not by our good behaviour: the key that Kim adds on the old server only allows a read-only SFTP session and one port forward (Part 2):

```text
restrict,port-forwarding,permitopen="127.0.0.1:3306",permitlisten="127.0.0.1:1",command="/usr/lib/openssh/sftp-server -R" ssh-ed25519 AAAA... hostashi-import
```

`restrict` turns off a shell, agent and X11 forwarding and a terminal; `command=` replaces whatever the client asks to run; `sftp-server -R` refuses every write; `permitopen` limits port forwarding to the database [V: `TestLockedKeyAgainstOpenSSH` against the distribution's sshd on Debian 13 and Ubuntu 26.04, 2026-11-19]. `port-forwarding` also allows remote forwarding, a listener on the old server: without `permitlisten` the test could open one. `authorized_keys` has no `permitlisten="none"` (OpenSSH then ignores the whole key [V: same test, OpenSSH 9.6]), so the line permits only `127.0.0.1:1`, a port nothing on the old server connects to, and every other listener is refused [V]. `permitopen` matches the text of the request, so only `127.0.0.1:3306` opens, not `localhost:3306` [V]. The path of `sftp-server` differs between distributions [U], so the panel shows the line for the path it detects in the scan report (or the person fixes it).

The final sync compares size and modification time per file and copies only what changed. Whole-file copies are enough for the expected data [E: web2 has 38 GB in total, most of it in files that do not change between the two runs].

## Part 2: how databases are read

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Port forward to MariaDB on the old server, local `mariadb-dump` through the tunnel, a read-only dump user on the old server** | Uses the existing `internal/mariadbctl` exception and the hardened import from ADR-0025. No command runs on the old server | Kim creates one database user on the old server by hand (one SQL statement, shown by the panel) |
| B. Run `mariadb-dump` on the old server over SSH | No database user | The key would have to allow a command, so it could no longer be locked to read-only SFTP; a dump command line is a shell string on the old side |
| C. Use CloudPanel's own database root password | No manual step | Reads a secret from CloudPanel's files and uses full root rights on the old database, more than needed [A] |

**Recommendation: A.** The dump user `hostashi_import` on the old server gets only `SELECT, SHOW VIEW, TRIGGER, EVENT, LOCK TABLES` and connects from `127.0.0.1`, because a forwarded connection arrives over TCP from sshd [V: the installer container test dumps through the locked key and sshd with exactly this account]. `TRIGGER` and `EVENT` are needed to dump triggers and events but also allow creating them, so the user is dropped on the old server when the migration is finished (`DROP USER 'hostashi_import'@'127.0.0.1'`) [A].

The agent generates the password (32 letters and digits) and keeps it root-only (`0600`) next to the SSH key in its state directory; the panel shows it once, inside the SQL statement to run on the old server, and never again. It is removed with the migration source and when the old server's address changes [V: `cpsource` tests, container test]. This differs from the first draft, where the panel stored it encrypted with the panel key: the job that uses it runs as root next to the SSH key, which already reads more than the database, so a second copy in the panel would only add a place to leak it [A].

The job dumps before it drops to the site user: it listens on a Unix socket in a new directory of its private `/tmp` that only the site user can enter, forwards each connection over the SSH session to `127.0.0.1:3306`, and runs `mariadb-dump` as the site user through `internal/mariadbctl` with the same fixed arguments as an export [V: `cpimport` tests, container test]. Each database lands in its own new file `<home>/cloudpanel-import-db/<new name>-<UTC time>.sql`, created like an export's (`0600`, the site user's, no symlinks) [V]; nothing is written on the old server. Loading a dump is the hardened import of ADR-0025 (temporary user, `--sandbox`, client as the site user) [V: container test]. Views, triggers and routines carry a `DEFINER` of the old server's users, which that import refuses [V: container test dumps them; A: ADR-0025]; WordPress databases normally have none [A], and rewriting definers comes with the step that imports automatically.

## Part 3: who does the transfer on the new server

- The private key is generated by Hostashi (ed25519), lives root-owned with mode `0600` in the agent's state directory, and is never shown. The panel shows the public key and the `authorized_keys` line [A: same pattern as the backup key].
- The old server's host key is pinned: the person pastes it once (as for the backup storage box), and every connection checks it. No trust on first use [V: the backup flow does this today].
- One systemd job per site and run, `hostashi-import@<id>.service`, started by the agent, like a restore. The job reads the key as root, opens the SSH connection, runs the database step, and then **drops to the site's user and group** (`setresgid`, `setresuid`, no supplementary groups) before it writes a single file of the old tree; only the dump files are created as root and handed to the site user, as for an export. So a symlink or a hostile file name from the old tree can at worst damage that one site, which the old tree already controls [V: `cpimport.Drop` checks all three uids and gids and that the way back fails; `TestDrop` and the installer container test, where the copied files belong to the site user].
- Files land in `<home>/cloudpanel-import`; every further run, including the final sync, works on that directory and never on the live web root [V: `hostashi-import@.service` and the installer container test]. Activating the import (agent op `cloudpanel.import.activate`, `POST /api/v1/migrations/cloudpanel/sites/{name}/activate`) exchanges it with `htdocs` in one `renameat2(RENAME_EXCHANGE)`, so the site always has a web root, sets the web root's mode and keeps the previous one as `htdocs-before-import-<UTC time>`. It is refused while an import runs or when the directory is not the site user's or a symlink [V: `cpimport` tests, container test]. A run after activating copies into a new `cloudpanel-import` from scratch [A]. The copies get the modes of a permissions reset (ADR-0067: directories `0755`, files `0644`, `0755` if the old file was executable), not the old server's, which nginx here often cannot read; a run also fixes the mode of a file it does not copy again [V: `transfer` tests, 2026-12-02].
- The writer refuses device files, FIFOs and sockets, never sets setuid or setgid bits, rewrites ownership to the site user, keeps symlinks as symlinks without following them, and opens every path with `openat2(RESOLVE_BENEATH | RESOLVE_NO_SYMLINKS)` below the target directory [A: same rules as S4].
- Paths are taken from the scan report only (home and document root), validated again on the new server, and must lie below `/home/<user>/` on the old side [V: the scanner blocks anything else].

## Consequences

- Kim's manual steps on the old server: add one `authorized_keys` line for root, create one read-only database user, copy the scan report to the new server, and remove the line and the user afterwards. Nothing else changes on the old server [A].
- New dependency `github.com/pkg/sftp` v1.13.12, the latest release on 2026-11-19 (BSD-2-Clause [V: its LICENSE]), with `github.com/kr/fs` (BSD-3-Clause [V]).
- No new `os/exec` exception. `internal/mariadbctl` dumps from a local socket of the tunnel, with the same fixed arguments [V: `cpimport.dumpDatabases`].
- The new server holds a key that can read every file of the old server, including other sites' secrets and certificate keys, until the line is removed. The panel shows a reminder to remove it after the migration, and the key is deleted when the migration is closed [A].
- Not covered here: the DNS switch per site, cron, TLS certificates (Let's Encrypt certificates are issued again on the new server [V: S6 finding 6]), custom snippets (ADR-0017 Part 2). They come in their own steps.

## Open questions

1. ~~Is a root `authorized_keys` line on the old server acceptable when it is locked to read-only SFTP and one port forward?~~ Decided by Kim (2026-11-19): yes [V: Kim, thread]. A separate user with read rights on all homes would need more changes on the old server and still read the same data [A].

## Addendum 1: the panel scans the old server over SFTP

**Status:** Accepted (Kim, 2026-11-29). **Date drafted:** 2026-11-29. **Decides:** Kim.

### Context

- Today the person copies the `hostashi` binary to the old server, runs `hostashi cloudpanel scan -json -full` there as root, copies the report back and uploads it [V: `web/src/Migrate.tsx`, `website/docs/docs/CloudPanel-import.md`]. Kim got stuck at exactly this step on 2026-11-29 and asked why the panel cannot do it with the key it already has [V: Kim, thread].
- When the scan has to run, the key and the pinned host key are already set up (steps 1 and 2 of the page come first) [V: `web/src/Migrate.tsx`].
- The key is locked to `sftp-server -R`: it can read, list and stat every file as root, nothing else [V: Part 1, `TestLockedKeyAgainstOpenSSH`]. Running the scanner on the old server over SSH would need a key that runs a command, which Part 1 rules out.
- The scanner reads the old system only through a small reader (`ReadFile`, `ReadDir`, `Mode`, `Exists`, `ReadOwned`, `ReadUserFile`, `Usage`) in `internal/cloudpanel/scan/fsx.go`; parsing works on bytes [V: code, 2026-11-29]. The import already reads the old tree through an SFTP interface (`transfer.Remote`: `ReadDir`, `Lstat`, `ReadLink`, `Open`) [V: `internal/cloudpanel/transfer/transfer.go`].
- The agent has no network (`IPAddressDeny=any`); network jobs run as their own units, like `hostashi-import@` [V: `packaging/systemd/hostashi-agent.service`].
- The full report can hold passwords from nginx snippets and cron commands [V: `-full` help text]. With the manual way it lies on the old server and on the person's computer for a while.
- Part 1 option C (a read-only `sshfs` mount plus the local scanner) was rejected for FUSE, a mount as root and a third process [V: Part 1]. Reading over SFTP in Go has none of these.

### Options

| Option | Pro | Contra |
|--------|-----|--------|
| **A. The scanner reads over the existing SFTP session, in a job on the new server** | No binary and no command on the old server; the key stays read-only; the full report never leaves the new server | A second reader to keep in line with the local one; measuring the size of each home is slower and less exact over SFTP |
| B. Keep the upload, explain the download better | No code | The step that blocked Kim stays: download, verify, copy, run, copy back |
| C. Allow one fixed command for the key (`command="hostashi cloudpanel scan …"`) | Scanner runs unchanged | Needs the binary on the old server anyway, and a key that runs a program as root is what Part 1 avoids |

**Recommendation: A.** The upload stays as a fallback, for example when the old server is not reachable from the new one.

### Proposal

1. **Reader interface.** The scanner takes an interface with the methods of today's reader. The local one (openat2, `-root`) stays for `hostashi cloudpanel scan`; a new one reads over `pkg/sftp`. Both pass the same fixture tests [A].
2. **Same checks over SFTP.** SFTP has no `O_NOFOLLOW` and no `openat2`, so the SFTP reader:
   - `lstat`s a path first and refuses anything that is not a regular file or directory (no FIFOs or devices, so `sftp-server` never blocks on an open);
   - after opening, checks the handle with `fstat` (owner, mode, regular file) before reading, so a file swapped in between is refused, not read [V: `sftp.File.Stat` sends `SSH_FXP_FSTAT` on the handle, pkg/sftp v1.13.13 `client.go`];
   - keeps the size limits and the owner checks of `ReadOwned` and `ReadUserFile` (also without `-strict`), and the root-owned check with `-strict`;
   - puts a time limit on the whole scan and on each request.
   The old server's own `/` is the root; there is no chroot to escape, as with `-root /` today [A].
3. **Usage.** The size per home is summed from `ReadDir` attributes (one request per directory). SFTP v3 has no link count and no block count, so hard links count twice and the number is the file size, not the disk use [V: `sftp.FileStat` has only size, mode, times, uid, gid, pkg/sftp v1.13.13]. The report marks it as an estimate; it only sizes the default limits (+50 %) [V: PR 138]. The person can skip it, as with `-no-usage`.
4. **Job.** A new oneshot unit `hostashi-cpscan@<id>.service`, started by the agent like an import. It reads the key and the pinned host key as root, opens the scan's record and a root-only (`0600`) report file, connects, and then drops to `nobody` with no groups and no capabilities (the same `Drop` as the import job) before it reads a single file of the old server, so a hostile file there meets the parser in an unprivileged process [V: `internal/cpscan`, container test]. The report is written through the file opened before the drop. The agent serves it to the panel in chunks (`cloudpanel.scan.read`, at most 40 KiB, since an agent frame holds 64 KiB) and removes it when the panel has stored it (`cloudpanel.scan.remove`); a report nobody collects is removed after a day. Network as for the import job. *Implementation note (2026-11-29): the first draft had a dynamic user with `LoadCredential=`; the drop after connecting reuses the import job's tested code and keeps the key out of a credentials directory.*
5. **API and UI.** `POST /api/v1/migrations/cloudpanel/reports/scan` (scope `migrations:write`) starts it; the result is stored as a report exactly like an upload, in the same list and limit (`MaxReports`). The page gets a **Scan old server** button above the upload, enabled once the host key is trusted, and shows the run's state. Screenshots before the UI PR.
6. **Docs.** The CloudPanel import page describes the button first and the manual scan as the fallback.

### Consequences

- No new `os/exec` exception, no new dependency (`pkg/sftp` is there), no change to the `authorized_keys` line or to anything on the old server.
- One more unit and one more agent operation (`cloudpanel.scan.start`, `cloudpanel.scan.get`), with an OpenAPI entry.
- The scan of the old server now runs where the key is, which already can read every file of the old server (Part 3 consequences), so the panel gains no new read rights.
- The full report is created on the new server and never shown in the chat or on another computer.
- The manual `hostashi cloudpanel scan` stays for the fallback and for checking a server before the key is added.

### Open questions

1. ~~Does Kim want the panel to scan by itself (A) or keep the upload only (B)?~~ Decided by Kim (2026-11-29): A [V: Kim, decision card in the thread].

## Addendum 2: several imports at the same time

**Status:** Accepted (Kim, 2026-12-03). **Date drafted:** 2026-12-03. **Decides:** Kim.

### Context

- Only one import ran on the whole server: the job held one lock file, and the agent refused a second start with "an import is in progress" until it was done [V: `internal/cpimport`, before this addendum]. Kim moves about 22 sites from web2 and asked for imports in parallel (2026-12-03) [V: Kim, thread].
- Each import opens its own SSH connection to the old server, dumps its databases through its own tunnel socket in its own private `/tmp`, and writes only into its own site's home [V: `cpimport.run`, `PrivateTmp=yes` in `hostashi-import@.service`]. Nothing in a job is shared with the job of another site except the read-only key and the records directory.
- The web root swap and the clean-up of a site take the same lock as the job, so they never run while that site's files are copied [V: `Activate`, `RemoveLeftovers`].
- The panel loads the dumps of each finished import by itself; two loads only conflict on the same database [V: `cpmigrate` loads, `mariadb.ErrBusy`].
- Load: each import reads the old disk and the old MariaDB (`mariadb-dump`) and writes the new disk. OpenSSH's defaults (`MaxStartups 10:30:100`, `MaxSessions 10`) leave room for a few connections at once [U]. The job already runs with `Nice=10` and best-effort I/O priority 7 [V: unit].

### Options

| Option | Pro | Contra |
|--------|-----|--------|
| **A. A lock per site plus a fixed number of slots; a further import waits in line** | Imports of different sites run side by side; a site never has two; the person can start all sites and leave; start order is kept | Waiting jobs are idle processes (one per waiting site) |
| B. Same, but refuse a start when all slots are taken | No waiting processes | The person has to come back and start each site again |
| C. Remove the limit | Simplest | 22 imports at once overload both servers and the old server's sshd |

**Recommendation: A**, with 2 at the same time by default and 1 to 4 to choose.

### Proposal

1. **Locks.** The job takes `site-<site>.lock` in the records directory first, then one of `slot-0.lock` to `slot-<n-1>.lock`, all with `flock` as before. The swap of the web root and the clean-up take only the site's lock, so they wait only for an import of the same site.
2. **Number.** The source gets `parallel` (1 to 4, empty is 2). It is stored with the address; changing it keeps the trusted host key and the dump user. A waiting job reads it again on every look, so a change applies to imports that already wait.
3. **Waiting in line.** A job that finds no free slot stays `queued` with phase `waiting` and records `ahead`, the number of imports of other sites queued before it that still wait. It takes a slot only when none is ahead, so imports start in the order they were started. A queued import counts as waiting while its job holds the site's lock, or for one minute after it was started; a record whose job never came is stale and does not hold up the line.
4. **Time limit.** A job waits at most 12 hours and then records the import as failed with the reason. The unit's `TimeoutStartSec` goes from 24 h to 36 h, so the copy keeps its day.
5. **A site at a time.** A second start for the same site is refused (`409`) while its import runs, waits or is about to start.
6. **UI.** The **Old server** card gets **Imports at the same time**. The plan and the import show **Waiting in line** and how many imports start before it.

### Consequences

- No migration, no new agent operation, no new `os/exec` exception. The source and the import record each get one optional field (`parallel`, `ahead`), described in the OpenAPI document.
- More load on both servers while several sites copy; the person lowers the number if the old server or its sites suffer [A]. Measured numbers do not exist yet [E: two imports roughly halve the wall time of a migration of many small sites].
- A job that waits is an idle process of the `hostashi` binary, a few MB each [E]; 20 waiting sites cost well under 1 GB.
- A record the old job left as `running` without its lock (the job was killed) no longer blocks a new import of that site.

### Open questions

1. ~~Is 2 by default and at most 4 right for Kim's servers?~~ Accepted by Kim (2026-12-03) [V: Kim, thread].
