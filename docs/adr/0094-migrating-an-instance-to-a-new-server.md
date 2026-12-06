# ADR-0094 Migrating a whole Hostashi instance to a new server

**Status:** Accepted (Kim, 2026-12-06). **Date drafted:** 2026-12-06. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0008 (backups with restic), ADR-0010 (target audience and v1 scope), ADR-0016 (storage pools), ADR-0024/0025 (MariaDB per site, import and export), ADR-0026 (CloudPanel transfer over SSH, addenda 1 and 2), ADR-0028 (cron), ADR-0030 (dumps with definers), ADR-0031 (DNS cut-over per site), ADR-0035 (users and roles), ADR-0039 (certificates), ADR-0050 (releases), ADR-0058 (OpenAPI and CLI), ADR-0070 (staging and cloning), ADR-0082 (moving a site between storage pools).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants to move a whole Hostashi instance to another Hostashi server automatically, for example when web3 is replaced by a new machine (2026-12-06) [V: Kim, thread].
- Today the only way between servers is the CloudPanel import: the new server pulls files over a read-only SFTP session, dumps databases through one port forward, copies twice (live, then a final sync), swaps the web root in one rename, and the person switches DNS per site [V: ADR-0026, ADR-0031]. The key on the old server is locked to `sftp-server -R` plus `permitopen="127.0.0.1:3306"` [V: `TestLockedKeyAgainstOpenSSH`]. Several sites can be imported at the same time [V: ADR-0026 addendum 2].
- A Hostashi server keeps its intent in two places: the panel database `/var/lib/hostashi/hostashi.db` (users, roles, grants, tokens, sites and their settings, cron, parked domains, SMTP, DNS accounts, audit log, metrics …) and the agent's registry (`sites.json`, pool per site) [V: `internal/store/migrations` 0001–0086, ADR-0082]. Everything else (nginx, PHP-FPM pools and drop-ins, systemd units, cron timers, quota) is generated from that intent by the reconciler [V: ADR-0082 context, `internal/agent`].
- Small secrets in the panel database (TOTP seeds, SMTP password, DNS account tokens, Git deploy keys, app environment values, external database passwords, backup credentials the panel holds) are sealed with AES-256-GCM under `/etc/hostashi/secret.key` [V: `internal/secrets`, callers in `internal/auth`, `internal/mail`, `internal/hosting`, `internal/backup`]. Other secrets live root-only under the agent: backup SSH key, restic password, S3 secret in `/etc/hostashi-agent/backup/` [V: paths in code].
- Site database passwords are shown once and not stored by the panel [V: ADR-0024, PR 785]. The MariaDB user hashes live in MariaDB itself; `SHOW CREATE USER` returns them, so an application keeps its password after a move without editing its config [U].
- Passkeys are bound to the panel's host name (WebAuthn RP ID = host of the panel URL) [V: `internal/auth/passkeys.go`]. They keep working only if the new server is reached under the same panel host name.
- v1 is a single-server panel; multi-server management is a non-goal and needs its own ADR [V: ADR-0010, `02-vision-scope.md`].

## Scope tension: is this multi-server?

A one-shot move from one instance to one other instance, after which the old one is switched off, is **not** multi-server management: no server manages another, nothing stays connected, and each server remains a single-server panel. It is the same shape as the CloudPanel import, with Hostashi as the source [A]. What would be multi-server, and stays out: syncing two live instances, failover, one panel showing several servers, moving single sites back and forth between instances as a routine feature. This ADR says so explicitly, so ADR-0010 stays unchanged.

## Decision 1: how the data travels

| Option | Pro | Contra |
|--------|-----|--------|
| **A. The new server pulls from the old one over a locked read-only SFTP key, as in ADR-0026** | Reuses the import code (key handling, pinned host key, SFTP transfer with parallel workers, dump tunnel, final sync, slots); no command runs on the old server; short downtime thanks to two passes; the old server is never written by the new one | Both servers must reach each other; the new server holds a key that reads everything on the old one until the migration is closed |
| B. Through the backup target: the old server writes a full instance snapshot to restic, the new one restores it | Works when the old server is dead (disaster recovery); no direct connection | Final sync over a backup round trip is slow, so downtime grows with the data [E]; depends on the backup target being complete; restic snapshots per site, not per instance, today [V: ADR-0008] |
| C. Panel to panel over the REST API with a token | No SSH | The API never exposes files or secrets by design; it would need export endpoints that hand out every secret over HTTP [A] |

**Recommendation: A.** The disaster case (B) is valuable on its own but is a different feature; the instance export format from Decision 3 is built so that a later "restore an instance from backup" can read the same bundle.

### Pairing without a shell

Both sides run Hostashi, so the manual `authorized_keys` step of ADR-0026 can become two pastes in the panels:

1. On the **new** server (empty instance, admin only): **Migrate from another Hostashi server** generates the ed25519 key (root-only, as in ADR-0026 Part 3) and shows a *migration code*: the public key plus a nonce.
2. On the **old** server: **Allow migration to a new server** takes the code. A new typed agent op writes exactly one locked line (the ADR-0026 line, `from="<new server address>"` added) into a Hostashi-managed file for root, with an expiry (default 7 days; a timer removes it). The panel shows the old server's SSH host key and its address to paste back.
3. On the **new** server: paste the host key; it is pinned, no trust on first use.

*Implementation note (Kim, 2026-12-06, decision card): the installer adds a fixed drop-in `11-hostashi-migrate.conf` with `Match User root` / `AuthorizedKeysFile .ssh/authorized_keys .ssh/authorized_keys2 /etc/hostashi-ssh/migrate/root`, checked with `sshd -t` like the site drop-in. The agent (`internal/migratekey`) only writes and removes that one root-only file; sshd reads key files at every login, so nothing is reloaded and no process is started. The line carries `from="<address>"` and `expiry-time=` (UTC), so sshd itself refuses the key after the expiry even if the file is left behind; the panel removes an expired file the next time it looks. Root must be allowed to log in with a key (`PermitRootLogin prohibit-password`, the Debian and Ubuntu default) [V: `TestGrantAgainstOpenSSH` against the distribution's sshd]. A server whose admin set a custom `AuthorizedKeysFile` for root loses it to this block [A]; the doctor can check it later.* The read-only dump user of ADR-0026 Part 2 is created by the old agent over its local socket in the same step, with the same grants, and dropped when the migration is closed.

## Decision 2: what moves and what does not

The rule: **move intent, not generated files.** The new server rebuilds nginx, PHP, systemd units, cron timers and quota from the imported intent with its own reconciler. No generated file of the old server is copied.

| Moves | How |
|-------|-----|
| Sites with all settings (type, PHP version and settings, mode, limits, pool mapping, headers, access rules, www, snippets, page and object cache, maintenance state, display name, profile, Git deploy config, app env) | Created on the new server through the normal typed site creation with the same name; settings from the export. Files over SFTP as the CloudPanel import (drop to the site user, `openat2`, two passes) |
| Site databases and their MariaDB users | Dump through the tunnel, load as in ADR-0030; users recreated with their hashes from `SHOW CREATE USER`, so applications keep their passwords [U] |
| Cron jobs | Imported **paused**, started at cut-over (as in the CloudPanel import) |
| Users, roles, grants, agency assignments, user preferences, notification preferences | Rows from the export; password hashes, TOTP and passkeys keep working (passkeys only under the same panel host name) |
| API tokens and their IP allowlists | Hashes move, so scripts keep working; the panel lists them after the move so the admin can revoke |
| Parked domains with owners, status pages, profiles, presets | Rows from the export |
| SMTP relay, DNS accounts, external database servers, fail2ban "never ban" list, firewall rules, time zone | Rows from the export; firewall rules and the token allowlist are shown for review before they apply, so an old server address does not lock the admin out |
| Certificates (Let's Encrypt and own, per site, parked and panel) and the ACME account | Copied, so HTTPS works the moment DNS points to the new server; renewal runs on the new server only after cut-over |
| Backup configuration (target, restic password, SSH key or S3 secret) | Moves, so old snapshots stay restorable; backups on the new server stay **paused until cut-over**, so two servers never write the same repository at once |
| Audit log | Moves, plus one entry "migrated from <old host name> at <time>" |

| Does not move | Why |
|---------------|-----|
| `/etc/hostashi/secret.key` | Server identity. The import job reads the old key over SFTP into memory only, opens each sealed value and seals it again with the new server's key; the old key is never written on the new server |
| SSH host keys, machine ID, host name, IP addresses | Server identity; the new server keeps its own |
| `/etc/hostashi/hostashi.env` as a file | It holds only the installer's options (listen address, public panel URL, panel port, database tool port) and the installer rewrites it on every run [V: `env_file` in `packaging/install.sh`], so a copied file would be overwritten at the next update. The export carries the values instead; the pre-flight check compares them and tells the admin to re-run the installer with the same panel domain if they differ, since passkeys depend on it |
| Metrics, samples, service events, scan history, job records (imports, clones, moves, deploy logs) | History of the old machine, large and not meaningful on new hardware [A]; the old server's last state is in its backups |
| Pending invitations, sessions, short-lived database tool sessions | Expire anyway; users log in again |
| Installed runtimes (PHP, Node.js, Python versions, ClamAV) | Installed on the new server by its own installer in a pre-flight step from the list the export names |

### Pre-flight checks (refuse instead of guessing)

- Same Hostashi version on both sides [A: the export carries the schema version; a mismatch is refused with "update first"].
- The new instance is empty (no sites, only the first admin). Merging into a used instance is out of scope.
- Every PHP version, runtime and storage pool the export needs exists on the new server, or the panel offers to install the runtime / map each old pool to a new one.
- Enough free space per pool and in `/var/lib/mysql` [E: from the old server's usage plus a margin].
- Distribution may differ (Debian 13 ↔ Ubuntu 26.04) [A: both are supported targets; site content does not depend on it].

## Decision 3: the consistent export on the old server

SQLite cannot be copied safely while the panel writes. **Allow migration** on the old server therefore also makes the old panel write a consistent snapshot of its database (`VACUUM INTO` a new root-only file, mode `0600`) plus a small manifest (Hostashi version, schema version, pools, runtimes, sites) into a migration directory, and refreshes it before the final sync. The new server reads only that snapshot, never the live file [A]. No new `os/exec` exception: the snapshot is an SQL statement, files go over `pkg/sftp`, dumps go through `internal/mariadbctl` as today.

## Decision 4: cut-over and downtime

1. **First pass** (old server live): panel state imported, sites created, files and databases copied, certificates copied, cron paused, backups paused. Sites on the new server are not yet reachable under their domains.
2. **Freeze** on the old server: the old panel turns read-only for everything the export covers (banner "migration in progress"), so a user created after the first pass is not lost. Sites keep serving.
3. **Final sync**, per site or all at once: the old server shows the maintenance page for the site (ADR-0027, done by the old panel on itself), the new server copies what changed and dumps the databases again, activates the import (one rename, ADR-0026 Part 3) and turns off the maintenance page there. Downtime per site ≈ its final sync [E: seconds to minutes].
4. **DNS**: the person points the domains (or moves the IP, outside Hostashi) to the new server. The new panel checks resolution per domain as in ADR-0031.
5. **Close**: after all domains point to the new server, the new server starts cron, backups and certificate renewal; the old server's backups and cron stop, the key line and the dump user are removed, and the migration key is deleted.

## Decision 5: rollback

- Until **Close**, the old server is unchanged apart from the freeze, maintenance pages and the key line. Rollback = **Cancel migration** on the old server (unfreeze, maintenance pages off, key and dump user removed) and DNS back. The new server can be reinstalled or its imported sites deleted.
- Data written on the new server after DNS points to it is **not** synced back. The panel says so before the final sync.
- If a step fails on the new server, it stops and shows the step; a run can be repeated (every step works into a staging directory or into the empty instance, as the import does).

## Security

- No general exec, no shell string: all steps are typed agent ops or jobs. New agent ops (old side): allow/revoke migration key, snapshot, freeze/unfreeze. New jobs (new side): instance import, built on `hostashi-import@` and `hostashi-cpscan@` with the same drop to the site user or `nobody` before reading foreign data [A].
- The old server's protection does not depend on the new server behaving: read-only SFTP, one port forward, `from=` restricted, expiry timer.
- The secrets bundle is the most sensitive part: it crosses the network only inside the SSH session and is re-sealed in memory; nothing decrypted is written to disk on either side [A].
- Until Close, the new server can read every file of the old one. The panel shows this, and the expiry timer limits it.
- No new dependency and no new `os/exec` exception are expected [A]; if implementation finds one, it gets an addendum first.

## Consequences

- One flow for server replacement, without shell steps on either server.
- A new migration (expected: one table for the migration's state on each side) and new API routes under `/api/v1/migrations/instance/…` with OpenAPI entries and CLI parity.
- Much of the work is reuse (ADR-0026 transfer, ADR-0030 loads, ADR-0031 checks); new code is the export/import of panel rows and the re-sealing [E: the largest part is a mapping per table that must be kept up to date with every new migration, guarded by a test that fails when a table is neither exported nor listed as "does not move"].
- Disaster recovery from backup (Option B) stays open as a later ADR that can reuse the export format.

## Open questions

1. ~~Direct pull over SSH (A) or through the backup target (B)?~~ Decided by Kim (2026-12-06): A now; restoring an instance from the backup target comes later as its own ADR that reuses the export format [V: Kim, decision card in the thread].
2. ~~Is moving the backup configuration (restic password, key) right, or should the new server start a fresh repository?~~ Decided by Kim (2026-12-06): move it, with backups on the new server paused until Close [V: Kim, decision card in the thread].
3. ~~Is it fine that metrics and job history do not move?~~ Decided by Kim (2026-12-06): yes, they stay on the old server; the audit log moves [V: Kim, decision card in the thread].

## Addendum 1: freeze the old panel before the first pass (2026-12-06)

**Status:** Accepted (Kim, 2026-12-06). Kim chose to freeze the old panel before the first pass instead of before the final sync (Kim, 2026-12-06, decision card).

**Context**

- Decision 4 freezes the old panel only after the first pass. The final sync would then have to import the panel state a second time, on top of sites the new server has already built: sites created, changed or deleted on the old server in between, new users, databases, SSH users, cron jobs and settings. The import only runs into an empty panel [V: `RPCInstanceMigration.StartImport` refuses a panel with sites], so a second import would be a merge, the riskiest part of the whole migration.
- The freeze only concerns the panel. Sites keep serving, and what they change in their files and databases is copied by the final sync anyway.

**Decision**

1. **Allow migration** on the old server freezes its panel first, waits for changes that were already running (at most 30 seconds, otherwise it undoes the freeze and asks to try again), then writes the snapshot and then the key line. The snapshot is therefore the final panel state; the refresh before the final sync in Decision 3 is dropped. Allowing again while frozen keeps the freeze.
2. **Frozen** means the old panel refuses every changing API request (`POST`, `PUT`, `PATCH`, `DELETE`) with `409 instance_frozen`. The check sits in the panel's route mux, so browser sessions, API tokens and every MCP tool call meet it alike. If the state cannot be read, the change is refused (`503`). Still allowed: signing in and out (password, passkey), everything under `/api/v1/migrations/instance/`, the maintenance page of a site (`PUT /api/v1/sites/{name}/maintenance`, needed for the final sync), sending the stored state to the agent again (`POST /api/v1/web/sync`, changes no row) and the MCP endpoint itself, whose tool calls are checked one by one. Reads stay allowed.
3. The old panel's own background work goes on (certificate renewal, cron jobs, backups, metrics), so the sites run as before.
4. The state is a row in the migration table (role `source`, state `frozen`); no new migration. It survives a restart of the panel.
5. **Cancel migration** (revoking the grant) unfreezes. An expired key leaves the panel frozen until the person cancels or allows again; the panel shows this.
6. The **final sync** copies files and databases only.

**Consequences**

- While the migration runs, nobody can change the old panel: no new site, database or SSH user, no cron or domain change, no password change, and no Git deploy (also not by webhook). Such changes wait until after Close on the new server, or the person cancels, changes, and starts again with a fresh new server. The panel says so before the freeze.
- The longer the first pass takes (large homes), the longer the panel stays frozen [E: hours for hundreds of GB].
- Simpler and safer final sync: no second panel import, no merge.
