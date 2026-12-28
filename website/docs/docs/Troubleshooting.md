---
tags:
  - Troubleshooting
  - Monitoring
  - Server admin
---

# Troubleshooting

**For:** panel admins and server admins.
{ .hs-for }

When something on the server or a site does not work, start with the health checks. They name most problems together with what to do.

## 1. Look at the health checks

In the panel, open **Server → Health**. On the server, run:

```sh
sudo hostashi doctor
```

Both run the same checks without changing anything: nginx, PHP, MariaDB, certificates, backups, storage pools and disk quota, fail2ban, updates and every site. Each warning or failure comes with a hint, for example the exact command to restart a service. `hostashi doctor -json` prints the same as JSON, and the exit code is `3` when a check failed. With [Checkmk](Checkmk.md) or [metrics](Metrics.md) you see the same problems in your monitoring.

## 2. Look at the logs

| What | Where |
|------|-------|
| A site's requests, nginx errors and PHP errors | the site's **Operations › Logs** tab, see [Site logs](Site-logs.md) |
| The output of a Node.js, Python or app site, and of WordPress runs | the same tab; on the server under `/var/log/hostashi/app/<site>/` |
| Cron jobs | the **Cron** tab shows the output of each run, see [Cron jobs](Cron-jobs.md) |
| Git deploys | the **Git deploy** tab keeps the log of each deploy |
| Panel and agent | `journalctl -u hostashi -u hostashi-agent` |
| A site's PHP | `journalctl -u hostashi-php-<version>@<site>` |
| Installer and upgrades | `/var/log/hostashi-install.log`, `/var/log/hostashi-upgrade.log` |
| Who changed what in the panel | the [audit log](Audit-log.md) |

All services and files are listed under [Ports and files](Ports-and-files.md).

## Common problems

### A site shows 502 or 503

1. Open the site's **Overview**: is it disabled, in maintenance, or still being created?
2. Read the PHP error log on the site's **Logs** tab. A fatal error in the application shows up there, not in the panel.
3. Check the site's PHP on the server. The health checks name its unit, for example:

    ```sh
    systemctl status hostashi-php-8.4@shop
    ```

4. A site that hits its memory or process limit gets errors under load. The **Usage** tab shows how close it is, see [Site usage](Site-usage.md) and [Limits](Limits.md).

With [PHP on demand](PHP-on-demand.md), the first request after a quiet period takes a little longer while PHP starts; that is not an error.

### A site shows a 500 error or a white screen

The site's PHP code stopped with an error. Visitors see no details, because PHP does not show errors in pages by default.

1. Read the PHP error log on the site's **Operations › Logs** tab. The last lines name the file and the error.
2. If it started after an update or a change, take that back: switch off the plugin or theme the log names, [roll back the deploy](Git-deploy.md) or [restore a backup](Backups.md#restore-a-backup).
3. If the log says `Allowed memory size … exhausted`, a request needed more than PHP's memory limit. Raise it in the [PHP settings](PHP-settings.md).

### A site is slow

1. Open the site's **Operations › Usage** tab. If CPU or memory is at the limit, raise the [limits](Limits.md) or find out what needs so much, see [Site usage](Site-usage.md).
2. For WordPress and other PHP sites, switch on the [page cache](Page-cache.md) and the [object cache](Object-cache.md).
3. If crawlers cause much of the traffic, slow them down or block them, see [Application profiles](Application-profiles.md#ai-crawlers).

### PHP misses an update

After an update of PHP, the health checks warn that a site's PHP runs old code and name the units to restart. Restart exactly the units in the hint, one per site:

```sh
sudo systemctl restart hostashi-php-8.4@shop hostashi-php-8.3@blog
```

Each site may run another PHP version, so never build the unit names from one version for all sites. Starting a unit with the wrong version starts a second, broken PHP for that site.

### nginx does not serve the current settings

When the health checks report that nginx serves an older generation, or that files of its configuration were changed by hand, send the stored state to the web server again. Log in with the [command line](Command-line.md) first, then run:

```sh
hostashi api system sync-web
```

Changes made by hand in the generated nginx files are replaced by the next change. Put your own directives into the site's nginx snippets instead (**Operations › nginx**, admins).

### No certificate for a domain

Let's Encrypt checks each name over port 80. Check that the domain's DNS records point to this server and that port 80 is open in every firewall in front of it. The **HTTPS** tab shows the error and tries again within the hour; see [Domains and HTTPS](Domains-and-HTTPS.md). For wildcards, or when port 80 cannot be reached, use a [DNS account](DNS-accounts.md).

### Someone cannot reach the server or the panel

fail2ban may have blocked their address after failed logins. Look under **Server → Firewall → Blocked addresses**, or run `sudo hostashi firewall bans -address 203.0.113.7`, and unblock it there or with `sudo hostashi firewall unban 203.0.113.7`. Addresses that must never be blocked go on the never-block list. See [Firewall](Firewall.md#blocked-after-failed-logins).

### Locked out of the panel

Lost your password or second factor and there is no other admin? See [Recovery](Recovery.md).

### A backup failed

The **Backups** page shows the reason, and admins get an email if [email notifications](Email-notifications.md) are set up. **Test connection** on the backup target checks the target alone. See [Backups](Backups.md).

### Disk limits are not enforced

Right after the install, disk quota waits for a reboot; the health checks say so. Reboot the server once. Storage pools on other volumes need project quota of their own, see [Command line](Command-line.md).

### An upgrade stopped

If `apt upgrade` reports an error for `hostashi`, the panel runs on as far as possible. Read `/var/log/hostashi-upgrade.log`, fix the cause it names, then run:

```sh
sudo dpkg --configure -a
```

To go back to the version before, see [Install](Install.md#going-back-to-an-older-version).

## Asking for help

Open an issue in the [repository](https://github.com/maki-it/hostashi/issues) with the Hostashi version, the distribution and what `sudo hostashi doctor` says. Replace domain names, addresses and user names you do not want to make public. Security problems go to [SECURITY.md](https://github.com/maki-it/hostashi/blob/main/SECURITY.md), not to a public issue.
