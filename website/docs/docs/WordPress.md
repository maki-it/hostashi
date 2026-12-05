---
tags:
  - WordPress
  - PHP
---

# WordPress

**For:** everyone who can change the site.
{ .hs-for }

Hostashi installs WordPress on a PHP site in one step and then keeps an eye on it from the site's **App › WordPress** tab: versions and waiting updates, updates of core, plugins and themes with a database dump before each one, WP-Cron as a real cron job, and the move to a new domain. Everything runs with WP-CLI as the site's own user.

Other pages cover the rest of a WordPress site:

| What | Where |
|------|-------|
| Hardening rules for `wp-config.php`, uploads, `xmlrpc.php` and the login | [Application profiles](Application-profiles.md) |
| Blocking addresses after failed logins | [Login protection](#login-protection) below and [Firewall](Firewall.md#blocked-after-failed-logins) |
| Keeping pages without starting PHP | [Page cache](Page-cache.md) |
| Keeping database results in memory | [Object cache](Object-cache.md#wordpress) |
| The `wp` command over SSH | [SSH and SFTP](SSH-and-SFTP.md#wp-cli) |
| A copy for testing changes | [Staging and copies](Staging-and-copies.md) |
| Moving a WordPress site from CloudPanel | [Moving from CloudPanel](CloudPanel-import.md) |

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

## Login protection

With the **WordPress** or **WooCommerce** [application profile](Application-profiles.md), nginx rate-limits `wp-login.php`, and fail2ban watches it: after 10 failed WordPress logins within 10 minutes the address is blocked for an hour, on the whole server. Details, the list of blocked addresses and the never-block list are under [Firewall](Firewall.md#blocked-after-failed-logins).

To keep a site out of this check, remove `wp-login.php` from its rate limited files on the site's **Security › Hardening** tab. Do not call the admin user `admin`: bots try that name first.
