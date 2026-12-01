# ADR-0084 Excluding a site from backups

**Status:** Accepted (Kim, 2026-12-01). **Date drafted:** 2026-12-01. **Decides:** Kim. **Related:** ADR-0008 (backups), ADR-0035 (roles), ADR-0073 (MCP server), ADR-0074 (backups of deleted sites), ADR-0083 (Checkmk local check).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

Kim wants to leave some sites out of the server's backups [V: Kim, 2026-12-01]. Typical cases [A]: a test or staging site, a site whose data is backed up elsewhere, a large site of static files that can be rebuilt.

What exists:

- Every run backs up every site of the agent's registry: its home and a dump of each of its databases, local and external (ADR-0041), then the panel [V: `internal/backup/run.go` `Plan`, `internal/backup/cmd.go`]. There is no way to leave a site out.
- The backup settings live in the agent (`/etc/hostashi-agent/backup/settings.json`), not in the panel database; the agent's files are the source of truth for backups [V: ADR-0008 step 2, `internal/backup/settings.go`]. ADR-0074 keeps its removal marks in a file next to them (`forget.json`) [V].
- Retention runs `restic forget` per group (host + tags, one group per site and kind) with count-based `--keep-*` options [V: `internal/backup/run.go`]. A group that gets no new snapshots keeps its newest ones; restic never empties a group by count rules alone [U: restic documentation "Removing snapshots according to a policy"; V for deleted sites in ADR-0074].
- "Overdue" is computed per server from the last finished run, not per site [V: `agentapi.BackupOverdue`]. The site's backup tile and the site list read the last run's item of the site; a site without an item shows no backup state [V: `web/src/SiteStatus.tsx`, `web/src/Sites.tsx`].

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. Per-site switch "Exclude from backups" in the agent, whole site** | One clear rule; nothing of the site is half saved; stored where the other backup state is; no migration | Cannot keep only the database of a site |
| B. Separate switches for files and databases | Finer, e.g. database only | Twice the states to show and explain; a half-saved site is easy to misread as backed up |
| C. Store the switch in the panel database (`sites` column) | Next to the other site settings | The run reads only agent files; the panel would have to push the list before every run, or the agent read the panel database |
| D. Exclude paths inside a site (restic `--exclude`) | Can leave out caches or uploads | Free-form patterns from the panel into restic arguments; a different feature; not asked for |

## Recommendation

**A.**

1. **What is left out.** An excluded site gets no new snapshot of its home and none of its databases, local or external. The panel backup is unchanged.
2. **Existing snapshots stay.** Retention still runs over the site's groups; since they get no new snapshots, restic keeps the newest ones by the count rules, so the last backups before the exclusion remain and can be restored as before. Nothing is deleted automatically. To remove them, the admin deletes the site's snapshots as today, or deletes the site (ADR-0074).
3. **Storage.** The agent keeps the list in `/etc/hostashi-agent/backup/excluded.json` (site name and time of the exclusion), written atomically like `forget.json`. A new typed agent operation `backup.exclude` (site, excluded true/false) changes it; excluding needs an existing site. `backup.get` returns the list. No panel migration.
4. **Deleting a site drops its entry.** The agent's `site.delete` removes the site from the list, and every read drops entries of sites that no longer exist, so a new site that takes the name is backed up again.
5. **Run.** `Plan` leaves excluded sites out. The run's status names the sites it left out, so the result shows what was skipped on purpose.
6. **Who.** Admins only (ADR-0035), API scope `backups:write`. Routes: `PUT` and `DELETE /api/v1/sites/{name}/backups/exclusion`. Every change goes to the audit log (`backup.exclude`, `backup.include`).
7. **How it is shown.**
   - Site page: the backup tile shows "Disabled" without a warning colour; the switch ("Disable backups" / "Enable backups") sits on the Backups page next to the site's snapshots, with a confirmation that says what is no longer saved.
   - Site list: "Disabled" instead of the time of the last backup, not counted as a problem.
   - Backups page: a list of sites with disabled backups, each linking to its switch.
   - Health, the overview and the Checkmk check `system.backup` (ADR-0083): an excluded site is never a failure. `system.backup` stays ok and names the number of excluded sites in its summary.
   - No email: excluding is a decision, not an incident.
8. **MCP (ADR-0073).** The read tools show which sites are excluded. There is no write tool for it, because turning backups off reduces protection and ADR-0073 limits write tools to small, harmless changes.

In the UI the feature is called "disable backups" ("Backups deaktivieren"), not "exclude", by Kim's wish (2026-12-01); API, agent and files keep the word "exclusion".

## Consequences

- One new agent operation, no new `os/exec` exception, no new dependency, no migration.
- An excluded site is not protected by Hostashi; the UI says so where the switch is turned on, and the site keeps showing "Disabled" everywhere its backup state appears.
- A site that is excluded for a long time keeps its old snapshots indefinitely; they take space in the target until they are deleted by hand.
- Including the site again takes effect with the next run; there is no backfill.
- Work: two PRs, backend (agent, API, OpenAPI, doctor, MCP read) and UI (tile, list, Backups page, docs) [E].
