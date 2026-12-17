# ADR-0100 Bulk actions in lists

**Status:** Accepted (Kim, 2026-12-17). **Date drafted:** 2026-12-17. **Decides:** Kim. **Related:** ADR-0008 (backups, addendum 1: backups on demand), ADR-0035 (roles), ADR-0037 (UI), ADR-0040 (file manager), ADR-0046 (page cache), ADR-0064 (malware scan), ADR-0080 (WordPress), ADR-0088 (agency role).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim wants bulk actions "wherever they make sense" [V: Kim, 2026-12-17]. The idea that started it: back up several sites at once, change their PHP version or purge their cache.
- Two lists already select several rows: the file manager (ADR-0040) and the WordPress overview (plugins and themes: update, auto-updates on/off). Both keep the selection in the page and send one request per action; the WordPress overview has a selection bar above the table [V: `web/src/Files.tsx`, `web/src/WordPressOverview.tsx`].
- The shared `Table` component already takes a header control (`headerCell`) for a "select all" checkbox [V: `web/src/ui/Table.tsx`].
- Every action that makes sense in bulk already has an API route for one item, with its own permission check per site (`ownSite`, `agcSite`, …) and its own audit entry [V: `internal/authz/authz.go`, `internal/serve`]. An agency or user only sees, and so can only select, their own sites.
- The agent runs one site backup at a time: a second `backup.site.run` while one runs fails with "a backup of a site is in progress". Non-admins also wait 30 minutes between two on-demand backups of the same site [V: `internal/agent/backup.go`, `internal/serve/backup_siterun_api.go`].
- Malware scans are queued per site; a second request for the same site gets `scan_running` [V: `internal/serve/scan_api.go`].
- The audit log already marks entries that came through an API token or the MCP server, from values in the request context [V: `internal/store/users.go` `AuditChange`].
- The panel has no API rate limit for logged-in requests other than the MCP endpoint [V: `internal/serve/mcp_api.go`; login limits in `internal/auth`].

### Lists in the panel (inventory, 2026-12-17)

| List | Size on a real server | Bulk actions that make sense |
|---|---|---|
| **Sites** | dozens, up to 2000 [V: performance baseline] | back up now, purge page cache, flush object cache, change PHP version, maintenance on/off, start virus scan, renew certificate, enable/disable site, apply limit preset (admin) |
| **Databases** (server-wide) | dozens | delete |
| **Users** | a handful to dozens | disable/enable, invite again, delete |
| **API tokens** | a handful | revoke |
| **Parked domains** | dozens | change status page, assign owner (admin), renew certificate, delete |
| **Firewall → blocked addresses** (fail2ban) | up to hundreds | unblock |
| Site → **Cron jobs** | a handful | pause/resume, delete |
| Site → **Virus findings** | can be many after one scan | quarantine, ignore |
| Site → **SSH keys** | a handful | delete |
| Site → **Access users** (Basic Auth) | a handful | delete |
| Files, WordPress plugins/themes | many | exist already; move to the shared parts below |

No bulk actions, because the lists are short or read-only: storage pools, limit presets, app profiles, status pages, database servers, DNS accounts, services, audit log, health, backups/snapshots, CloudPanel import (it already imports several sites in one plan).

## Options

| Option | Pro | Contra |
|---|---|---|
| **A. The panel calls the existing route once per item, a few at a time, and shows a result per item** | No new API, permission and audit per item exactly as today; MCP/CLI unchanged; small PRs; the WordPress overview already works this way | The run stops when the tab is closed; many requests (harmless at this scale) |
| B. One generic route `POST /api/v1/bulk {action, targets}` that the panel works off in the background | Runs on when the tab is closed | A second way into every action, its own permission mapping, a job state that a restart loses (no job queue, see the 2026-11-21 check); larger attack surface |
| C. One bulk route per list and action (`POST /sites/bulk/page-cache/purge`, …) | Clear in OpenAPI | Dozens of new routes that repeat the single ones; same permission and audit work as B |
| D. Nothing new | No work | Kim's request stays open |

## Recommendation

**Option A**, with shared parts in the UI and one small mark in the audit log.

1. **Selecting.** A checkbox column on the lists in the table above, through a shared hook and component (taken from the WordPress overview). "Select all" in the header selects the rows that the current filter and search show, never hidden ones. The selection is kept while the list refreshes; rows that are gone drop out.
2. **Selection bar.** Above the table, as in the WordPress overview: "N selected", the actions, "Clear". An action that fits only some of the selected rows names how many it applies to, for example "Purge page cache (3 of 5)", and skips the others; one that fits none is disabled with a reason as tooltip. Lists with many actions (sites) put the less common ones in a "More" menu.
3. **Running.** The panel sends one request per item, at most 4 at a time. A shared result dialog shows each item as waiting, running, done, skipped (with the reason, for example "page cache is off") or failed (with the API's error text). Failed items stay selected so "Try again" runs only those. While a run is going, the dialog says to keep the tab open; closing it stops the items that have not started yet, those that started finish on the server.
4. **Backups.** "Back up now" runs the sites one after another: the panel starts the next one when the previous one has ended, because the agent backs up one site at a time. For non-admins a site backed up in the last 30 minutes is skipped with the time it is possible again. Sites left out of backups (ADR-0084) are skipped.
5. **PHP version.** The dialog offers only versions installed on the server; non-PHP sites are skipped. Each site keeps its PHP settings; the pool restarts as with the single change.
6. **Confirmations.** Actions that delete, revoke, take a site offline or cannot be undone (delete databases, users, parked domains, cron jobs, SSH keys, access users; revoke tokens; disable sites; quarantine findings) open a confirmation that lists every name. To confirm, the user types the number of items and the noun, for example **`3 databases`**, shown highlighted with `ui-confirm-phrase` and a copy button (Kim's rule). Reversible quick actions (purge cache, maintenance on/off, back up, scan, renew certificate, pause cron, unblock, invite again) run after one click on the button in the bar.
7. **Not in bulk.** Deleting sites stays one site at a time with its own typed confirmation: it removes files, databases and possibly backups, and a slip in a selection is too costly. Restoring backups also stays single.
8. **Audit.** Every item keeps its normal audit entry. The panel sends a header `X-Hostashi-Bulk` with a random id per run; the server checks its form (22 characters, base64url), puts it in the request context and `AuditChange` adds it as `bulk` to the detail, like the token and MCP marks. The audit page can then filter by it ("show the whole run"). No migration: the detail is JSON already.
9. **Roles.** Nothing new: each request is checked like a single one, and lists only show rows the user may see. The bar only shows actions the role has; an action the server denies for one item shows as failed for that item.
10. **API, CLI, MCP.** No new routes. The header is documented once in the OpenAPI document as an optional parameter. The CLI and MCP keep one item per call; a loop in a script does the same as the panel.
11. **Order of work (one small PR each, screenshots first):** (1) shared selection, bar, runner, result dialog and the audit mark, with the WordPress overview moved onto them; (2) sites list; (3) databases, users, API tokens, parked domains, blocked addresses; (4) cron jobs, virus findings, SSH keys, access users; (5) docs page "Bulk actions" in English and German, and the existing pages linked.

## Consequences

- Bulk actions behave exactly like the single ones, with the same checks, errors and audit entries; a bug in a bulk path cannot open a way around a permission.
- A run is bound to the open tab. If this turns out to hurt for backups of many sites, an addendum can let `backup.site.run` take a list of sites so the agent works them off in one run.
- With 2000 sites, "Select all" plus "Back up now" starts a long serial run; the dialog shows the count and an estimate before it starts [A].
- No migration, no new agent operation, no `os/exec`.
