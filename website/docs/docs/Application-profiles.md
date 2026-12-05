---
tags:
  - Security
  - WordPress
  - PHP
---

# Application profiles and hardening

**For:** everyone who can change the site.
{ .hs-for }

An application profile tells the panel what runs on a static or PHP site, such as WordPress or Laravel. The profile brings hardening rules: nginx answers requests for files that should never be public with 404, before the site's files or PHP see them. You choose the profile when you create a site and can change it later on the site's **Security › Hardening** tab.

![The Hardening tab of a WordPress site](images/site-hardening.png)

## The profiles

| Profile | Needs PHP | Serves | Rules besides blocked dumps and backups |
|---------|-----------|--------|-----------------------------------------|
| Static site | – | `htdocs` | none |
| Generic PHP | any | `htdocs` | none |
| WordPress | 7.4 | `htdocs` | no PHP in `wp-content/uploads`, `xmlrpc.php` and `readme.html` blocked, `wp-login.php` rate limited and watched by fail2ban ([Firewall](Firewall.md#blocked-after-failed-logins)) |
| WooCommerce | 7.4 | `htdocs` | as WordPress |
| Laravel | 8.2 | `htdocs/public` | none |
| Symfony | 8.2 | `htdocs/public` | none |
| Shopware 6 | 8.2 | `htdocs/public` | none |
| TYPO3 | 8.2 | `htdocs/public` | no PHP in `fileadmin` and `typo3temp` |
| Drupal | 8.3 | `htdocs/web` | no PHP in `sites/default/files` |

TYPO3 has no rate limited PHP file on purpose: its backend and frontend logins run through `index.php`, and TYPO3 already limits failed logins per address itself (by default 5 in 15 minutes for the backend, 10 for the frontend). A limit on `index.php` would slow down every visitor.

The folder a profile serves only applies to new sites. Changing the profile of an existing site never touches its files or its web root.

## Choose a profile for a new site

On **Hosting → Sites → New site**, pick the **Application** of a PHP site below the PHP version. The panel refuses a PHP version older than the profile needs. Without a choice, a PHP site gets *Generic PHP*, and a static site always starts with *Static site*.

![Choosing the application of a new site](images/site-new-profile.png)

## Change the profile or its rules

1. Open the site and go to the **Security › Hardening** tab.
2. Choose a **Profile**. Its rules fill the form, and its notes appear below it.
3. Change the rules if the site needs it, for example clear `xmlrpc.php` from **Blocked files** when the WordPress app or Jetpack needs it.
4. Click **Save profile and rules**. nginx uses the new rules right away.

The panel stores only what differs from the profile. When a later Hostashi version changes a profile, a site keeps its own changes and gets the rest. The badge *Changed from the profile* shows that the site has changes; **Use the profile's rules** drops them.

### See the server block

**Show the server block** below the rules shows the nginx configuration the site gets with the chosen profile and the rules in the form, before you save them. It changes as you edit the form. The panel renders it with the same templates as the server, but it is read only and saves nothing. Paths below `/placeholder`, such as the web root, the PHP socket and the certificate, stand for the server's own paths. Password protection shows its rules but never the users or their password hashes. Custom snippets that point into the site's home are left out with a note. A site in maintenance or switched off is shown as it is served when it is back online. Everyone who can see the site can open it; the API route is `POST /api/v1/sites/{name}/profile/preview`.

![The server block of a WordPress site](images/site-hardening-preview.png)

## The rules

| Rule | What nginx does |
|------|-----------------|
| **Block dumps, backups, logs, databases, keys and editor copies** | 404 for files ending in `.sql`, `.sql.gz`, `.sql.bz2`, `.sql.xz`, `.sql.zst`, `.dump`, `.bak`, `.backup`, `.old`, `.orig`, `.save`, `.swp`, `.swo`, `~`, `.log`, `.env`, `.ini`, SQLite databases (`.sqlite`, `.sqlite3`, `.db`) or private keys (`.pem`, `.key`, `.p12`, `.pfx`), anywhere below the web root |
| **Blocked file endings** | 404 for files with these endings, anywhere below the web root, for example `.sh`, `.exe` or `.tar.gz`; empty in every built-in profile |
| **Blocked folders** | 404 for everything in these folders |
| **Blocked files** | 404 for these files |
| **Folders without PHP** (PHP sites) | a `.php` file in these folders never runs, it gets 404; other files are served as before |
| **Rate limited PHP files** (PHP sites) | at most 12 requests per minute per address, 10 more at once, then 429 |

Paths are relative to the web root, one per line, at most 20 per list, for example `wp-content/uploads`. They may contain letters, digits, `.`, `_` and `-`, separated by `/`.

Blocked file endings start with a dot and hold lowercase letters, digits and dots, at most 16 characters and 20 endings; upper and lower case in the address don't matter. They are not blocked by default because many sites offer such files as downloads; add an ending only if the site never does. Left-over backup archives such as `.zip` or `.tar.gz` in the web root are a common leak. PHP endings (`.php`, `.phtml`, `.phar`) can't be blocked this way, because the whole site would answer 404: use **Folders without PHP** instead.

Hidden files and folders such as `.git`, `.env` or `.htaccess` are always blocked with 404, whatever the profile. `/.well-known` stays open, so Let's Encrypt and other checks keep working.

## Own profiles

Admins can make their own profiles, for example a WordPress profile that also blocks `readme.html`, or a static profile that serves `htdocs/dist`. An own profile has the same values as a built-in one and no nginx text.

**For:** admins. Everyone who can create or change a site can choose an own profile.
{ .hs-for }

![The list of application profiles](images/profiles.png)

### Copy a profile

1. Go to **Hosting → App profiles**.
2. Click **Copy** next to the profile to start from.
3. Give the copy a **Name** (up to 40 lower-case letters, digits and dashes, starting with a letter; built-in names are taken) and a **Title**.
4. Change the values: the site type, the lowest PHP version, the web root folder, the page cache preset, the hardening rules, suggested cron jobs and the checklist.
5. Click **Add profile**.

![Copying the WordPress profile](images/profile-copy.png)

Own profiles appear after the built-in ones on **New site** and on the site's **Security › Hardening** tab. Static profiles are offered for static sites.

### Change or delete an own profile

**Change** saves new values. Sites that use the profile get its new hardening rules right away and keep their own changes. The web root folder only applies to sites created afterwards. The name cannot change, and the site type cannot change while sites use the profile.

**Delete** works only while no site uses the profile; the panel names the sites that still do. Give them another profile on their Hardening tab first. Built-in profiles cannot be changed or deleted.

Every change of an own profile is in the [audit log](Audit-log.md) as `profile.create`, `profile.import`, `profile.update` or `profile.delete`.

### Export and import as YAML

**Export** downloads a profile, built-in or own, as `hostashi-profile-<name>.yaml`:

```yaml
version: 1
name: agency-wp
title: Agency WordPress
type: php
minPhp: "8.2"
hardening:
  configFiles: true
  noPhpDirs:
    - wp-content/uploads
  denyFiles:
    - xmlrpc.php
    - readme.html
  limitFiles:
    - wp-login.php
  denyExtensions:
    - .sh
pageCache: wordpress
checklist:
  - Install the agency's plugin set.
```

To import, click **Import YAML**, choose the file or paste it, and click **Import profile**. The panel refuses a file without `version: 1`, with fields it does not know (such as nginx text), with more than one document or larger than 64 KiB, and every value it would refuse in the form. The name must not be taken: edit it in the text field to import a profile a second time.

![Importing a profile](images/profile-import.png)

From the command line, the same works through `hostashi api`; a token needs the scope `settings:write` to change profiles:

```sh
hostashi api sites export-profile agency-wp > agency-wp.yaml
jq -Rs '{yaml: .}' agency-wp.yaml | hostashi api sites import-profile -d -
```

Own profiles do not carry nginx snippets. For extra nginx rules, an admin adds a custom snippet on the site's **Operations › nginx** tab.

## Install WordPress

Any active PHP site can get WordPress in one step. The panel creates a database and its user, then WP-CLI downloads and installs WordPress as the site's user. The PHP site's own PHP version runs it.

1. Open the site and go to the **App › WordPress** tab. The tab is there for active PHP sites whose web root is empty or holds WordPress.
2. Under **WordPress**, fill in the site title, the language, the admin user and the admin email. Do not call the admin user `admin`: bots try that name first.
3. Leave **Generate a strong admin password** on, or set your own of 12 to 128 characters.
4. Click **Install WordPress**.

![The WordPress install form](images/site-wordpress.png)

The **web root must be empty**; WordPress installs only into an empty folder. The database is called `<site>_wp`, with `-` in the site name turned into `_`; if that name is taken, the panel uses `<site>_wp2` and so on. It counts for the site's databases like any other, see [Databases](Databases.md).

A generated password is shown **once**, together with the login address, the user and the database. Copy it before you click **I have saved it**; the panel does not keep it. A lost password can be reset from the WordPress login page.

![The admin password, shown once](images/site-wordpress-password.png)

The install takes about a minute. The card shows its progress and, at the end, the log of WP-CLI. The log stays readable afterwards under **Operations › Logs › WordPress install**, see [Site logs](Site-logs.md). A site whose profile was *Generic PHP* gets the WordPress profile. The installed WordPress has file editing in the dashboard switched off (`DISALLOW_FILE_EDIT`).

After the install, a [Shell key](SSH-and-SFTP.md#wp-cli) gives you the `wp` command for WP-CLI on the site, with the site's PHP version.

### When the install fails

The card shows the error and the log. The database stays. If the web root is empty, the form is there again; otherwise empty it in the [file manager](File-manager.md) or over [SSH](SSH-and-SFTP.md), or use **Reinstall WordPress**. Delete the database on the **Databases** tab if you no longer need it.

### Reinstall WordPress

The **App › WordPress** tab looks at the web root itself. It says **WordPress is installed** when it finds `wp-config.php` or `wp-includes/version.php`, also for a WordPress you installed by hand. If you delete WordPress in the file manager, the install form comes back.

![WordPress is installed](images/site-wordpress-installed.png)

**Reinstall WordPress** replaces everything in the web root with a new WordPress:

1. Back up the site first, see [Backups](Backups.md). A reinstall cannot be undone.
2. Click **Reinstall WordPress**, fill in the form as for a new install, and type the site's name to confirm.
3. Click **Reinstall WordPress** again.

![The reinstall form](images/site-wordpress-reinstall.png)

The install run empties the web root first, as the site's user, then installs WordPress into a new database (`<site>_wp2` if `<site>_wp` is taken). Themes, plugins, uploads and every other file in the web root are gone. The old WordPress database, the one `wp-config.php` names, is deleted once the install started, but only if it belongs to the site and has a quick install's name (`<site>_wp` to `<site>_wp9`). Any other database stays; delete it on the **Databases** tab if you no longer need it.

## WordPress overview

Once WordPress is installed, quick install or not, the **App › WordPress** tab also shows a **WordPress overview**:

- the WordPress version, and the newer version WordPress offers, if any;
- when the panel last checked and how many updates are waiting;
- the plugins and themes with their status, their version and an offered update, those with an update first. The **Auto-updates** column shows whether WordPress updates one in the background by itself.

![The WordPress overview](images/site-wordpress-overview.png)

The panel reads the overview with WP-CLI as the site's user, in its own run next to the install. It reads it again by itself when you open the tab and the last check is older than six hours; **Check now** reads it at once. Only one WordPress run of a site goes at a time: while another one is going on, **Check now** says so.

The run does not load the site's plugins and themes, so a broken plugin cannot stop it. Plugins that update through their own servers instead of wordpress.org, such as some paid ones, may therefore not show their updates here.

If WordPress cannot be read, for example because its database is not reachable, the card shows WP-CLI's error and its output.

## Updating WordPress, plugins and themes

The overview updates WordPress itself, plugins and themes:

- **Update WordPress** next to the version updates the core.
- **Update all** at the top updates everything that has an update waiting.
- The boxes in front of the plugins and themes select single ones. The bar above the table then offers **Update** for the selected ones that have an update, and **Turn auto-updates on** or **off** for WordPress's own background updates of them.

![Plugins selected for an update](images/site-wordpress-select.png)

Every update first writes a dump of the site's database. Without that dump nothing is updated. Then WP-CLI updates as the site's user, without loading the site's plugins, and the panel reads the overview again and empties the site's page cache. The card lists what changed, item by item, with WP-CLI's message for an item that could not be updated and the whole output under **Show log**.

![The result of an update](images/site-wordpress-update-result.png)

### Database dumps and restore

The dumps are kept in the site's home under `.hostashi/wordpress/dumps`, readable only by the site's user; updates keep the newest three. Site backups include them. The **Database dumps** card lists them.

**Restore** loads one back into the site's database after you typed the site's name. This replaces the whole database: posts, comments, orders and settings since the dump are lost. Files, plugins and themes stay as they are, so a plugin that changed its tables in an update may need its old version too. After the restore the panel flushes WordPress's object cache, reads the overview again and empties the page cache.

![Restoring a database dump](images/site-wordpress-restore.png)

An API token needs the scope `databases:delete` as well as `sites:write` to restore a dump.

## Scheduled events: a cron job instead of WP-Cron

WordPress has its own scheduler, WP-Cron, for publishing planned posts, checking for updates and the jobs of plugins. It runs only when someone visits the site, and it slows down that visit. On a quiet site planned posts appear late; on a busy one every visit pays for the check.

The **Scheduled events** card in the **WordPress** tab switches this to a cron job of the panel. The panel sets `DISABLE_WP_CRON` in `wp-config.php`, and a cron job runs `wp cron event run --due-now` every 5 minutes as the site's user, with or without visitors. A quick install switches it on at once.

![The Scheduled events card](images/site-wordpress-cron.png)

The job appears under [Cron jobs](Cron-jobs.md), marked **WordPress**. There you can run it by hand, see its output or pause it; to change or remove it, switch it off in the **WordPress** tab. The job follows the constant in `wp-config.php`: if you delete `DISABLE_WP_CRON` there yourself, the panel removes the job the next time it reads the site's WordPress, and adds it again when the constant comes back.

![The WordPress job in the cron list](images/site-cron-wordpress.png)

## The page cache empties itself when content changes

With the **WordPress** or **WooCommerce** rules of the page cache (tab **Cache**), the panel puts a small must-use plugin into the site, `wp-content/mu-plugins/hostashi.php`. When you publish, change or delete a post or page, approve a comment, change menus, widgets, categories, the theme or the settings, turn a plugin on or off, delete a plugin or theme, save a file in the plugin or theme editor, or update WordPress, a plugin or a theme, the plugin writes the file `~/.hostashi/purge` in the site's home. The server watches that file and empties the site's page cache at once, so visitors see the new content without waiting for the cache time to run out.

The plugin has no password or token and cannot reach the panel: it only writes that file. Many changes in a short time empty the cache once at first and once more after a few seconds. The **Purge** button on the **Cache** tab still empties the cache at once.

Must-use plugins load without being switched on and cannot be switched off in WordPress. With other page cache rules, or with the page cache off, the panel removes the plugin again. If you changed the file yourself, the panel replaces it while the WordPress rules are on, and leaves it alone otherwise.

## Moving WordPress to a new domain

WordPress stores its own address, and every link to it, in its database. When you [change the primary domain](Domains-and-HTTPS.md#change-the-primary-domain) of a site with WordPress, the form offers **Change WordPress's addresses** and turns it on by default. The panel then rewrites the database once the new domain is live. When the change waits for its certificate, the panel rewrites WordPress only after that.

The rewrite runs as the site's user, with the site's plugins and themes switched off:

1. A dump of the database is written, as before an update (see [Database dumps and restore](#database-dumps-and-restore)).
2. Every link to the old primary domain and its `www` name becomes the new domain, written with `//` as well as escaped as `\/\/` (in block attributes). The `guid` column keeps the old addresses, as WordPress wants. Links that still use the other scheme on the new domain get the site's scheme.
3. The object cache and the page cache are emptied.

Redirect domains and mail addresses are not rewritten. While the rewrite runs, the **WordPress** tab shows it. If it fails, the tab shows WP-CLI's error and the dump that was written before it, with **Try again** and **Dismiss**. The audit log records each rewrite.

![A failed rewrite on the WordPress tab](images/site-wordpress-rewrite-failed.png)
