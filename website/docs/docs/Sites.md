---
tags:
  - Sites
---

# Sites

**For:** panel admins and managers. Users see and change only the sites they were given.
{ .hs-for }

A site is everything that answers for a set of domains: the web server configuration, the certificate and, for most types, its own Linux user with a home folder, its own PHP, Node.js or Python processes, cron jobs, SSH access and limits. Sites cannot read each other's files.

![The Sites page with six sample sites](images/sites.png)

## Site types

| Type | For | Linux user and files |
|------|-----|----------------------|
| **PHP** | WordPress, Laravel, TYPO3 and other PHP software | yes |
| **Static** | HTML, CSS and JavaScript, for example the build of a static site generator or a single-page app | yes |
| **Node.js** | an app such as Next.js, Nuxt or Express that runs all the time; requests go to its port | yes |
| **Python** | a Django, Flask or FastAPI app that runs all the time, from its own environment; requests go to its port | yes |
| **App** | a program of your own, for example a Go or Rust service, that runs all the time; requests go to its port | yes |
| **Reverse proxy** | passing every request to another web server, for example an app in your network | no |
| **Redirect** | sending every address to another one, for example an old domain to the new one | no |

A site without a Linux user has no files, cron jobs, SSH access or limits. [Site types](Site-types.md) describes each type and how to change it later.

To see the sites of one type, pick it in the type filter above the list. For PHP, Node.js and Python it also offers each version in use, for example **PHP 8.4**. Under **Server → Runtimes**, the number of sites beside a version links to the list with that filter. The filter stays in the address, so you can bookmark it.

## Create a site

1. Open **Hosting → Sites** and choose **New site**.
2. **Domains:** one per line. The first one is the primary domain.
3. **Name:** filled in from the first domain (`www.shop.example.com` becomes `shop-example`), until you type your own. 2 to 32 characters, lowercase letters, digits, `_` and `-`. For sites with files the name is also the Linux user and the home folder, `/home/<name>`, and cannot be changed later.
4. **Display name (optional):** free text up to 64 characters, shown in the panel instead of the name. It is filled in with the first domain, without `www.`. It can be changed later, see [Rename a site](#rename-a-site).
5. **Type:** see the table above. For PHP choose the version; only installed versions are listed (more under **Server → Runtimes › PHP**).
   For PHP also choose the **Application**, such as WordPress or Laravel. It brings the hardening rules, see [Application profiles](Application-profiles.md).
6. **HTTPS with a Let's Encrypt certificate:** leave it on. The domains must already point to this server, see [Domains and HTTPS](Domains-and-HTTPS.md).
7. If the server has more than one storage pool, choose where the site's home lives. An admin can [move the site to another pool](Moving-a-site.md) later.

Choose **Create site**. The panel opens the new site; it is live right away. Until the certificate is there, it answers over HTTP.

Upload your files with SFTP ([SSH and SFTP](SSH-and-SFTP.md)) or the [file manager](File-manager.md). For PHP and static sites, the web root is `/home/<name>/htdocs`; another folder can be set on the site's **App › Web** tab.

![The form for a new site](images/site-new.png)

## The tabs of a site

The tabs are grouped in the bar at the top of the site.

| Group › tab | What you do there |
|-------------|-------------------|
| **Overview** | state, display name, [notes](#notes), last [backup](Backups.md), [copy and staging](Staging-and-copies.md), [move to another pool](Moving-a-site.md), availability (enable, disable), delete |
| **Domains & HTTPS** › Domains, HTTPS | [domains, certificate and HSTS](Domains-and-HTTPS.md) |
| **App** › Web | web root folder, single-page app fallback, asset caching; the app, proxy or redirect settings; search engines (noindex); [changing the type](Site-types.md#change-the-type) |
| **App** › PHP | PHP version, [settings](PHP-settings.md) and [PHP on demand](PHP-on-demand.md) |
| **App** › WordPress | [install, update and move WordPress](WordPress.md) |
| **App** › Cache | the [page cache](Page-cache.md) and the [object cache](Object-cache.md) |
| **App** › Cron | [scheduled jobs](Cron-jobs.md) |
| **Files** › File manager, Git deploy | the [file manager](File-manager.md); [deploys from a Git repository](Git-deploy.md), rollbacks and the webhook |
| **Security** › Access, Hardening, Security headers, Virus scan, SSH & SFTP | [IP rules and password protection](Access-protection.md), [hardening rules](Application-profiles.md), [security headers](Security-headers.md), [virus scan](Virus-scan.md), [keys for logging in as the site's user](SSH-and-SFTP.md) |
| **Operations** › Usage, Services, Limits, Logs, Real IP, nginx | [CPU, memory, disk and traffic](Site-usage.md), the site's services (admins), [limits](Limits.md), [logs](Site-logs.md), the [visitor's real address](Real-visitor-address.md), own nginx directives (admins) |

Tabs that do not apply to a site's type are not shown: PHP, WordPress and Cache only on sites with PHP, WordPress only when the web root is empty or holds WordPress.

To act on several sites at once, such as backing up or purging the page cache of a whole selection, see [Bulk actions](Bulk-actions.md).

## Rename a site

Open the site, choose **Actions → Rename…** in its header, set the **Display name** and choose **Save display name**. The panel then shows it in the site list and as the page title; **Remove display name** goes back to the name.

The name you chose when creating the site stays the site's system name: the Linux user, the home folder `/home/<name>`, the SSH and SFTP login, and the name in the [API and command line](Command-line.md). The site page always shows it next to the display name. Changing the display name changes nothing on the server and needs no restart.

The display name is plain text: up to 64 characters, no line breaks and no control characters.

![The Rename card of a site with a display name](images/site-rename.png)

## Notes

The **Overview** of a site holds notes for contacts and special cases, such as who to ask before a big update. There are two:

- **Internal note:** admins and managers read and write it. Agencies and users do not see it.
- **Agency note:** admins, managers and the [agency](Users-and-roles.md#what-an-agency-may-do) of the site read and write it. Users do not see it.

Choose **Add note** or **Edit note**, write and choose **Save note**; an empty note is removed. A note is plain text of up to 10,000 characters. Web addresses (`https://…`) and email addresses become links, nothing else is formatted. Below the note the panel shows who changed it last and when. The [audit log](Audit-log.md) records each change with the length of the note, not its text.

Do not put passwords into notes: they are stored unencrypted in the panel's database and go along when you [move to a new server](Moving-to-a-new-server.md). Deleting a site deletes its notes; a copy or staging site starts without them.

In the site list, a note icon beside the name shows that a site has notes you may read. Hovering it shows the first line of each.

![The internal and the agency note of a site](images/site-notes.png)

## Disable a site

On **Overview → Availability**, **Disable** shows a maintenance page to every visitor and stops the site's PHP. Files, databases and settings stay. **Enable** brings it back.

### Your own maintenance and parking pages

Under **Maintenance pages** you can upload your own page: one `.html` file, or a `.zip` file with `index.html` at the top and its CSS, JavaScript, images and fonts. Write `%%DOMAIN%%` in the HTML where the visitor should see the domain they opened, for example `<p>%%DOMAIN%%</p>`. The web server puts in the visited domain in lower case, such as `www.example.com`; internationalized domains appear in their ASCII form (`xn--…`). The preview shows `example.com`. The placeholder is replaced in HTML files only, not in CSS or JavaScript.

## Delete a site

On **Overview → Delete site**. This deletes the site **with its files and databases** and cannot be undone. Backups stay until you delete them or they expire, see [Backups of deleted sites](Restore-a-backup.md#backups-of-deleted-sites).

Administrators can delete the backups in the same step: tick **Also delete the site's backups**. It is off by default and only shown when the site has snapshots. The next backup run removes every snapshot of the site; until then, **Keep backups** on the Backups page takes it back. Once removed, the snapshots cannot be restored.

![Deleting a site together with its backups](images/site-delete-backups.png)

To keep the domains answering, you can park them in the same step: choose the domains to park and a parking page. Domains you leave out are free afterwards. See [Parked domains](Parked-domains.md).
