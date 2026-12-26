# ADR-0102 TYPO3 tab: version, caches and scheduler

**Status:** Accepted (Kim, 2026-12-26). **Date drafted:** 2026-12-26. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0028 (cron), ADR-0033 (hardening), ADR-0046 (page cache), ADR-0062 (Git deploy), ADR-0069 (application profiles), ADR-0070 (staging), ADR-0073 (MCP server), ADR-0080 (WordPress management).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Kim picked this idea on 2026-12-26. Kim hosts many TYPO3 sites next to WordPress.
- TYPO3 has a hardening profile, and the CloudPanel scan reads its database name. The panel knows nothing about an installed TYPO3: no version, no cache button, no scheduler [V: `internal/profile`, `internal/cloudpanel/scan`].
- WordPress has an App tab whose tasks run WP-CLI in `hostashi-wp-task@<site>` as the site user [V: ADR-0080]. WP-CLI is pinned and owned by root. TYPO3's command line tool is part of each site instead, `vendor/bin/typo3` in Composer mode and `typo3/sysext/core/bin/typo3` in classic mode [V: both paths in the TYPO3 scheduler docs].
- Checked on a fresh TYPO3 13.4.42 on 2026-12-26 [V]:
  - `typo3 --version` prints version, context and PHP version; `cache:flush` takes about 1.2 s.
  - `cache:flush`, `extension:list`, `upgrade:list`, `backend:lock` and `backend:unlock` exist. `extension:list` and `scheduler:list` print tables for people and offer no JSON option.
  - The scheduler is an optional extension. Without it, `scheduler:run` does not exist; before `extension:setup` it fails because its table is missing.
- `https://get.typo3.org/api/v1/major/` lists support dates, and `/major/13/release/latest` the newest release with its type, for example `13.4.42`, `security` [V: 2026-12-26]. Free support: 14 until 2029-06-30, 13 until 2027-12-31, 12 ended on 2026-04-30. Older lines only get paid updates (ELTS), 12 until 2030-04-30 [V].
- TYPO3 is updated with Composer or, in classic mode, by replacing its source. With Git deploy, an update made on the server is lost at the next deploy [A].

## Options

| Option | Pro | Contra |
|--------|-----|--------|
| A. Read files only: version from `composer.lock` or the core, no commands | No `os/exec`, nothing of the site runs | No cache button, no scheduler check |
| **B. A, plus a fixed list of TYPO3 commands in a sandboxed unit as the site user** | Covers the daily work; same pattern as WordPress | One new `os/exec` exception; runs the site's own code |
| C. B, plus updates through Composer | Complete | Long and memory-hungry runs, conflicts with Git deploy, extensions can break, database upgrades cannot simply be undone |
| D. Ask people to install `helhum/typo3-console` | More commands | Changes the site's dependencies; not needed for this scope |

## Recommendation

**Option B.** Updates stay outside; the tab says what is due.

**Detection**

- Hostashi looks for the core in the site's project folder: the parent of the document root when that is a subfolder such as `public`, else the document root itself. Composer mode: `typo3/cms-core` in `composer.lock`. Classic mode: `typo3/sysext/core`.
- The version is read from files as data, through the existing no-link file routines and with a size limit. No PHP runs for it.
- Supported by the commands: TYPO3 12, 13 and 14 [A: 12 and 14 to be checked in tests]. Older versions show version and support state only.

**What the tab "App → TYPO3" shows**

1. **Version card:** installed version, mode (Composer or classic), newest release of the same line, whether that is a security release, and the end of free support. An ended line shows a warning that names ELTS. Whether a site has bought ELTS is unknown to Hostashi, so the text says "only paid updates".
2. **Caches:** a button that runs `cache:flush` and then purges the site's page cache, if it is on.
3. **Scheduler:** a switch for a managed cron job that runs `scheduler:run` every 5 minutes. TYPO3's docs suggest an interval that fits the most frequent task [V]. The cron list marks it as "TYPO3"; it can be paused but not edited, like the WordPress one. The switch is off by default and disabled with a reason if the extension is missing. If another cron job of the site already contains `scheduler:run`, the panel names it instead of adding a second one.
4. **Backend lock:** lock and unlock the backend for editors, for example during an import or an update.

**Running commands**

- A new package `internal/typo3cli` starts `/usr/bin/php<version>` with the detected TYPO3 script and one of these fixed argument lists: `cache:flush`, `backend:lock`, `backend:unlock`, `list --raw`. No text from the panel becomes an argument.
- **New `os/exec` exception:** this package only. It refuses root and runs only in the unit `hostashi-typo3-task@<site>`, with the same sandbox as `hostashi-wp-task@`: the site's user, an empty capability set, only the site's own home, 5 minutes at most. Web process and agent start no PHP.
- The script belongs to the site and may be manipulated. It gets the same rights as the site's PHP and cron jobs, nothing more. Its output is untrusted: limited in size, shown as text, never as HTML.
- One task per site at a time. The output goes to the site's log.

**Newest version and support dates**

- The panel asks `get.typo3.org` once a day, only if at least one site runs TYPO3, and only for the lines in use. No site name or installed patch version is sent. On an error the last answer stays, with its date.

**API and permissions**

- `GET /api/v1/sites/{name}/typo3`, `POST .../typo3/cache/flush`, `PUT .../typo3/scheduler`, `PUT .../typo3/backend-lock`, all in OpenAPI and the audit log.
- Same people as the WordPress tab: admins, managers, and users or agencies on their own sites. New action `sites.typo3:manage`.
- "Flush caches" joins the bulk actions of the sites list (ADR-0100). The MCP server gets a read-only tool in a later PR.
- Migration for the managed job: `cron_jobs.managed` only allows `''` and `'wordpress'` today [V: migration 0075], so the table must be rebuilt with `'typo3'` added. Migration 0093.

## Not in this ADR

- Composer updates, upgrade wizards, installing extensions or TYPO3 itself, resetting backend passwords.
- Adjusting the site's base after a staging clone or a domain change. This would help and fits a later addendum, because `config.yaml` can hold several languages and variants.
- A list of extensions with known security issues.

## Consequences

- One more `os/exec` exception and one more unit template; both are narrower than the WordPress ones, because no arguments come from outside.
- One new outbound address, `get.typo3.org`. It learns the server's IP address and which TYPO3 lines run there. The docs name it.
- A broken TYPO3 can make a command fail; the tab shows the error, and the version card still works because it only reads files.
- Effort [E]: 4 to 6 PRs: detection and version source; runner and unit; caches and lock; scheduler with migration; UI; docs in English and German.
- Tests: detection table (Composer, classic, other folder names, links, huge or broken `composer.lock`), fixed arguments, refusal of root, output limits, a missing scheduler extension, a second scheduler job, an unreachable version service, and an installer test with a real TYPO3 that flushes its caches and runs the scheduler.

## Open questions for Kim

1. ~~Option B with the new `os/exec` exception for the four fixed commands?~~ Decided (Kim, 2026-12-26): yes.
2. ~~Show that an update is due, but do not install it?~~ Decided (Kim, 2026-12-26): yes.

The ADR as a whole was accepted by Kim on 2026-12-26.

## Implementation notes

- The version is read from the core's own `Classes/Information/Typo3Version.php` in both modes, not from `composer.lock`: a lock file can be newer than what is installed, and a Git deploy may leave it out. TYPO3 9 and older do not have this file and are shown without a version. Nothing of it is executed; reads are bounded and stay inside the site's home.
- The scheduler extension counts as installed when its files are there (`vendor/typo3/cms-scheduler`); in classic mode, which always has the files, when `typo3conf/PackageStates.php` lists it.
- Whether the backend is locked is read from the lock file: the one `lockBackendFile` in `settings.php` names, else TYPO3's default places.
- The newest release is the newest one with free updates. Paid (ELTS) releases only count for a site that already runs one.
- Three commands instead of four: `list --raw` is not needed, because the files tell whether the scheduler extension is installed.
- The page cache is emptied after TYPO3's own flush has ended, not before, so nginx cannot store an old page again.
- The scheduler's cron job calls `/usr/bin/php<version>` directly, because sites have no `php` command of their own version. A PHP version change of the site rewrites the job; a new document root or mode is followed when the tab is read. Switching it on is refused while an unpaused cron job of the person contains `scheduler:run`.
