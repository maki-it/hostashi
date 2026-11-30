# ADR-0082 Moving a site between storage pools

**Status:** Accepted (Kim, 2026-11-30). **Date drafted:** 2026-11-30. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0015 (resource limits and quota), ADR-0016 (storage pools, finding 5 "Backups and moves"), ADR-0027 (maintenance pages), ADR-0032 (SSH and SFTP per site), ADR-0058 (OpenAPI and CLI), ADR-0061 (Python sites), ADR-0062 (Git deploy), ADR-0070 (staging and cloning, typed home copy), ADR-0071 (UI in English and German).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants to move existing sites from one storage pool to another (2026-11-30). ADR-0016 chose the pool at creation only and left the move for later, with a sketch in its finding 5 [V: ADR-0016 recommendation 6].
- A site's home is always `<pool path>/<user>`; the agent derives it from the registry (`sites.json`, field `pool` per site) and nothing else [V: `sites.Manager.Home`]. So the registry entry is the single switch for "where the site lives". Every generated file takes the home from there: PHP-FPM pool and drop-in (`open_basedir`, `BindPaths`, `ReadWritePaths`) [V: `internal/php/php.go`], the web state for nginx and the custom snippet check [V: `internal/agent/agent.go`, `internal/snippet`], cron units (`WorkingDirectory`, `HOME`, `RequiresMountsFor`) [V: `internal/cron/unit.go`], app units for Node.js and Python, the venv unit [V: `internal/appunit`], Git deploy, WordPress, scan and file manager units [V: `internal/deployunit`, `internal/wpunit`, `internal/scanunit`, `internal/filesunit`], restore drop-ins [V: `internal/backup/restore.go`] and the list of paths each unit hides [V: `sites.UnitIsolation`].
- Outside the registry the home also sits in `/etc/passwd`, written by `useradd --home-dir` [V: `internal/sysuser`]. `usermod` is already allowed in that package, but only for the login shell [V: `.golangci.yml` comment, `sysuser.shellArgs`].
- SSH keys live outside the home in `/etc/hostashi-ssh/keys/<user>` [V: `packaging/ssh/10-hostashi.conf`], so a move does not touch them. A login session's working directory is in the old home until it ends [U].
- Git deploy links `current` to a release with a relative target [V: `deployunit.releaseTarget`]. Shared paths can be absolute links into the home; the clone copy already rewrites those [V: `copyWalk.copyLink`].
- ADR-0070 added a typed copy routine on file descriptors (`sites.Manager.CopyHome`): it never follows links, stays on one file system, maps owners to the target site and copies modes and times. It does **not** copy ACLs, extended attributes or hard links (a hard-linked file becomes several files), and it does not keep holes in sparse files [V: `internal/sites/copy.go`, ADR-0070]. ADR-0070 names it as the base for the pool move [V].
- Project quota is per file system; the agent sets the project ID and limit per pool [V: `internal/quota`, ADR-0016 addendum 1]. Root bypasses the quota while it writes [U], so free space must be checked before the copy.
- Backups: restic stores the absolute home path of each snapshot; a restore takes the path from the snapshot and restores into the current home [V: `internal/backup/restore_run.go`]. So old snapshots stay restorable after a move. The first backup after a move finds no parent snapshot for the new path and reads every file again; deduplication keeps the upload small [U].
- Site databases live in `/var/lib/mysql` and do not follow the pool [V: ADR-0016 owner input]. A move never touches them.
- Content the site itself wrote can contain the old absolute path: `.env` files, framework caches, WordPress plugins that store paths, and the console scripts of a Python venv (`#!<home>/.venv/bin/python`) [U]. Hostashi does not edit site content.

## Options

### Downtime

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Two passes: a live first copy while the site runs, then a short stop for a final sync of what changed, then the switch** | Downtime is about the time of the final sync [E: seconds to a few minutes for typical sites]; the source is never changed, so every step before the switch can be undone | Two code paths (copy and sync); a site that writes a lot keeps the final sync long |
| B. One pass with the site stopped | Simplest; one copy | Downtime grows with the size [E: minutes per GB on provider volumes, hours for hundreds of GB] |
| C. No stop, copy and switch live | No downtime | Files written during the copy are lost; not acceptable |

### Copy routine

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Extend the typed copy of ADR-0070 with a move mode (same owner, hard links, sparse files, ACLs and xattrs, final sync with deletes)** | Same safety (fd-based, no link followed, one file system); tests and code exist; no new `os/exec` exception | More own code to test |
| B. Run `rsync` with fixed arguments | rsync is mature and keeps everything | New `os/exec` exception for a program that runs as root over a tree the site user controls; its link and path handling is outside our tests; new package dependency |

### Old copy

| Option | Pro | Contra |
|--------|-----|--------|
| **A. Keep it as a hidden, root-only folder on the old pool for 7 days, then delete it; the admin can delete it earlier** | A way back if the new volume fails in the first days | Takes the space twice for a week |
| B. Delete it right after the switch | Space is free at once | No way back except the backup |
| C. Keep it until the admin deletes it | Most control | Forgotten copies fill the old pool |

## Recommendation

Options **A, A, A** (downtime decided by Kim, 2026-11-30: A, two passes; old copy decided by Kim, 2026-11-30: A, 7 days, deletable earlier; who decided by Kim, 2026-11-30: admins only).

1. **Operation.** New agent operation `site.move {site, pool}` (start), `site.move.get {site}` and `site.move.cancel {site}`. Only names cross the socket; the agent resolves both paths from its registry. The move runs as a background job of the agent with its state in a root-only file (`/var/lib/hostashi-agent/moves/<site>.json`), so it survives an agent restart (item 9). One move per server at a time [A: the copy is bound by disk I/O]; other work that writes into the home (clone, restore, Git deploy, import, permission reset, scan, WP-CLI tasks) is refused with "busy" for that site while it runs, and a move is refused while one of them runs.
2. **Checks before the start** (409 or 422 with the reason):
   - the target pool exists, is not the site's pool and is available (mounted, marker fits) [V: `sites.Manager.CheckPool`];
   - free bytes and inodes on the target are at least the home's usage plus 10 % [E: margin for writes during the first pass];
   - no other move, import or copy runs for the site (item 1);
   - if the site has a disk limit and the target pool has no quota, the move needs `allowNoQuota` and the panel says the limit no longer applies there.
3. **First pass (live).** The agent creates `<target>/.hostashi-move/<user>` (root `0700`, opened with `openat2` below the pool fd) and copies the home into it with the move mode of the copy routine:
   - owners, modes, times (ns), ACLs and extended attributes are kept; `security.*` attributes other than ACLs are not copied [A: no SELinux or capabilities on site files];
   - hard links inside the home stay hard links (inode map); holes in sparse files stay holes (`SEEK_DATA`/`SEEK_HOLE`);
   - links are copied as links; an absolute link into the old home is rewritten to the new home, as for a clone;
   - setuid and setgid bits are never copied, as today; sockets, device files and entries on other file systems are skipped and listed in the result;
   - nothing is skipped by name: `.ssh`, `.deploy/repo` and `.deploy/results` belong to the same site and move with it.
4. **Stop and final sync.** When the first pass is done, the site goes down for the final pass:
   - nginx answers every domain of the site with the maintenance page (ADR-0027), without the IP allow list, so nobody writes through the web;
   - the PHP-FPM pool, app units, cron timers, file manager and any WP-CLI or scan unit of the site stop;
   - the site's SSH key file is set aside and its running sessions end (`KillUnit` on the user's slice through D-Bus, `godbus` is already used) [A: sessions run in `user-<uid>.slice`]; SFTP stops with them;
   - the final pass walks the source again and copies only what changed (type, size, mtime, mode, owner, link target, xattrs), and deletes in the copy what is gone in the source.
   The final pass cannot be skipped. If it takes longer than 30 minutes [E] it is canceled, the site comes back on the old pool, and the panel suggests a quieter time.
5. **Switch.** In this order, each step idempotent:
   1. rename `.hostashi-move/<user>` to `<target>/<user>` (same file system, atomic) and set the project ID and limit of the site on the target file system;
   2. write the registry with the site's new pool: **this is the commit point**;
   3. `usermod --home <new home> <user>` (fixed arguments, no `--move-home`; a new argument in the existing `sysuser` exception, recorded by this ADR, no new package exception);
   4. write every generated file again from the registry (PHP, web state, cron, app and venv units, deploy, WordPress, scan and files units, the hidden paths of all sites), `daemon-reload`, start the site's units, put the SSH key file back, end the maintenance page;
   5. rename the old home to `<old pool>/.hostashi-moved/<user>-<UTC time>` (root `0700`) and drop the site's quota limit on the old file system.
   The panel changes `sites.pool` and rewrites the old home prefix in the site's custom nginx snippets in one transaction once the agent reports the switch. A snippet whose rewritten form fails the snippet check stops the move before the first pass (the preview shows it).
6. **Rollback.** Before the commit point, cancel or any error leaves the source untouched: the copy is deleted and the site starts again on the old pool. After the commit point, an error in step 3 or 4 is retried once and then reverted in reverse order (registry back, `usermod` back, files written again, units started), because the old home is still complete until step 5. If the revert fails too, the site stays in maintenance and the panel and a mail to the admins say so with the step that failed [A: rare; the admin can run the move again].
7. **Old copy.** Kept for 7 days [E], listed on the storage pool page with its size and a "Delete now" button for admins, deleted by the agent's daily job after that. It is hidden from every site unit like the rest of a foreign pool. A way back is a move in the other direction, not a restore of the old copy, so changes since the move are never lost.
8. **What the move does not change.** Databases, domains, certificates, SSH keys, cron jobs, limits other than disk, backups. Files inside the site that hold the old absolute path are not edited; the preview warns about it, and for Python sites names the venv's console scripts, which need `pip install --force-reinstall` or a new Git deploy [U: shebangs are absolute]. After the switch the agent runs the venv unit once without `--clear`, which updates the venv's own files [U].
9. **Restart and reboot.** On start, the agent reads the move file. Before the commit point it deletes the copy and brings the site back on the old pool (the admin starts again; resume of a half copy is not worth the code [A]). After the commit point it finishes the switch from the step it reached.
10. **API and CLI.** `POST /api/v1/sites/{name}/move {pool, allowNoQuota}` (202 with the job), `GET /api/v1/sites/{name}/move`, `POST /api/v1/sites/{name}/move/cancel`, `DELETE /api/v1/pools/{name}/moved/{entry}` for the old copy, all through `mux.Op`. Admins only (new action `sites:move`, token scope `system:write`; decided by Kim, 2026-11-30), because a move costs disk space on another volume and causes downtime, like the pool settings of ADR-0016 addendum 2. The audit log records start, end, cancel and deletion of the old copy with both pools. CLI: `hostashi site move NAME POOL [-wait]` through the API like the other aliases. A mail goes to the admins when a move fails or is reverted; a successful move sends none (as Git deploy).
11. **UI.** Site settings get "Storage pool" with "Move to another pool": target pool with free space, home size, a rough duration [E], what stays (database) and the warnings of item 8, then a confirm field for the site name, shown highlighted and copyable. During the move the site page shows the phase (copying, final sync, switching), bytes and files, and a cancel button until the commit point. Screenshots (light, dark, phone, EN and DE) before the PR.
12. **Tests.** Root tests (CI step `TestRoot`) for the move mode: hard links, sparse files, ACLs and xattrs, link rewrite, changes and deletes between the passes, cancel in every phase, a home swapped for a link, an agent restart before and after the commit point, refused moves (full target, unavailable pool, busy site). An installer test moves a PHP site and a Node.js site between two loop-device pools and checks that they answer afterwards.
13. **Steps** (small PRs): ADR; copy move mode with root tests; agent operations for the steps (Addendum 1); panel orchestration with stop, switch and rollback; `usermod --home`; API, OpenAPI and CLI; old copy cleanup; UI (screenshots first); docs page "Moving a site".

## Consequences

- A site can change its volume with downtime of about the final sync [E], without a path ever crossing the API.
- New agent state (move files), three new agent operations, one new `usermod` argument inside the existing `sysuser` exception, no new `os/exec` exception and no new Go dependency [A: `golang.org/x/sys/unix` has the xattr and seek calls].
- The copy routine grows (ACLs, xattrs, hard links, sparse files, sync with deletes); clones can use the same parts later.
- For 7 days the site takes space on both pools.
- No panel migration is needed [A: `sites.pool` exists; the job state lives in the agent]. If the implementation needs one, its number comes from the coordinator.
- Follow-ups if accepted: `03-features.md` row for moves, `04-architecture.md` 4.4 (move), `05-security.md` (new agent operations, `usermod --home`), docs page, ADR-0016 cross-reference.

## Open questions

None.

## Addendum 1: the panel runs the move, not an agent job (2026-11-30)

Decided by Kim on 2026-11-30. Items 1 and 9 change; the rest stays.

- The move runs in the panel, as a clone does (ADR-0070): a table `site_moves` (migration 0078) holds the site, both pools, the phase and the times, and a poller in the panel takes each move one step further. There is no state file in the agent [A: the agent's request timeout is 10 s, so every long step is a job the panel polls anyway, and the panel already keeps the web, app and cron state it has to write again after the switch].
- The agent offers the single steps, each idempotent and each with only names on the socket:
  - `site.move.copy {site, pool, sync, since}` starts the first pass, or with `sync` the final pass, as a background job; its status comes from `site.home.copy.status`. The first pass prepares `.hostashi-move/<user>` on the target and checks free bytes and inodes there (item 2).
  - `site.move.commit {site, pool}` renames the copy into place, moves the disk limit, writes the registry (commit point) and runs `usermod --home`; it answers with the old pool.
  - `site.move.revert {site, pool}` undoes a commit while the old home is still complete; `site.move.abort {site, pool}` deletes an uncommitted copy; `site.move.retire {site, pool}` renames the old home to `.hostashi-moved/<user>-<UTC time>` and clears its limit.
- The panel stops the site before the final pass and, after the commit, writes the web state, app units and cron timers again through the operations it already uses, then retires the old home (item 5, steps 4 and 5).
- Restart (item 9): a panel restart continues from the saved phase. An agent restart loses a running copy job; the panel then aborts the copy and brings the site back on the old pool before the commit point, and after it finishes the switch from the saved phase.
- Consequences: one panel migration (0078) instead of none, and no agent state for moves.
