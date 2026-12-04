# ADR-0080 WordPress management after the install

**Status:** Accepted (Kim, 2026-11-29). **Date drafted:** 2026-11-29. **Decides:** Kim. **Related:** ADR-0004 (web/agent privilege split), ADR-0025 (database import and export), ADR-0028 (cron), ADR-0045 (object cache), ADR-0046 (page cache), ADR-0068 (change the domain of a site), ADR-0069 (application profiles and WordPress quick install), ADR-0070 (staging and cloning), ADR-0073 (MCP server, starts after this one).

Evidence tags as in [README](README.md): [V] verified, [A] assumption, [E] estimate, [U] unverified general knowledge.

## Context

- Hostashi installs WordPress with a pinned WP-CLI in the unit `hostashi-wp@<site>`, running as the site user; it can reinstall it, detects whether it is there, clones it to staging with `search-replace`, and gives SSH users a `wp` command [V: ADR-0069 and Addenda 1 and 2, ADR-0070, `internal/wpcli`].
- After the install Hostashi leaves WordPress alone: ADR-0069 says "Hostashi does not manage WordPress updates", ADR-0045 says "Hostashi does not install or edit WordPress plugins" [V]. The WordPress card only knows installed, empty or database [V: `site.wordpress.status`].
- Gaps in day-to-day hosting [V: code on 2026-11-29]:
  - no view of the WordPress version, plugins, themes and waiting updates;
  - no updates from the panel;
  - WordPress runs its scheduled tasks through WP-Cron on page views; the WordPress profile does not even suggest a cron job [V: `internal/profile/profile.go`];
  - the page cache is only purged through `POST /api/v1/sites/{name}/page-cache/purge` with a token; ADR-0046 left an own WordPress plugin for after v1 [V];
  - the object cache shows the socket and the `wp-config.php` lines, the person installs a plugin by hand [V: ADR-0045];
  - "change the domain" does not rewrite URLs in the database and shows the WP-CLI command instead (ADR-0068 option G), so the site is usually broken until the person runs it [A].
- PHP-FPM of a site has `open_basedir` = the site's home and `/tmp` [V: `internal/php/php.go`], so WordPress can write below `~/.hostashi/`.
- "Redis Object Cache" (slug `redis-cache`, by Till Krüss) is at version 3.0.2, updated 2026-11-26, 500,000+ active installs, needs PHP 7.2 [V: `api.wordpress.org/plugins/info/1.2`, 2026-11-29]. It has WP-CLI commands `wp redis enable|disable|status|update-dropin` [V: `includes/cli/class-commands.php` in its repository]. Plugins on wordpress.org must be GPL-compatible [U].
- WordPress 7.1.5 is current [V: `api.wordpress.org/core/version-check/1.7`, 2026-11-29].

## Decisions taken with Kim (2026-11-29)

1. Hostashi manages WordPress after the install, but narrowly: an overview, updates on request, a real cron, and an own small must-use plugin only for the page cache purge. No installing or deleting of other plugins and themes, no control of WordPress's own auto-updates, no vulnerability feed.
2. Before every update from the panel, a database dump of the site is written into the site's home; the last three are kept. Files come from the normal backup.
3. Real cron instead of WP-Cron: on for every new quick install; a switch for existing WordPress sites. Hostashi never changes `wp-config.php` of an existing site without the person asking.
4. The must-use plugin purges the page cache through a signal file and a systemd path unit, with no token in WordPress.
5. The object cache is connected through the known plugin "Redis Object Cache", installed with WP-CLI from wordpress.org when the object cache is turned on.
6. "Change the domain" gets a checkbox, on for detected WordPress sites, that rewrites the URLs in the database after the change.

## Design

Everything that touches WordPress runs as WP-CLI steps in `hostashi-wp@<site>` as the site user, through the existing runner in `internal/wpcli`. The agent never starts PHP of a site. No new `os/exec` exception. Every new job type gets a fixed list of sub-commands and checked arguments, like the install.

**1. Overview.** A new job `inspect` runs `core version`, `core check-update --format=json`, `plugin list --format=json --fields=name,title,status,version,update_version,auto_update` and the same for `theme list`, with `--skip-plugins --skip-themes` where the command allows it [A: so a broken plugin cannot stop the overview], and returns the parsed result. The panel keeps the last result with its time in memory, refreshes it when the card opens and it is older than 6 hours [E], and has a "Check now" button. A failed run shows WP-CLI's error line.

**2. Updates.** A job `update` with `core` (bool), `plugins` and `themes` (lists of slugs from the last overview, or `all`). Steps: `db export` to `~/.hostashi/wordpress/dumps/<UTC time>-before-update.sql` (mode 0600), remove dumps beyond the newest three, `core update` and `core update-db` if asked, `plugin update <slugs>`, `theme update <slugs>`, `cache flush`, then the page cache purge. WordPress puts the site into its own maintenance mode during updates [U]. The job reports per item old version, new version or error; one failing plugin does not stop the others [A]. The WordPress card lists the dumps with "Restore": `db import` of the chosen dump, confirmed by typing the site's name, audited, HighRisk for tokens.

**3. Real cron.** On: `config set DISABLE_WP_CRON true --raw`, and a Hostashi-managed cron job (ADR-0028) `wp cron event run --due-now --quiet` every 5 minutes, marked as managed so the cron list shows it as "WordPress" and the person cannot edit its command (only pause it). Off: remove the constant and the job. New quick installs turn it on as their last step. The switch shows the current state read from `wp-config.php` by the `inspect` job.

**4. Must-use plugin and page cache purge.** A small PHP file, written by Hostashi (clean-room, not derived from any purge plugin), embedded in the binary and copied by the runner to `wp-content/mu-plugins/hostashi.php`. It hooks the usual content changes (posts and pages published, updated or deleted, comments approved, menus, widgets, customizer, theme switch, finished upgrades) and, at most once per request on `shutdown`, touches `~/.hostashi/purge`. It does nothing else and reads no settings.

- A path unit `hostashi-pagecache-purge@<site>.path` watches that file (`PathChanged=`) and starts `hostashi-pagecache-purge@<site>.service` as root, which purges that site's cache directory through the existing pure-Go `pagecache.purge`. The service never reads the file, so its content does not matter; the site name comes from the unit instance. Repeated triggers are limited with `TriggerLimitIntervalSec=`/`TriggerLimitBurst=` on the path unit [U: available on systemd 257 and newer; checked in the container test], so a save loop cannot keep the cache empty.
- The plugin and the path unit are there while the page cache is on for a WordPress site and are removed when it is turned off. A managed plugin file that the person changed is replaced; the card says so.
- The file carries an SPDX header with the license `GPL-2.0-or-later`, so it fits WordPress's license (decided, Kim, 2026-11-29; Kim as copyright holder licenses this one file differently from the AGPL code).

**5. Object cache.** Turning on the object cache on a WordPress site adds a job `objectcache`: `plugin install redis-cache --activate` from wordpress.org, `config set WP_REDIS_SCHEME unix`, `WP_REDIS_PATH` = the site's socket, `WP_REDIS_PREFIX` = the site name, then `redis enable`. Turning it off runs `redis disable` and deactivates the plugin, the files stay. If an `object-cache.php` from another plugin exists, Hostashi stops and says which one, it never overwrites it. The plugin is not pinned; it updates like every other plugin, including through the overview. It is downloaded at run time, not shipped with Hostashi, so no license question arises for Hostashi [A].

**6. Domain change.** A field `rewriteWordPress` on `PUT /api/v1/sites/{name}/domains`, stored with the pending change (migration 0075, column on `site_domain_changes`). The rewrite runs only after the change is finished (certificate first, ADR-0068): `db export` (as in 2), then the same `search-replace` steps as the staging clone (`//old` and `\/\/old`, `--all-tables-with-prefix`, `--skip-columns=guid`), `cache flush` and the page cache purge. Only the old first name to the new first name; redirect domains are not rewritten. A failure is shown on the site and in the audit log with the dump to restore.

**Detection.** Every action above is offered only when `site.wordpress.status` reports WordPress, for quick installs and for WordPress that came by import, upload or Git deploy.

**API.** All through `mux.Op` (ADR-0058), audited, in the OpenAPI document:

- `GET /api/v1/sites/{name}/wordpress/overview`, `POST .../overview/refresh`
- `POST /api/v1/sites/{name}/wordpress/update`, `GET .../wordpress/jobs/{id}`
- `GET /api/v1/sites/{name}/wordpress/dumps`, `POST .../dumps/{id}/restore` (`confirm` = site name)
- `PUT /api/v1/sites/{name}/wordpress/cron` `{enabled}`

Reads need `sites:read`, writes `sites:write` with a new authz action `sites.wordpress:manage` (admins, managers, users with a grant on the site); restore additionally `databases:write` and HighRisk. The object cache and page cache routes stay as they are and trigger the WordPress steps themselves.

## Order of work

1. Overview (job `inspect`, API, card).
2. Updates with dump, dump list and restore.
3. Real cron (switch, managed cron job, default for quick installs).
4. Must-use plugin and purge path unit.
5. Object cache through "Redis Object Cache".
6. Domain change rewrite (migration 0075).

Each step is its own small set of PRs with tests; UI changes are shown as screenshots first. Docs on hostashi.com/docs (ADR-0079) with each step.

## Consequences

- ADR-0069 ("does not manage WordPress updates") and ADR-0045 ("does not install or edit WordPress plugins") get an addendum pointing here.
- WP-CLI steps run the site's own WordPress code as the site user, the same trust as PHP-FPM (ADR-0069) [A]. A broken plugin can make the overview or an update fail; the card shows the error.
- The panel writes into site files (`wp-config.php`, `mu-plugins/hostashi.php`), always as the site user through WP-CLI or the runner, never as root.
- One more root unit pattern (`hostashi-pagecache-purge@`) triggered by a file the site user controls. It reads nothing from the site and only purges that site's own cache. It goes into the hostile tests: symlink instead of file, a directory instead of file, a flood of touches.
- More external downloads at run time: WordPress core updates, plugin and theme updates and `redis-cache` come from wordpress.org, like the quick install.
- Dumps count toward the site's quota [V: they are in the home]. A full quota makes the update stop before it changes anything.
- Effort [E]: about 10 to 12 PRs.
- Tests: runner argument checks per job; a container test that installs WordPress, installs an old plugin version, updates it from the panel, restores the dump, switches cron on and off, checks `MISS` → `HIT` → purge after saving a post → `MISS`, turns the object cache on and sees `wp redis status` connected, and changes the domain with rewrite.

## Open questions for Kim

1. ~~License of the must-use plugin file: `GPL-2.0-or-later` (recommended, like WordPress) or AGPL-3.0 like the rest of Hostashi?~~ Decided (Kim, 2026-11-29): `GPL-2.0-or-later`; `REUSE.toml` gets an override for that one file.
2. ~~Should the panel check all WordPress sites daily and send a mail when updates wait, or only show them on the card (recommended for now, a mail can come later)?~~ Decided (Kim, 2026-11-29): not for now; waiting updates are shown on the card only.

The ADR as a whole, including the order of work, was accepted by Kim on 2026-11-29.

## Addendum 1: purges are bundled, not limited by systemd (2026-11-29)

Decided by Kim on 2026-11-29. Part 4 does not use `TriggerLimitIntervalSec=`/`TriggerLimitBurst=` on the path unit. When systemd reaches that limit, it puts the path unit into a failed state, and the path unit stops watching the file until someone restarts it. After a burst of saves, the cache would then never be purged again, not even after normal changes.

Instead, `hostashi-pagecache-purge@<site>.service` runs `hostashi pagecache-purge <site>`. That command purges at once, so a single change shows without delay. It then waits 5 seconds. If the signal file changed after the first purge began, it purges once more; for this it reads only the file's modification time, with `lstat`, never its content. Many changes in a row thus empty the cache about once every 5 seconds, and no change is lost. The path of the file reaches the path unit (`PathChanged=`) and the service (`HOSTASHI_PURGE_SIGNAL`) through drop-ins that the agent writes from its own registry. The units run for the sites whose page cache uses the WordPress or WooCommerce rule set.

## Addendum 2: how the domain rewrite runs (2026-11-29)

Part 6 as built. The migration is 0076, not 0075 (0075 went to the managed cron job of part 3).

- `PUT /api/v1/sites/{name}/domains` takes `rewriteWordPress`, for PHP sites only. A change that waits for its certificate keeps the flag in `site_domain_changes.rewrite_wordpress`.
- When the change is live, the panel stores a row in `site_wordpress_rewrites`: the old primary domain and the new address (`https://` when the site wants HTTPS). Nothing is stored when the primary domain stays, or when either name is not a plain domain. A second change before the first rewrite ran replaces the row.
- The row runs as the WordPress task `rewrite` as soon as no other task of the site runs. `RunWordPressRewrites` looks every minute and right after a change. Every read of the WordPress state also moves it on, and the rewrite goes before the plugin tasks of parts 4 and 5.
- The task writes a dump as in part 2. It then runs the same `search-replace` steps as the staging clone, from the old domain and its `www` name to the new domain, plus the other scheme of the new domain to its own. After that come `cache flush` and the overview. The panel empties the page cache when the task succeeded.
- Success removes the row and writes `site.wordpress.rewrite` to the audit log. A failure stays on the row with WP-CLI's last error and the name of the dump, and is audited as `site.wordpress.rewrite.failed`. `GET /api/v1/sites/{name}/wordpress` shows it under `rewrite`. It does not run again until someone sends `POST .../wordpress/rewrite/retry`; `DELETE .../wordpress/rewrite` drops it. Both need `sites.wordpress:manage`.
- When the site has no WordPress any more, or is no longer a PHP site, the row is dropped.

## Addendum 3: the agent checks the signal file, more triggers (2026-12-04)

As built, correcting addendum 1. `hostashi-pagecache-purge@<site>.service` runs as root without capabilities, and the site's `~/.hostashi` is mode 0700, so its own `lstat` of the signal file always failed [V: container test, and `stat` under `setpriv --bounding-set=-all`]. The second purge never ran, and a change within the 5 seconds after a purge was lost. The service now asks the agent for the second purge with `changedSince` set to the start of the first; the agent, which knows the site's home, reads the file's modification time with `lstat` and purges only when it is the same second or later. The service keeps no capabilities and no longer gets the file's path through a drop-in; a service drop-in from an older version is removed.

The must-use plugin also signals when a plugin is activated, deactivated or deleted, a theme is deleted, a file is saved in the plugin or theme editor, and a settings page (`options.php`, `options-permalink.php`) is saved (Kim, 2026-12-04). After the panel starts, it reads the WordPress state of every active site with WordPress page cache rules once, so a changed plugin file reaches all sites with an upgrade.
