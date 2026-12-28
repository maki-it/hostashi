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

Hidden files and folders such as `.git`, `.env` or `.htaccess` are always blocked with 404, whatever the profile. nginx does not read `.htaccess` files, so rules in them have no effect. `/.well-known` stays open, so Let's Encrypt and other checks keep working.

## AI crawlers

AI crawlers can load a site with a great many requests, for example when they try every combination of a search form or a filter list. Each of those pages runs PHP, and the [page cache](Page-cache.md) doesn't help because every combination is a new address. **AI crawlers** in the hardening card chooses what nginx does with them:

| Choice | What nginx does |
|--------|-----------------|
| **Treat like everyone else** (default) | nothing of its own |
| **Slow down** | all AI crawlers together get at most 60 requests per minute to the site, 10 more at once, then 429; answers in AI search stay possible |
| **Block** | 403 for AI crawlers; the site then also drops out of these vendors' AI search |

Hostashi recognizes them by the name in their User-Agent: `GPTBot`, `OAI-SearchBot`, `ChatGPT-User`, `ClaudeBot`, `Claude-User`, `Claude-SearchBot`, `anthropic-ai`, `PerplexityBot`, `Perplexity-User`, `CCBot`, `Bytespider`, `Amazonbot`, `meta-externalagent`, `meta-externalfetcher`, `cohere-ai`, `Diffbot`, `DuckAssistBot`, `MistralAI-User` and `YouBot`. The list comes with Hostashi and is updated with its releases. Ordinary visitors and search engines such as Googlebot or Bingbot are never affected.

- `robots.txt` and Let's Encrypt challenges always stay reachable, so crawlers can still read the site's own rules.
- Crawlers that pose as a browser are not caught. Against those, use a CDN or the [firewall](Firewall.md).
- The choice is part of the profile's rules: own profiles can set it (`aiCrawlers: limit` or `block` in YAML), and the site's user may change it for their own site.
- It applies to static and PHP sites. Reverse proxy and app sites have no hardening rules.

If the site has its own `robots.txt`, a `Disallow` for search and filter addresses is the polite way as well, but crawlers only read it again after a while, and not every crawler honours it.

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

## WordPress

Installing, updating and moving WordPress is on its own page: [WordPress](WordPress.md).
