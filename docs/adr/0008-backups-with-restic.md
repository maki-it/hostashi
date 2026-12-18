# ADR-0008 Backups with restic

**Status:** Accepted (Kim, 2026-11-19). **Date drafted:** 2026-11-19. **Decides:** Kim. **Related:** ADR-0003 (stack), ADR-0004 (web/agent privilege split), ADR-0010 (v1 scope: Hetzner Storage Box as the only integration at the start), ADR-0016 (storage pools), ADR-0018 (API, scope `backups:restore`), ADR-0022 (metrics), ADR-0024 (MariaDB), [`03-features.md`](../03-features.md) 3.7, [`05-security.md`](../05-security.md) 5.8.

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Backups per site (files and databases) with restic are P0, targets include the Hetzner Storage Box [V: `03-features.md` 3.7]. The Storage Box is the only integration in scope at the start [V: ADR-0010]. The short ADR-0008 in `07-decisions.md` already chose restic, consistent dumps and a restore test as a feature [V].
- Backups are always encrypted on the client side, keys are kept apart from the target, and an export guide exists [V: `05-security.md` 5.8].
- restic versions on 2026-11-19: upstream v0.19.1 (2026-07-05) [V: proxy.golang.org], Debian 13 `restic` 0.18.0 [V: `apt-cache policy` in `debian:trixie`], Ubuntu 26.04 0.18.1 [V: same in `ubuntu:26.04`].
- restic 0.18.0 has `backup --stdin-from-command`: restic starts the given command itself and stores its stdout as a file, and fails the snapshot if the command fails [V: `restic backup --help` in `debian:trixie`; failure behaviour U, to be tested]. A database dump therefore needs no second process started by Hostashi and no pipe between two programs.
- Changes after 0.18.0 that matter here [V: `CHANGELOG.md` of restic v0.19.1]: 0.19.0 fixes a hang of `--stdin-from-command` when the backup stops early, for example after a failed upload (#5683), and makes `backup` exit with code 3 instead of 0 when a top-level source path is missing (#4467). 0.18.1 fixes `--stdin-filename` with a directory part (#5324). Hostashi works around all three on 0.18: a hard timeout on the unit and on each restic call, an existence check of every source path before the run, and plain file names for dumps. Nothing else in 0.19 is needed for this design.
- restic's SFTP backend starts `ssh` itself and accepts `-o sftp.args` [V: `restic options`]. The Storage Box offers SFTP on port 23 with SSH keys, and sub-accounts limited to one directory [U].
- restic is a CLI, not a stable Go library. ADR-0003 already decided to call it with an argument list and parse its JSON output [V: ADR-0003]. The depguard rule names a "restic wrapper" as the expected next `os/exec` exception [V: `.golangci.yml`].
- The panel database is SQLite in WAL mode. A consistent copy is `VACUUM INTO` [V: `04-architecture.md`].

## Options

### Who runs restic

| Option | Pro | Contra |
|--------|-----|--------|
| **A. The agent starts a fixed systemd unit `hostashi-backup.service`, which runs `hostashi backup run` as root, sandboxed; a systemd timer schedules it** | A run of hours does not block the agent's socket. systemd gives logs, `Nice`/`IOSchedulingClass=idle`, a read-only file system view and "only one run at a time" for free [U] | One more unit and a status file between the run and the agent |
| B. The agent runs restic inside an RPC call | Simple | An RPC that takes hours, timeouts on both sides, and the agent's sandbox would have to allow everything restic needs |
| C. The web process runs restic | No root | It cannot read the site homes or dump the databases without root, against ADR-0004 [A] |

### Where restic comes from

| Option | Pro | Contra |
|--------|-----|--------|
| **A. The distribution's package** (0.18.0 / 0.18.1) | Security updates from the distribution, signed by its archive key, same rule as nginx and PHP (ADR-0019, ADR-0020) | One minor version behind upstream, and the two distributions differ |
| B. The upstream release binary, pinned with a checksum in Hostashi's package | Current version (0.19.1), the same on both distributions | We own the updates and a second download path in the installer |

### Repository layout

| Option | Pro | Contra |
|--------|-----|--------|
| **A. One repository per server, snapshots tagged by site** | Deduplication across sites (WordPress cores are nearly identical), one key, one target, one `check` | A key opens all sites' backups |
| B. One repository per site | Separate keys | N repositories, N passwords, no deduplication across sites |

The single administrator holds every key anyway (v1 has no resellers), so B buys little [A].

## Recommendation

Options **A, A, A** (restic source decided by Kim, 2026-11-19: the distribution's package).

1. **What is backed up, per run** (decided by Kim, 2026-11-19):
   - each site's home directory (with `--one-file-system` and `--exclude-caches`), tagged `site:<name>`, `kind:files`;
   - each database of the site, dumped by `mariadb-dump --single-transaction --routines --events --triggers <db>` through `--stdin-from-command`, stored as `<db>.sql`, tagged `site:<name>`, `kind:db`;
   - the panel: a `VACUUM INTO` copy of the panel database, `/etc/hostashi/hostashi.env` and the agent's registries under `/var/lib/hostashi-agent`, tagged `kind:panel`. The restic password and the SSH key are not part of it (see 4). Neither is the panel's encryption key `/etc/hostashi/secret.key`: the installer already requires it to stay apart from the data it protects, so it is exported together with the restic password (clarified during implementation, 2026-11-19).
2. **Target in v1:** SFTP, with a form made for the Storage Box (user, host, port 23, directory). *Amended (Kim, 2026-11-25):* the target is any SFTP server with key login, not only the Storage Box: host is a DNS name or an IP address (not loopback), the user may contain `.` and `_`, the directory may be absolute, and the form defaults to port 22. The Storage Box stays the documented example; the form only adds hints for it (port 23, Hetzner's console). The agent generates an ed25519 key for it and the panel shows the public key. The host key is fetched once, shown with its fingerprint, and pinned after the administrator confirms it; restic then runs `ssh` with `StrictHostKeyChecking=yes` and that `known_hosts` file. S3 and rclone are later, as further typed target kinds, never as free-form restic URLs.
3. **Schedule and retention** (defaults decided by Kim, 2026-11-19, adjustable in the panel and the API): daily at a random minute between 01:00 and 05:00 local time (`RandomizedDelaySec`), `forget --keep-daily 7 --keep-weekly 4 --keep-monthly 6` per site and kind, `prune` weekly, `check` weekly, and `check --read-data-subset=1/12` monthly as the restore test, so every pack file is read once a year. The panel and `/api/v1` can change the time window, the keep counts per kind (daily 1 to 90, weekly 0 to 52, monthly 0 to 120) and the share read by the monthly check, as typed fields with bounds, never as restic arguments. The agent turns them into the timer's `OnCalendar` and fixed `forget` flags. Fewer than one daily snapshot is refused. *Amended (Kim, 2026-11-25):* backups can run more often than daily, and hourly and yearly snapshots can be kept:
   - **Interval:** `intervalHours` is one of 1, 2, 3, 4, 6, 8, 12 or 24, the divisors of 24, so runs fall on the same hours every day. 24 is the daily run in the window above (default). A shorter interval fires at `00/<n>:00` local time plus a random delay below one hour that is fixed per server (`FixedRandomDelay=yes`, already set in the packaged timer), so runs stay evenly spaced and servers do not all hit the target at the same minute; the window does not apply to it. Settings written before this field existed run daily.
   - **Overlap:** a run that takes longer than the interval never overlaps the next: the service is `Type=oneshot`, so systemd does not start it again while it is active, and the run lock in the status directory refuses a second run [U: systemd behaviour; the lock is tested]. The missed start is skipped, not queued.
   - **Retention:** `forget` also gets `--keep-hourly` (0 to 168, one week) and `--keep-yearly` (0 to 50), both 0 by default, so existing servers keep what they kept. Hourly only matters with an interval below 24 hours. Daily stays at least 1.
   - **Maintenance** stays time-based: `forget` runs after every run, `prune` and `check` weekly, the data check monthly. More runs mean more snapshots and more `forget` work per day, but restic deduplicates, so the stored data grows by what changed, not by the number of runs [U].
   - **Parallel items** (*amended, Kim, 2026-12-01; Proposed until Kim accepts it*): a run saves several items at the same time, by the number of sites, with no setting: one up to 50 sites, two from 51, four from 200. Every restic call opens the repository and loads its index again, so with many small sites the round trips set the length of a run, not the data. Measured with restic 0.18.0 over SFTP (a second container, latency added by a proxy) and 200 small sites: 1.04 s per site one at a time, 0.59 s with two, 0.37 s with four at about 2 ms round trip; 2.29, 1.40 and 0.86 s at about 20 ms [V: `docs/performance-baseline.md`]. restic takes a shared lock for `backup`, so the calls do not wait for each other [V: the measurement]; `forget`, `prune` and `check` still run alone, after all items. The results keep the order of the items. Each restic process needs memory, and the dumps put load on MariaDB at the same time; four is the cap for that reason [E: about 100 to 300 MB per restic process, not measured]. Small servers keep the one-at-a-time run of before.
4. **Keys:** the agent creates the repository with a random 32-byte password in `/etc/hostashi-agent/backup/` (root, 0700/0600), next to the SSH key. Without that password the backups are lost if the server dies, so it is shown to the administrator once when the target is set up and can be shown again with `hostashi backup key show` on the server (root only), never over the API.
5. **Process boundary:** a new package `internal/resticctl` is the fourth `os/exec` exception. It runs only the restic binary by absolute path, with a cleared environment (`RESTIC_REPOSITORY_FILE`, `RESTIC_PASSWORD_FILE`, `RESTIC_CACHE_DIR`), fixed sub-commands, arguments built from validated site names, database names and snapshot IDs, `--json` output parsed into types, and stderr only in the log. The dump command for `--stdin-from-command` is built in that package from a validated database name, never passed in.
6. **Agent operations:** `backup.target.set`, `backup.target.get`, `backup.hostkey.fetch`, `backup.run` (starts the unit, returns at once), `backup.status`, `backup.snapshots` (per site), `backup.restore`. Each request validates itself like the existing operations.
7. **Restore in v1:** files are restored into a new directory `<home>/restore-<timestamp>` owned by the site user, never over the live site; a database is restored into a new, empty database of the same site, which the administrator can then switch to. Restoring in place and restoring onto a fresh server (feature "restore on a new server", P1) come later.
8. **Status and alerts:** the run writes a result file (start, end, per item ok/error, snapshot IDs, bytes added). The panel shows it per site, and a failed or missing run (older than 26 hours) shows a warning. Metrics follow ADR-0022 in the metrics work. E-mail and webhooks belong to notifications (`03-features.md` 3.8).

## Consequences

- The installer installs `restic` (and `openssh-client`) from the distribution.
- New panel tables for the target settings and the schedule, `/api/v1/backups` endpoints and the scopes `backups:read`, `backups:write` and the high-risk `backups:restore` (already named in ADR-0018).
- Disk: restic's cache lives under `/var/cache/hostashi-backup`, outside site quotas (ADR-0015 already lists it) [V: ADR-0015].
- A CI job runs the restic tests against a local repository and an SFTP server in a container, never against a real Storage Box.
- The first run against Kim's Storage Box needs Kim's explicit go-ahead.
- If a site lies in another storage pool (ADR-0016), the backup reads its resolved path; nothing else changes [A].

## Open questions for Kim

1. ~~What is backed up?~~ Decided by Kim (2026-11-19): site files, database dumps and the panel, as in recommendation 1.
2. ~~Schedule and retention?~~ Decided by Kim (2026-11-19): the defaults of recommendation 3, adjustable in the panel.
3. ~~restic from the distribution or upstream?~~ Decided by Kim (2026-11-19): the distribution's package (option A).

## Addendum 1: site owners back up and restore their own sites (2026-12-04)

**Status:** Accepted (Kim, 2026-12-04, decision card, with the recommendations of the three questions). Kim wants users to create backups of their sites and to restore them, and to see the backup state of their sites in the site list and on the site page (Kim, 2026-12-04). Kim decided that a restore may also replace the live site, with a safety backup before it (Kim, 2026-12-04, decision card).

**Context**

- Every role may already list the snapshots of its own sites and restore one, but only as a copy: files go into `<home>/restore-<time>`, a dump into a new, empty database of the site (recommendation 7) [V: `internal/authz/authz.go` `backups:read`, `backups:restore` are `ownSite`; `web/src/Backups.tsx`]. Importing over an existing database is refused (`409 database_not_new`) [V: `internal/serve/backups_api.go`].
- A run on demand (`POST /api/v1/backups/run`) is for admins only and backs up the whole server [V: `backups.server:write`]. There is no backup of one site.
- The site list and the backup tile on the site page read the server's backup status, which only admins may read; for every other role they show nothing [V: `web/src/Sites.tsx` `useBackupStatus`, `web/src/SiteStatus.tsx`]. The overview for non-admins already gets "last backup ok/at" per visible site without any error text (PR 857) [V: `internal/serve/overview_api.go`].
- Retention runs `restic forget` per group of host and tags (one group per site and kind) [V: `internal/backup/run.go`]. With `--keep-daily`, the newest snapshot of a day stays and the others of that day go [U: restic documentation].
- Replacing a home except some paths already exists for staging ("refresh from source", ADR-0070): it empties the target home apart from `.ssh` and the Git deploy cache and results, then copies [V: `internal/sites/copy.go` `emptyHome`, `agentapi.HomeCopySkippedDirs`].

**Options**

| Option | Pro | Contra |
|---|---|---|
| **A. Back up one site on demand + restore in place with a safety snapshot, both as agent jobs like today's restore** | Same unit pattern, locks and records as the restore; every step can be undone from the safety snapshot; no panel migration | Two new code paths in the agent (swap of a home, import over a database) |
| B. Only "back up now" per site, restore stays a copy | Smallest change, nothing overwritten | Site owners have to move files and switch databases themselves; not what Kim asked for |
| C. Let non-admins start the whole server's run | No new agent code | Anyone with a site can make the server back up every site; spam and load |

**Recommendation: A.**

1. **Back up one site now.** A new typed agent operation `backup.site.run` (site) records a job and starts `hostashi-backup-site@<id>.service` (id: 16 hex digits, like a restore). The job backs up exactly the items `Plan` gives for that one site (home and its databases, local and external), with the same tags as a scheduled run, so retention treats them alike. It does no retention, prune or check; the next scheduled run does. It takes the run lock, so it never overlaps a scheduled run or another site's job (`409 backup_busy`). An excluded site (ADR-0084) is refused (`409 site_excluded`). Afterwards the job adds the site's new snapshots to the snapshot list.
2. **Limits against spam.** At most one site job at a time on the server, and per site at most one manual backup every 30 minutes for roles other than admin (`429 backup_too_soon` with the time it is possible again). The limit is read from the agent's job records, so no migration is needed.
3. **Restore in place.** The restore gets a mode: `copy` (today, default) or `replace`. `replace`:
   - **Files:** first a safety snapshot of the site's home, tagged `reason:pre-restore` in addition to the usual tags, so it forms its own retention group and a later backup on the same day cannot push it out. If the safety snapshot fails, nothing is replaced. Then the snapshot is extracted into `<home>/restore-<time>` as today (with the same quota check), the live entries of the home move into `<home>/.restore-old-<time>`, the restored entries move into the home (renames on one file system), and the old entries are deleted. If a move fails, the moved entries go back. Kept as they are: `.ssh`, `.sessions`, the Git deploy cache and results (as in `HomeCopySkippedDirs`), and other `restore-*` directories.
   - **Database:** first a safety dump of that database, tagged `reason:pre-restore`. Then the database is emptied (dropped and created again with the same name, character set and collation; its users and grants stay) and the dump is imported with the existing import job. A failed import leaves the safety dump to restore from; the panel says so.
   - In this step only databases on the local MariaDB; databases on external servers keep the copy restore (question 3).
   - The site keeps running; visitors may see a mix of old and new files for the seconds the moves take [E]. After a file restore the panel offers "Reset permissions" (ADR-0067), because a restore writes everything as the site user with setuid/setgid bits dropped.
4. **Who.** Every role on its own sites: the new action `sites.backups:run` (token scope `backups:run`) and the existing `backups:restore` for both modes. Site-limited tokens reach only their sites, as today. Nothing a non-admin sees names the backup target: job and restore errors shown to non-admins are fixed texts; the full text goes to the log and to admins.
5. **Confirmation.** "Back up now" needs no confirmation. "Replace the site" needs the site's name typed, with the name shown in code style with a copy button, and the dialog says what is replaced (files or which database), that a safety snapshot comes first, and that the replaced data is gone from the live site.
6. **Audit.** `backup.site.run` (site), `backup.restore` (site, snapshot, mode, safety snapshot id). Admins get the usual mail when a job fails.
7. **Backup state for everyone.** The site list and the site page show every role the time of the newest snapshot of its own sites and whether the last backup of that site failed, from the per-site data (newest snapshot, last scheduled run's item, last manual job), never an error text. "Disabled" for excluded sites as today.

**Consequences**

- Agent: operation `backup.site.run` and `backup.site.job` (state), unit `hostashi-backup-site@.service` (sandbox as `hostashi-backup.service`), `replace` mode in `backup.restore` and the restore unit (it then also needs the MariaDB socket and the network to write the safety snapshot); tests for the swap, the rollback on a failed move, the kept paths, the lock, the 30-minute limit, an excluded site and a foreign site.
- New token scope `backups:run`, granted to every role in `authz.RoleScopes`; existing tokens do not get it automatically.
- API: `POST /api/v1/sites/{name}/backups/run`, `GET /api/v1/backups/site-runs/{id}`, `mode` on `POST /api/v1/sites/{name}/backups/{id}/restore`; OpenAPI document updated.
- Panel: "Back up now" on the Backups page and the site page, the mode choice in the restore dialog, backup state in the site list and the site tile for every role. Screenshots first (German and English, light and dark).
- No panel migration.
- Coordination: the work "slimmer backups for Git deploy sites" changes what `Plan` puts into a site's file snapshot; a restore in place of such a site restores what the snapshot holds and keeps the deploy cache, so its releases outside the snapshot are gone after a replace [A], and the next deploy rebuilds them.

**Risks to name openly**

- A restore in place overwrites live data. A wrong snapshot, or a restore while the site's application writes, loses what was written since the snapshot. The safety snapshot makes it recoverable, but only while the backup target is reachable and only until retention removes it.
- A site owner can now cause load on demand (restic reading the home, a dump). The 30-minute limit and one job at a time bound it; a very large site still takes its time.
- The swap runs as root in a home the site user controls. It uses the same openat2-without-symlinks rules as the extraction; the moves are inside one home only. This is our own review, not a pentest.

**Open questions for Kim**

1. ~~Is 30 minutes per site between manual backups right, and for whom?~~ Decided by Kim (2026-12-04): 30 minutes, for every role except admins.
2. ~~Should the safety snapshot be optional?~~ Decided by Kim (2026-12-04): no, always.
3. ~~Restore in place for databases on external servers?~~ Decided by Kim (2026-12-04): later; copy restore for them until then.

## Addendum 2: restore files and databases of one backup together (2026-12-18)

**Status:** Accepted (Kim, 2026-12-18, after the screenshots). Kim wants to restore the database and the files of one backup at the same time (Kim, 2026-12-18).

**Context**

- A backup run writes one restic snapshot per item: the site's home (`kind:files`) and one per database (`kind:db`, `db:<name>`), in that order per site [V: `internal/backup/run.go` `Plan`, `Runner.items`]. "Back up now" for one site uses the same items [V: addendum 1, recommendation 1].
- The snapshots carry no run id. Retention groups by host and tags, so a new tag per run would put every run into its own group and break retention [V: addendum 1, Context]. A snapshot's time is when restic started that item [U: restic documentation].
- The Backups page lists every snapshot as its own row, and a restore takes exactly one snapshot [V: `web/src/Backups.tsx` `SnapshotsCard`, `agentapi.BackupRestoreRequest`]. Restoring a site completely today means two or more restores one after another, each with its own dialog, typed name and safety snapshot; files and database can end up from different points in time.
- The restore unit holds one lock, so restores already run one at a time [V: `internal/backup/restore_run.go` `restoreLock`].

**Options**

| Option | Pro | Contra |
|---|---|---|
| **A. Group the snapshots of one run into a "backup" row; one restore takes the files and any of its databases together** | Matches how people think of "a backup"; one dialog, one confirmation; all safety snapshots are taken before anything is replaced | Grouping by time, not by a stored id; changes the snapshot list, the restore record and the restore unit |
| B. Keep the list; the restore dialog of a files snapshot offers "also restore the databases of this backup" | Smaller UI change | The list still shows three rows for one backup; a database row has no way to bring its files along |
| C. The panel starts the existing restores one after another | No agent change | The files are already replaced when the database's safety snapshot fails; two safety snapshots at different times |

**Recommendation: A.**

1. **Grouping.** A `kind:db` snapshot belongs to the newest `kind:files` snapshot of the same site with the same `reason` that started at or before it, when no other files snapshot of that site lies between them and it started at most 6 hours later [A: no single site's run takes longer]. A snapshot that fits no group stays a group of its own. The agent computes this when it writes the snapshot list and gives each entry `backup` (the id of the group's first snapshot); no new restic tag, so retention is unchanged. Safety snapshots of a combined restore form their own group the same way.
2. **List.** The Backups page shows one row per backup: time, content ("Files + 2 databases"), total size. The restore dialog lists the parts with a checkbox each, all ticked by default, and the mode (copy or replace) as today. At least one part must be ticked.
3. **Restore.** The restore request gets `include`: further snapshot ids of the same backup (at most one files snapshot in total). The agent checks that all ids belong to one group of that site and that the sum of their sizes fits (quota check as today). The restore record lists its parts, each with its kind, database, dump file and safety snapshot.
   - **Copy:** files and dumps go into the same `<home>/restore-<time>`; each dump can be imported into a new database as today.
   - **Replace:** first a safety snapshot of every part that will be replaced (home, each database). If one fails, nothing is replaced. Then everything is extracted, then the home is swapped as in addendum 1, then the panel imports the dumps over the live databases one after another (as in addendum 1).
   - A database on an external server is only offered as a copy (addendum 1, question 3): in replace mode its checkbox is off and says so.
4. **Failure after the swap.** If a dump import fails after the files were replaced, the panel says which part failed and that the safety backup from just before holds the old state of every part. Because the safety snapshots form one group, "restore" on that group in replace mode undoes the whole restore. No automatic rollback [A: an automatic rollback that fails too is worse than a clear message].
5. **Confirmation and audit.** One typed site name for the whole restore (in code style with a copy button, as today); the dialog names every part that will be replaced. One audit entry `backup.restore` with all snapshot ids and safety snapshot ids. Rights and the 30-minute limit are unchanged (`backups:restore`).
6. **Compatibility.** Without `include` the API behaves as today. Deleted sites (ADR-0074) get the grouped list too; their restore stays a copy.

**Consequences**

- Agent: `backup` per snapshot entry; `include` in `backup.restore`; the restore unit handles several parts; tests for grouping (hourly runs, "back up now", safety groups, a database without files), a foreign or ungrouped id, a failed safety snapshot that leaves everything in place, and quota on the sum.
- API: `include` on `POST /api/v1/sites/{name}/backups/{snapshot}/restore`, `backup` on snapshots, `parts` on restores; OpenAPI document updated. CLI and MCP read the new fields.
- Panel: grouped snapshot list and the dialog with parts; screenshots first (German and English, light and dark). Docs page on backups in English and German.
- No panel migration.

**Risks to name openly**

- Grouping by time can be wrong when a site's backup takes longer than 6 hours or snapshots were made by hand with the same tags; then a database shows as a backup of its own and can still be restored alone.
- A combined restore in place replaces more at once. A wrong pick costs more, but every part has its safety snapshot, and they can be restored together.

**Open questions for Kim**

1. ~~Grouped list (option A) or only a checkbox in today's dialog (option B)?~~ Decided by Kim (2026-12-18, decision card): A, the grouped list.
