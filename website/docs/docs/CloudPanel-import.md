---
tags:
  - Migration
  - Server admin
---

# Moving from CloudPanel

**For:** panel admins.
{ .hs-for }

Hostashi can take over the sites of a CloudPanel server: their domains, files, databases, PHP settings, cron jobs, SSH keys and checked nginx directives. The move goes from the old server to a **new** server with Hostashi; the old server keeps running until every site is switched, and is turned off afterwards.

Open **Administration → Migration**, tab **CloudPanel**. The page walks through these steps.

## 1. Connect the old server

1. Under **Old server**, enter its address and SSH port. Prefer the IP address: DNS names move during the migration. **Imports at the same time** sets how many sites copy at once, 1 to 4 (2 by default). More is faster but puts more load on both servers.
2. The panel shows an **`authorized_keys` line**. Add it to root's `~/.ssh/authorized_keys` on the old server. The key is locked: it can only read files over SFTP and reach the old server's database port, nothing else.
3. Under **Host key of the old server**, run the **fingerprint command** on the old server and compare. Confirm the matching key. Nothing is copied before that.

## 2. Give database access

To copy databases, Hostashi needs a read-only database user on the old server. Under **Database access**, the panel shows the **SQL for the old server**; run it there as the database root. Files are copied without it.

A new password replaces the old one. If you make a new one, run the new SQL on the old server too.

## 3. Scan the old server

Under **Scan reports**, choose **Scan old server**. Hostashi reads the CloudPanel configuration over the locked key from step 1; nothing runs on the old server and nothing there changes. With **Measure the space of each site** on, the scan also adds up each site's files, which takes longer; the result is an estimate and only sets the default disk limits. When the scan is done, the panel saves the report and opens its plan.

If the new server cannot reach the old one, create the report by hand instead (**Create and upload the report yourself**):

1. Download the `hostashi` archive for the old server's architecture (`linux_amd64` or `linux_arm64`) from the [releases](https://github.com/maki-it/hostashi/releases), check it against `SHA256SUMS` and unpack it on the old server.
2. Run the **scan command** shown on the page as root:

   ```sh
   ./hostashi cloudpanel scan -json -full > hostashi-scan.json
   ```

   It only reads the CloudPanel configuration and changes nothing. The report can contain passwords from nginx snippets and cron commands: keep it private and delete it from the old server afterwards.
3. Upload `hostashi-scan.json` under **Scan reports**.

The report lists every site and what can be taken over. **Show plan** shows what Hostashi would create for a site and which entries it skips.

## 4. Move each site

Do this site by site. You can start the imports of several sites one after the other: as many as set under **Imports at the same time** copy at once, the others show **Waiting in line** with the number of imports before them and start in the order you started them. A site has one import at a time.

1. **Create the site.** The site gets the old domains, its PHP version and settings, cron jobs and SSH keys (as SFTP only; switch a key to Shell afterwards if needed). It has no certificate yet; HTTPS follows after the DNS switch. If the old site sent `www.example.com` to `example.com` (or the other way round), the new site gets the same [www redirect](Domains-and-HTTPS.md#redirect-to-or-from-www); other redirect hosts become [redirect domains](Domains-and-HTTPS.md#change-the-domains-of-a-site) of the site. A site the scan found WordPress in gets the WordPress [application profile](Application-profiles.md): `xmlrpc.php` is blocked, PHP never runs in `wp-content/uploads` and `wp-login.php` is rate limited. If the site needs `xmlrpc.php`, for example for Jetpack, allow it on the site's **Security › Hardening** tab.
2. **Files and databases.** Start the import. The old files land in `cloudpanel-import` in the site's home, and the web root stays as it is. Below, choose the databases to copy, one row each: on the left the name on the old server, on the right the database of the site here. Rows start with the databases the scan read from the old site's configuration (`wp-config.php`, TYPO3's `settings.php` or `LocalConfiguration.php` with `additional.php`, or `DATABASE_URL`/`DB_DATABASE` in `.env`), under their name on the old server, each going into the site's database of the same or the derived name. Only names are read, never passwords, and only databases on the old server's own MariaDB count. Without any found, rows start with the site's databases under the same name; change the old name where it differs (old names may contain capitals and `-`). A site without databases, such as a static one, starts without a row, and an empty row is left out. For a database the site does not have yet, choose **Create new**: it is named after the old one (`shop-live` becomes `shop_live`) and created with a user of the same name when the import starts. The panel shows that user's password once; put it into the site's configuration (for WordPress, step 5 does that). The dumps are loaded into the databases shortly after.
3. **Custom nginx.** Directives from the old site are shown once for checking. Check every line, then save them; they are active right away.
4. **Final sync.** Shortly before the DNS switch, run the import again. Then choose **Use imported files as web root**.
5. **WordPress database.** For a site the scan found WordPress in, the **WordPress database** card shows `DB_NAME`, `DB_USER` and `DB_HOST` from the imported `wp-config.php` and proposes the database the import copied into, with its user. **Write to wp-config.php** gives that user a new password and writes the database, the user, `localhost` and the password into the file, as the site user. The password is not shown anywhere; anything else that logs in as this user needs a new one too. The previous file is kept as `~/.hostashi/import/wp-config-<time>.php`, outside the web root.
6. **DNS switch.** The panel shows the records to set for every domain: point them to this server and remove all other `A` and `AAAA` records. It asks all name servers of each domain's zone directly, so a resolver's cache does not delay the check, and once every one of them points the domains here it gets the certificate and turns on HTTPS. Lower long DNS TTLs to 300 seconds a day before, so the switch is quick.
7. **Clean up the site.** Once the site works from this server, the **Clean up** card at the end lists what the import left in the site's home: the database dumps in `cloudpanel-import-db`, the web root from before the import (`htdocs-before-import-<time>`) and imported files that were never made the web root and the copies of `wp-config.php` from step 5. Only these names are listed; the web root and the site's other files never are. Imported files not in use start unticked, since they may still wait for step 4. Type the site's name to delete the ticked entries for good. The dumps hold a full copy of the old databases, so do not keep them longer than needed.

## Node.js, Python and reverse proxy sites

- A **Node.js** site becomes a Node.js site. It gets the newest Node.js line installed on this server (install one on the Node.js page first), or another line you choose. Its app gets a new port in `PORT` and stays stopped until you set the start command on the site's **App › Web** tab, after the final sync. The old process manager, for example pm2, is not taken over.
- A **Python** site becomes a Python site. It gets the newest Python line installed on this server (install one under **Python versions** first), or another line you choose; the old version is not scanned. Hostashi makes `~/.venv`. The app gets a new port in `PORT` and stays stopped. After the final sync, install the packages into `~/.venv` over SSH (the plan names `requirements.txt` or `pyproject.toml` when the scan found one), then set the start command on the site's **App › Web** tab. The old process manager is not taken over.
- A **reverse proxy** site becomes a reverse proxy site to the same target. It has no Linux account here, so there are no files, databases, cron jobs or SSH keys to move: skip step 2. A target on the old server itself, such as `127.0.0.1`, cannot be taken over. An `https` target's certificate is checked; turn the check off in the site's settings if the target uses a self-signed certificate.

## 5. Clean up

When every site is switched and cleaned up (step 7 above):

- **Forget old server** in the panel, and remove the `authorized_keys` line and the read-only database user on the old server.
- Turn the old server off.

CloudPanel's own panel users and its backups are not taken over: invite the people again ([Users and roles](Users-and-roles.md)) and set up [backups](Backups.md) on the new server.
